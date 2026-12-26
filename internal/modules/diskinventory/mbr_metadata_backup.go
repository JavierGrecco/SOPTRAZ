package diskinventory

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
	"time"
)

const (
	MBRMetadataBackupSchemaVersion   = "1.0.0"
	MBRMetadataBackupMaxArchiveBytes = 2 << 20
	MBRMetadataBackupMaxEBRs         = 128
	maxDisposableVirtualDiskBytes    = 1 << 30
)

var ErrMBRMetadataBackupRejected = errors.New("MBR/EBR metadata backup rejected")

type MBRMetadataBackupRegion struct {
	Name          string `json:"name"`
	ArchivePath   string `json:"archive_path"`
	StartLBA      uint64 `json:"start_lba"`
	SectorCount   uint64 `json:"sector_count"`
	CapturedBytes uint64 `json:"captured_bytes"`
	SHA256        string `json:"sha256"`
}

type MBRMetadataBackupManifest struct {
	SchemaVersion          string                    `json:"schema_version"`
	CapturedAt             time.Time                 `json:"captured_at"`
	Purpose                string                    `json:"purpose"`
	SourceStableID         string                    `json:"source_stable_id"`
	DiskSizeBytes          uint64                    `json:"disk_size_bytes"`
	LogicalSectorSize      uint32                    `json:"logical_sector_size_bytes"`
	PhysicalSectorSize     uint32                    `json:"physical_sector_size_bytes"`
	BusType                uint32                    `json:"bus_type"`
	MBRDiskSignatureSHA256 string                    `json:"mbr_disk_signature_sha256,omitempty"`
	PartitionCount         uint32                    `json:"partition_count"`
	LogicalPartitionCount  uint32                    `json:"logical_partition_count"`
	EBRCount               uint32                    `json:"ebr_count"`
	ReadOnlySource         bool                      `json:"read_only_source"`
	ExclusiveAccessProven  bool                      `json:"exclusive_access_proven"`
	MutationsApplied       bool                      `json:"mutations_applied"`
	RestoreEnabled         bool                      `json:"restore_enabled"`
	DiskWritesEnabled      bool                      `json:"disk_writes_enabled"`
	Regions                []MBRMetadataBackupRegion `json:"regions"`
	ScopeNote              string                    `json:"scope_note"`
}

type MBRMetadataBackup struct {
	Manifest      MBRMetadataBackupManifest `json:"manifest"`
	Archive       []byte                    `json:"-"`
	ArchiveBytes  uint64                    `json:"archive_bytes"`
	ArchiveSHA256 string                    `json:"archive_sha256"`
}

type mbrMetadataBackupPayload struct {
	region MBRMetadataBackupRegion
	data   []byte
}

// BuildMBRMetadataBackup preserves only the MBR sector and the EBR sectors
// reached by a complete, validated chain. It never writes to the source disk.
func BuildMBRMetadataBackup(
	ctx context.Context,
	reader io.ReaderAt,
	inventory PhysicalDiskPartitionInventory,
) (MBRMetadataBackup, error) {
	var result MBRMetadataBackup
	if ctx == nil {
		ctx = context.Background()
	}
	if reader == nil || !ValidPhysicalDiskFingerprint(inventory.Device.StableID) ||
		!inventory.IdentityVerified || !inventory.PhysicalBusSupported ||
		!inventory.ReadOnlyHandle || inventory.MutationsApplied ||
		inventory.CollectionStatus != CollectionOK ||
		inventory.DiskSizeBytes == 0 ||
		(inventory.LogicalSectorSizeBytes != 512 && inventory.LogicalSectorSizeBytes != 4096) ||
		inventory.PartitionTable.Scheme != PartitionSchemeMBR ||
		inventory.PartitionTable.Status != PartitionTableValid ||
		inventory.PartitionTable.Integrity != PartitionIntegrityMBRStructural ||
		inventory.ExclusiveAccessProven {
		return result, fmt.Errorf("%w: source identity, read-only state, geometry or complete MBR/EBR map is not verified", ErrMBRMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	sectorSize := uint64(inventory.LogicalSectorSizeBytes)
	if inventory.DiskSizeBytes > math.MaxInt64 ||
		inventory.DiskSizeBytes%sectorSize != 0 ||
		inventory.PartitionTable.DiskSizeBytes != inventory.DiskSizeBytes ||
		inventory.PartitionTable.LogicalSectorSizeBytes != inventory.LogicalSectorSizeBytes ||
		inventory.PartitionTable.TotalSectors != inventory.DiskSizeBytes/sectorSize {
		return result, fmt.Errorf("%w: disk geometry does not match the inspected inventory", ErrMBRMetadataBackupRejected)
	}

	before, err := ParsePartitionTable(reader, inventory.LogicalSectorSizeBytes, inventory.DiskSizeBytes)
	if err != nil || !reflect.DeepEqual(before, inventory.PartitionTable) {
		return result, fmt.Errorf("%w: on-disk MBR/EBR map no longer matches the selected inventory", ErrMBRMetadataBackupRejected)
	}
	ebrLBAs := before.MBRLogicalSectorLBAs()
	if len(ebrLBAs) > MBRMetadataBackupMaxEBRs {
		return result, fmt.Errorf("%w: EBR chain exceeds the configured limit", ErrMBRMetadataBackupRejected)
	}

	payloads := make([]mbrMetadataBackupPayload, 0, len(ebrLBAs)+1)
	addRegion := func(name, archivePath string, lba uint64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if lba >= before.TotalSectors || lba > math.MaxInt64/sectorSize {
			return fmt.Errorf("%w: metadata sector is outside disk bounds", ErrMBRMetadataBackupRejected)
		}
		raw, readErr := partitionReadExactAt(reader, inventory.DiskSizeBytes, lba*sectorSize, int(sectorSize))
		if readErr != nil {
			return fmt.Errorf("%w: cannot read metadata sector at LBA %d: %v", ErrMBRMetadataBackupRejected, lba, readErr)
		}
		digest := sha256.Sum256(raw)
		payloads = append(payloads, mbrMetadataBackupPayload{
			region: MBRMetadataBackupRegion{
				Name: name, ArchivePath: archivePath, StartLBA: lba,
				SectorCount: 1, CapturedBytes: sectorSize,
				SHA256: hex.EncodeToString(digest[:]),
			},
			data: raw,
		})
		return nil
	}
	if err := addRegion("mbr_sector", "raw/mbr-sector.bin", 0); err != nil {
		return result, err
	}
	for index, lba := range ebrLBAs {
		name := fmt.Sprintf("ebr_%04d", index+1)
		path := fmt.Sprintf("raw/ebr/%04d.bin", index+1)
		if err := addRegion(name, path, lba); err != nil {
			return result, err
		}
	}

	logicalCount := uint32(0)
	for _, partition := range before.Partitions {
		if partition.IsLogical {
			logicalCount++
		}
	}
	manifest := MBRMetadataBackupManifest{
		SchemaVersion:          MBRMetadataBackupSchemaVersion,
		CapturedAt:             time.Now().UTC().Round(0),
		Purpose:                "mbr_ebr_metadata_preservation",
		SourceStableID:         inventory.Device.StableID,
		DiskSizeBytes:          inventory.DiskSizeBytes,
		LogicalSectorSize:      inventory.LogicalSectorSizeBytes,
		PhysicalSectorSize:     inventory.PhysicalSectorSizeBytes,
		BusType:                inventory.BusType,
		MBRDiskSignatureSHA256: before.MBRDiskSignatureSHA256(),
		PartitionCount:         uint32(len(before.Partitions)),
		LogicalPartitionCount:  logicalCount,
		EBRCount:               uint32(len(ebrLBAs)),
		ReadOnlySource:         true,
		ExclusiveAccessProven:  false,
		MutationsApplied:       false,
		RestoreEnabled:         false,
		DiskWritesEnabled:      false,
		Regions:                make([]MBRMetadataBackupRegion, 0, len(payloads)),
		ScopeNote:              "Preservación read-only del sector MBR y de cada EBR alcanzable desde la partición extendida. No incluye código de arranque genérico, sectores no referenciados, datos de volúmenes ni permite restauración física. La validación de restauración se limita a archivos de imagen raw temporales desechables, no montados y sin dispositivo físico asociado.",
	}
	for _, payload := range payloads {
		manifest.Regions = append(manifest.Regions, payload.region)
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result, fmt.Errorf("encode MBR metadata manifest: %w", err)
	}

	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	writeEntry := func(name string, raw []byte) error {
		header := &zip.FileHeader{Name: name, Method: zip.Store}
		header.SetModTime(time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC))
		header.SetMode(0o600)
		entry, createErr := zipWriter.CreateHeader(header)
		if createErr != nil {
			return createErr
		}
		_, writeErr := entry.Write(raw)
		return writeErr
	}
	if err := writeEntry("manifest.json", manifestBytes); err != nil {
		_ = zipWriter.Close()
		return result, fmt.Errorf("write MBR metadata manifest: %w", err)
	}
	for _, payload := range payloads {
		if err := writeEntry(payload.region.ArchivePath, payload.data); err != nil {
			_ = zipWriter.Close()
			return result, fmt.Errorf("write MBR metadata sector %s: %w", payload.region.Name, err)
		}
	}
	if err := zipWriter.Close(); err != nil {
		return result, fmt.Errorf("close MBR metadata archive: %w", err)
	}
	if archive.Len() == 0 || archive.Len() > MBRMetadataBackupMaxArchiveBytes {
		return result, fmt.Errorf("%w: archive exceeds the configured size limit", ErrMBRMetadataBackupRejected)
	}

	after, err := ParsePartitionTable(reader, inventory.LogicalSectorSizeBytes, inventory.DiskSizeBytes)
	if err != nil || !reflect.DeepEqual(before, after) {
		return result, fmt.Errorf("%w: MBR/EBR map changed while metadata was captured", ErrMBRMetadataBackupRejected)
	}
	for _, payload := range payloads {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		current, readErr := partitionReadExactAt(reader, inventory.DiskSizeBytes, payload.region.StartLBA*sectorSize, len(payload.data))
		if readErr != nil || !bytes.Equal(current, payload.data) {
			return result, fmt.Errorf("%w: metadata sector %s changed during capture", ErrMBRMetadataBackupRejected, payload.region.Name)
		}
	}

	archiveBytes := append([]byte(nil), archive.Bytes()...)
	archiveDigest := sha256.Sum256(archiveBytes)
	result.Manifest = manifest
	result.Archive = archiveBytes
	result.ArchiveBytes = uint64(len(archiveBytes))
	result.ArchiveSHA256 = hex.EncodeToString(archiveDigest[:])
	return result, nil
}

// ValidateMBRMetadataBackup validates the ZIP, every raw-sector digest and the
// reconstructed MBR/EBR chain before the archive is used or exported.
func ValidateMBRMetadataBackup(backup MBRMetadataBackup) error {
	_, _, err := inspectMBRMetadataBackup(backup)
	return err
}

func inspectMBRMetadataBackup(backup MBRMetadataBackup) (PartitionTable, []mbrMetadataBackupPayload, error) {
	var empty PartitionTable
	manifest := backup.Manifest
	if len(backup.Archive) == 0 || uint64(len(backup.Archive)) != backup.ArchiveBytes ||
		backup.ArchiveBytes > MBRMetadataBackupMaxArchiveBytes ||
		!ValidPhysicalDiskFingerprint(manifest.SourceStableID) ||
		manifest.SchemaVersion != MBRMetadataBackupSchemaVersion ||
		manifest.Purpose != "mbr_ebr_metadata_preservation" ||
		manifest.DiskSizeBytes == 0 || manifest.DiskSizeBytes > math.MaxInt64 ||
		(manifest.LogicalSectorSize != 512 && manifest.LogicalSectorSize != 4096) ||
		manifest.DiskSizeBytes%uint64(manifest.LogicalSectorSize) != 0 ||
		manifest.EBRCount > MBRMetadataBackupMaxEBRs ||
		!manifest.ReadOnlySource || manifest.ExclusiveAccessProven ||
		manifest.MutationsApplied || manifest.RestoreEnabled || manifest.DiskWritesEnabled ||
		len(manifest.Regions) != int(manifest.EBRCount)+1 {
		return empty, nil, fmt.Errorf("%w: manifest or archive metadata is invalid", ErrMBRMetadataBackupRejected)
	}
	archiveDigest := sha256.Sum256(backup.Archive)
	if backup.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) {
		return empty, nil, fmt.Errorf("%w: archive SHA-256 does not match", ErrMBRMetadataBackupRejected)
	}
	zipReader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil || len(zipReader.File) != len(manifest.Regions)+1 {
		return empty, nil, fmt.Errorf("%w: ZIP structure is invalid", ErrMBRMetadataBackupRejected)
	}
	files := make(map[string]*zip.File, len(zipReader.File))
	for _, file := range zipReader.File {
		if file.Name == "" || strings.Contains(file.Name, "\\") ||
			strings.HasPrefix(file.Name, "/") || strings.Contains(file.Name, "../") ||
			file.Mode().IsDir() || file.Mode()&os.ModeSymlink != 0 {
			return empty, nil, fmt.Errorf("%w: unsafe ZIP entry", ErrMBRMetadataBackupRejected)
		}
		if _, exists := files[file.Name]; exists {
			return empty, nil, fmt.Errorf("%w: duplicate ZIP entry", ErrMBRMetadataBackupRejected)
		}
		files[file.Name] = file
	}
	manifestFile, exists := files["manifest.json"]
	if !exists || manifestFile.UncompressedSize64 > 64<<10 {
		return empty, nil, fmt.Errorf("%w: embedded manifest is absent or too large", ErrMBRMetadataBackupRejected)
	}
	manifestReader, err := manifestFile.Open()
	if err != nil {
		return empty, nil, fmt.Errorf("%w: cannot open embedded manifest", ErrMBRMetadataBackupRejected)
	}
	manifestBytes, readErr := io.ReadAll(io.LimitReader(manifestReader, (64<<10)+1))
	closeErr := manifestReader.Close()
	if readErr != nil || closeErr != nil || len(manifestBytes) > 64<<10 {
		return empty, nil, fmt.Errorf("%w: embedded manifest cannot be read", ErrMBRMetadataBackupRejected)
	}
	var embedded MBRMetadataBackupManifest
	if json.Unmarshal(manifestBytes, &embedded) != nil || !reflect.DeepEqual(embedded, manifest) {
		return empty, nil, fmt.Errorf("%w: embedded manifest does not match the reported manifest", ErrMBRMetadataBackupRejected)
	}

	sectorSize := uint64(manifest.LogicalSectorSize)
	payloads := make([]mbrMetadataBackupPayload, 0, len(manifest.Regions))
	seenLBAs := make(map[uint64]struct{}, len(manifest.Regions))
	for index, region := range manifest.Regions {
		expectedName, expectedPath := "mbr_sector", "raw/mbr-sector.bin"
		if index > 0 {
			expectedName = fmt.Sprintf("ebr_%04d", index)
			expectedPath = fmt.Sprintf("raw/ebr/%04d.bin", index)
		}
		if region.Name != expectedName || region.ArchivePath != expectedPath ||
			region.SectorCount != 1 || region.CapturedBytes != sectorSize ||
			region.StartLBA >= manifest.DiskSizeBytes/sectorSize {
			return empty, nil, fmt.Errorf("%w: metadata region geometry is invalid", ErrMBRMetadataBackupRejected)
		}
		if index == 0 && region.StartLBA != 0 {
			return empty, nil, fmt.Errorf("%w: MBR sector is not stored at LBA zero", ErrMBRMetadataBackupRejected)
		}
		if index > 0 && region.StartLBA == 0 {
			return empty, nil, fmt.Errorf("%w: EBR region aliases the MBR sector", ErrMBRMetadataBackupRejected)
		}
		if _, exists := seenLBAs[region.StartLBA]; exists {
			return empty, nil, fmt.Errorf("%w: duplicate metadata LBA", ErrMBRMetadataBackupRejected)
		}
		seenLBAs[region.StartLBA] = struct{}{}
		file, exists := files[region.ArchivePath]
		if !exists || file.UncompressedSize64 != sectorSize {
			return empty, nil, fmt.Errorf("%w: raw metadata region is absent or has an invalid size", ErrMBRMetadataBackupRejected)
		}
		fileReader, err := file.Open()
		if err != nil {
			return empty, nil, fmt.Errorf("%w: cannot open raw metadata region", ErrMBRMetadataBackupRejected)
		}
		raw, readErr := io.ReadAll(io.LimitReader(fileReader, int64(sectorSize)+1))
		closeErr := fileReader.Close()
		if readErr != nil || closeErr != nil || uint64(len(raw)) != sectorSize {
			return empty, nil, fmt.Errorf("%w: raw metadata region cannot be read", ErrMBRMetadataBackupRejected)
		}
		digest := sha256.Sum256(raw)
		if region.SHA256 != hex.EncodeToString(digest[:]) {
			return empty, nil, fmt.Errorf("%w: raw metadata sector digest mismatch", ErrMBRMetadataBackupRejected)
		}
		payloads = append(payloads, mbrMetadataBackupPayload{region: region, data: raw})
	}
	if len(files) != len(payloads)+1 {
		return empty, nil, fmt.Errorf("%w: ZIP contains unreferenced entries", ErrMBRMetadataBackupRejected)
	}
	sparse := newMBRMetadataSparseReader(manifest.DiskSizeBytes, payloads)
	table, err := ParsePartitionTable(sparse, manifest.LogicalSectorSize, manifest.DiskSizeBytes)
	if err != nil || table.Scheme != PartitionSchemeMBR || table.Status != PartitionTableValid ||
		table.Integrity != PartitionIntegrityMBRStructural ||
		uint32(len(table.Partitions)) != manifest.PartitionCount ||
		table.MBRDiskSignatureSHA256() != manifest.MBRDiskSignatureSHA256 {
		return empty, nil, fmt.Errorf("%w: preserved MBR/EBR sectors do not form a valid complete table", ErrMBRMetadataBackupRejected)
	}
	logicalCount := uint32(0)
	for _, partition := range table.Partitions {
		if partition.IsLogical {
			logicalCount++
		}
	}
	if logicalCount != manifest.LogicalPartitionCount || uint32(len(table.MBRLogicalSectorLBAs())) != manifest.EBRCount {
		return empty, nil, fmt.Errorf("%w: preserved MBR/EBR counts do not match the manifest", ErrMBRMetadataBackupRejected)
	}
	ebrLBAs := table.MBRLogicalSectorLBAs()
	for index, payload := range payloads[1:] {
		if index >= len(ebrLBAs) || payload.region.StartLBA != ebrLBAs[index] {
			return empty, nil, fmt.Errorf("%w: EBR region order does not match the linked chain", ErrMBRMetadataBackupRejected)
		}
	}
	return table, payloads, nil
}

type mbrMetadataSparseReader struct {
	diskSize uint64
	regions  []mbrMetadataBackupPayload
}

func newMBRMetadataSparseReader(diskSize uint64, regions []mbrMetadataBackupPayload) *mbrMetadataSparseReader {
	return &mbrMetadataSparseReader{diskSize: diskSize, regions: regions}
}

func (reader *mbrMetadataSparseReader) ReadAt(destination []byte, offset int64) (int, error) {
	if offset < 0 {
		return 0, errors.New("negative sparse disk offset")
	}
	start := uint64(offset)
	if start >= reader.diskSize {
		return 0, io.EOF
	}
	count := len(destination)
	if uint64(count) > reader.diskSize-start {
		count = int(reader.diskSize - start)
	}
	clear(destination[:count])
	end := start + uint64(count)
	for _, region := range reader.regions {
		regionStart := region.region.StartLBA * uint64(region.region.CapturedBytes)
		regionEnd := regionStart + uint64(len(region.data))
		if regionStart >= end || regionEnd <= start {
			continue
		}
		overlapStart := max(start, regionStart)
		overlapEnd := min(end, regionEnd)
		copy(destination[overlapStart-start:overlapEnd-start], region.data[overlapStart-regionStart:overlapEnd-regionStart])
	}
	if count != len(destination) {
		return count, io.EOF
	}
	return count, nil
}

// DisposableVirtualDiskImage is a temporary raw disk image stored in a
// private file. It is not mounted and has no physical device or OS block handle.
type DisposableVirtualDiskImage struct {
	file              *os.File
	path              string
	sizeBytes         uint64
	logicalSectorSize uint32
	writes            int
	failWriteNumber   int
	writeFailureUsed  bool
	failRollback      bool
	closed            bool
}

func NewDisposableVirtualDiskImage(image []byte, logicalSectorSize uint32) (*DisposableVirtualDiskImage, error) {
	if (logicalSectorSize != 512 && logicalSectorSize != 4096) ||
		len(image) == 0 || uint64(len(image)) > maxDisposableVirtualDiskBytes ||
		uint64(len(image))%uint64(logicalSectorSize) != 0 {
		return nil, fmt.Errorf("%w: invalid disposable image size or sector geometry", ErrMBRMetadataBackupRejected)
	}
	file, err := os.CreateTemp("", "soptraz-disposable-mbr-*.img")
	if err != nil {
		return nil, fmt.Errorf("create disposable raw disk image: %w", err)
	}
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}
	if err := file.Chmod(0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("secure disposable raw disk image: %w", err)
	}
	written, err := file.WriteAt(image, 0)
	if err != nil || written != len(image) {
		cleanup()
		if err == nil {
			err = io.ErrShortWrite
		}
		return nil, fmt.Errorf("initialize disposable raw disk image: %w", err)
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return nil, fmt.Errorf("sync disposable raw disk image: %w", err)
	}
	return &DisposableVirtualDiskImage{
		file: file, path: file.Name(), sizeBytes: uint64(len(image)),
		logicalSectorSize: logicalSectorSize,
	}, nil
}

// ReadAt allows the partition parser to read the temporary disk image without
// exposing its file path or opening any physical device.
func (disk *DisposableVirtualDiskImage) ReadAt(destination []byte, offset int64) (int, error) {
	if disk == nil || disk.closed || disk.file == nil {
		return 0, os.ErrClosed
	}
	return disk.file.ReadAt(destination, offset)
}

// WriteAt is available only on the disposable temporary image. Tests can
// inject one partial write to exercise the rollback path.
func (disk *DisposableVirtualDiskImage) WriteAt(source []byte, offset int64) (int, error) {
	if disk == nil || disk.closed || disk.file == nil {
		return 0, os.ErrClosed
	}
	disk.writes++
	if disk.failWriteNumber > 0 && disk.writes == disk.failWriteNumber && !disk.writeFailureUsed {
		disk.writeFailureUsed = true
		partial := len(source) / 2
		written, err := disk.file.WriteAt(source[:partial], offset)
		if err != nil {
			return written, err
		}
		return written, io.ErrShortWrite
	}
	return disk.file.WriteAt(source, offset)
}

func (disk *DisposableVirtualDiskImage) Sync() error {
	if disk == nil || disk.closed || disk.file == nil {
		return os.ErrClosed
	}
	return disk.file.Sync()
}

// Snapshot returns a detached full copy of the temporary disk image.
func (disk *DisposableVirtualDiskImage) Snapshot() []byte {
	if disk == nil || disk.closed || disk.file == nil || disk.sizeBytes > uint64(^uint(0)>>1) {
		return nil
	}
	image := make([]byte, int(disk.sizeBytes))
	read, err := disk.file.ReadAt(image, 0)
	if err != nil && !(errors.Is(err, io.EOF) && read == len(image)) {
		return nil
	}
	if read != len(image) {
		return nil
	}
	return image
}

// Close deletes the temporary raw disk image. No file is retained after the
// test/verifier finishes; callers should defer Close immediately after create.
func (disk *DisposableVirtualDiskImage) Close() error {
	if disk == nil || disk.closed {
		return nil
	}
	disk.closed = true
	var closeErr error
	if disk.file != nil {
		closeErr = disk.file.Close()
		disk.file = nil
	}
	removeErr := os.Remove(disk.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}

type MBRRestoreVerification struct {
	Status                      string `json:"status"`
	DisposableRawImageFile      bool   `json:"disposable_raw_image_file"`
	BackupValidated             bool   `json:"backup_validated"`
	RestoreAttempted            bool   `json:"restore_attempted"`
	RestoredRegionCount         uint32 `json:"restored_region_count"`
	RestoredPartitionCount      uint32 `json:"restored_partition_count"`
	RestoredPartitionTableValid bool   `json:"restored_partition_table_valid"`
	RestoreVerified             bool   `json:"restore_verified"`
	RollbackAttempted           bool   `json:"rollback_attempted"`
	RollbackVerified            bool   `json:"rollback_verified"`
	PhysicalDiskWritesEnabled   bool   `json:"physical_disk_writes_enabled"`
}

// VerifyMBRMetadataBackupRestoreOnVirtualDisk applies preserved sectors only
// to a private temporary raw disk image, syncs and reads the bytes back,
// reparses the partition table and tests rollback on an injected partial write.
// It has no physical-disk writer or OS-device capability.
func VerifyMBRMetadataBackupRestoreOnVirtualDisk(
	backup MBRMetadataBackup,
	target *DisposableVirtualDiskImage,
) (MBRRestoreVerification, error) {
	result := MBRRestoreVerification{
		Status:                    "blocked",
		DisposableRawImageFile:    target != nil,
		PhysicalDiskWritesEnabled: false,
	}
	if target == nil || target.closed || target.file == nil || target.sizeBytes == 0 {
		return result, fmt.Errorf("%w: disposable raw disk image is required", ErrMBRMetadataBackupRejected)
	}
	expectedTable, payloads, err := inspectMBRMetadataBackup(backup)
	if err != nil {
		return result, err
	}
	result.BackupValidated = true
	if target.logicalSectorSize != backup.Manifest.LogicalSectorSize ||
		target.sizeBytes != backup.Manifest.DiskSizeBytes {
		return result, fmt.Errorf("%w: disposable image geometry does not match the backup", ErrMBRMetadataBackupRejected)
	}
	snapshots := make([][]byte, len(payloads))
	for index, payload := range payloads {
		start := payload.region.StartLBA * uint64(target.logicalSectorSize)
		if start > uint64(^uint(0)>>1) || start+uint64(len(payload.data)) > target.sizeBytes {
			return result, fmt.Errorf("%w: target metadata range is outside the disposable image", ErrMBRMetadataBackupRejected)
		}
		snapshots[index] = make([]byte, len(payload.data))
		read, readErr := target.ReadAt(snapshots[index], int64(start))
		if readErr != nil && !(errors.Is(readErr, io.EOF) && read == len(snapshots[index])) {
			return result, fmt.Errorf("%w: could not snapshot target metadata region: %v", ErrMBRMetadataBackupRejected, readErr)
		}
		if read != len(snapshots[index]) {
			return result, fmt.Errorf("%w: short read while snapshotting target metadata region", ErrMBRMetadataBackupRejected)
		}
	}
	result.RestoreAttempted = true
	rollback := func(cause error) (MBRRestoreVerification, error) {
		result.RollbackAttempted = true
		result.RollbackVerified = true
		for index := len(payloads) - 1; index >= 0; index-- {
			if target.failRollback && index == 0 {
				result.RollbackVerified = false
				continue
			}
			start := payloads[index].region.StartLBA * uint64(target.logicalSectorSize)
			written, writeErr := target.file.WriteAt(snapshots[index], int64(start))
			if writeErr != nil || written != len(snapshots[index]) {
				result.RollbackVerified = false
			}
		}
		if syncErr := target.Sync(); syncErr != nil {
			result.RollbackVerified = false
		}
		for index, payload := range payloads {
			start := payload.region.StartLBA * uint64(target.logicalSectorSize)
			readBack := make([]byte, len(snapshots[index]))
			read, readErr := target.ReadAt(readBack, int64(start))
			if readErr != nil && !(errors.Is(readErr, io.EOF) && read == len(readBack)) {
				result.RollbackVerified = false
				break
			}
			if read != len(readBack) || !bytes.Equal(readBack, snapshots[index]) {
				result.RollbackVerified = false
				break
			}
		}
		if result.RollbackVerified {
			result.Status = "rolled_back"
		} else {
			result.Status = "rollback_unverified"
		}
		return result, fmt.Errorf("%w: restoration verification failed (%v); rollback verified=%t", ErrMBRMetadataBackupRejected, cause, result.RollbackVerified)
	}

	for _, payload := range payloads {
		start := payload.region.StartLBA * uint64(target.logicalSectorSize)
		written, writeErr := target.WriteAt(payload.data, int64(start))
		if writeErr != nil || written != len(payload.data) {
			if writeErr == nil {
				writeErr = io.ErrShortWrite
			}
			return rollback(writeErr)
		}
	}
	if err := target.Sync(); err != nil {
		return rollback(fmt.Errorf("sync restored metadata: %w", err))
	}
	actualTable, parseErr := ParsePartitionTable(target, target.logicalSectorSize, target.sizeBytes)
	if parseErr != nil || !reflect.DeepEqual(actualTable, expectedTable) {
		return rollback(errors.New("restored partition table did not match the preserved metadata"))
	}
	for _, payload := range payloads {
		start := payload.region.StartLBA * uint64(target.logicalSectorSize)
		readBack := make([]byte, len(payload.data))
		read, readErr := target.ReadAt(readBack, int64(start))
		if readErr != nil && !(errors.Is(readErr, io.EOF) && read == len(readBack)) {
			return rollback(fmt.Errorf("read back restored sector %s: %w", payload.region.Name, readErr))
		}
		if read != len(readBack) || !bytes.Equal(readBack, payload.data) {
			return rollback(fmt.Errorf("restored sector %s failed byte comparison", payload.region.Name))
		}
		result.RestoredRegionCount++
	}
	result.Status = "verified"
	result.RestoredPartitionCount = uint32(len(actualTable.Partitions))
	result.RestoredPartitionTableValid = actualTable.Status == PartitionTableValid
	result.RestoreVerified = result.RestoredPartitionTableValid
	return result, nil
}

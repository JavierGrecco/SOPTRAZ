package diskinventory

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"reflect"
	"time"
)

const (
	GPTMetadataBackupSchemaVersion   = "1.0.0"
	GPTMetadataBackupMaxArchiveBytes = 40 << 20
	gptMetadataBackupMaxRegionBytes  = partitionMaxGPTArrayBytes + 4096
)

var ErrGPTMetadataBackupRejected = errors.New("GPT metadata backup rejected")

// GPTMetadataBackupRegion describes the exact disk range copied into the
// archive. Sector ranges are inclusive by count: StartLBA plus SectorCount.
type GPTMetadataBackupRegion struct {
	Name          string `json:"name"`
	ArchivePath   string `json:"archive_path"`
	StartLBA      uint64 `json:"start_lba"`
	SectorCount   uint64 `json:"sector_count"`
	ValidBytes    uint64 `json:"valid_bytes"`
	CapturedBytes uint64 `json:"captured_bytes"`
	SHA256        string `json:"sha256"`
}

// GPTMetadataBackupManifest is embedded in the archive. It deliberately
// contains no hardware serials or raw device identifiers.
type GPTMetadataBackupManifest struct {
	SchemaVersion         string                    `json:"schema_version"`
	CapturedAt            time.Time                 `json:"captured_at"`
	Purpose               string                    `json:"purpose"`
	SourceStableID        string                    `json:"source_stable_id"`
	DiskGUID              string                    `json:"disk_guid"`
	DiskSizeBytes         uint64                    `json:"disk_size_bytes"`
	LogicalSectorSize     uint32                    `json:"logical_sector_size_bytes"`
	PhysicalSectorSize    uint32                    `json:"physical_sector_size_bytes"`
	BusType               uint32                    `json:"bus_type"`
	PartitionCount        uint32                    `json:"partition_count"`
	GPTIntegrity          string                    `json:"gpt_integrity"`
	FirstUsableLBA        uint64                    `json:"first_usable_lba"`
	LastUsableLBA         uint64                    `json:"last_usable_lba"`
	PrimaryEntriesLBA     uint64                    `json:"primary_entries_lba"`
	BackupEntriesLBA      uint64                    `json:"backup_entries_lba"`
	GPTEntryCount         uint32                    `json:"gpt_entry_count"`
	GPTEntrySize          uint32                    `json:"gpt_entry_size_bytes"`
	ReadOnlySource        bool                      `json:"read_only_source"`
	ExclusiveAccessProven bool                      `json:"exclusive_access_proven"`
	MutationsApplied      bool                      `json:"mutations_applied"`
	RestoreEnabled        bool                      `json:"restore_enabled"`
	DiskWritesEnabled     bool                      `json:"disk_writes_enabled"`
	Regions               []GPTMetadataBackupRegion `json:"regions"`
	ScopeNote             string                    `json:"scope_note"`
}

// GPTMetadataBackup holds an archive of raw GPT metadata blocks and its
// separately reported archive digest. The archive is not a restore command.
type GPTMetadataBackup struct {
	Manifest      GPTMetadataBackupManifest `json:"manifest"`
	Archive       []byte                    `json:"-"`
	ArchiveBytes  uint64                    `json:"archive_bytes"`
	ArchiveSHA256 string                    `json:"archive_sha256"`
}

type gptMetadataBackupHeader struct {
	currentLBA uint64
	backupLBA  uint64
	entriesLBA uint64
	entryCount uint32
	entrySize  uint32
}

// BuildGPTMetadataBackup captures the five raw metadata regions needed for a
// future GPT reconstruction. It accepts only a complete, verified, read-only
// inventory and rechecks both the parsed table and every captured byte range
// before returning. It never writes to the source device.
func BuildGPTMetadataBackup(
	ctx context.Context,
	reader io.ReaderAt,
	inventory PhysicalDiskPartitionInventory,
) (GPTMetadataBackup, error) {
	var result GPTMetadataBackup
	if ctx == nil {
		ctx = context.Background()
	}
	if reader == nil || !ValidPhysicalDiskFingerprint(inventory.Device.StableID) ||
		!inventory.IdentityVerified || !inventory.PhysicalBusSupported ||
		!inventory.ReadOnlyHandle || inventory.MutationsApplied ||
		inventory.CollectionStatus != CollectionOK ||
		inventory.DiskSizeBytes == 0 ||
		(inventory.LogicalSectorSizeBytes != 512 && inventory.LogicalSectorSizeBytes != 4096) ||
		inventory.PartitionTable.Scheme != PartitionSchemeGPT ||
		inventory.PartitionTable.Status != PartitionTableValid ||
		inventory.PartitionTable.Integrity != PartitionIntegrityGPTBothCopies ||
		!inventory.PartitionTable.BackupEntriesChecked ||
		!inventory.PartitionTable.BackupEntriesMatch ||
		!validGPTMetadataBackupGUID(inventory.PartitionTable.DiskGUID) {
		return result, fmt.Errorf("%w: source identity, read-only state, geometry or both GPT copies are not fully verified", ErrGPTMetadataBackupRejected)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if inventory.DiskSizeBytes > math.MaxInt64 ||
		inventory.DiskSizeBytes%uint64(inventory.LogicalSectorSizeBytes) != 0 ||
		inventory.PartitionTable.DiskSizeBytes != inventory.DiskSizeBytes ||
		inventory.PartitionTable.LogicalSectorSizeBytes != inventory.LogicalSectorSizeBytes ||
		inventory.PartitionTable.TotalSectors != inventory.DiskSizeBytes/uint64(inventory.LogicalSectorSizeBytes) {
		return result, fmt.Errorf("%w: disk geometry does not match the inspected inventory", ErrGPTMetadataBackupRejected)
	}

	before, err := ParsePartitionTable(reader, inventory.LogicalSectorSizeBytes, inventory.DiskSizeBytes)
	if err != nil || !reflect.DeepEqual(before, inventory.PartitionTable) {
		return result, fmt.Errorf("%w: on-disk partition table no longer matches the selected inventory", ErrGPTMetadataBackupRejected)
	}

	sectorSize := uint64(inventory.LogicalSectorSizeBytes)
	totalSectors := inventory.DiskSizeBytes / sectorSize
	primaryHeader, err := readGPTMetadataBackupHeader(reader, inventory.DiskSizeBytes, sectorSize, 1, true)
	if err != nil {
		return result, err
	}
	primaryHeaderRaw, err := partitionReadExactAt(reader, inventory.DiskSizeBytes, sectorSize, int(sectorSize))
	if err != nil {
		return result, fmt.Errorf("%w: cannot preserve primary GPT header sector", ErrGPTMetadataBackupRejected)
	}
	backupHeader, err := readGPTMetadataBackupHeader(reader, inventory.DiskSizeBytes, sectorSize, totalSectors-1, false)
	if err != nil {
		return result, err
	}
	if primaryHeader.backupLBA != backupHeader.currentLBA ||
		backupHeader.backupLBA != primaryHeader.currentLBA ||
		primaryHeader.entryCount != backupHeader.entryCount ||
		primaryHeader.entrySize != backupHeader.entrySize {
		return result, fmt.Errorf("%w: primary and backup GPT header geometry disagrees", ErrGPTMetadataBackupRejected)
	}

	validArrayBytes := uint64(primaryHeader.entryCount) * uint64(primaryHeader.entrySize)
	if validArrayBytes == 0 || validArrayBytes > partitionMaxGPTArrayBytes {
		return result, fmt.Errorf("%w: GPT entry array exceeds the parser bound", ErrGPTMetadataBackupRejected)
	}
	arraySectors := (validArrayBytes + sectorSize - 1) / sectorSize
	if arraySectors == 0 || arraySectors > math.MaxUint64/sectorSize {
		return result, fmt.Errorf("%w: GPT entry array sector count overflows", ErrGPTMetadataBackupRejected)
	}
	capturedArrayBytes := arraySectors * sectorSize
	if capturedArrayBytes > gptMetadataBackupMaxRegionBytes ||
		primaryHeader.entriesLBA > totalSectors ||
		arraySectors > totalSectors-primaryHeader.entriesLBA ||
		backupHeader.entriesLBA > totalSectors ||
		arraySectors > totalSectors-backupHeader.entriesLBA {
		return result, fmt.Errorf("%w: GPT entry array range is outside disk bounds", ErrGPTMetadataBackupRejected)
	}
	if rangesOverlap(primaryHeader.entriesLBA, arraySectors, 1, 1) ||
		rangesOverlap(backupHeader.entriesLBA, arraySectors, totalSectors-1, 1) {
		return result, fmt.Errorf("%w: GPT entry array overlaps a header", ErrGPTMetadataBackupRejected)
	}

	type rawRegion struct {
		manifest GPTMetadataBackupRegion
		data     []byte
	}
	regions := make([]rawRegion, 0, 5)
	addRegion := func(name, archivePath string, startLBA, sectorCount, validBytes uint64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if sectorCount == 0 || sectorCount > math.MaxUint64/sectorSize {
			return fmt.Errorf("%w: invalid sector count for %s", ErrGPTMetadataBackupRejected, name)
		}
		capturedBytes := sectorCount * sectorSize
		if capturedBytes > gptMetadataBackupMaxRegionBytes || capturedBytes > uint64(math.MaxInt) ||
			startLBA > totalSectors || sectorCount > totalSectors-startLBA ||
			startLBA > math.MaxInt64/sectorSize {
			return fmt.Errorf("%w: region %s exceeds supported disk bounds", ErrGPTMetadataBackupRejected, name)
		}
		data, readErr := partitionReadExactAt(reader, inventory.DiskSizeBytes, startLBA*sectorSize, int(capturedBytes))
		if readErr != nil {
			return fmt.Errorf("%w: cannot read %s: %v", ErrGPTMetadataBackupRejected, name, readErr)
		}
		digest := sha256.Sum256(data)
		regions = append(regions, rawRegion{
			manifest: GPTMetadataBackupRegion{
				Name: name, ArchivePath: archivePath, StartLBA: startLBA,
				SectorCount: sectorCount, ValidBytes: validBytes,
				CapturedBytes: capturedBytes, SHA256: hex.EncodeToString(digest[:]),
			},
			data: data,
		})
		return nil
	}

	if err := addRegion("protective_mbr", "raw/protective-mbr.bin", 0, 1, sectorSize); err != nil {
		return result, err
	}
	if err := addRegion("primary_header", "raw/gpt-primary-header.bin", 1, 1, sectorSize); err != nil {
		return result, err
	}
	if err := addRegion("primary_entries", "raw/gpt-primary-entries.bin", primaryHeader.entriesLBA, arraySectors, validArrayBytes); err != nil {
		return result, err
	}
	if err := addRegion("backup_entries", "raw/gpt-backup-entries.bin", backupHeader.entriesLBA, arraySectors, validArrayBytes); err != nil {
		return result, err
	}
	if err := addRegion("backup_header", "raw/gpt-backup-header.bin", totalSectors-1, 1, sectorSize); err != nil {
		return result, err
	}

	manifest := GPTMetadataBackupManifest{
		SchemaVersion:         GPTMetadataBackupSchemaVersion,
		CapturedAt:            time.Now().UTC().Round(0),
		Purpose:               "gpt_metadata_preservation",
		SourceStableID:        inventory.Device.StableID,
		DiskGUID:              before.DiskGUID,
		DiskSizeBytes:         inventory.DiskSizeBytes,
		LogicalSectorSize:     inventory.LogicalSectorSizeBytes,
		PhysicalSectorSize:    inventory.PhysicalSectorSizeBytes,
		BusType:               inventory.BusType,
		PartitionCount:        uint32(len(before.Partitions)),
		GPTIntegrity:          before.Integrity,
		FirstUsableLBA:        binary.LittleEndian.Uint64(primaryHeaderRaw[40:48]),
		LastUsableLBA:         binary.LittleEndian.Uint64(primaryHeaderRaw[48:56]),
		PrimaryEntriesLBA:     primaryHeader.entriesLBA,
		BackupEntriesLBA:      backupHeader.entriesLBA,
		GPTEntryCount:         primaryHeader.entryCount,
		GPTEntrySize:          primaryHeader.entrySize,
		ReadOnlySource:        true,
		ExclusiveAccessProven: inventory.ExclusiveAccessProven,
		MutationsApplied:      false,
		RestoreEnabled:        false,
		DiskWritesEnabled:     false,
		Regions:               make([]GPTMetadataBackupRegion, 0, len(regions)),
		ScopeNote:             "Respaldo de preservación de metadatos GPT sin restauración. Incluye el sector MBR protector, ambos encabezados y ambos arrays GPT. Cada región conserva su rango LBA, tamaño y SHA-256. La restauración y toda escritura al disco permanecen deshabilitadas; el handle compartido no demuestra exclusividad.",
	}
	for _, region := range regions {
		manifest.Regions = append(manifest.Regions, region.manifest)
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result, fmt.Errorf("encode GPT metadata manifest: %w", err)
	}

	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	writeZipEntry := func(name string, data []byte) error {
		header := &zip.FileHeader{Name: name, Method: zip.Store}
		header.SetModTime(time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC))
		header.SetMode(0o600)
		entry, createErr := zipWriter.CreateHeader(header)
		if createErr != nil {
			return createErr
		}
		_, writeErr := entry.Write(data)
		return writeErr
	}
	if err := writeZipEntry("manifest.json", manifestBytes); err != nil {
		_ = zipWriter.Close()
		return result, fmt.Errorf("write GPT metadata manifest: %w", err)
	}
	for _, region := range regions {
		if err := writeZipEntry(region.manifest.ArchivePath, region.data); err != nil {
			_ = zipWriter.Close()
			return result, fmt.Errorf("write GPT metadata region %s: %w", region.manifest.Name, err)
		}
	}
	if err := zipWriter.Close(); err != nil {
		return result, fmt.Errorf("close GPT metadata archive: %w", err)
	}
	if archive.Len() == 0 || archive.Len() > GPTMetadataBackupMaxArchiveBytes {
		return result, fmt.Errorf("%w: archive size exceeds the configured limit", ErrGPTMetadataBackupRejected)
	}

	// Reparse and re-read every raw range so a concurrent change during capture
	// cannot silently produce a mixed-generation backup.
	if err := ctx.Err(); err != nil {
		return result, err
	}
	after, err := ParsePartitionTable(reader, inventory.LogicalSectorSizeBytes, inventory.DiskSizeBytes)
	if err != nil || !reflect.DeepEqual(before, after) {
		return result, fmt.Errorf("%w: partition table changed while metadata was captured", ErrGPTMetadataBackupRejected)
	}
	for _, region := range regions {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		current, readErr := partitionReadExactAt(
			reader, inventory.DiskSizeBytes,
			region.manifest.StartLBA*sectorSize, len(region.data),
		)
		if readErr != nil || !bytes.Equal(current, region.data) {
			return result, fmt.Errorf("%w: raw region %s changed during capture", ErrGPTMetadataBackupRejected, region.manifest.Name)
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

func readGPTMetadataBackupHeader(
	reader io.ReaderAt,
	diskSize, sectorSize, headerLBA uint64,
	primary bool,
) (gptMetadataBackupHeader, error) {
	var result gptMetadataBackupHeader
	if sectorSize == 0 || headerLBA > math.MaxInt64/sectorSize {
		return result, fmt.Errorf("%w: GPT header offset overflows", ErrGPTMetadataBackupRejected)
	}
	sector, err := partitionReadExactAt(reader, diskSize, headerLBA*sectorSize, int(sectorSize))
	if err != nil || len(sector) < int(partitionGPTHeaderMinBytes) ||
		string(sector[:8]) != partitionGPTSignature {
		return result, fmt.Errorf("%w: GPT header at LBA %d is unreadable", ErrGPTMetadataBackupRejected, headerLBA)
	}
	headerSize := binaryLittleEndianUint32(sector[12:16])
	if headerSize < partitionGPTHeaderMinBytes || uint64(headerSize) > sectorSize {
		return result, fmt.Errorf("%w: GPT header at LBA %d has an invalid size", ErrGPTMetadataBackupRejected, headerLBA)
	}
	storedCRC := binaryLittleEndianUint32(sector[16:20])
	checksumBytes := append([]byte(nil), sector[:headerSize]...)
	for i := 16; i < 20; i++ {
		checksumBytes[i] = 0
	}
	if crc32.ChecksumIEEE(checksumBytes) != storedCRC {
		return result, fmt.Errorf("%w: GPT header at LBA %d failed its CRC", ErrGPTMetadataBackupRejected, headerLBA)
	}
	result.currentLBA = binary.LittleEndian.Uint64(sector[24:32])
	result.backupLBA = binary.LittleEndian.Uint64(sector[32:40])
	result.entriesLBA = binary.LittleEndian.Uint64(sector[72:80])
	result.entryCount = binary.LittleEndian.Uint32(sector[80:84])
	result.entrySize = binary.LittleEndian.Uint32(sector[84:88])
	lastLBA := diskSize/sectorSize - 1
	expectedCurrent, expectedBackup := uint64(1), lastLBA
	if !primary {
		expectedCurrent, expectedBackup = lastLBA, 1
	}
	if result.currentLBA != expectedCurrent || result.backupLBA != expectedBackup ||
		result.entryCount == 0 || result.entryCount > partitionMaxGPTEntries ||
		result.entrySize < partitionMinGPTEntryBytes || result.entrySize > partitionMaxGPTEntryBytes ||
		result.entrySize%8 != 0 {
		return gptMetadataBackupHeader{}, fmt.Errorf("%w: GPT header at LBA %d contains unsupported metadata geometry", ErrGPTMetadataBackupRejected, headerLBA)
	}
	return result, nil
}

func binaryLittleEndianUint32(value []byte) uint32 {
	return uint32(value[0]) | uint32(value[1])<<8 | uint32(value[2])<<16 | uint32(value[3])<<24
}

func rangesOverlap(firstStart, firstCount, secondStart, secondCount uint64) bool {
	if firstCount == 0 || secondCount == 0 ||
		firstStart > math.MaxUint64-firstCount ||
		secondStart > math.MaxUint64-secondCount {
		return true
	}
	firstEnd, secondEnd := firstStart+firstCount, secondStart+secondCount
	return firstStart < secondEnd && secondStart < firstEnd
}

// ValidateGPTMetadataBackup checks the archive container, manifest, raw region
// names, sizes and digests before the archive is exported to another disk.
func ValidateGPTMetadataBackup(backup GPTMetadataBackup) error {
	manifest := backup.Manifest
	if len(backup.Archive) == 0 || uint64(len(backup.Archive)) != backup.ArchiveBytes ||
		backup.ArchiveBytes > GPTMetadataBackupMaxArchiveBytes ||
		!ValidPhysicalDiskFingerprint(manifest.SourceStableID) ||
		!validGPTMetadataBackupGUID(manifest.DiskGUID) ||
		manifest.SchemaVersion != GPTMetadataBackupSchemaVersion ||
		manifest.Purpose != "gpt_metadata_preservation" ||
		manifest.DiskSizeBytes == 0 || manifest.DiskSizeBytes > math.MaxInt64 ||
		(manifest.LogicalSectorSize != 512 && manifest.LogicalSectorSize != 4096) ||
		manifest.GPTIntegrity != PartitionIntegrityGPTBothCopies ||
		!manifest.ReadOnlySource || manifest.MutationsApplied ||
		manifest.RestoreEnabled || manifest.DiskWritesEnabled ||
		manifest.ExclusiveAccessProven {
		return fmt.Errorf("%w: backup manifest or archive metadata is invalid", ErrGPTMetadataBackupRejected)
	}
	archiveDigest := sha256.Sum256(backup.Archive)
	if backup.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) {
		return fmt.Errorf("%w: archive SHA-256 does not match", ErrGPTMetadataBackupRejected)
	}
	zipReader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil || len(zipReader.File) != 6 {
		return fmt.Errorf("%w: ZIP archive is malformed or does not contain exactly six files", ErrGPTMetadataBackupRejected)
	}

	expectedPaths := map[string]string{
		"protective_mbr":  "raw/protective-mbr.bin",
		"primary_header":  "raw/gpt-primary-header.bin",
		"primary_entries": "raw/gpt-primary-entries.bin",
		"backup_entries":  "raw/gpt-backup-entries.bin",
		"backup_header":   "raw/gpt-backup-header.bin",
	}
	files := make(map[string][]byte, len(zipReader.File))
	for _, file := range zipReader.File {
		if file.FileInfo().IsDir() || file.Mode()&0o170000 == 0o120000 ||
			file.UncompressedSize64 > gptMetadataBackupMaxRegionBytes {
			return fmt.Errorf("%w: archive contains an unexpected file type or oversized entry", ErrGPTMetadataBackupRejected)
		}
		if _, exists := files[file.Name]; exists {
			return fmt.Errorf("%w: archive contains duplicate paths", ErrGPTMetadataBackupRejected)
		}
		limit := uint64(gptMetadataBackupMaxRegionBytes)
		if file.Name == "manifest.json" {
			limit = 64 << 10
		}
		if file.UncompressedSize64 > limit {
			return fmt.Errorf("%w: archive entry exceeds its size limit", ErrGPTMetadataBackupRejected)
		}
		opened, openErr := file.Open()
		if openErr != nil {
			return fmt.Errorf("%w: cannot open archive entry", ErrGPTMetadataBackupRejected)
		}
		data, readErr := io.ReadAll(io.LimitReader(opened, int64(limit)+1))
		closeErr := opened.Close()
		if readErr != nil || closeErr != nil || uint64(len(data)) != file.UncompressedSize64 {
			return fmt.Errorf("%w: archive entry is truncated or unreadable", ErrGPTMetadataBackupRejected)
		}
		files[file.Name] = data
	}
	manifestBytes, exists := files["manifest.json"]
	if !exists {
		return fmt.Errorf("%w: archive manifest is missing", ErrGPTMetadataBackupRejected)
	}
	var embedded GPTMetadataBackupManifest
	if err := json.Unmarshal(manifestBytes, &embedded); err != nil || !reflect.DeepEqual(embedded, manifest) {
		return fmt.Errorf("%w: embedded manifest differs from the reported manifest", ErrGPTMetadataBackupRejected)
	}
	if len(manifest.Regions) != len(expectedPaths) {
		return fmt.Errorf("%w: manifest does not describe the five required GPT metadata regions", ErrGPTMetadataBackupRejected)
	}
	sectorSize := uint64(manifest.LogicalSectorSize)
	totalSectors := manifest.DiskSizeBytes / sectorSize
	if manifest.DiskSizeBytes%sectorSize != 0 || totalSectors < 3 ||
		manifest.FirstUsableLBA < 2 || manifest.FirstUsableLBA > manifest.LastUsableLBA ||
		manifest.LastUsableLBA >= totalSectors-1 ||
		manifest.GPTEntryCount == 0 || manifest.GPTEntryCount > partitionMaxGPTEntries ||
		manifest.GPTEntrySize < partitionMinGPTEntryBytes ||
		manifest.GPTEntrySize > partitionMaxGPTEntryBytes ||
		manifest.GPTEntrySize%8 != 0 ||
		uint64(manifest.GPTEntryCount)*uint64(manifest.GPTEntrySize) > partitionMaxGPTArrayBytes {
		return fmt.Errorf("%w: manifest GPT geometry is invalid", ErrGPTMetadataBackupRejected)
	}

	arrayBytes := uint64(manifest.GPTEntryCount) * uint64(manifest.GPTEntrySize)
	arraySectors := (arrayBytes + sectorSize - 1) / sectorSize
	if arrayBytes == 0 || arraySectors == 0 ||
		manifest.PrimaryEntriesLBA < 2 ||
		manifest.PrimaryEntriesLBA > manifest.FirstUsableLBA ||
		arraySectors > manifest.FirstUsableLBA-manifest.PrimaryEntriesLBA ||
		manifest.BackupEntriesLBA <= manifest.LastUsableLBA ||
		manifest.BackupEntriesLBA >= totalSectors-1 ||
		arraySectors > totalSectors-1-manifest.BackupEntriesLBA ||
		rangesOverlap(manifest.PrimaryEntriesLBA, arraySectors, manifest.BackupEntriesLBA, arraySectors) {
		return fmt.Errorf("%w: GPT entry array ranges overlap or escape the usable bounds", ErrGPTMetadataBackupRejected)
	}
	expectedRegions := map[string]GPTMetadataBackupRegion{
		"protective_mbr": {
			Name: "protective_mbr", ArchivePath: expectedPaths["protective_mbr"],
			StartLBA: 0, SectorCount: 1, ValidBytes: sectorSize, CapturedBytes: sectorSize,
		},
		"primary_header": {
			Name: "primary_header", ArchivePath: expectedPaths["primary_header"],
			StartLBA: 1, SectorCount: 1, ValidBytes: sectorSize, CapturedBytes: sectorSize,
		},
		"primary_entries": {
			Name: "primary_entries", ArchivePath: expectedPaths["primary_entries"],
			StartLBA: manifest.PrimaryEntriesLBA, SectorCount: arraySectors,
			ValidBytes: arrayBytes, CapturedBytes: arraySectors * sectorSize,
		},
		"backup_entries": {
			Name: "backup_entries", ArchivePath: expectedPaths["backup_entries"],
			StartLBA: manifest.BackupEntriesLBA, SectorCount: arraySectors,
			ValidBytes: arrayBytes, CapturedBytes: arraySectors * sectorSize,
		},
		"backup_header": {
			Name: "backup_header", ArchivePath: expectedPaths["backup_header"],
			StartLBA: totalSectors - 1, SectorCount: 1,
			ValidBytes: sectorSize, CapturedBytes: sectorSize,
		},
	}
	seenNames := make(map[string]struct{}, len(manifest.Regions))
	rawRegions := make(map[string][]byte, len(manifest.Regions))
	seenPaths := make(map[string]struct{}, len(manifest.Regions))
	for _, region := range manifest.Regions {
		expectedPath, known := expectedPaths[region.Name]
		if !known || region.ArchivePath != expectedPath || region.SectorCount == 0 ||
			region.SectorCount > math.MaxUint64/sectorSize ||
			region.CapturedBytes != region.SectorCount*sectorSize ||
			region.CapturedBytes > gptMetadataBackupMaxRegionBytes ||
			region.ValidBytes == 0 || region.ValidBytes > region.CapturedBytes ||
			region.StartLBA > totalSectors ||
			region.SectorCount > totalSectors-region.StartLBA {
			return fmt.Errorf("%w: metadata region range or file path is invalid", ErrGPTMetadataBackupRejected)
		}
		expected, expectedOK := expectedRegions[region.Name]
		if !expectedOK || region.StartLBA != expected.StartLBA ||
			region.SectorCount != expected.SectorCount ||
			region.ValidBytes != expected.ValidBytes ||
			region.CapturedBytes != expected.CapturedBytes {
			return fmt.Errorf("%w: metadata region does not match its exact GPT LBA range", ErrGPTMetadataBackupRejected)
		}
		if _, exists := seenNames[region.Name]; exists {
			return fmt.Errorf("%w: manifest contains duplicate region names", ErrGPTMetadataBackupRejected)
		}
		if _, exists := seenPaths[region.ArchivePath]; exists {
			return fmt.Errorf("%w: manifest contains duplicate archive paths", ErrGPTMetadataBackupRejected)
		}
		seenNames[region.Name] = struct{}{}
		seenPaths[region.ArchivePath] = struct{}{}
		data, ok := files[region.ArchivePath]
		if !ok || uint64(len(data)) != region.CapturedBytes {
			return fmt.Errorf("%w: raw region is missing or has an incorrect captured size", ErrGPTMetadataBackupRejected)
		}
		digest := sha256.Sum256(data)
		if region.SHA256 != hex.EncodeToString(digest[:]) {
			return fmt.Errorf("%w: raw region SHA-256 does not match", ErrGPTMetadataBackupRejected)
		}
		rawRegions[region.Name] = data
	}
	if len(files) != 6 {
		return fmt.Errorf("%w: archive contains unreferenced files", ErrGPTMetadataBackupRejected)
	}
	if err := validateGPTMetadataBackupRawRegions(manifest, rawRegions); err != nil {
		return err
	}
	return nil
}

func validateGPTMetadataBackupRawRegions(
	manifest GPTMetadataBackupManifest,
	regions map[string][]byte,
) error {
	sectorSize := uint64(manifest.LogicalSectorSize)
	totalSectors := manifest.DiskSizeBytes / sectorSize
	primaryMBR := regions["protective_mbr"]
	if len(primaryMBR) < 512 || primaryMBR[partitionMBRSignatureOffset] != 0x55 ||
		primaryMBR[partitionMBRSignatureOffset+1] != 0xAA {
		return fmt.Errorf("%w: protective MBR signature is invalid", ErrGPTMetadataBackupRejected)
	}
	protectiveCount := 0
	for slot := 0; slot < partitionMBRPartitionCount; slot++ {
		start := partitionMBRPartitionOffset + slot*partitionMBRPartitionBytes
		entry := primaryMBR[start : start+partitionMBRPartitionBytes]
		if entry[4] == 0 {
			if !bytes.Equal(entry, make([]byte, partitionMBRPartitionBytes)) {
				return fmt.Errorf("%w: unused protective MBR slot contains nonzero fields", ErrGPTMetadataBackupRejected)
			}
			continue
		}
		if slot != 0 || entry[0] != 0 || entry[4] != 0xEE ||
			binary.LittleEndian.Uint32(entry[8:12]) != 1 ||
			uint64(binary.LittleEndian.Uint32(entry[12:16])) != protectiveMBRSize(totalSectors) {
			return fmt.Errorf("%w: protective MBR entry is invalid or hybrid", ErrGPTMetadataBackupRejected)
		}
		protectiveCount++
	}
	if protectiveCount != 1 {
		return fmt.Errorf("%w: protective MBR must contain exactly one GPT marker entry", ErrGPTMetadataBackupRejected)
	}

	primaryHeader := regions["primary_header"]
	backupHeader := regions["backup_header"]
	primaryEntries := regions["primary_entries"]
	backupEntries := regions["backup_entries"]
	if err := validateGPTMetadataBackupHeader(primaryHeader, sectorSize, 1, totalSectors-1, manifest); err != nil {
		return err
	}
	if err := validateGPTMetadataBackupHeader(backupHeader, sectorSize, totalSectors-1, 1, manifest); err != nil {
		return err
	}
	validArrayBytes := uint64(manifest.GPTEntryCount) * uint64(manifest.GPTEntrySize)
	if uint64(len(primaryEntries)) < validArrayBytes || uint64(len(backupEntries)) < validArrayBytes ||
		!bytes.Equal(primaryEntries[:validArrayBytes], backupEntries[:validArrayBytes]) {
		return fmt.Errorf("%w: primary and backup GPT entry arrays do not match", ErrGPTMetadataBackupRejected)
	}
	primaryCRC := binary.LittleEndian.Uint32(primaryHeader[88:92])
	backupCRC := binary.LittleEndian.Uint32(backupHeader[88:92])
	if crc32.ChecksumIEEE(primaryEntries[:validArrayBytes]) != primaryCRC ||
		crc32.ChecksumIEEE(backupEntries[:validArrayBytes]) != backupCRC ||
		primaryCRC != backupCRC {
		return fmt.Errorf("%w: GPT entry array CRC does not match both headers", ErrGPTMetadataBackupRejected)
	}
	partitions, _, err := parseGPTEntries(primaryEntries[:validArrayBytes], gptHeader{
		firstUsableLBA: manifest.FirstUsableLBA,
		lastUsableLBA:  manifest.LastUsableLBA,
		entryCount:     manifest.GPTEntryCount,
		entrySize:      manifest.GPTEntrySize,
	}, manifest.LogicalSectorSize)
	if err != nil || len(partitions) != int(manifest.PartitionCount) {
		return fmt.Errorf("%w: GPT entry array partition count or structure does not match the manifest", ErrGPTMetadataBackupRejected)
	}
	return nil
}

func validateGPTMetadataBackupHeader(
	sector []byte,
	sectorSize uint64,
	expectedCurrentLBA, expectedBackupLBA uint64,
	manifest GPTMetadataBackupManifest,
) error {
	if uint64(len(sector)) != sectorSize || len(sector) < int(partitionGPTHeaderMinBytes) ||
		string(sector[:8]) != partitionGPTSignature {
		return fmt.Errorf("%w: GPT header signature or sector length is invalid", ErrGPTMetadataBackupRejected)
	}
	revision := binary.LittleEndian.Uint32(sector[8:12])
	headerSize := binary.LittleEndian.Uint32(sector[12:16])
	if revision&0xFFFF0000 != 0x00010000 ||
		headerSize < partitionGPTHeaderMinBytes || uint64(headerSize) > sectorSize ||
		binary.LittleEndian.Uint32(sector[20:24]) != 0 {
		return fmt.Errorf("%w: GPT header size or reserved field is invalid", ErrGPTMetadataBackupRejected)
	}
	storedCRC := binary.LittleEndian.Uint32(sector[16:20])
	checksum := append([]byte(nil), sector[:headerSize]...)
	clear(checksum[16:20])
	if crc32.ChecksumIEEE(checksum) != storedCRC {
		return fmt.Errorf("%w: GPT header CRC does not match", ErrGPTMetadataBackupRejected)
	}
	if binary.LittleEndian.Uint64(sector[24:32]) != expectedCurrentLBA ||
		binary.LittleEndian.Uint64(sector[32:40]) != expectedBackupLBA ||
		binary.LittleEndian.Uint64(sector[40:48]) != manifest.FirstUsableLBA ||
		binary.LittleEndian.Uint64(sector[48:56]) != manifest.LastUsableLBA ||
		formatGPTGUID(sector[56:72]) != manifest.DiskGUID ||
		binary.LittleEndian.Uint32(sector[80:84]) != manifest.GPTEntryCount ||
		binary.LittleEndian.Uint32(sector[84:88]) != manifest.GPTEntrySize {
		return fmt.Errorf("%w: GPT header fields do not match the manifest", ErrGPTMetadataBackupRejected)
	}
	entriesLBA := binary.LittleEndian.Uint64(sector[72:80])
	if expectedCurrentLBA == 1 && entriesLBA != manifest.PrimaryEntriesLBA ||
		expectedCurrentLBA != 1 && entriesLBA != manifest.BackupEntriesLBA {
		return fmt.Errorf("%w: GPT header entry array LBA differs from the manifest", ErrGPTMetadataBackupRejected)
	}
	return nil
}

func validGPTMetadataBackupGUID(value string) bool {
	if len(value) != 36 || value == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for index, character := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if character != '-' {
				return false
			}
			continue
		}
		if !((character >= '0' && character <= '9') ||
			(character >= 'a' && character <= 'f') ||
			(character >= 'A' && character <= 'F')) {
			return false
		}
	}
	return true
}

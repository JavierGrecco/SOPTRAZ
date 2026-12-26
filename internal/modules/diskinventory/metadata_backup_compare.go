package diskinventory

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"time"
)

const PartitionMetadataBackupComparisonSchemaVersion = "1.0.0"

var ErrPartitionMetadataBackupComparisonRejected = errors.New("partition metadata backup comparison rejected")

type PartitionMetadataBackupPartition struct {
	Scheme      string `json:"scheme"`
	Number      uint32 `json:"number"`
	FirstLBA    uint64 `json:"first_lba"`
	LastLBA     uint64 `json:"last_lba"`
	SizeBytes   uint64 `json:"size_bytes"`
	MBRType     uint8  `json:"mbr_type,omitempty"`
	GPTTypeGUID string `json:"gpt_type_guid,omitempty"`
	IsLogical   bool   `json:"is_logical,omitempty"`
	RoleHint    string `json:"role_hint,omitempty"`
}

type PartitionMetadataBackupRangeMatch struct {
	MBR PartitionMetadataBackupPartition `json:"mbr"`
	GPT PartitionMetadataBackupPartition `json:"gpt"`
}

type PartitionMetadataBackupComparison struct {
	Status                    string                               `json:"status"`
	SchemaVersion             string                               `json:"schema_version"`
	SourceStableID            string                               `json:"source_stable_id"`
	DiskSizeBytes             uint64                               `json:"disk_size_bytes"`
	LogicalSectorSizeBytes    uint32                               `json:"logical_sector_size_bytes"`
	MBRCapturedAt             time.Time                            `json:"mbr_captured_at"`
	GPTCapturedAt             time.Time                            `json:"gpt_captured_at"`
	CaptureChronology         string                               `json:"capture_chronology"`
	MBRDataPartitionCount     uint32                               `json:"mbr_data_partition_count"`
	MBRLogicalPartitionCount  uint32                               `json:"mbr_logical_partition_count"`
	GPTPartitionCount         uint32                               `json:"gpt_partition_count"`
	MatchedRangeCount         uint32                               `json:"matched_range_count"`
	RangeMatches              []PartitionMetadataBackupRangeMatch `json:"range_matches"`
	MBROnly                   []PartitionMetadataBackupPartition  `json:"mbr_only"`
	GPTOnly                   []PartitionMetadataBackupPartition  `json:"gpt_only"`
	LayoutRangesIdentical     bool                                 `json:"layout_ranges_identical"`
	RestoreEnabled            bool                                 `json:"restore_enabled"`
	DiskWritesEnabled         bool                                 `json:"disk_writes_enabled"`
	ScopeNote                 string                               `json:"scope_note"`
}

type metadataBackupRangeKey struct {
	first uint64
	last  uint64
}

type metadataBackupSparseRegion struct {
	startLBA uint64
	data     []byte
}

type metadataBackupSparseReader struct {
	diskSize   uint64
	sectorSize uint64
	regions    []metadataBackupSparseRegion
}

// ComparePartitionMetadataBackups validates and compares one MBR/EBR archive
// with one GPT archive for the same physical disk. It compares partition LBA
// ranges only; matching ranges do not prove filesystem contents or boot health.
func ComparePartitionMetadataBackups(
	mbrBackup MBRMetadataBackup,
	gptBackup GPTMetadataBackup,
) (PartitionMetadataBackupComparison, error) {
	result := PartitionMetadataBackupComparison{
		SchemaVersion:     PartitionMetadataBackupComparisonSchemaVersion,
		Status:            "rejected",
		RestoreEnabled:    false,
		DiskWritesEnabled: false,
		RangeMatches:      []PartitionMetadataBackupRangeMatch{},
		MBROnly:           []PartitionMetadataBackupPartition{},
		GPTOnly:           []PartitionMetadataBackupPartition{},
		ScopeNote:         "Comparación estructural read-only de manifiestos MBR/EBR y GPT del mismo disco. Solo compara rangos LBA y cronología de captura; no compara contenido de filesystem, datos, bootloaders ni demuestra que una conversión haya sido correcta. No restaura ni escribe discos.",
	}
	if err := ValidateMBRMetadataBackup(mbrBackup); err != nil {
		return result, fmt.Errorf("%w: MBR/EBR archive is invalid: %v", ErrPartitionMetadataBackupComparisonRejected, err)
	}
	if err := ValidateGPTMetadataBackup(gptBackup); err != nil {
		return result, fmt.Errorf("%w: GPT archive is invalid: %v", ErrPartitionMetadataBackupComparisonRejected, err)
	}
	mbrManifest := mbrBackup.Manifest
	gptManifest := gptBackup.Manifest
	if mbrManifest.SourceStableID != gptManifest.SourceStableID ||
		mbrManifest.DiskSizeBytes != gptManifest.DiskSizeBytes ||
		mbrManifest.LogicalSectorSize != gptManifest.LogicalSectorSize {
		return result, fmt.Errorf("%w: archives do not describe the same verified disk identity and logical geometry", ErrPartitionMetadataBackupComparisonRejected)
	}

	mbrTable, _, err := inspectMBRMetadataBackup(mbrBackup)
	if err != nil {
		return result, fmt.Errorf("%w: cannot reconstruct MBR/EBR layout: %v", ErrPartitionMetadataBackupComparisonRejected, err)
	}
	gptTable, err := parseGPTMetadataBackupPartitionTable(gptBackup)
	if err != nil {
		return result, fmt.Errorf("%w: cannot reconstruct GPT layout: %v", ErrPartitionMetadataBackupComparisonRejected, err)
	}
	if mbrTable.Status != PartitionTableValid || mbrTable.Integrity != PartitionIntegrityMBRStructural ||
		gptTable.Status != PartitionTableValid || gptTable.Integrity != PartitionIntegrityGPTBothCopies {
		return result, fmt.Errorf("%w: one or both archived partition tables are not complete and valid", ErrPartitionMetadataBackupComparisonRejected)
	}

	mbrPartitions := make([]PartitionMetadataBackupPartition, 0, len(mbrTable.Partitions))
	mbrLogicalCount := uint32(0)
	for _, partition := range mbrTable.Partitions {
		if partition.IsExtended {
			continue
		}
		if partition.IsLogical {
			mbrLogicalCount++
		}
		mbrPartitions = append(mbrPartitions, PartitionMetadataBackupPartition{
			Scheme:    "mbr",
			Number:    partition.Number,
			FirstLBA:  partition.FirstLBA,
			LastLBA:   partition.LastLBA,
			SizeBytes: partition.SizeBytes,
			MBRType:   partition.MBRType,
			IsLogical: partition.IsLogical,
			RoleHint:  partition.RoleHint,
		})
	}
	gptPartitions := make([]PartitionMetadataBackupPartition, 0, len(gptTable.Partitions))
	for _, partition := range gptTable.Partitions {
		gptPartitions = append(gptPartitions, PartitionMetadataBackupPartition{
			Scheme:      "gpt",
			Number:      partition.Number,
			FirstLBA:    partition.FirstLBA,
			LastLBA:     partition.LastLBA,
			SizeBytes:   partition.SizeBytes,
			GPTTypeGUID: partition.TypeGUID,
			RoleHint:    partition.RoleHint,
		})
	}

	gptByRange := make(map[metadataBackupRangeKey]int, len(gptPartitions))
	for index, partition := range gptPartitions {
		key := metadataBackupRangeKey{first: partition.FirstLBA, last: partition.LastLBA}
		if _, exists := gptByRange[key]; exists {
			return result, fmt.Errorf("%w: GPT archive contains duplicate partition ranges", ErrPartitionMetadataBackupComparisonRejected)
		}
		gptByRange[key] = index
	}
	matchedGPT := make([]bool, len(gptPartitions))
	for _, mbrPartition := range mbrPartitions {
		key := metadataBackupRangeKey{first: mbrPartition.FirstLBA, last: mbrPartition.LastLBA}
		index, matched := gptByRange[key]
		if !matched {
			result.MBROnly = append(result.MBROnly, mbrPartition)
			continue
		}
		matchedGPT[index] = true
		result.RangeMatches = append(result.RangeMatches, PartitionMetadataBackupRangeMatch{
			MBR: mbrPartition,
			GPT: gptPartitions[index],
		})
	}
	for index, partition := range gptPartitions {
		if !matchedGPT[index] {
			result.GPTOnly = append(result.GPTOnly, partition)
		}
	}

	result.Status = "compared"
	result.SourceStableID = mbrManifest.SourceStableID
	result.DiskSizeBytes = mbrManifest.DiskSizeBytes
	result.LogicalSectorSizeBytes = mbrManifest.LogicalSectorSize
	result.MBRCapturedAt = mbrManifest.CapturedAt
	result.GPTCapturedAt = gptManifest.CapturedAt
	result.CaptureChronology = metadataBackupCaptureChronology(mbrManifest.CapturedAt, gptManifest.CapturedAt)
	result.MBRDataPartitionCount = uint32(len(mbrPartitions))
	result.MBRLogicalPartitionCount = mbrLogicalCount
	result.GPTPartitionCount = uint32(len(gptPartitions))
	result.MatchedRangeCount = uint32(len(result.RangeMatches))
	result.LayoutRangesIdentical = len(result.MBROnly) == 0 && len(result.GPTOnly) == 0 &&
		len(mbrPartitions) == len(gptPartitions)
	return result, nil
}

func metadataBackupCaptureChronology(mbrCapturedAt, gptCapturedAt time.Time) string {
	if mbrCapturedAt.IsZero() || gptCapturedAt.IsZero() {
		return "unknown"
	}
	switch {
	case mbrCapturedAt.Before(gptCapturedAt):
		return "mbr_before_gpt"
	case gptCapturedAt.Before(mbrCapturedAt):
		return "gpt_before_mbr"
	default:
		return "same_timestamp"
	}
}

func parseGPTMetadataBackupPartitionTable(backup GPTMetadataBackup) (PartitionTable, error) {
	var empty PartitionTable
	reader, err := zip.NewReader(bytes.NewReader(backup.Archive), int64(len(backup.Archive)))
	if err != nil {
		return empty, err
	}
	files := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		files[file.Name] = file
	}
	regions := make([]metadataBackupSparseRegion, 0, len(backup.Manifest.Regions))
	for _, region := range backup.Manifest.Regions {
		file, exists := files[region.ArchivePath]
		if !exists || file.UncompressedSize64 != region.CapturedBytes ||
			region.StartLBA > math.MaxUint64/uint64(backup.Manifest.LogicalSectorSize) {
			return empty, errors.New("GPT metadata region does not match its manifest")
		}
		opened, openErr := file.Open()
		if openErr != nil {
			return empty, openErr
		}
		raw, readErr := io.ReadAll(io.LimitReader(opened, int64(region.CapturedBytes)+1))
		closeErr := opened.Close()
		if readErr != nil || closeErr != nil || uint64(len(raw)) != region.CapturedBytes {
			return empty, errors.New("GPT metadata region is truncated or unreadable")
		}
		regions = append(regions, metadataBackupSparseRegion{
			startLBA: region.StartLBA,
			data:     raw,
		})
	}
	manifest := backup.Manifest
	sparse := metadataBackupSparseReader{
		diskSize:   manifest.DiskSizeBytes,
		sectorSize: uint64(manifest.LogicalSectorSize),
		regions:    regions,
	}
	table, err := ParsePartitionTable(&sparse, manifest.LogicalSectorSize, manifest.DiskSizeBytes)
	if err != nil {
		return empty, err
	}
	if table.Status != PartitionTableValid || table.Integrity != PartitionIntegrityGPTBothCopies ||
		table.DiskGUID != manifest.DiskGUID {
		return empty, errors.New("reconstructed GPT table does not match the backup manifest")
	}
	return table, nil
}

func (reader *metadataBackupSparseReader) ReadAt(destination []byte, offset int64) (int, error) {
	if reader == nil || offset < 0 {
		return 0, errors.New("invalid sparse metadata reader offset")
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
		if region.startLBA > math.MaxUint64/reader.sectorSize {
			return 0, errors.New("metadata sparse region offset overflows")
		}
		regionStart := region.startLBA * reader.sectorSize
		if uint64(len(region.data)) > math.MaxUint64-regionStart {
			return 0, errors.New("metadata sparse region range overflows")
		}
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

package diskinventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"sort"
	"unicode/utf16"
)

const (
	PartitionSchemeGPT               = "gpt"
	PartitionSchemeMBR               = "mbr"
	PartitionTableValid              = "valid"
	PartitionTablePartial            = "partial"
	PartitionIntegrityGPTBothCopies  = "gpt_primary_and_backup_crc_verified"
	PartitionIntegrityGPTPrimaryOnly = "gpt_primary_crc_verified"
	PartitionIntegrityGPTBackupOnly  = "gpt_backup_crc_verified"
	PartitionIntegrityMBRStructural  = "mbr_structural_only_no_crc"

	partitionMaxGPTEntries      = uint32(4096)
	partitionMaxGPTEntryBytes   = uint32(4096)
	partitionMinGPTEntryBytes   = uint32(128)
	partitionMaxGPTArrayBytes   = uint64(16 << 20)
	partitionGPTHeaderMinBytes  = uint32(92)
	partitionGPTEntryNameOffset = 56
	partitionGPTEntryNameBytes  = 72
	partitionGPTSignature       = "EFI PART"
	partitionMBRSignatureOffset = 510
	partitionMBRPartitionOffset = 446
	partitionMBRPartitionBytes  = 16
	partitionMBRPartitionCount  = 4
	partitionMBRMaxEBRCount     = 128
)

var (
	ErrInvalidPartitionTable     = errors.New("invalid partition table")
	ErrUnsupportedPartitionTable = errors.New("unsupported partition table")
)

// PartitionTable is a bounded, read-only interpretation of an MBR or GPT
// structure. A partial result is diagnostic evidence only; it cannot authorize
// a mutation.
type PartitionTable struct {
	Scheme                 string `json:"scheme"`
	Status                 string `json:"status"`
	Integrity              string `json:"integrity"`
	LogicalSectorSizeBytes uint32 `json:"logical_sector_size_bytes"`
	DiskSizeBytes          uint64 `json:"disk_size_bytes"`
	TotalSectors           uint64 `json:"total_sectors"`
	DiskGUID               string `json:"disk_guid,omitempty"`
	PrimaryHeaderStatus    string `json:"primary_header_status,omitempty"`
	BackupHeaderStatus     string `json:"backup_header_status,omitempty"`
	BackupEntriesChecked   bool   `json:"backup_entries_checked,omitempty"`
	BackupEntriesMatch     bool   `json:"backup_entries_match,omitempty"`
	mbrDiskSignatureSHA256 string
	mbrEBRLBAs             []uint64
	Partitions             []PartitionTableEntry `json:"partitions"`
	Findings               []Finding             `json:"findings"`
}

// MBRDiskSignatureSHA256 returns a one-way fingerprint of the four-byte MBR
// disk signature captured during the same read-only sector inspection. The
// raw value is not serialized or exposed.
func (table PartitionTable) MBRDiskSignatureSHA256() string {
	if table.Scheme != PartitionSchemeMBR {
		return ""
	}
	return table.mbrDiskSignatureSHA256
}

// PartitionTableEntry describes an inclusive LBA range. Number is a GPT
// entry slot or a 1-based primary MBR slot, not a stable device identity.
type PartitionTableEntry struct {
	Number       uint32 `json:"number"`
	TypeGUID     string `json:"type_guid,omitempty"`
	UniqueGUID   string `json:"unique_guid,omitempty"`
	MBRType      uint8  `json:"mbr_type,omitempty"`
	FirstLBA     uint64 `json:"first_lba"`
	LastLBA      uint64 `json:"last_lba"`
	SizeBytes    uint64 `json:"size_bytes"`
	Attributes   uint64 `json:"attributes,omitempty"`
	Name         string `json:"name,omitempty"`
	TypeLabel    string `json:"type_label,omitempty"`
	RoleHint     string `json:"role_hint,omitempty"`
	RoleEvidence string `json:"role_evidence,omitempty"`
	IsExtended   bool   `json:"is_extended,omitempty"`
	IsLogical    bool   `json:"is_logical,omitempty"`
	ParentNumber uint32 `json:"parent_number,omitempty"`
}

type gptHeader struct {
	revision, headerSize              uint32
	currentLBA, backupLBA             uint64
	firstUsableLBA, lastUsableLBA     uint64
	diskGUID                          string
	entriesLBA                        uint64
	entryCount, entrySize, entriesCRC uint32
}

type gptCopy struct {
	header     gptHeader
	partitions []PartitionTableEntry
	rawEntries []byte
	findings   []Finding
}

// ParsePartitionTable parses a disk image through a caller-supplied ReaderAt.
// It performs no device discovery, mounting, writes, or process execution.
// The caller must open a real device with a read-only native handle.
//
// Reads are bounded to two GPT entry arrays of at most 16 MiB each plus fixed
// headers and at most 128 EBR sectors. Only 512-byte and 4096-byte logical
// sectors are accepted. Hybrid MBR/GPT layouts are rejected.
func ParsePartitionTable(reader io.ReaderAt, logicalSectorSize uint32, diskSizeBytes uint64) (PartitionTable, error) {
	if reader == nil {
		return PartitionTable{}, fmt.Errorf("%w: reader is nil", ErrInvalidPartitionTable)
	}
	if logicalSectorSize != 512 && logicalSectorSize != 4096 {
		return PartitionTable{}, fmt.Errorf("%w: logical sector size must be 512 or 4096 bytes", ErrUnsupportedPartitionTable)
	}
	if diskSizeBytes == 0 || diskSizeBytes > math.MaxInt64 || diskSizeBytes%uint64(logicalSectorSize) != 0 {
		return PartitionTable{}, fmt.Errorf("%w: disk size is zero, too large, or not sector-aligned", ErrInvalidPartitionTable)
	}
	totalSectors := diskSizeBytes / uint64(logicalSectorSize)
	if totalSectors < 3 {
		return PartitionTable{}, fmt.Errorf("%w: disk has too few logical sectors", ErrInvalidPartitionTable)
	}

	mbr, err := partitionReadExactAt(reader, diskSizeBytes, 0, 512)
	if err != nil {
		return PartitionTable{}, fmt.Errorf("%w: cannot read the MBR sector", ErrInvalidPartitionTable)
	}
	if mbr[partitionMBRSignatureOffset] != 0x55 || mbr[partitionMBRSignatureOffset+1] != 0xAA {
		return PartitionTable{}, fmt.Errorf("%w: missing 0x55AA MBR signature", ErrInvalidPartitionTable)
	}

	base := PartitionTable{
		Status:                 PartitionTableValid,
		LogicalSectorSizeBytes: logicalSectorSize,
		DiskSizeBytes:          diskSizeBytes,
		TotalSectors:           totalSectors,
		Partitions:             []PartitionTableEntry{},
		Findings:               []Finding{},
	}
	// UEFI MBR Hard Drive Device Paths carry this four-byte disk signature.
	// Retain only its digest in memory; the raw value is never exposed.
	if !bytes.Equal(mbr[440:444], []byte{0, 0, 0, 0}) {
		digest := sha256.Sum256(mbr[440:444])
		base.mbrDiskSignatureSHA256 = hex.EncodeToString(digest[:])
	}
	protective := false
	mbrEntries := make([]PartitionTableEntry, 0, partitionMBRPartitionCount)
	protectiveCount := 0
	for slot := 0; slot < partitionMBRPartitionCount; slot++ {
		offset := partitionMBRPartitionOffset + slot*partitionMBRPartitionBytes
		entry := mbr[offset : offset+partitionMBRPartitionBytes]
		status, typeCode := entry[0], entry[4]
		start := binary.LittleEndian.Uint32(entry[8:12])
		size := binary.LittleEndian.Uint32(entry[12:16])
		if typeCode == 0 {
			if status != 0 || start != 0 || size != 0 {
				return PartitionTable{}, fmt.Errorf("%w: unused MBR slot %d contains nonzero fields", ErrInvalidPartitionTable, slot+1)
			}
			continue
		}
		if status != 0 && status != 0x80 {
			return PartitionTable{}, fmt.Errorf("%w: invalid MBR boot indicator in slot %d", ErrInvalidPartitionTable, slot+1)
		}
		if size == 0 || start == 0 {
			return PartitionTable{}, fmt.Errorf("%w: empty MBR partition range in slot %d", ErrInvalidPartitionTable, slot+1)
		}
		endExclusive := uint64(start) + uint64(size)
		if endExclusive < uint64(start) || endExclusive > totalSectors {
			return PartitionTable{}, fmt.Errorf("%w: MBR partition slot %d exceeds disk bounds", ErrInvalidPartitionTable, slot+1)
		}
		if typeCode == 0xEE {
			protective, protectiveCount = true, protectiveCount+1
			if start != 1 || uint64(size) != protectiveMBRSize(totalSectors) || status != 0 {
				return PartitionTable{}, fmt.Errorf("%w: protective MBR entry is malformed", ErrInvalidPartitionTable)
			}
			continue
		}
		partition := PartitionTableEntry{
			Number: uint32(slot + 1), MBRType: typeCode, FirstLBA: uint64(start),
			LastLBA: endExclusive - 1, SizeBytes: uint64(size) * uint64(logicalSectorSize),
			IsExtended: isExtendedMBRType(typeCode),
		}
		applyPartitionTypeClassification(&partition)
		mbrEntries = append(mbrEntries, partition)
	}
	if protectiveCount > 1 {
		return PartitionTable{}, fmt.Errorf("%w: multiple protective MBR entries", ErrInvalidPartitionTable)
	}
	if protective {
		if len(mbrEntries) != 0 {
			return PartitionTable{}, fmt.Errorf("%w: hybrid MBR layouts are not supported", ErrUnsupportedPartitionTable)
		}
		return parseGPT(reader, base)
	}
	primaryPartitions := make([]PartitionTableEntry, 0, len(mbrEntries))
	extendedPartitions := make([]PartitionTableEntry, 0, 1)
	for _, partition := range mbrEntries {
		if partition.IsExtended {
			extendedPartitions = append(extendedPartitions, partition)
		} else {
			primaryPartitions = append(primaryPartitions, partition)
		}
	}
	if err := validatePartitionTableRanges(primaryPartitions); err != nil {
		return PartitionTable{}, fmt.Errorf("%w: %v", ErrInvalidPartitionTable, err)
	}
	for _, extended := range extendedPartitions {
		for _, primary := range primaryPartitions {
			if mbrRangesOverlap(extended.FirstLBA, extended.LastLBA, primary.FirstLBA, primary.LastLBA) {
				return PartitionTable{}, fmt.Errorf("%w: primary and extended MBR partitions overlap", ErrInvalidPartitionTable)
			}
		}
	}

	base.Scheme = PartitionSchemeMBR
	base.Integrity = PartitionIntegrityMBRStructural
	base.Partitions = append([]PartitionTableEntry(nil), mbrEntries...)
	if len(extendedPartitions) > 1 {
		base.Status = PartitionTablePartial
		base.Findings = append(base.Findings, Finding{
			Code: "mbr_multiple_extended_partitions_not_enumerated", Severity: "blocker",
			Message: "La tabla MBR declara más de una partición extendida; SOPTRAZ conserva la evidencia primaria pero bloquea la interpretación de cadenas EBR múltiples.",
		})
		return base, nil
	}
	if len(extendedPartitions) == 1 {
		logical, ebrLBAs, chainErr := parseMBREBRChain(reader, base, extendedPartitions[0])
		if chainErr != nil {
			base.Status = PartitionTablePartial
			base.Findings = append(base.Findings, Finding{
				Code: "mbr_ebr_chain_invalid", Severity: "blocker",
				Message: "La cadena EBR contiene una referencia, firma, geometría o ciclo inválido; las particiones lógicas no se incorporan al mapa ni se habilita su preservación.",
			})
			return base, nil
		}
		if err := validatePartitionTableRanges(logical); err != nil {
			base.Status = PartitionTablePartial
			base.Findings = append(base.Findings, Finding{
				Code: "mbr_ebr_logical_ranges_overlap", Severity: "blocker",
				Message: "Las particiones lógicas EBR se superponen; el mapa queda incompleto y no se habilita su preservación.",
			})
			return base, nil
		}
		for _, partition := range logical {
			for _, primary := range primaryPartitions {
				if mbrRangesOverlap(partition.FirstLBA, partition.LastLBA, primary.FirstLBA, primary.LastLBA) {
					base.Status = PartitionTablePartial
					base.Findings = append(base.Findings, Finding{
						Code: "mbr_ebr_logical_overlaps_primary", Severity: "blocker",
						Message: "Una partición lógica EBR se superpone con una partición primaria; no se incorpora al mapa.",
					})
					return base, nil
				}
			}
			for _, ebrLBA := range ebrLBAs {
				if ebrLBA >= partition.FirstLBA && ebrLBA <= partition.LastLBA {
					base.Status = PartitionTablePartial
					base.Findings = append(base.Findings, Finding{
						Code: "mbr_ebr_sector_inside_logical_partition", Severity: "blocker",
						Message: "Un sector EBR cae dentro del rango de datos de una partición lógica; la cadena no se considera segura para preservar.",
					})
					return base, nil
				}
			}
		}
		base.Partitions = append(base.Partitions, logical...)
		base.mbrEBRLBAs = append([]uint64(nil), ebrLBAs...)
	}
	return base, nil
}

// MBRLogicalSectorLBAs returns the exact EBR sectors reached by the validated
// chain. The returned slice is detached from the parsed table.
func (table PartitionTable) MBRLogicalSectorLBAs() []uint64 {
	if table.Scheme != PartitionSchemeMBR {
		return nil
	}
	return append([]uint64(nil), table.mbrEBRLBAs...)
}

func mbrRangesOverlap(firstStart, firstLast, secondStart, secondLast uint64) bool {
	return firstStart <= secondLast && secondStart <= firstLast
}

func parseMBREBRChain(
	reader io.ReaderAt,
	disk PartitionTable,
	extended PartitionTableEntry,
) ([]PartitionTableEntry, []uint64, error) {
	sectorSize := uint64(disk.LogicalSectorSizeBytes)
	containerStart := extended.FirstLBA
	containerEnd := extended.LastLBA + 1
	current := containerStart
	visited := make(map[uint64]struct{}, partitionMBRMaxEBRCount)
	logical := make([]PartitionTableEntry, 0)
	ebrLBAs := make([]uint64, 0)

	for len(ebrLBAs) < partitionMBRMaxEBRCount {
		if current < containerStart || current >= containerEnd {
			return nil, nil, errors.New("EBR pointer escapes the extended partition")
		}
		if _, exists := visited[current]; exists {
			return nil, nil, errors.New("EBR chain contains a cycle")
		}
		visited[current] = struct{}{}
		if current > math.MaxInt64/sectorSize {
			return nil, nil, errors.New("EBR sector offset overflows")
		}
		ebr, err := partitionReadExactAt(reader, disk.DiskSizeBytes, current*sectorSize, int(sectorSize))
		if err != nil {
			return nil, nil, errors.New("EBR sector is unreadable")
		}
		if len(ebr) >= 512 && allZeroBytes(ebr[:512]) {
			if current == containerStart && len(ebrLBAs) == 0 {
				return []PartitionTableEntry{}, []uint64{}, nil
			}
			return nil, nil, errors.New("linked EBR sector is empty")
		}
		if ebr[partitionMBRSignatureOffset] != 0x55 || ebr[partitionMBRSignatureOffset+1] != 0xAA {
			return nil, nil, errors.New("EBR signature is invalid")
		}
		for slot := 2; slot < partitionMBRPartitionCount; slot++ {
			start := partitionMBRPartitionOffset + slot*partitionMBRPartitionBytes
			if !allZeroBytes(ebr[start : start+partitionMBRPartitionBytes]) {
				return nil, nil, errors.New("reserved EBR entry is nonzero")
			}
		}

		dataEntry := ebr[partitionMBRPartitionOffset : partitionMBRPartitionOffset+partitionMBRPartitionBytes]
		linkEntry := ebr[partitionMBRPartitionOffset+partitionMBRPartitionBytes : partitionMBRPartitionOffset+2*partitionMBRPartitionBytes]
		dataType := dataEntry[4]
		if dataType == 0 {
			if !allZeroBytes(dataEntry) {
				return nil, nil, errors.New("empty EBR data entry contains nonzero fields")
			}
		} else {
			status := dataEntry[0]
			relativeStart := uint64(binary.LittleEndian.Uint32(dataEntry[8:12]))
			size := uint64(binary.LittleEndian.Uint32(dataEntry[12:16]))
			if (status != 0 && status != 0x80) || isExtendedMBRType(dataType) || dataType == 0xEE ||
				relativeStart == 0 || size == 0 || current > math.MaxUint64-relativeStart {
				return nil, nil, errors.New("EBR logical partition entry is malformed")
			}
			first := current + relativeStart
			if first > math.MaxUint64-size {
				return nil, nil, errors.New("EBR logical partition range overflows")
			}
			endExclusive := first + size
			if first < containerStart || first <= current || endExclusive > containerEnd ||
				endExclusive > disk.TotalSectors || size > math.MaxUint64/sectorSize {
				return nil, nil, errors.New("EBR logical partition escapes its extended container")
			}
			partition := PartitionTableEntry{
				Number: uint32(5 + len(logical)), ParentNumber: extended.Number,
				MBRType: dataType, FirstLBA: first, LastLBA: endExclusive - 1,
				SizeBytes: size * sectorSize, IsLogical: true,
			}
			applyPartitionTypeClassification(&partition)
			logical = append(logical, partition)
		}

		ebrLBAs = append(ebrLBAs, current)
		linkType := linkEntry[4]
		if linkType == 0 {
			if !allZeroBytes(linkEntry) {
				return nil, nil, errors.New("empty EBR link entry contains nonzero fields")
			}
			return logical, ebrLBAs, nil
		}
		linkStatus := linkEntry[0]
		relativeLink := uint64(binary.LittleEndian.Uint32(linkEntry[8:12]))
		linkSize := uint64(binary.LittleEndian.Uint32(linkEntry[12:16]))
		if linkStatus != 0 || !isExtendedMBRType(linkType) || relativeLink == 0 ||
			linkSize == 0 || containerStart > math.MaxUint64-relativeLink {
			return nil, nil, errors.New("EBR chain link is malformed")
		}
		next := containerStart + relativeLink
		if next > math.MaxUint64-linkSize || next < containerStart ||
			next+linkSize > containerEnd || next == current {
			return nil, nil, errors.New("EBR chain link escapes or repeats its container")
		}
		current = next
	}
	return nil, nil, errors.New("EBR chain exceeds the configured logical partition limit")
}

func allZeroBytes(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

func parseGPT(reader io.ReaderAt, base PartitionTable) (PartitionTable, error) {
	lastLBA := base.TotalSectors - 1
	primary, primaryErr := parseGPTCopy(reader, base, 1, true)
	backup, backupErr := parseGPTCopy(reader, base, lastLBA, false)
	base.Scheme = PartitionSchemeGPT
	if primaryErr == nil {
		base.PrimaryHeaderStatus = "valid"
		base.Partitions = primary.partitions
		base.DiskGUID = primary.header.diskGUID
		base.Findings = append(base.Findings, primary.findings...)
	} else {
		base.PrimaryHeaderStatus = "invalid"
		base.Findings = append(base.Findings, Finding{
			Code: "gpt_primary_copy_invalid", Severity: "blocker",
			Message: "La copia primaria GPT no superó la validación estructural/CRC.",
		})
	}
	if backupErr == nil {
		base.BackupHeaderStatus = "valid"
	} else {
		base.BackupHeaderStatus = "invalid"
		base.Findings = append(base.Findings, Finding{
			Code: "gpt_backup_copy_invalid", Severity: "blocker",
			Message: "La copia de respaldo GPT no superó la validación estructural/CRC.",
		})
	}
	if primaryErr != nil && backupErr != nil {
		return PartitionTable{}, fmt.Errorf("%w: both GPT header/entry-array copies failed validation", ErrInvalidPartitionTable)
	}
	if primaryErr != nil && backupErr == nil {
		base.Findings = append(base.Findings, backup.findings...)
	}
	if primaryErr == nil && backupErr == nil {
		base.BackupEntriesChecked = true
		base.BackupEntriesMatch = bytes.Equal(primary.rawEntries, backup.rawEntries) && gptHeadersAgree(primary.header, backup.header)
		if base.BackupEntriesMatch {
			base.Integrity = PartitionIntegrityGPTBothCopies
		} else {
			base.Status = PartitionTablePartial
			base.Integrity = PartitionIntegrityGPTPrimaryOnly
			base.Findings = append(base.Findings, Finding{
				Code: "gpt_copies_disagree", Severity: "blocker",
				Message: "Las copias primaria y de respaldo GPT no coinciden; se conserva el mapa primario solo como evidencia diagnóstica.",
			})
		}
		return base, nil
	}
	base.Status = PartitionTablePartial
	if primaryErr == nil {
		base.Integrity = PartitionIntegrityGPTPrimaryOnly
	} else {
		base.Partitions, base.DiskGUID = backup.partitions, backup.header.diskGUID
		base.Integrity = PartitionIntegrityGPTBackupOnly
	}
	return base, nil
}

func parseGPTCopy(reader io.ReaderAt, disk PartitionTable, headerLBA uint64, primary bool) (gptCopy, error) {
	sectorSize := disk.LogicalSectorSizeBytes
	sector, err := partitionReadExactAt(reader, disk.DiskSizeBytes, headerLBA*uint64(sectorSize), int(sectorSize))
	if err != nil {
		return gptCopy{}, errors.New("GPT header sector unreadable")
	}
	if string(sector[:8]) != partitionGPTSignature {
		return gptCopy{}, errors.New("GPT signature absent")
	}
	headerSize := binary.LittleEndian.Uint32(sector[12:16])
	if headerSize < partitionGPTHeaderMinBytes || headerSize > sectorSize {
		return gptCopy{}, errors.New("GPT header size outside bounds")
	}
	revision := binary.LittleEndian.Uint32(sector[8:12])
	if revision&0xFFFF0000 != 0x00010000 || binary.LittleEndian.Uint32(sector[20:24]) != 0 {
		return gptCopy{}, errors.New("unsupported GPT revision or nonzero reserved field")
	}
	storedCRC := binary.LittleEndian.Uint32(sector[16:20])
	headerForCRC := append([]byte(nil), sector[:headerSize]...)
	clear(headerForCRC[16:20])
	if crc32.ChecksumIEEE(headerForCRC) != storedCRC {
		return gptCopy{}, errors.New("GPT header CRC mismatch")
	}
	h := gptHeader{
		revision: revision, headerSize: headerSize,
		currentLBA:     binary.LittleEndian.Uint64(sector[24:32]),
		backupLBA:      binary.LittleEndian.Uint64(sector[32:40]),
		firstUsableLBA: binary.LittleEndian.Uint64(sector[40:48]),
		lastUsableLBA:  binary.LittleEndian.Uint64(sector[48:56]),
		diskGUID:       formatGPTGUID(sector[56:72]),
		entriesLBA:     binary.LittleEndian.Uint64(sector[72:80]),
		entryCount:     binary.LittleEndian.Uint32(sector[80:84]),
		entrySize:      binary.LittleEndian.Uint32(sector[84:88]),
		entriesCRC:     binary.LittleEndian.Uint32(sector[88:92]),
	}
	lastLBA := disk.TotalSectors - 1
	expectedCurrent, expectedBackup := uint64(1), lastLBA
	if !primary {
		expectedCurrent, expectedBackup = lastLBA, 1
	}
	if h.currentLBA != expectedCurrent || h.backupLBA != expectedBackup {
		return gptCopy{}, errors.New("GPT current/backup LBA mismatch")
	}
	if h.diskGUID == "00000000-0000-0000-0000-000000000000" ||
		h.firstUsableLBA < 2 || h.firstUsableLBA > h.lastUsableLBA || h.lastUsableLBA >= lastLBA {
		return gptCopy{}, errors.New("GPT GUID or usable LBA range is invalid")
	}
	if h.entryCount == 0 || h.entryCount > partitionMaxGPTEntries ||
		h.entrySize < partitionMinGPTEntryBytes || h.entrySize > partitionMaxGPTEntryBytes || h.entrySize%8 != 0 {
		return gptCopy{}, errors.New("GPT entry count or size outside parser limits")
	}
	arrayBytes := uint64(h.entryCount) * uint64(h.entrySize)
	if arrayBytes == 0 || arrayBytes > partitionMaxGPTArrayBytes {
		return gptCopy{}, errors.New("GPT entry array exceeds parser limit")
	}
	arraySectors := (arrayBytes + uint64(sectorSize) - 1) / uint64(sectorSize)
	if h.entriesLBA >= disk.TotalSectors || arraySectors > disk.TotalSectors-h.entriesLBA {
		return gptCopy{}, errors.New("GPT entry array outside disk bounds")
	}
	arrayEnd := h.entriesLBA + arraySectors
	if primary {
		if h.entriesLBA < 2 || arrayEnd > h.firstUsableLBA {
			return gptCopy{}, errors.New("primary GPT entry array overlaps header or usable partitions")
		}
	} else if h.entriesLBA <= h.lastUsableLBA || arrayEnd > lastLBA {
		return gptCopy{}, errors.New("backup GPT entry array overlaps usable partitions or backup header")
	}
	entries, err := partitionReadExactAt(reader, disk.DiskSizeBytes, h.entriesLBA*uint64(sectorSize), int(arrayBytes))
	if err != nil || crc32.ChecksumIEEE(entries) != h.entriesCRC {
		return gptCopy{}, errors.New("GPT entry array unreadable or CRC mismatch")
	}
	partitions, findings, err := parseGPTEntries(entries, h, sectorSize)
	if err != nil {
		return gptCopy{}, err
	}
	return gptCopy{header: h, partitions: partitions, rawEntries: entries, findings: findings}, nil
}

func parseGPTEntries(raw []byte, h gptHeader, sectorSize uint32) ([]PartitionTableEntry, []Finding, error) {
	partitions := make([]PartitionTableEntry, 0, h.entryCount)
	findings := make([]Finding, 0)
	seenGUIDs := make(map[string]struct{}, h.entryCount)
	for i := uint32(0); i < h.entryCount; i++ {
		offset := uint64(i) * uint64(h.entrySize)
		entry := raw[int(offset):int(offset+uint64(h.entrySize))]
		typeGUID := formatGPTGUID(entry[:16])
		if typeGUID == "00000000-0000-0000-0000-000000000000" {
			continue
		}
		uniqueGUID := formatGPTGUID(entry[16:32])
		if uniqueGUID == "00000000-0000-0000-0000-000000000000" {
			return nil, nil, errors.New("GPT partition has a zero unique GUID")
		}
		if _, exists := seenGUIDs[uniqueGUID]; exists {
			return nil, nil, errors.New("GPT partition unique GUID is duplicated")
		}
		seenGUIDs[uniqueGUID] = struct{}{}
		first, last := binary.LittleEndian.Uint64(entry[32:40]), binary.LittleEndian.Uint64(entry[40:48])
		if first > last || first < h.firstUsableLBA || last > h.lastUsableLBA || last == math.MaxUint64 {
			return nil, nil, errors.New("GPT partition range is invalid")
		}
		sectors := last - first + 1
		if sectors > math.MaxUint64/uint64(sectorSize) {
			return nil, nil, errors.New("GPT partition size overflows")
		}
		name, valid := decodeGPTName(entry[partitionGPTEntryNameOffset : partitionGPTEntryNameOffset+partitionGPTEntryNameBytes])
		if !valid {
			findings = append(findings, Finding{
				Code: "gpt_partition_name_invalid_utf16", Severity: "warning",
				Message: "Una etiqueta GPT contiene UTF-16 inválido; se omite la etiqueta y se conserva el rango estructural.",
			})
			name = ""
		}
		partition := PartitionTableEntry{
			Number: i + 1, TypeGUID: typeGUID, UniqueGUID: uniqueGUID, FirstLBA: first, LastLBA: last,
			SizeBytes: sectors * uint64(sectorSize), Attributes: binary.LittleEndian.Uint64(entry[48:56]), Name: name,
		}
		applyPartitionTypeClassification(&partition)
		partitions = append(partitions, partition)
	}
	if err := validatePartitionTableRanges(partitions); err != nil {
		return nil, nil, err
	}
	return partitions, findings, nil
}

func decodeGPTName(raw []byte) (string, bool) {
	if len(raw)%2 != 0 {
		return "", false
	}
	units := make([]uint16, 0, len(raw)/2)
	terminated := false
	for i := 0; i < len(raw); i += 2 {
		unit := binary.LittleEndian.Uint16(raw[i : i+2])
		if terminated {
			if unit != 0 {
				return "", false
			}
			continue
		}
		if unit == 0 {
			terminated = true
			continue
		}
		units = append(units, unit)
	}
	for i := 0; i < len(units); i++ {
		switch unit := units[i]; {
		case unit >= 0xD800 && unit <= 0xDBFF:
			if i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
				return "", false
			}
			i++
		case unit >= 0xDC00 && unit <= 0xDFFF:
			return "", false
		}
	}
	return string(utf16.Decode(units)), true
}

func validatePartitionTableRanges(partitions []PartitionTableEntry) error {
	ordered := append([]PartitionTableEntry(nil), partitions...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].FirstLBA == ordered[j].FirstLBA {
			return ordered[i].LastLBA < ordered[j].LastLBA
		}
		return ordered[i].FirstLBA < ordered[j].FirstLBA
	})
	for i := 1; i < len(ordered); i++ {
		if ordered[i].FirstLBA <= ordered[i-1].LastLBA {
			return errors.New("partition ranges overlap")
		}
	}
	return nil
}

func gptHeadersAgree(a, b gptHeader) bool {
	return a.diskGUID == b.diskGUID && a.firstUsableLBA == b.firstUsableLBA &&
		a.lastUsableLBA == b.lastUsableLBA && a.entryCount == b.entryCount &&
		a.entrySize == b.entrySize && a.entriesCRC == b.entriesCRC
}

func formatGPTGUID(raw []byte) string {
	if len(raw) != 16 {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%s-%s",
		binary.LittleEndian.Uint32(raw[0:4]),
		binary.LittleEndian.Uint16(raw[4:6]),
		binary.LittleEndian.Uint16(raw[6:8]),
		hex.EncodeToString(raw[8:10]), hex.EncodeToString(raw[10:16]))
}

func protectiveMBRSize(totalSectors uint64) uint64 {
	size := totalSectors - 1
	if size > math.MaxUint32 {
		return math.MaxUint32
	}
	return size
}

func isExtendedMBRType(code uint8) bool {
	return code == 0x05 || code == 0x0F || code == 0x85
}

func partitionReadExactAt(reader io.ReaderAt, diskSize, offset uint64, length int) ([]byte, error) {
	if length < 0 || offset > diskSize || uint64(length) > diskSize-offset || offset > math.MaxInt64 {
		return nil, io.ErrUnexpectedEOF
	}
	buffer := make([]byte, length)
	n, err := reader.ReadAt(buffer, int64(offset))
	if n != len(buffer) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return buffer, nil
}

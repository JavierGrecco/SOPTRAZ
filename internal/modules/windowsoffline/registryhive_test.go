package windowsoffline

import (
	"encoding/binary"
	"testing"
)

func registryHiveFixture() []byte {
	const baseSize = registryHiveBaseBlockSize
	const binSize = registryHiveAlignment
	data := make([]byte, baseSize+binSize)
	copy(data[:4], "regf")
	binary.LittleEndian.PutUint32(data[0x04:0x08], 7)
	binary.LittleEndian.PutUint32(data[0x08:0x0c], 7)
	binary.LittleEndian.PutUint32(data[0x14:0x18], 1)
	binary.LittleEndian.PutUint32(data[0x18:0x1c], 5)
	binary.LittleEndian.PutUint32(data[0x1c:0x20], 0)
	binary.LittleEndian.PutUint32(data[0x20:0x24], 1)
	binary.LittleEndian.PutUint32(data[0x24:0x28], registryHiveBinHeaderSize)
	binary.LittleEndian.PutUint32(data[0x28:0x2c], binSize)
	binary.LittleEndian.PutUint32(data[0x2c:0x30], 1)

	bin := data[baseSize:]
	copy(bin[:4], "hbin")
	binary.LittleEndian.PutUint32(bin[4:8], 0)
	binary.LittleEndian.PutUint32(bin[8:12], binSize)

	const rootCellOffset = registryHiveBinHeaderSize
	const allocatedCellSize = 88
	rootCell := bin[rootCellOffset:]
	allocatedSize := int32(allocatedCellSize)
	binary.LittleEndian.PutUint32(rootCell[:4], uint32(-allocatedSize))
	payload := rootCell[4:]
	copy(payload[:2], "nk")
	binary.LittleEndian.PutUint16(payload[2:4], 0x20)
	binary.LittleEndian.PutUint32(payload[0x1c:0x20], 0xffffffff)
	binary.LittleEndian.PutUint32(payload[0x28:0x2c], 0xffffffff)
	binary.LittleEndian.PutUint16(payload[0x48:0x4a], 4)
	copy(payload[0x4c:0x50], "ROOT")

	freeCellOffset := rootCellOffset + allocatedCellSize
	freeCell := bin[freeCellOffset:]
	binary.LittleEndian.PutUint32(freeCell[:4], uint32(binSize-registryHiveBinHeaderSize-allocatedCellSize))
	binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
	return data
}

func registryHiveHasWarning(report RegistryHiveInspection, code string) bool {
	for _, warning := range report.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

func TestInspectRegistryHiveSnapshotCleanStructure(t *testing.T) {
	report := InspectRegistryHiveSnapshot(registryHiveFixture())
	if report.Status != RegistryHiveClean {
		t.Fatalf("status = %q, want clean; warnings=%+v", report.Status, report.Warnings)
	}
	if !report.BaseBlockChecksumValid || !report.RootCellValidated ||
		report.HiveBinCount != 1 || report.AllocatedCellCount != 1 || report.FreeCellCount != 1 {
		t.Fatalf("unexpected structural inspection: %+v", report)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("hive validation must remain non-mutating")
	}
}

func TestInspectRegistryHiveSnapshotClassifiesDirtyBaseBlock(t *testing.T) {
	tests := []struct {
		name   string
		change func([]byte)
		code   string
	}{
		{
			name: "sequence mismatch",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[0x08:0x0c], 8)
				binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
			},
			code: "registry_hive_sequence_mismatch",
		},
		{
			name: "checksum mismatch",
			change: func(data []byte) {
				data[0x70] ^= 0x01
			},
			code: "registry_hive_base_checksum_invalid",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := registryHiveFixture()
			test.change(data)
			report := InspectRegistryHiveSnapshot(data)
			if report.Status != RegistryHiveDirtyUnreplayed {
				t.Fatalf("status = %q, want dirty_unreplayed; warnings=%+v", report.Status, report.Warnings)
			}
			if !registryHiveHasWarning(report, test.code) {
				t.Fatalf("expected warning code %q: %+v", test.code, report.Warnings)
			}
		})
	}
}

func TestInspectRegistryHiveSnapshotRejectsInvalidBaseBlocks(t *testing.T) {
	tests := []struct {
		name   string
		change func([]byte)
		status string
		code   string
	}{
		{
			name: "signature",
			change: func(data []byte) {
				copy(data[:4], "nope")
			},
			status: RegistryHiveCorrupt, code: "registry_hive_signature_invalid",
		},
		{
			name: "version",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[0x18:0x1c], 99)
				binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
			},
			status: RegistryHiveUnsupported, code: "registry_hive_version_unsupported",
		},
		{
			name: "transaction log type",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[0x1c:0x20], 1)
				binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
			},
			status: RegistryHiveUnsupported, code: "registry_hive_not_primary",
		},
		{
			name: "misaligned bins size",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[0x28:0x2c], 4097)
				binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
			},
			status: RegistryHiveCorrupt, code: "registry_hive_bins_size_invalid",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := registryHiveFixture()
			test.change(data)
			report := InspectRegistryHiveSnapshot(data)
			if report.Status != test.status {
				t.Fatalf("status = %q, want %q; warnings=%+v", report.Status, test.status, report.Warnings)
			}
			if !registryHiveHasWarning(report, test.code) {
				t.Fatalf("expected warning code %q: %+v", test.code, report.Warnings)
			}
		})
	}
}

func TestInspectRegistryHiveSnapshotRejectsTruncatedAndOversizedSnapshots(t *testing.T) {
	if got := InspectRegistryHiveSnapshot(nil); got.Status != RegistryHiveCorrupt {
		t.Fatalf("empty input status = %q", got.Status)
	}
	data := registryHiveFixture()
	truncated := data[:registryHiveBaseBlockSize+64]
	if got := InspectRegistryHiveSnapshot(truncated); got.Status != RegistryHiveCorrupt {
		t.Fatalf("truncated input status = %q", got.Status)
	}
	if registryHiveSnapshotSizeAllowed(registryHiveMaxBytes + 1) {
		t.Fatal("snapshot above the hard size limit was accepted")
	}
}

func TestInspectRegistryHiveSnapshotValidatesBinAndCellBoundaries(t *testing.T) {
	tests := []struct {
		name   string
		change func([]byte)
		code   string
	}{
		{
			name: "bin offset mismatch",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[registryHiveBaseBlockSize+4:registryHiveBaseBlockSize+8], 4096)
			},
			code: "registry_hive_bin_bounds_invalid",
		},
		{
			name: "bin signature",
			change: func(data []byte) {
				copy(data[registryHiveBaseBlockSize:registryHiveBaseBlockSize+4], "bad!")
			},
			code: "registry_hive_bin_signature_invalid",
		},
		{
			name: "zero cell size",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[registryHiveBaseBlockSize+registryHiveBinHeaderSize:], 0)
			},
			code: "registry_hive_cell_bounds_invalid",
		},
		{
			name: "cell exceeds its bin",
			change: func(data []byte) {
				oversizedCell := int32(8192)
				binary.LittleEndian.PutUint32(data[registryHiveBaseBlockSize+registryHiveBinHeaderSize:], uint32(-oversizedCell))
			},
			code: "registry_hive_cell_bounds_invalid",
		},
		{
			name: "root cell is free",
			change: func(data []byte) {
				binary.LittleEndian.PutUint32(data[registryHiveBaseBlockSize+registryHiveBinHeaderSize:], 88)
			},
			code: "registry_hive_root_cell_unallocated",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := registryHiveFixture()
			test.change(data)
			report := InspectRegistryHiveSnapshot(data)
			if report.Status != RegistryHiveCorrupt {
				t.Fatalf("status = %q, want corrupt; warnings=%+v", report.Status, report.Warnings)
			}
			if !registryHiveHasWarning(report, test.code) {
				t.Fatalf("expected warning code %q: %+v", test.code, report.Warnings)
			}
		})
	}
}

func TestInspectRegistryHiveSnapshotReportsTrailingSlackAsPartial(t *testing.T) {
	data := append(registryHiveFixture(), []byte("slack")...)
	report := InspectRegistryHiveSnapshot(data)
	if report.Status != RegistryHivePartial {
		t.Fatalf("status = %q, want partial", report.Status)
	}
	if !registryHiveHasWarning(report, "registry_hive_trailing_slack") ||
		report.MutationsApplied || report.DiskWritesEnabled {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func FuzzInspectRegistryHiveSnapshot(f *testing.F) {
	f.Add(registryHiveFixture())
	f.Add([]byte("regf"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > registryHiveMaxBytes+1 {
			t.Skip()
		}
		report := InspectRegistryHiveSnapshot(data)
		if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
			t.Fatal("pure structural validator reported a mutation")
		}
	})
}

func TestRegistryHiveBaseBlockChecksumSpecialValues(t *testing.T) {
	baseBlock := make([]byte, registryHiveBaseBlockSize)
	if got := registryHiveBaseBlockChecksum(baseBlock); got != 1 {
		t.Fatalf("zero checksum normalized to %#x, want 1", got)
	}

	binary.LittleEndian.PutUint32(baseBlock[:4], 0xffffffff)
	if got := registryHiveBaseBlockChecksum(baseBlock); got != 0xfffffffe {
		t.Fatalf("all-ones checksum normalized to %#x, want 0xfffffffe", got)
	}

	binary.LittleEndian.PutUint32(baseBlock[:4], 0x12345678)
	if got := registryHiveBaseBlockChecksum(baseBlock); got != 0x12345678 {
		t.Fatalf("ordinary checksum = %#x, want 0x12345678", got)
	}
}

func TestRegistryHiveSnapshotSizeBounds(t *testing.T) {
	tests := []struct {
		name string
		size int64
		want bool
	}{
		{name: "below base block", size: registryHiveBaseBlockSize - 1, want: false},
		{name: "minimum base block", size: registryHiveBaseBlockSize, want: true},
		{name: "maximum supported", size: registryHiveMaxBytes, want: true},
		{name: "above maximum", size: registryHiveMaxBytes + 1, want: false},
		{name: "negative", size: -1, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := registryHiveSnapshotSizeAllowed(test.size); got != test.want {
				t.Fatalf("size %d allowed = %t, want %t", test.size, got, test.want)
			}
		})
	}
}


func TestInspectRegistryHiveSnapshotResourceLimitsAreUnsupported(t *testing.T) {
	data := registryHiveFixture()
	rootCell := binary.LittleEndian.Uint32(data[0x24:0x28])
	binsSize := binary.LittleEndian.Uint32(data[0x28:0x2c])

	tests := []struct {
		name     string
		maxBins  int
		maxCells int
		wantCode string
	}{
		{name: "bin count limit", maxBins: 0, maxCells: registryHiveMaxCells, wantCode: "registry_hive_bin_limit"},
		{name: "cell count limit", maxBins: registryHiveMaxBins, maxCells: 1, wantCode: "registry_hive_cell_limit"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := RegistryHiveInspection{}
			err := inspectRegistryHiveBins(data, binsSize, rootCell, &report, test.maxBins, test.maxCells)
			structural, ok := err.(*registryHiveStructuralError)
			if !ok {
				t.Fatalf("expected bounded structural stop, got %v", err)
			}
			if structural.status != RegistryHiveUnsupported || structural.code != test.wantCode {
				t.Fatalf("limit error = %+v, want unsupported/%s", structural, test.wantCode)
			}
		})
	}
}

func TestInspectRegistryHiveSnapshotDeclaredBinsAboveLimitIsUnsupported(t *testing.T) {
	data := registryHiveFixture()
	binary.LittleEndian.PutUint32(data[0x28:0x2c], registryHiveMaxBytes)
	binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
	report := InspectRegistryHiveSnapshot(data)
	if report.Status != RegistryHiveUnsupported || !registryHiveHasWarning(report, "registry_hive_bins_size_limit") {
		t.Fatalf("oversized declared bins must be unsupported, not corrupt: %+v", report)
	}
}

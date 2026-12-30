package windowsoffline

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
	"time"
	"unicode/utf16"
)

type metadataHiveBuilder struct {
	data     []byte
	nextCell uint32
}

func newMetadataHiveBuilder() *metadataHiveBuilder {
	data := make([]byte, registryHiveBaseBlockSize+registryHiveAlignment)
	copy(data[:4], "regf")
	binary.LittleEndian.PutUint32(data[0x04:0x08], 1)
	binary.LittleEndian.PutUint32(data[0x08:0x0c], 1)
	binary.LittleEndian.PutUint32(data[0x14:0x18], 1)
	binary.LittleEndian.PutUint32(data[0x18:0x1c], 5)
	binary.LittleEndian.PutUint32(data[0x1c:0x20], 0)
	binary.LittleEndian.PutUint32(data[0x20:0x24], 1)
	binary.LittleEndian.PutUint32(data[0x28:0x2c], registryHiveAlignment)
	bin := data[registryHiveBaseBlockSize:]
	copy(bin[:4], "hbin")
	binary.LittleEndian.PutUint32(bin[4:8], 0)
	binary.LittleEndian.PutUint32(bin[8:12], registryHiveAlignment)
	return &metadataHiveBuilder{data: data, nextCell: registryHiveBinHeaderSize}
}

func (builder *metadataHiveBuilder) addCell(payload []byte) uint32 {
	offset := builder.nextCell
	cellSize := (len(payload) + 4 + 7) &^ 7
	absolute := registryHiveBaseBlockSize + int(offset)
	if absolute+cellSize > len(builder.data) {
		panic("metadata hive fixture exceeds one hbin")
	}
	binary.LittleEndian.PutUint32(builder.data[absolute:absolute+4], uint32(-int32(cellSize)))
	copy(builder.data[absolute+4:absolute+cellSize], payload)
	builder.nextCell += uint32(cellSize)
	return offset
}

func (builder *metadataHiveBuilder) addKey(name string, children []uint32, values []uint32) uint32 {
	var subkeyList uint32 = 0xffffffff
	if len(children) > 0 {
		list := make([]byte, 4+len(children)*4)
		copy(list[:2], "li")
		binary.LittleEndian.PutUint16(list[2:4], uint16(len(children)))
		for index, offset := range children {
			binary.LittleEndian.PutUint32(list[4+index*4:8+index*4], offset)
		}
		subkeyList = builder.addCell(list)
	}
	var valueList uint32 = 0xffffffff
	if len(values) > 0 {
		list := make([]byte, len(values)*4)
		for index, offset := range values {
			binary.LittleEndian.PutUint32(list[index*4:index*4+4], offset)
		}
		valueList = builder.addCell(list)
	}
	nameBytes := []byte(name)
	payload := make([]byte, 0x4c+len(nameBytes))
	copy(payload[:2], "nk")
	binary.LittleEndian.PutUint16(payload[2:4], 0x20)
	binary.LittleEndian.PutUint32(payload[0x14:0x18], uint32(len(children)))
	binary.LittleEndian.PutUint32(payload[0x18:0x1c], 0)
	binary.LittleEndian.PutUint32(payload[0x1c:0x20], subkeyList)
	binary.LittleEndian.PutUint32(payload[0x24:0x28], uint32(len(values)))
	binary.LittleEndian.PutUint32(payload[0x28:0x2c], valueList)
	binary.LittleEndian.PutUint16(payload[0x48:0x4a], uint16(len(nameBytes)))
	copy(payload[0x4c:], nameBytes)
	return builder.addCell(payload)
}

func (builder *metadataHiveBuilder) addDWordValue(name string, value uint32) uint32 {
	nameBytes := []byte(name)
	payload := make([]byte, 0x14+len(nameBytes))
	copy(payload[:2], "vk")
	binary.LittleEndian.PutUint16(payload[2:4], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint32(payload[4:8], registryMetadataInlineDataMarker|4)
	binary.LittleEndian.PutUint32(payload[8:0x0c], value)
	binary.LittleEndian.PutUint32(payload[0x0c:0x10], registryTypeDWord)
	binary.LittleEndian.PutUint16(payload[0x10:0x12], 1)
	copy(payload[0x14:], nameBytes)
	return builder.addCell(payload)
}

func (builder *metadataHiveBuilder) addOpaqueValue(name string) uint32 {
	nameBytes := []byte(name)
	payload := make([]byte, 0x14+len(nameBytes))
	copy(payload[:2], "vk")
	binary.LittleEndian.PutUint16(payload[2:4], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint32(payload[4:8], registryMetadataInlineDataMarker|5)
	binary.LittleEndian.PutUint32(payload[8:0x0c], 0xffffffff)
	binary.LittleEndian.PutUint32(payload[0x0c:0x10], 3)
	binary.LittleEndian.PutUint16(payload[0x10:0x12], 1)
	copy(payload[0x14:], nameBytes)
	return builder.addCell(payload)
}

func (builder *metadataHiveBuilder) addStringValue(name, value string) uint32 {
	nameBytes := []byte(name)
	units := utf16.Encode([]rune(value + "\x00"))
	data := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(data[index*2:index*2+2], unit)
	}
	dataOffset := builder.addCell(data)
	payload := make([]byte, 0x14+len(nameBytes))
	copy(payload[:2], "vk")
	binary.LittleEndian.PutUint16(payload[2:4], uint16(len(nameBytes)))
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(data)))
	binary.LittleEndian.PutUint32(payload[8:0x0c], dataOffset)
	binary.LittleEndian.PutUint32(payload[0x0c:0x10], registryTypeString)
	binary.LittleEndian.PutUint16(payload[0x10:0x12], 1)
	copy(payload[0x14:], nameBytes)
	return builder.addCell(payload)
}

func (builder *metadataHiveBuilder) finish(rootOffset uint32) []byte {
	binary.LittleEndian.PutUint32(builder.data[0x24:0x28], rootOffset)
	freeSize := len(builder.data) - registryHiveBaseBlockSize - int(builder.nextCell)
	if freeSize >= 8 {
		absolute := registryHiveBaseBlockSize + int(builder.nextCell)
		binary.LittleEndian.PutUint32(builder.data[absolute:absolute+4], uint32(freeSize))
	}
	binary.LittleEndian.PutUint32(builder.data[0x1fc:0x200], registryHiveBaseBlockChecksum(builder.data[:registryHiveBaseBlockSize]))
	return builder.data
}

func buildSoftwareMetadataFixture() []byte {
	builder := newMetadataHiveBuilder()
	values := []uint32{
		builder.addStringValue("ProductName", "Windows 11 Pro"),
		builder.addStringValue("EditionID", "Professional"),
		builder.addStringValue("DisplayVersion", "24H2"),
		builder.addStringValue("CurrentBuild", "26100"),
		builder.addDWordValue("UBR", 1234),
		builder.addStringValue("InstallationType", "Client"),
		builder.addOpaqueValue("UnapprovedOpaqueValue"),
	}
	currentVersion := builder.addKey("CurrentVersion", nil, values)
	windowsNT := builder.addKey("Windows NT", []uint32{currentVersion}, nil)
	microsoft := builder.addKey("Microsoft", []uint32{windowsNT}, nil)
	root := builder.addKey("ROOT", []uint32{microsoft}, nil)
	return builder.finish(root)
}

func buildSystemMetadataFixture() []byte {
	builder := newMetadataHiveBuilder()
	values := []uint32{
		builder.addDWordValue("Current", 1),
		builder.addDWordValue("Default", 1),
		builder.addDWordValue("LastKnownGood", 2),
	}
	selectKey := builder.addKey("Select", nil, values)
	root := builder.addKey("ROOT", []uint32{selectKey}, nil)
	return builder.finish(root)
}

func snapshotFixture(t *testing.T, data []byte) *RegistryHiveSnapshot {
	t.Helper()
	snapshot, err := CaptureRegistryHiveSnapshot(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func metadataField(report RegistryMetadataReport, name string) (RegistryMetadataField, bool) {
	for _, field := range report.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return RegistryMetadataField{}, false
}

func TestRegistryHiveViewRejectsInteriorCellOffset(t *testing.T) {
	builder := newMetadataHiveBuilder()
	rootName := string(bytes.Repeat([]byte{'R'}, 160))
	rootOffset := builder.addKey(rootName, nil, nil)
	data := builder.finish(rootOffset)

	// Forge an aligned, allocated-looking NK cell inside the root cell payload.
	// It is not an entry in the HBIN cell chain and therefore must be rejected.
	fakeOffset := rootOffset + 0x58
	fakeAbsolute := registryHiveBaseBlockSize + int(fakeOffset)
	const fakeCellSize = int32(0x50)
	negativeFakeCellSize := -fakeCellSize
	binary.LittleEndian.PutUint32(data[fakeAbsolute:fakeAbsolute+4], uint32(negativeFakeCellSize))
	fakePayload := data[fakeAbsolute+4 : fakeAbsolute+int(fakeCellSize)]
	copy(fakePayload[:2], "nk")

	view, err := newRegistryHiveView(data)
	if err != nil {
		t.Fatalf("newRegistryHiveView: %v", err)
	}
	if _, err := view.cell(rootOffset, 0x4c); err != nil {
		t.Fatalf("actual root cell was rejected: %v", err)
	}
	if _, err := view.cell(fakeOffset, 0x4c); err == nil {
		t.Fatal("aligned offset inside another cell payload was accepted as a cell")
	}
}

func TestRegistryKeyNodeUsesStableSubkeyFieldsFromREGFLayout(t *testing.T) {
	data := buildSystemMetadataFixture()
	rootOffset := binary.LittleEndian.Uint32(data[0x24:0x28])
	rootAbsolute := registryHiveBaseBlockSize + int(rootOffset) + 4
	rootPayload := data[rootAbsolute:]

	if count := binary.LittleEndian.Uint32(rootPayload[0x14:0x18]); count != 1 {
		t.Fatalf("NK stable subkey count at 0x14 = %d, want 1", count)
	}
	if count := binary.LittleEndian.Uint32(rootPayload[0x18:0x1c]); count != 0 {
		t.Fatalf("NK volatile subkey count at 0x18 = %d, want 0", count)
	}
	listOffset := binary.LittleEndian.Uint32(rootPayload[0x1c:0x20])
	if listOffset == 0xffffffff || listOffset == 0 {
		t.Fatalf("NK stable subkey list offset at 0x1c = %#x, want an allocated cell offset", listOffset)
	}

	view, err := newRegistryHiveView(data)
	if err != nil {
		t.Fatalf("newRegistryHiveView: %v", err)
	}
	node, err := view.readKey(rootOffset)
	if err != nil {
		t.Fatalf("readKey: %v", err)
	}
	if node.stableCount != 1 || node.volatileCount != 0 || node.stableList != listOffset {
		t.Fatalf("decoded NK fields = %+v, want stable count 1, volatile count 0, list %#x", node, listOffset)
	}
}

func TestReadRegistryMetadataSnapshotSoftwareAllowlist(t *testing.T) {
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, buildSoftwareMetadataFixture()), "SOFTWARE")
	if report.Status != RegistryMetadataAvailable || report.StructuralStatus != RegistryHiveClean {
		t.Fatalf("unexpected report status: %+v", report)
	}
	for _, test := range []struct {
		name string
		want string
	}{
		{"ProductName", "Windows 11 Pro"},
		{"EditionID", "Professional"},
		{"DisplayVersion", "24H2"},
		{"CurrentBuild", "26100"},
		{"InstallationType", "Client"},
	} {
		field, ok := metadataField(report, test.name)
		if !ok || field.State != RegistryMetadataPresent || field.StringValue != test.want {
			t.Errorf("%s = %+v (found %t), want %q", test.name, field, ok, test.want)
		}
	}
	ubr, ok := metadataField(report, "UBR")
	if !ok || ubr.State != RegistryMetadataPresent || ubr.DWordValue == nil || *ubr.DWordValue != 1234 {
		t.Fatalf("UBR = %+v (found %t)", ubr, ok)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("metadata read must not mutate the hive")
	}
	if report.SnapshotSHA256 == "" {
		t.Fatal("snapshot digest missing")
	}
	if report.GeneratedAt.IsZero() || report.GeneratedAt.Location() != time.UTC {
		t.Fatalf("generated_at must be populated in UTC: %v", report.GeneratedAt)
	}
}

func TestReadRegistryMetadataSnapshotDoesNotReadUnapprovedValuePayload(t *testing.T) {
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, buildSoftwareMetadataFixture()), "SOFTWARE")
	if report.Status != RegistryMetadataAvailable {
		t.Fatalf("unapproved value payload affected allowlisted report: %+v", report)
	}
	if _, found := metadataField(report, "UnapprovedOpaqueValue"); found {
		t.Fatal("unapproved registry value was exposed in the report")
	}
}

func TestReadRegistryMetadataSnapshotSystemAllowlist(t *testing.T) {
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, buildSystemMetadataFixture()), "SYSTEM")
	if report.Status != RegistryMetadataAvailable || len(report.Fields) != 3 {
		t.Fatalf("unexpected SYSTEM report: %+v", report)
	}
	for _, test := range []struct {
		name string
		want uint32
	}{
		{"Current", 1},
		{"Default", 1},
		{"LastKnownGood", 2},
	} {
		field, ok := metadataField(report, test.name)
		if !ok || field.State != RegistryMetadataPresent || field.DWordValue == nil || *field.DWordValue != test.want {
			t.Errorf("%s = %+v (found %t), want %d", test.name, field, ok, test.want)
		}
	}
}

func TestReadRegistryMetadataSnapshotRejectsNonASCIIDiscriminator(t *testing.T) {
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, buildSoftwareMetadataFixture()), "ＳＯＦＴＷＡＲＥ")
	if report.Status != RegistryMetadataUnsupported || report.Hive != "unsupported" {
		t.Fatalf("non-ASCII hive discriminator was not rejected: %+v", report)
	}
}

func TestReadRegistryMetadataSnapshotDoesNotReadDirtyHive(t *testing.T) {
	data := buildSoftwareMetadataFixture()
	binary.LittleEndian.PutUint32(data[0x08:0x0c], 2)
	snapshot := snapshotFixture(t, data)
	report := ReadRegistryMetadataSnapshot(snapshot, "SOFTWARE")
	if report.StructuralStatus != RegistryHiveDirtyUnreplayed || report.Status != RegistryMetadataPartial {
		t.Fatalf("dirty hive was not rejected: %+v", report)
	}
	for _, field := range report.Fields {
		if field.State != RegistryMetadataNotRead {
			t.Errorf("dirty hive exposed field %s: %+v", field.Name, field)
		}
	}
}

func TestReadRegistryMetadataSnapshotMissingAndInvalidValues(t *testing.T) {
	builder := newMetadataHiveBuilder()
	value := builder.addDWordValue("ProductName", 7)
	key := builder.addKey("CurrentVersion", nil, []uint32{value})
	windowsNT := builder.addKey("Windows NT", []uint32{key}, nil)
	microsoft := builder.addKey("Microsoft", []uint32{windowsNT}, nil)
	root := builder.addKey("ROOT", []uint32{microsoft}, nil)
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, builder.finish(root)), "SOFTWARE")
	product, _ := metadataField(report, "ProductName")
	edition, _ := metadataField(report, "EditionID")
	if product.State != RegistryMetadataInvalidType {
		t.Fatalf("ProductName type state = %q, want invalid_type", product.State)
	}
	if edition.State != RegistryMetadataMissing {
		t.Fatalf("EditionID state = %q, want missing", edition.State)
	}
	if report.Status != RegistryMetadataPartial {
		t.Fatalf("status = %q, want partial", report.Status)
	}
}

func TestReadRegistryMetadataSnapshotRejectsUnsupportedHiveAndInvalidUTF16(t *testing.T) {
	unsupported := ReadRegistryMetadataSnapshot(snapshotFixture(t, buildSoftwareMetadataFixture()), "SAM")
	if unsupported.Status != RegistryMetadataUnsupported {
		t.Fatalf("unsupported hive status = %q", unsupported.Status)
	}
	if _, err := decodeRegistryString([]byte{0x00, 0xd8, 0x00, 0x00}); err == nil {
		t.Fatal("unpaired UTF-16 surrogate accepted")
	}
	if _, err := decodeRegistryString([]byte{0x41, 0x00, 0x42, 0x00}); err == nil {
		t.Fatal("unterminated REG_SZ accepted")
	}
}

func TestReadRegistryMetadataSnapshotRejectsMalformedSubkeyIndex(t *testing.T) {
	builder := newMetadataHiveBuilder()
	child := builder.addKey("Microsoft", nil, nil)
	root := builder.addKey("ROOT", []uint32{child}, nil)
	data := builder.finish(root)
	rootCell := registryHiveBaseBlockSize + int(root)
	nkPayload := data[rootCell+4:]
	listOffset := binary.LittleEndian.Uint32(nkPayload[0x1c:0x20])
	listAbsolute := registryHiveBaseBlockSize + int(listOffset)
	data[listAbsolute+4] = 'x'
	binary.LittleEndian.PutUint32(data[0x1fc:0x200], registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize]))
	report := ReadRegistryMetadataSnapshot(snapshotFixture(t, data), "SOFTWARE")
	if report.Status != RegistryMetadataPartial || len(report.Warnings) == 0 {
		t.Fatalf("malformed index was not reported: %+v", report)
	}
}

func FuzzReadRegistryMetadataSnapshot(f *testing.F) {
	f.Add(buildSoftwareMetadataFixture(), "SOFTWARE")
	f.Add(buildSystemMetadataFixture(), "SYSTEM")
	f.Add([]byte("not a registry hive"), "SOFTWARE")
	f.Fuzz(func(t *testing.T, data []byte, hive string) {
		if len(data) < registryHiveBaseBlockSize || len(data) > registryHiveMaxBytes {
			return
		}
		snapshot, err := CaptureRegistryHiveSnapshot(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return
		}
		report := ReadRegistryMetadataSnapshot(snapshot, hive)
		if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
			t.Fatal("fuzzed read-only parser reported a mutation")
		}
		if report.SnapshotSHA256 != "" {
			if _, err := hex.DecodeString(report.SnapshotSHA256); err != nil {
				t.Fatalf("snapshot digest is not hex: %v", err)
			}
		}
	})
}

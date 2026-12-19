package windowsoffline

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	RegistryMetadataSchemaVersion = "1.0.0"

	RegistryMetadataAvailable   = "available"
	RegistryMetadataPartial     = "partial"
	RegistryMetadataUnavailable = "unavailable"
	RegistryMetadataUnsupported = "unsupported"

	RegistryMetadataPresent     = "present"
	RegistryMetadataMissing     = "missing"
	RegistryMetadataInvalidType = "invalid_type"
	RegistryMetadataInvalidData = "invalid_data"
	RegistryMetadataNotRead     = "not_read"

	registryMetadataMaxSubkeys       = 65536
	registryMetadataMaxValues        = 4096
	registryMetadataMaxIndexDepth    = 8
	registryMetadataMaxValueData     = 64 << 10
	registryMetadataMaxStringUnits   = 256
	registryMetadataMaxWarnings      = 16
	registryMetadataInlineDataMarker = uint32(0x80000000)

	registryTypeString = uint32(1)
	registryTypeDWord  = uint32(4)
)

// RegistryMetadataField contains only normalized, allowlisted values.
// Exactly one typed value field is populated when State is present.
type RegistryMetadataField struct {
	Name         string  `json:"name"`
	ExpectedType string  `json:"expected_type"`
	State        string  `json:"state"`
	StringValue  string  `json:"string_value,omitempty"`
	DWordValue   *uint32 `json:"dword_value,omitempty"`
}

// RegistryMetadataReport is a read-only, allowlisted view of one captured hive.
// It does not expose raw cells, registry paths beyond the fixed allowlist, or
// arbitrary values from the hive.
type RegistryMetadataReport struct {
	SchemaVersion     string                  `json:"schema_version"`
	GeneratedAt       time.Time               `json:"generated_at"`
	Hive              string                  `json:"hive"`
	Status            string                  `json:"status"`
	SnapshotSizeBytes int64                   `json:"snapshot_size_bytes"`
	SnapshotSHA256    string                  `json:"snapshot_sha256,omitempty"`
	StructuralStatus  string                  `json:"structural_status"`
	Fields            []RegistryMetadataField `json:"fields"`
	Warnings          []Warning               `json:"warnings"`
	MutationsApplied  bool                    `json:"mutations_applied"`
	DiskWritesEnabled bool                    `json:"disk_writes_enabled"`
	ToolsInvoked      bool                    `json:"tools_invoked"`
	ScopeNote         string                  `json:"scope_note"`
}

type registryMetadataFieldSpec struct {
	name      string
	valueType uint32
	valueKind string
}

var registrySoftwareMetadataFields = []registryMetadataFieldSpec{
	{name: "ProductName", valueType: registryTypeString, valueKind: "REG_SZ"},
	{name: "EditionID", valueType: registryTypeString, valueKind: "REG_SZ"},
	{name: "DisplayVersion", valueType: registryTypeString, valueKind: "REG_SZ"},
	{name: "CurrentBuild", valueType: registryTypeString, valueKind: "REG_SZ"},
	{name: "UBR", valueType: registryTypeDWord, valueKind: "REG_DWORD"},
	{name: "InstallationType", valueType: registryTypeString, valueKind: "REG_SZ"},
}

var registrySystemMetadataFields = []registryMetadataFieldSpec{
	{name: "Current", valueType: registryTypeDWord, valueKind: "REG_DWORD"},
	{name: "Default", valueType: registryTypeDWord, valueKind: "REG_DWORD"},
	{name: "LastKnownGood", valueType: registryTypeDWord, valueKind: "REG_DWORD"},
}

type registryHiveCell struct {
	offset      uint32
	payloadSize uint32
}

type registryHiveView struct {
	data     []byte
	binsSize uint32
	cells    []registryHiveCell
}

type registryKeyNode struct {
	name          string
	stableCount   uint32
	stableList    uint32
	volatileCount uint32
	valueCount    uint32
	valueList     uint32
}

type registryValueHeader struct {
	name       string
	valueType  uint32
	rawLength  uint32
	dataOffset uint32
}

// ReadRegistryMetadataSnapshot parses only the fixed SOFTWARE or SYSTEM
// allowlist from an already captured immutable hive snapshot. It refuses to
// parse dirty, corrupt, truncated, or unsupported hives and never replays logs.
func ReadRegistryMetadataSnapshot(snapshot *RegistryHiveSnapshot, hive string) RegistryMetadataReport {
	if len(hive) > 16 || !registryMetadataASCII(hive) {
		hive = "unsupported"
	} else {
		hive = strings.ToUpper(strings.TrimSpace(hive))
	}
	report := RegistryMetadataReport{
		SchemaVersion:     RegistryMetadataSchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            RegistryMetadataUnavailable,
		StructuralStatus:  RegistryHiveUnavailable,
		Fields:            []RegistryMetadataField{},
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "Solo procesa una captura inmutable proporcionada por el llamador. Lee exclusivamente los valores allowlisted de SOFTWARE\\\\Microsoft\\\\Windows NT\\\\CurrentVersion o SYSTEM\\\\Select. No abre archivos, no monta ni desbloquea volúmenes, no lee SAM/SECURITY, perfiles ni secretos, no procesa LOG/LOG1/LOG2 y no modifica el hive original. SHA-256 identifica la captura en memoria; no autentica la procedencia ni prueba que el origen no cambiara antes de capturarse.",
	}

	var specs []registryMetadataFieldSpec
	var keyPath []string
	switch hive {
	case "SOFTWARE":
		report.Hive = "SOFTWARE"
		specs = registrySoftwareMetadataFields
		keyPath = []string{"Microsoft", "Windows NT", "CurrentVersion"}
	case "SYSTEM":
		report.Hive = "SYSTEM"
		specs = registrySystemMetadataFields
		keyPath = []string{"Select"}
	default:
		report.Hive = "unsupported"
		report.Status = RegistryMetadataUnsupported
		report.addMetadataWarning("registry_metadata_hive_unsupported", "Solo se admiten las hives SOFTWARE y SYSTEM.")
		return report
	}

	for _, spec := range specs {
		report.Fields = append(report.Fields, RegistryMetadataField{
			Name:         spec.name,
			ExpectedType: spec.valueKind,
			State:        RegistryMetadataNotRead,
		})
	}

	if snapshot == nil {
		report.addMetadataWarning("registry_metadata_snapshot_unavailable", "No hay una captura inmutable de la hive.")
		return report
	}
	report.SnapshotSizeBytes = snapshot.Size()
	digest, ok := snapshot.VerifiedSHA256()
	if !ok {
		report.addMetadataWarning("registry_metadata_snapshot_digest_unavailable", "No se pudo verificar el hash de la captura en memoria.")
		return report
	}
	report.SnapshotSHA256 = hex.EncodeToString(digest[:])

	inspection := snapshot.Inspect()
	report.StructuralStatus = inspection.Status
	if inspection.Status != RegistryHiveClean {
		switch inspection.Status {
		case RegistryHiveUnsupported:
			report.Status = RegistryMetadataUnsupported
		case RegistryHiveUnavailable:
			report.Status = RegistryMetadataUnavailable
		default:
			report.Status = RegistryMetadataPartial
		}
		report.addMetadataWarning("registry_metadata_hive_not_clean", "La hive no superó la validación estructural completa; no se extrajeron valores.")
		return report
	}

	view, err := newRegistryHiveView(snapshot.data)
	if err != nil {
		report.Status = RegistryMetadataPartial
		report.addMetadataWarning("registry_metadata_hive_unavailable", "No se pudo inicializar el lector acotado de la hive.")
		return report
	}
	keyOffset, found, err := view.findKey(keyPath)
	if err != nil {
		report.Status = RegistryMetadataPartial
		report.addMetadataWarning("registry_metadata_key_invalid", "La estructura de subclaves necesaria para la allowlist no es válida o no está soportada.")
		return report
	}
	if !found {
		report.Status = RegistryMetadataPartial
		for index := range report.Fields {
			report.Fields[index].State = RegistryMetadataMissing
		}
		report.addMetadataWarning("registry_metadata_key_missing", "No se encontró la clave fija requerida para esta hive.")
		return report
	}

	key, err := view.readKey(keyOffset)
	if err != nil {
		report.Status = RegistryMetadataPartial
		report.addMetadataWarning("registry_metadata_key_invalid", "La clave de Registro seleccionada no pudo validarse.")
		return report
	}

	presentCount := 0
	for index, spec := range specs {
		header, present, lookupErr := view.findValueHeader(key, spec.name)
		if lookupErr != nil {
			report.Fields[index].State = RegistryMetadataInvalidData
			report.addMetadataWarning("registry_metadata_value_invalid", "Una entrada de la lista de valores está malformada; la cobertura queda parcial.")
			continue
		}
		if !present {
			report.Fields[index].State = RegistryMetadataMissing
			continue
		}
		if header.valueType != spec.valueType {
			report.Fields[index].State = RegistryMetadataInvalidType
			continue
		}
		data, dataErr := view.readValueData(header)
		if dataErr != nil {
			report.Fields[index].State = RegistryMetadataInvalidData
			report.addMetadataWarning("registry_metadata_value_data_invalid", "Los datos de un valor allowlisted están malformados o exceden el límite.")
			continue
		}
		switch spec.valueType {
		case registryTypeString:
			decoded, decodeErr := decodeRegistryString(data)
			if decodeErr != nil {
				report.Fields[index].State = RegistryMetadataInvalidData
				continue
			}
			report.Fields[index].State = RegistryMetadataPresent
			report.Fields[index].StringValue = decoded
			presentCount++
		case registryTypeDWord:
			if len(data) != 4 {
				report.Fields[index].State = RegistryMetadataInvalidData
				continue
			}
			dword := binary.LittleEndian.Uint32(data)
			report.Fields[index].State = RegistryMetadataPresent
			report.Fields[index].DWordValue = &dword
			presentCount++
		default:
			report.Fields[index].State = RegistryMetadataInvalidType
		}
	}

	if presentCount == len(specs) {
		report.Status = RegistryMetadataAvailable
	} else {
		report.Status = RegistryMetadataPartial
	}
	return report
}

func registryMetadataASCII(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] >= 0x80 {
			return false
		}
	}
	return true
}

func (report *RegistryMetadataReport) addMetadataWarning(code, message string) {
	for _, warning := range report.Warnings {
		if warning.Code == code {
			return
		}
	}
	if len(report.Warnings) >= registryMetadataMaxWarnings {
		return
	}
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
}

func newRegistryHiveView(data []byte) (registryHiveView, error) {
	if len(data) < registryHiveBaseBlockSize {
		return registryHiveView{}, errors.New("registry hive base block unavailable")
	}
	binsSize := binary.LittleEndian.Uint32(data[0x28:0x2c])
	expected := uint64(registryHiveBaseBlockSize) + uint64(binsSize)
	if binsSize == 0 || expected > uint64(len(data)) {
		return registryHiveView{}, errors.New("registry hive bins outside snapshot")
	}

	// Build a sorted index of allocated cells by walking the HBIN/cell chain.
	// Registry offsets are valid only at these exact boundaries; aligned
	// offsets into the payload of another cell are not registry cells.
	cells := make([]registryHiveCell, 0)
	var binOffset uint32
	for binOffset < binsSize {
		binAbsolute := uint64(registryHiveBaseBlockSize) + uint64(binOffset)
		if binAbsolute+registryHiveBinHeaderSize > uint64(len(data)) {
			return registryHiveView{}, errors.New("registry hive bin header truncated")
		}
		binHeader := data[int(binAbsolute) : int(binAbsolute)+registryHiveBinHeaderSize]
		binSize := binary.LittleEndian.Uint32(binHeader[8:12])
		declaredOffset := binary.LittleEndian.Uint32(binHeader[4:8])
		if string(binHeader[:4]) != "hbin" || declaredOffset != binOffset ||
			binSize < registryHiveAlignment || binSize%registryHiveAlignment != 0 ||
			binSize > binsSize-binOffset {
			return registryHiveView{}, errors.New("registry hive bin bounds invalid")
		}

		cellOffset := binOffset + registryHiveBinHeaderSize
		binEnd := binOffset + binSize
		for cellOffset < binEnd {
			cellAbsolute := uint64(registryHiveBaseBlockSize) + uint64(cellOffset)
			if cellAbsolute+4 > uint64(len(data)) {
				return registryHiveView{}, errors.New("registry cell header truncated")
			}
			rawSize := int64(int32(binary.LittleEndian.Uint32(data[int(cellAbsolute) : int(cellAbsolute)+4])))
			allocated := rawSize < 0
			cellSize := rawSize
			if cellSize < 0 {
				cellSize = -cellSize
			}
			if cellSize < 8 || cellSize%8 != 0 || uint64(cellOffset)+uint64(cellSize) > uint64(binEnd) {
				return registryHiveView{}, errors.New("registry cell bounds invalid")
			}
			if allocated {
				if len(cells) >= registryHiveMaxCells {
					return registryHiveView{}, errors.New("registry allocated cell count exceeds limit")
				}
				cells = append(cells, registryHiveCell{
					offset:      cellOffset,
					payloadSize: uint32(cellSize - 4),
				})
			}
			cellOffset += uint32(cellSize)
		}
		if cellOffset != binEnd {
			return registryHiveView{}, errors.New("registry hive bin cell chain incomplete")
		}
		binOffset += binSize
	}
	if binOffset != binsSize {
		return registryHiveView{}, errors.New("registry hive bin chain incomplete")
	}
	return registryHiveView{data: data, binsSize: binsSize, cells: cells}, nil
}

func (view registryHiveView) cell(offset uint32, minimum int) ([]byte, error) {
	if offset == 0xffffffff || offset%8 != 0 || minimum < 0 {
		return nil, errors.New("registry cell offset outside bins")
	}
	index := sort.Search(len(view.cells), func(index int) bool {
		return view.cells[index].offset >= offset
	})
	if index >= len(view.cells) || view.cells[index].offset != offset {
		return nil, errors.New("registry cell offset is not an allocated cell boundary")
	}
	cell := view.cells[index]
	if cell.payloadSize < uint32(minimum) {
		return nil, errors.New("registry cell payload shorter than required")
	}
	payloadStart := uint64(registryHiveBaseBlockSize) + uint64(offset) + 4
	payloadEnd := payloadStart + uint64(cell.payloadSize)
	if payloadEnd > uint64(len(view.data)) {
		return nil, errors.New("registry cell payload truncated")
	}
	return view.data[int(payloadStart):int(payloadEnd)], nil
}

func (view registryHiveView) readKey(offset uint32) (registryKeyNode, error) {
	payload, err := view.cell(offset, 0x4c)
	if err != nil {
		return registryKeyNode{}, err
	}
	if string(payload[:2]) != "nk" {
		return registryKeyNode{}, errors.New("registry key cell signature invalid")
	}
	flags := binary.LittleEndian.Uint16(payload[2:4])
	nameLength := int(binary.LittleEndian.Uint16(payload[0x48:0x4a]))
	if nameLength > registryMetadataMaxStringUnits*2 || 0x4c+nameLength > len(payload) {
		return registryKeyNode{}, errors.New("registry key name length invalid")
	}
	name, err := decodeRegistryName(payload[0x4c:0x4c+nameLength], flags&0x20 != 0)
	if err != nil {
		return registryKeyNode{}, err
	}
	return registryKeyNode{
		name:          name,
		stableCount:   binary.LittleEndian.Uint32(payload[0x14:0x18]),
		stableList:    binary.LittleEndian.Uint32(payload[0x18:0x1c]),
		volatileCount: binary.LittleEndian.Uint32(payload[0x1c:0x20]),
		valueCount:    binary.LittleEndian.Uint32(payload[0x24:0x28]),
		valueList:     binary.LittleEndian.Uint32(payload[0x28:0x2c]),
	}, nil
}

func (view registryHiveView) findKey(path []string) (uint32, bool, error) {
	if len(path) == 0 || len(path) > registryMetadataMaxIndexDepth {
		return 0, false, errors.New("registry key path depth unsupported")
	}
	rootOffset := binary.LittleEndian.Uint32(view.data[0x24:0x28])
	currentOffset := rootOffset
	current, err := view.readKey(currentOffset)
	if err != nil {
		return 0, false, err
	}
	for _, component := range path {
		nextOffset, found, findErr := view.findSubkey(current, component)
		if findErr != nil || !found {
			return 0, found, findErr
		}
		currentOffset = nextOffset
		current, err = view.readKey(currentOffset)
		if err != nil {
			return 0, false, err
		}
	}
	return currentOffset, true, nil
}

func (view registryHiveView) findSubkey(parent registryKeyNode, wanted string) (uint32, bool, error) {
	if parent.volatileCount != 0 {
		return 0, false, errors.New("volatile registry subkeys are unsupported")
	}
	if parent.stableCount > registryMetadataMaxSubkeys {
		return 0, false, errors.New("registry subkey count exceeds limit")
	}
	if parent.stableCount == 0 {
		return 0, false, nil
	}
	offsets := make([]uint32, 0, parent.stableCount)
	visited := make(map[uint32]struct{})
	if err := view.readSubkeyIndex(parent.stableList, 0, visited, &offsets); err != nil {
		return 0, false, err
	}
	if uint32(len(offsets)) != parent.stableCount {
		return 0, false, errors.New("registry subkey index count mismatch")
	}
	var match uint32
	matches := 0
	seen := make(map[uint32]struct{}, len(offsets))
	for _, offset := range offsets {
		if _, duplicate := seen[offset]; duplicate {
			return 0, false, errors.New("registry subkey index contains duplicate cells")
		}
		seen[offset] = struct{}{}
		child, err := view.readKey(offset)
		if err != nil {
			return 0, false, err
		}
		if equalRegistryASCIIName(child.name, wanted) {
			match = offset
			matches++
		}
	}
	if matches > 1 {
		return 0, false, errors.New("registry subkey name is ambiguous")
	}
	return match, matches == 1, nil
}

func (view registryHiveView) readSubkeyIndex(offset uint32, depth int, visited map[uint32]struct{}, result *[]uint32) error {
	if depth > registryMetadataMaxIndexDepth {
		return errors.New("registry subkey index depth exceeds limit")
	}
	if len(*result) > registryMetadataMaxSubkeys {
		return errors.New("registry subkey index entries exceed limit")
	}
	if _, exists := visited[offset]; exists {
		return errors.New("registry subkey index cycle or duplicate reference")
	}
	visited[offset] = struct{}{}
	payload, err := view.cell(offset, 4)
	if err != nil {
		return err
	}
	signature := string(payload[:2])
	count := int(binary.LittleEndian.Uint16(payload[2:4]))
	switch signature {
	case "li":
		if count > registryMetadataMaxSubkeys-len(*result) || 4+count*4 > len(payload) {
			return errors.New("li subkey index bounds invalid")
		}
		for index := 0; index < count; index++ {
			entry := 4 + index*4
			*result = append(*result, binary.LittleEndian.Uint32(payload[entry:entry+4]))
		}
	case "lf", "lh":
		if count > registryMetadataMaxSubkeys-len(*result) || 4+count*8 > len(payload) {
			return errors.New("lf/lh subkey index bounds invalid")
		}
		for index := 0; index < count; index++ {
			entry := 4 + index*8
			*result = append(*result, binary.LittleEndian.Uint32(payload[entry:entry+4]))
		}
	case "ri":
		if count > registryMetadataMaxSubkeys-len(*result) || 4+count*4 > len(payload) {
			return errors.New("ri subkey index bounds invalid")
		}
		for index := 0; index < count; index++ {
			entry := 4 + index*4
			childOffset := binary.LittleEndian.Uint32(payload[entry : entry+4])
			if err := view.readSubkeyIndex(childOffset, depth+1, visited, result); err != nil {
				return err
			}
		}
	default:
		return errors.New("registry subkey index signature unsupported")
	}
	return nil
}

func (view registryHiveView) findValueHeader(key registryKeyNode, wanted string) (registryValueHeader, bool, error) {
	if key.valueCount > registryMetadataMaxValues {
		return registryValueHeader{}, false, errors.New("registry value count exceeds limit")
	}
	if key.valueCount == 0 {
		return registryValueHeader{}, false, nil
	}
	list, err := view.cell(key.valueList, int(key.valueCount)*4)
	if err != nil {
		return registryValueHeader{}, false, err
	}
	var match registryValueHeader
	matches := 0
	for index := uint32(0); index < key.valueCount; index++ {
		entry := int(index * 4)
		offset := binary.LittleEndian.Uint32(list[entry : entry+4])
		header, err := view.readValueHeader(offset)
		if err != nil {
			return registryValueHeader{}, false, err
		}
		if equalRegistryASCIIName(header.name, wanted) {
			match = header
			matches++
		}
	}
	if matches > 1 {
		return registryValueHeader{}, false, errors.New("registry value name is ambiguous")
	}
	return match, matches == 1, nil
}

func (view registryHiveView) readValueHeader(offset uint32) (registryValueHeader, error) {
	payload, err := view.cell(offset, 0x14)
	if err != nil {
		return registryValueHeader{}, err
	}
	if string(payload[:2]) != "vk" {
		return registryValueHeader{}, errors.New("registry value cell signature invalid")
	}
	nameLength := int(binary.LittleEndian.Uint16(payload[2:4]))
	if nameLength > registryMetadataMaxStringUnits*2 || 0x14+nameLength > len(payload) {
		return registryValueHeader{}, errors.New("registry value name length invalid")
	}
	flags := binary.LittleEndian.Uint16(payload[0x10:0x12])
	name, err := decodeRegistryName(payload[0x14:0x14+nameLength], flags&1 != 0)
	if err != nil {
		return registryValueHeader{}, err
	}
	return registryValueHeader{
		name:       name,
		valueType:  binary.LittleEndian.Uint32(payload[0x0c:0x10]),
		rawLength:  binary.LittleEndian.Uint32(payload[4:8]),
		dataOffset: binary.LittleEndian.Uint32(payload[8:0x0c]),
	}, nil
}

func (view registryHiveView) readValueData(header registryValueHeader) ([]byte, error) {
	dataLength := header.rawLength &^ registryMetadataInlineDataMarker
	if dataLength > registryMetadataMaxValueData {
		return nil, errors.New("registry value data exceeds limit")
	}
	if header.rawLength&registryMetadataInlineDataMarker != 0 {
		if dataLength > 4 {
			return nil, errors.New("inline registry value exceeds four bytes")
		}
		var inline [4]byte
		binary.LittleEndian.PutUint32(inline[:], header.dataOffset)
		return append([]byte(nil), inline[:dataLength]...), nil
	}
	if dataLength == 0 {
		return []byte{}, nil
	}
	dataCell, err := view.cell(header.dataOffset, int(dataLength))
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), dataCell[:int(dataLength)]...), nil
}

func decodeRegistryName(data []byte, compressed bool) (string, error) {
	if compressed {
		for _, character := range data {
			if character >= 0x80 {
				return "", errors.New("compressed registry name is outside the supported ASCII subset")
			}
		}
		return string(data), nil
	}
	if len(data)%2 != 0 || len(data)/2 > registryMetadataMaxStringUnits {
		return "", errors.New("UTF-16 registry name length invalid")
	}
	units := make([]uint16, len(data)/2)
	for index := range units {
		units[index] = binary.LittleEndian.Uint16(data[index*2 : index*2+2])
	}
	if !validRegistryUTF16(units) {
		return "", errors.New("UTF-16 registry name contains invalid surrogate sequence")
	}
	return string(utf16.Decode(units)), nil
}

func decodeRegistryString(data []byte) (string, error) {
	if len(data) < 2 || len(data)%2 != 0 || len(data)/2 > registryMetadataMaxStringUnits {
		return "", errors.New("REG_SZ length invalid")
	}
	units := make([]uint16, len(data)/2)
	for index := range units {
		units[index] = binary.LittleEndian.Uint16(data[index*2 : index*2+2])
	}
	if units[len(units)-1] != 0 {
		return "", errors.New("REG_SZ is not NUL terminated")
	}
	if !validRegistryUTF16(units[:len(units)-1]) {
		return "", errors.New("REG_SZ contains invalid surrogate sequence")
	}
	for _, unit := range units[:len(units)-1] {
		if unit == 0 {
			return "", errors.New("REG_SZ contains embedded NUL")
		}
	}
	return string(utf16.Decode(units[:len(units)-1])), nil
}

func validRegistryUTF16(units []uint16) bool {
	for index := 0; index < len(units); index++ {
		unit := units[index]
		switch {
		case unit >= 0xd800 && unit <= 0xdbff:
			if index+1 >= len(units) || units[index+1] < 0xdc00 || units[index+1] > 0xdfff {
				return false
			}
			index++
		case unit >= 0xdc00 && unit <= 0xdfff:
			return false
		}
	}
	return true
}

func equalRegistryASCIIName(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		l, r := left[index], right[index]
		if l >= 0x80 || r >= 0x80 {
			return false
		}
		if l >= 'a' && l <= 'z' {
			l -= 'a' - 'A'
		}
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		if l != r {
			return false
		}
	}
	return true
}

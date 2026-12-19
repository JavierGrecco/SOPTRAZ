package uefiboot

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

const (
	SchemaVersion       = "1.0.0"
	StatusAvailable     = "available"
	StatusPartial       = "partial"
	StatusUnavailable   = "unavailable"
	StatusUnsupported   = "unsupported"
	FirmwareUEFI        = "uefi"
	FirmwareBIOS        = "bios"
	FirmwareUnknown     = "unknown"
	MaxBootOptions      = 256
	MaxVariableBytes    = 16 << 10
	MaxDevicePathBytes  = 4 << 10
	MaxDevicePathNodes  = 64
	MaxDescriptionUnits = 128
	MaxFilePathUnits    = 512
)

var (
	ErrUnsupported          = errors.New("UEFI firmware inventory is unsupported")
	ErrSourceUnavailable    = errors.New("UEFI firmware inventory source unavailable")
	ErrVariableNotFound     = errors.New("UEFI variable not found")
	ErrVariableAccessDenied = errors.New("UEFI variable access denied")
)

type Source interface {
	FirmwareType(context.Context) (string, error)
	ReadVariable(context.Context, string) ([]byte, error)
}

type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type DevicePathNode struct {
	Instance                 int    `json:"instance"`
	Kind                     string `json:"kind"`
	PartitionNumber          uint32 `json:"partition_number,omitempty"`
	PartitionStartLBA        uint64 `json:"partition_start_lba,omitempty"`
	PartitionSizeLBA         uint64 `json:"partition_size_lba,omitempty"`
	PartitionSignatureType   string `json:"partition_signature_type,omitempty"`
	PartitionSignatureSHA256 string `json:"partition_signature_sha256,omitempty"`
	Path                     string `json:"path,omitempty"`
}

type BootOption struct {
	Number              string           `json:"number"`
	OrderIndex          int              `json:"order_index"`
	Active              bool             `json:"active"`
	Description         string           `json:"description"`
	LoaderFamily        string           `json:"loader_family"`
	DevicePath          []DevicePathNode `json:"device_path"`
	OptionalDataPresent bool             `json:"optional_data_present"`
}

type Report struct {
	SchemaVersion         string       `json:"schema_version"`
	GeneratedAt           time.Time    `json:"generated_at"`
	Status                string       `json:"status"`
	FirmwareType          string       `json:"firmware_type"`
	BootCurrent           string       `json:"boot_current,omitempty"`
	BootNext              string       `json:"boot_next,omitempty"`
	BootOrder             []string     `json:"boot_order"`
	Options               []BootOption `json:"options"`
	Findings              []Finding    `json:"findings"`
	MutationsApplied      bool         `json:"mutations_applied"`
	FirmwareWritesEnabled bool         `json:"firmware_writes_enabled"`
	ScopeNote             string       `json:"scope_note"`
	PrivacyNotice         string       `json:"privacy_notice"`
}

func NewUnavailableSource() Source { return unavailableSource{} }

func Collect(ctx context.Context, source Source) Report {
	report := Report{
		SchemaVersion:         SchemaVersion,
		GeneratedAt:           time.Now().UTC().Round(0),
		Status:                StatusUnavailable,
		FirmwareType:          FirmwareUnknown,
		BootOrder:             []string{},
		Options:               []BootOption{},
		Findings:              []Finding{},
		MutationsApplied:      false,
		FirmwareWritesEnabled: false,
		ScopeNote:             "Consulta de solo lectura de variables UEFI BootCurrent, BootNext, BootOrder y Boot####. Windows puede requerir que el proceso ya cuente con SE_SYSTEM_ENVIRONMENT_NAME; SOPTRAZ no eleva privilegios ni modifica el token. No modifica NVRAM, no ejecuta cargadores, no lee BCD, archivos EFI, GRUB ni sistemas de archivos y no prueba que una entrada pueda arrancar. Las referencias de partición proceden del Device Path declarado por el firmware y todavía deben correlacionarse con el inventario GPT/MBR.",
		PrivacyNotice:         "Se conserva la etiqueta descriptiva de la entrada y la ruta EFI para orientar al técnico. Las firmas GUID/MBR del Device Path no se exponen en claro: se muestran como SHA-256. No se leen números de serie, claves de cifrado ni contenidos de discos.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if source == nil {
		report.addFinding("uefi_source_unavailable", "No está disponible el proveedor de lectura de variables UEFI.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("uefi_collection_interrupted", "La consulta se interrumpió antes de leer el firmware.")
		return report
	}

	firmwareType, err := source.FirmwareType(ctx)
	if err != nil {
		if errors.Is(err, ErrUnsupported) {
			report.Status = StatusUnsupported
			report.addFinding("uefi_firmware_unsupported", "La plataforma no permite consultar el tipo de firmware UEFI.")
		} else {
			report.addFinding("uefi_firmware_type_unavailable", "No se pudo determinar el modo de firmware del equipo.")
		}
		return report
	}
	switch firmwareType {
	case FirmwareUEFI:
		report.FirmwareType = FirmwareUEFI
	case FirmwareBIOS:
		report.FirmwareType = FirmwareBIOS
		report.Status = StatusUnsupported
		report.addFinding("uefi_legacy_bios", "El equipo inició en modo BIOS heredado; las variables de arranque UEFI no están disponibles en este modo.")
		return report
	default:
		report.FirmwareType = FirmwareUnknown
		report.addFinding("uefi_firmware_type_unknown", "El firmware no informó un modo UEFI o BIOS reconocido.")
		return report
	}

	if value, readErr := source.ReadVariable(ctx, "BootCurrent"); readErr == nil {
		if option, parseErr := parseBootSelection(value); parseErr == nil {
			report.BootCurrent = formatOptionNumber(option)
		} else {
			report.addFinding("uefi_boot_current_invalid", "BootCurrent tiene una longitud o formato inválido.")
		}
	} else if !errors.Is(readErr, ErrVariableNotFound) {
		report.addFinding("uefi_boot_current_unavailable", "No se pudo consultar la entrada que el firmware marcó como arranque actual.")
	}
	if value, readErr := source.ReadVariable(ctx, "BootNext"); readErr == nil {
		if option, parseErr := parseBootSelection(value); parseErr == nil {
			report.BootNext = formatOptionNumber(option)
		} else {
			report.addFinding("uefi_boot_next_invalid", "BootNext tiene una longitud o formato inválido.")
		}
	} else if !errors.Is(readErr, ErrVariableNotFound) {
		report.addFinding("uefi_boot_next_unavailable", "No se pudo consultar la entrada de arranque de una sola vez, si existe.")
	}

	orderData, err := source.ReadVariable(ctx, "BootOrder")
	if err != nil {
		report.addFinding("uefi_boot_order_unavailable", "No se pudo leer BootOrder; el firmware no permite presentar el orden de arranque completo.")
		report.Status = StatusPartial
		return report
	}
	order, err := ParseBootOrder(orderData)
	if err != nil {
		report.addFinding("uefi_boot_order_invalid", "BootOrder está truncado, vacío, duplicado o supera el límite admitido.")
		report.Status = StatusPartial
		return report
	}
	for _, number := range order {
		report.BootOrder = append(report.BootOrder, formatOptionNumber(number))
	}

	for index, number := range order {
		if err := ctx.Err(); err != nil {
			report.addFinding("uefi_option_enumeration_interrupted", "La lectura de entradas Boot#### se interrumpió; el inventario queda parcial.")
			break
		}
		name := formatOptionNumber(number)
		data, readErr := source.ReadVariable(ctx, name)
		if readErr != nil {
			code := "uefi_boot_option_read_failed"
			message := "No se pudo leer una entrada incluida en BootOrder; puede faltar o no estar accesible."
			if errors.Is(readErr, ErrVariableNotFound) {
				code = "uefi_boot_option_missing"
				message = "BootOrder referencia una entrada Boot#### que no está disponible en el firmware."
			}
			report.addFinding(code, message)
			continue
		}
		option, parseErr := ParseLoadOption(number, data)
		if parseErr != nil {
			report.addFinding("uefi_boot_option_invalid", "Una entrada Boot#### tiene una estructura EFI_LOAD_OPTION inválida y se omitió.")
			continue
		}
		option.OrderIndex = index
		report.Options = append(report.Options, option)
	}

	if len(report.Findings) > 0 {
		report.Status = StatusPartial
	} else {
		report.Status = StatusAvailable
	}
	return report
}

func ParseBootOrder(data []byte) ([]uint16, error) {
	if len(data) == 0 || len(data)%2 != 0 || len(data) > MaxBootOptions*2 {
		return nil, errors.New("invalid BootOrder size")
	}
	values := make([]uint16, len(data)/2)
	seen := make(map[uint16]struct{}, len(values))
	for index := range values {
		value := binary.LittleEndian.Uint16(data[index*2 : index*2+2])
		if _, exists := seen[value]; exists {
			return nil, errors.New("duplicate BootOrder entry")
		}
		seen[value] = struct{}{}
		values[index] = value
	}
	return values, nil
}

func parseBootSelection(data []byte) (uint16, error) {
	if len(data) != 2 {
		return 0, errors.New("invalid boot selection size")
	}
	return binary.LittleEndian.Uint16(data), nil
}

func ParseLoadOption(number uint16, data []byte) (BootOption, error) {
	option := BootOption{
		Number:       formatOptionNumber(number),
		LoaderFamily: "unknown",
		DevicePath:   []DevicePathNode{},
	}
	if len(data) < 6 || len(data) > MaxVariableBytes {
		return option, errors.New("EFI_LOAD_OPTION size outside supported range")
	}
	attributes := binary.LittleEndian.Uint32(data[:4])
	pathLength := int(binary.LittleEndian.Uint16(data[4:6]))
	description, consumed, err := decodeUTF16Terminated(data[6:], MaxDescriptionUnits)
	if err != nil {
		return option, fmt.Errorf("invalid EFI load option description: %w", err)
	}
	pathStart := 6 + consumed
	if pathLength < 4 || pathLength > MaxDevicePathBytes || pathLength > len(data)-pathStart {
		return option, errors.New("EFI device path length outside available data")
	}
	pathData := data[pathStart : pathStart+pathLength]
	nodes, paths, err := parseDevicePath(pathData)
	if err != nil {
		return option, err
	}
	option.Active = attributes&1 != 0
	option.Description = description
	option.DevicePath = nodes
	option.OptionalDataPresent = pathStart+pathLength < len(data)
	for _, path := range paths {
		family := classifyLoader(path)
		if family != "unknown" {
			option.LoaderFamily = family
			break
		}
	}
	return option, nil
}

func parseDevicePath(data []byte) ([]DevicePathNode, []string, error) {
	if len(data) < 4 || len(data) > MaxDevicePathBytes {
		return nil, nil, errors.New("device path size outside supported range")
	}
	nodes := make([]DevicePathNode, 0, 8)
	pathsByInstance := make(map[int][]string)
	offset, instance := 0, 0
	ended := false
	for count := 0; offset < len(data) && count < MaxDevicePathNodes; count++ {
		if len(data)-offset < 4 {
			return nil, nil, errors.New("truncated device path header")
		}
		nodeType, subtype := data[offset], data[offset+1]
		nodeLength := int(binary.LittleEndian.Uint16(data[offset+2 : offset+4]))
		if nodeLength < 4 || nodeLength > len(data)-offset {
			return nil, nil, errors.New("invalid device path node length")
		}
		nodeData := data[offset : offset+nodeLength]
		switch {
		case nodeType == 0x04 && subtype == 0x01:
			if nodeLength != 42 {
				return nil, nil, errors.New("invalid hard-drive device path node")
			}
			node := DevicePathNode{
				Instance:          instance,
				Kind:              "hard_drive",
				PartitionNumber:   binary.LittleEndian.Uint32(nodeData[4:8]),
				PartitionStartLBA: binary.LittleEndian.Uint64(nodeData[8:16]),
				PartitionSizeLBA:  binary.LittleEndian.Uint64(nodeData[16:24]),
			}
			mbrType, signatureType := nodeData[40], nodeData[41]
			var signature []byte
			switch signatureType {
			case 0:
			case 1:
				if mbrType != 1 {
					return nil, nil, errors.New("MBR signature type conflicts with partition style")
				}
				node.PartitionSignatureType = "mbr"
				signature = nodeData[24:28]
			case 2:
				if mbrType != 2 {
					return nil, nil, errors.New("GPT signature type conflicts with partition style")
				}
				node.PartitionSignatureType = "gpt"
				signature = nodeData[24:40]
			default:
				return nil, nil, errors.New("unsupported hard-drive signature type")
			}
			if len(signature) > 0 {
				digest := sha256.Sum256(signature)
				node.PartitionSignatureSHA256 = hex.EncodeToString(digest[:])
			}
			nodes = append(nodes, node)
		case nodeType == 0x04 && subtype == 0x04:
			if nodeLength < 6 || (nodeLength-4)%2 != 0 {
				return nil, nil, errors.New("invalid file-path device path node")
			}
			path, consumed, err := decodeUTF16Terminated(nodeData[4:], MaxFilePathUnits)
			if err != nil || consumed != nodeLength-4 {
				return nil, nil, errors.New("invalid EFI file path encoding")
			}
			path, err = normalizeEFIPath(path)
			if err != nil {
				return nil, nil, err
			}
			nodes = append(nodes, DevicePathNode{Instance: instance, Kind: "file_path", Path: path})
			pathsByInstance[instance] = append(pathsByInstance[instance], path)
		case nodeType == 0x7f && subtype == 0x01:
			if nodeLength != 4 {
				return nil, nil, errors.New("invalid end-instance device path node")
			}
			nodes = append(nodes, DevicePathNode{Instance: instance, Kind: "end_instance"})
			instance++
		case nodeType == 0x7f && subtype == 0xff:
			if nodeLength != 4 || offset+nodeLength != len(data) {
				return nil, nil, errors.New("invalid end-entire device path node")
			}
			ended = true
		default:
			nodes = append(nodes, DevicePathNode{Instance: instance, Kind: "other"})
		}
		offset += nodeLength
		if ended {
			break
		}
	}
	if !ended || offset != len(data) {
		return nil, nil, errors.New("device path has no valid end-entire node")
	}
	paths := make([]string, 0, len(pathsByInstance))
	for index := 0; index <= instance; index++ {
		if values := pathsByInstance[index]; len(values) > 0 {
			paths = append(paths, strings.Join(values, ""))
		}
	}
	return nodes, paths, nil
}

func decodeUTF16Terminated(data []byte, maxUnits int) (string, int, error) {
	if len(data) < 2 || maxUnits <= 0 {
		return "", 0, errors.New("invalid UTF-16 buffer")
	}
	units := make([]uint16, 0, min(len(data)/2, maxUnits))
	terminated := false
	consumed := 0
	for offset := 0; offset+1 < len(data) && len(units) <= maxUnits; offset += 2 {
		unit := binary.LittleEndian.Uint16(data[offset : offset+2])
		consumed = offset + 2
		if unit == 0 {
			terminated = true
			break
		}
		units = append(units, unit)
	}
	if !terminated || len(units) > maxUnits {
		return "", 0, errors.New("UTF-16 string is unterminated or too long")
	}
	for index, unit := range units {
		if unit >= 0xD800 && unit <= 0xDBFF {
			if index+1 >= len(units) || units[index+1] < 0xDC00 || units[index+1] > 0xDFFF {
				return "", 0, errors.New("unpaired UTF-16 high surrogate")
			}
		} else if unit >= 0xDC00 && unit <= 0xDFFF {
			if index == 0 || units[index-1] < 0xD800 || units[index-1] > 0xDBFF {
				return "", 0, errors.New("unpaired UTF-16 low surrogate")
			}
		}
	}
	value := string(utf16.Decode(units))
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return "", 0, errors.New("control character in firmware string")
		}
	}
	return value, consumed, nil
}

func normalizeEFIPath(value string) (string, error) {
	value = strings.ReplaceAll(value, "/", "\\")
	if value == "" || len(value) > 1024 || strings.ContainsAny(value, ":\x00") {
		return "", errors.New("EFI file path rejected")
	}
	parts := strings.Split(strings.Trim(value, "\\"), "\\")
	if len(parts) == 0 || len(parts) > 64 {
		return "", errors.New("EFI file path component count outside range")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return "", errors.New("EFI file path contains an unsafe component")
		}
	}
	return "\\" + strings.Join(parts, "\\"), nil
}

func classifyLoader(path string) string {
	path = strings.ToLower(strings.ReplaceAll(path, "/", "\\"))
	switch {
	case strings.HasSuffix(path, "\\efi\\microsoft\\boot\\bootmgfw.efi"):
		return "windows_boot_manager"
	case strings.HasSuffix(path, "\\systemd-bootx64.efi"), strings.HasSuffix(path, "\\systemd-bootaa64.efi"):
		return "systemd_boot_candidate"
	case strings.HasSuffix(path, "\\shimx64.efi"), strings.HasSuffix(path, "\\shimaa64.efi"),
		strings.HasSuffix(path, "\\grubx64.efi"), strings.HasSuffix(path, "\\grubaa64.efi"),
		strings.HasSuffix(path, "\\grub.efi"):
		return "linux_bootloader_candidate"
	case strings.HasSuffix(path, "\\bootx64.efi"), strings.HasSuffix(path, "\\bootaa64.efi"):
		return "uefi_fallback_candidate"
	default:
		return "unknown"
	}
}

func formatOptionNumber(value uint16) string { return fmt.Sprintf("Boot%04X", value) }

func (report *Report) addFinding(code, message string) {
	if report == nil || len(report.Findings) >= 32 {
		return
	}
	for _, existing := range report.Findings {
		if existing.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{Code: code, Message: message})
}

type unavailableSource struct{}

func (unavailableSource) FirmwareType(context.Context) (string, error) {
	return FirmwareUnknown, ErrUnsupported
}
func (unavailableSource) ReadVariable(context.Context, string) ([]byte, error) {
	return nil, ErrUnsupported
}

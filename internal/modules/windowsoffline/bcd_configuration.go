package windowsoffline

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

const (
	BCDBootConfigurationSchemaVersion = "1.2.0"
	BCDBootConfigurationAvailable     = "available"
	BCDBootConfigurationPartial       = "partial"
	BCDBootConfigurationUnsupported   = "unsupported"
	BCDBootConfigurationUnavailable   = "unavailable"

	BCDObjectAvailable = "available"
	BCDObjectMissing   = "missing"
	BCDObjectPartial   = "partial"

	bcdBootManagerGUID        = "{9dea862c-5cdd-4e70-acc1-f32b344d4795}"
	bcdElementApplicationPath = "12000002"
	bcdElementDescription     = "12000004"
	bcdElementDisplayOrder    = "24000001"
	bcdElementDefaultObject   = "23000003"

	registryTypeMultiString = uint32(7)
	maxBCDBootEntries       = 128
	maxBCDElementUnits      = 4096
)

// BCDBootObject contains a small allowlist of BCD object metadata. It does not
// expose arbitrary registry values or raw binary device payloads.
type BCDBootObject struct {
	ID              string                  `json:"id"`
	State           string                  `json:"state"`
	ObjectType      *uint32                 `json:"object_type,omitempty"`
	Description     string                  `json:"description,omitempty"`
	ApplicationPath string                  `json:"application_path,omitempty"`
	Device          *BCDBootDeviceReference `json:"device,omitempty"`
	OSDevice        *BCDBootDeviceReference `json:"os_device,omitempty"`
}

// BCDBootConfigurationWarning records bounded semantic parsing limitations.
type BCDBootConfigurationWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BCDBootConfigurationReport describes only the Windows Boot Manager object,
// its default reference, its display-order references and a bounded set of
// referenced objects.
type BCDBootConfigurationReport struct {
	SchemaVersion     string                        `json:"schema_version"`
	Status            string                        `json:"status"`
	BootManager       BCDBootObject                 `json:"boot_manager"`
	DefaultObjectGUID string                        `json:"default_object_guid,omitempty"`
	DisplayOrder      []string                      `json:"display_order"`
	Entries           []BCDBootObject               `json:"entries"`
	Warnings          []BCDBootConfigurationWarning `json:"warnings"`
	MutationsApplied  bool                          `json:"mutations_applied"`
	DiskWritesEnabled bool                          `json:"disk_writes_enabled"`
	ToolsInvoked      bool                          `json:"tools_invoked"`
	ScopeNote         string                        `json:"scope_note"`
}

// ReadBCDBootConfigurationSnapshot parses a narrow, read-only subset of a
// structurally clean BCD registry hive. Dirty or unreplayed hives are not
// queried because their values cannot be represented as current configuration.
func ReadBCDBootConfigurationSnapshot(snapshot *RegistryHiveSnapshot) BCDBootConfigurationReport {
	report := BCDBootConfigurationReport{
		SchemaVersion:     BCDBootConfigurationSchemaVersion,
		Status:            BCDBootConfigurationUnavailable,
		BootManager:       BCDBootObject{ID: bcdBootManagerGUID, State: BCDObjectMissing},
		DisplayOrder:      []string{},
		Entries:           []BCDBootObject{},
		Warnings:          []BCDBootConfigurationWarning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "Lectura allowlist de BCD: Windows Boot Manager, DisplayOrder, DefaultObject, descripciones, rutas y referencias Device/OSDevice. Solo decodifica QualifiedPartition GPT (GUID de disco y partición); MBR, archivo, ramdisk, VHD/VMBus, BitLocker y demás variantes quedan sin interpretar. No resuelve herencia ni correlaciona todavía los GUID con discos físicos. Solo consulta hives REGF clean; no reproduce LOG/LOG1/LOG2, no monta, ejecuta, repara ni escribe. La presencia de una ruta o GUID no demuestra que Windows pueda iniciar.",
	}
	if snapshot == nil || snapshot.Size() < registryHiveBaseBlockSize {
		report.addBCDBootWarning("bcd_semantic_snapshot_unavailable", "No hay una captura BCD válida para la inspección semántica.")
		return report
	}
	structural := snapshot.Inspect()
	if structural.Status != RegistryHiveClean {
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_semantic_hive_not_clean", "No se interpretaron objetos BCD porque la hive no tiene estado REGF clean; no se consultan valores de una hive dirty, parcial o corrupta.")
		return report
	}
	view, err := newRegistryHiveView(snapshot.data)
	if err != nil {
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_semantic_registry_view_invalid", "La vista de celdas REGF no pudo construirse para leer los elementos BCD allowlist.")
		return report
	}

	bootManager, objectFound, objectErr := readBCDBootObject(view, bcdBootManagerGUID)
	if objectErr != nil || !objectFound {
		report.Status = BCDBootConfigurationPartial
		if objectErr != nil {
			report.addBCDBootWarning("bcd_boot_manager_unreadable", "El objeto Windows Boot Manager no pudo leerse de forma inequívoca.")
		} else {
			report.addBCDBootWarning("bcd_boot_manager_missing", "No se encontró el objeto conocido Windows Boot Manager en Objects.")
		}
		return report
	}
	report.BootManager = bootManager
	if bootManager.State != BCDObjectAvailable {
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_boot_manager_type_missing", "El objeto Windows Boot Manager existe, pero su tipo BCD no pudo validarse.")
	}

	displayOrder, displayState, displayErr := readBCDObjectListElement(view, bcdBootManagerGUID, bcdElementDisplayOrder)
	switch {
	case displayErr != nil:
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_display_order_unreadable", "El elemento DisplayOrder no pudo interpretarse como una lista BCD válida.")
	case displayState != bcdElementPresent:
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_display_order_missing", "Windows Boot Manager no contiene un DisplayOrder legible.")
	default:
		report.DisplayOrder = displayOrder
	}

	defaultGUID, defaultState, defaultErr := readBCDObjectElement(view, bcdBootManagerGUID, bcdElementDefaultObject)
	switch {
	case defaultErr != nil:
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_default_object_unreadable", "El elemento DefaultObject no pudo interpretarse como una referencia BCD válida.")
	case defaultState != bcdElementPresent:
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_default_object_missing", "Windows Boot Manager no contiene un DefaultObject legible.")
	default:
		report.DefaultObjectGUID = defaultGUID
	}
	if report.DefaultObjectGUID != "" {
		_, found, lookupErr := view.findKey([]string{"Objects", report.DefaultObjectGUID})
		switch {
		case lookupErr != nil:
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_default_object_unreadable", "La referencia DefaultObject no pudo resolverse de forma inequívoca en el índice Objects.")
		case !found:
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_default_object_reference_missing", "DefaultObject referencia un GUID que no existe en el índice Objects de la captura.")
		}
	}

	seen := make(map[string]struct{}, min(len(report.DisplayOrder), maxBCDBootEntries))
	for index, guid := range report.DisplayOrder {
		if index >= maxBCDBootEntries {
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_display_order_limit", "La lista DisplayOrder supera el límite de 128 referencias; se inspeccionó solo el prefijo acotado.")
			break
		}
		if _, duplicate := seen[guid]; duplicate {
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_display_order_duplicate_reference", "DisplayOrder contiene GUID duplicados; no se deduplicó silenciosamente la evidencia.")
			report.Entries = append(report.Entries, BCDBootObject{ID: guid, State: BCDObjectPartial})
			continue
		}
		seen[guid] = struct{}{}
		entry, found, readErr := readBCDBootObject(view, guid)
		if readErr != nil {
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_display_order_entry_unreadable", "Una referencia de DisplayOrder no pudo resolverse de forma inequívoca en Objects.")
			report.Entries = append(report.Entries, BCDBootObject{ID: guid, State: BCDObjectPartial})
			continue
		}
		if !found {
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_display_order_reference_missing", "DisplayOrder referencia un GUID que no existe en el índice Objects de la captura.")
			report.Entries = append(report.Entries, BCDBootObject{ID: guid, State: BCDObjectMissing})
			continue
		}
		if entry.State != BCDObjectAvailable {
			report.Status = BCDBootConfigurationPartial
			report.addBCDBootWarning("bcd_display_order_entry_partial", "Una entrada referenciada existe, pero no se pudo leer su tipo de objeto de manera completa.")
		}
		if entry.ObjectType != nil && *entry.ObjectType == bcdWindowsOSLoaderObjectType {
			if entry.Device == nil || entry.Device.State != BCDBootConfigurationAvailable {
				report.Status = BCDBootConfigurationPartial
				report.addBCDBootWarning("bcd_os_loader_device_unresolved", "La entrada Windows Loader no tiene una referencia Device GPT interpretada de forma completa.")
			}
			if entry.OSDevice == nil || entry.OSDevice.State != BCDBootConfigurationAvailable {
				report.Status = BCDBootConfigurationPartial
				report.addBCDBootWarning("bcd_os_loader_osdevice_unresolved", "La entrada Windows Loader no tiene una referencia OSDevice GPT interpretada de forma completa.")
			}
		}
		report.Entries = append(report.Entries, entry)
	}
	if report.Status == BCDBootConfigurationUnavailable {
		report.Status = BCDBootConfigurationAvailable
	}
	if len(report.DisplayOrder) == 0 && report.Status == BCDBootConfigurationAvailable {
		report.Status = BCDBootConfigurationPartial
		report.addBCDBootWarning("bcd_display_order_empty", "DisplayOrder está vacío; no se puede inferir una entrada Windows seleccionable.")
	}
	return report
}

const bcdElementPresent = "present"

func readBCDBootObject(view registryHiveView, guid string) (BCDBootObject, bool, error) {
	object := BCDBootObject{ID: guid, State: BCDObjectPartial}
	objectOffset, found, err := view.findKey([]string{"Objects", guid})
	if err != nil || !found {
		return object, found, err
	}
	objectKey, err := view.readKey(objectOffset)
	if err != nil {
		return object, true, err
	}
	descriptionOffset, descriptionFound, err := view.findSubkey(objectKey, "Description")
	if err != nil {
		return object, true, err
	}
	if descriptionFound {
		descriptionKey, err := view.readKey(descriptionOffset)
		if err != nil {
			return object, true, err
		}
		header, hasType, err := view.findValueHeader(descriptionKey, "Type")
		if err != nil {
			return object, true, err
		}
		if hasType {
			data, err := view.readValueData(header)
			if err != nil || header.valueType != registryTypeDWord || len(data) != 4 {
				return object, true, errors.New("BCD object Type is not a DWORD")
			}
			value := binary.LittleEndian.Uint32(data)
			object.ObjectType = &value
			object.State = BCDObjectAvailable
		}
	}
	if value, state := readBCDElementString(view, guid, bcdElementDescription); state == bcdElementPresent {
		object.Description = value
	} else if state != "missing" {
		object.State = BCDObjectPartial
	}
	if value, state := readBCDElementString(view, guid, bcdElementApplicationPath); state == bcdElementPresent {
		object.ApplicationPath = value
	} else {
		// ApplicationPath is needed to identify what this boot object launches.
		// A missing or malformed value must not leave its metadata marked complete.
		object.State = BCDObjectPartial
	}
	object.Device = readBCDBootDeviceReference(view, guid, bcdElementDevice)
	object.OSDevice = readBCDBootDeviceReference(view, guid, bcdElementOSDevice)
	return object, true, nil
}

func readBCDElementString(view registryHiveView, guid, elementID string) (string, string) {
	data, valueType, state, err := readBCDElementData(view, guid, elementID)
	if err != nil {
		return "", "invalid"
	}
	if state != bcdElementPresent {
		return "", state
	}
	if valueType != registryTypeString {
		return "", "unsupported"
	}
	value, err := decodeRegistryString(data)
	if err != nil || len(value) > 256 {
		return "", "invalid"
	}
	return value, bcdElementPresent
}

func readBCDElementData(view registryHiveView, guid, elementID string) ([]byte, uint32, string, error) {
	elementOffset, found, err := view.findKey([]string{"Objects", guid, "Elements", elementID})
	if err != nil {
		return nil, 0, "invalid", err
	}
	if !found {
		return nil, 0, "missing", nil
	}
	key, err := view.readKey(elementOffset)
	if err != nil {
		return nil, 0, "invalid", err
	}
	header, found, err := view.findValueHeader(key, "Element")
	if err != nil {
		return nil, 0, "invalid", err
	}
	if !found {
		return nil, 0, "missing", nil
	}
	data, err := view.readValueData(header)
	if err != nil {
		return nil, 0, "invalid", err
	}
	return data, header.valueType, bcdElementPresent, nil
}

func readBCDObjectElement(view registryHiveView, guid, elementID string) (string, string, error) {
	data, valueType, state, err := readBCDElementData(view, guid, elementID)
	if err != nil || state != bcdElementPresent {
		return "", state, err
	}
	if valueType != registryTypeString {
		return "", "unsupported", nil
	}
	raw, err := decodeRegistryString(data)
	if err != nil {
		return "", "invalid", err
	}
	return normalizeBCDGUID(raw)
}

func readBCDObjectListElement(view registryHiveView, guid, elementID string) ([]string, string, error) {
	data, valueType, state, err := readBCDElementData(view, guid, elementID)
	if err != nil || state != bcdElementPresent {
		return nil, state, err
	}
	if valueType != registryTypeMultiString {
		return nil, "unsupported", nil
	}
	values, err := decodeBCDGUIDMultiString(data)
	if err != nil {
		return nil, "invalid", err
	}
	return values, bcdElementPresent, nil
}

func normalizeBCDGUID(value string) (string, string, error) {
	value = strings.TrimSpace(value)
	if len(value) == 38 && value[0] == '{' && value[37] == '}' {
		value = value[1:37]
	}
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return "", "invalid", errors.New("BCD object reference is not a GUID")
	}
	hexValue := strings.ReplaceAll(value, "-", "")
	if len(hexValue) != 32 {
		return "", "invalid", errors.New("BCD object reference is not a GUID")
	}
	for _, character := range hexValue {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')) {
			return "", "invalid", errors.New("BCD object reference is not a GUID")
		}
	}
	return "{" + strings.ToLower(value) + "}", bcdElementPresent, nil
}

func decodeBCDGUIDMultiString(data []byte) ([]string, error) {
	if len(data) < 4 || len(data)%2 != 0 || len(data)/2 > maxBCDElementUnits {
		return nil, errors.New("BCD object list UTF-16 length invalid")
	}
	units := make([]uint16, len(data)/2)
	for index := range units {
		units[index] = binary.LittleEndian.Uint16(data[index*2 : index*2+2])
	}
	if !validRegistryUTF16(units) || units[len(units)-1] != 0 || units[len(units)-2] != 0 {
		return nil, errors.New("BCD object list is not a terminated REG_MULTI_SZ")
	}
	if units[0] == 0 {
		return []string{}, nil
	}
	limit := len(units) - 1
	values := make([]string, 0, min(len(units)/38, maxBCDBootEntries+1))
	start := 0
	for index := 0; index < limit; index++ {
		if units[index] != 0 {
			continue
		}
		if index == start {
			if index != limit-1 {
				return nil, errors.New("BCD object list contains an empty interior entry")
			}
			break
		}
		entry := string(utf16.Decode(units[start:index]))
		guid, state, err := normalizeBCDGUID(entry)
		if err != nil || state != bcdElementPresent {
			return nil, errors.New("BCD object list contains an invalid GUID")
		}
		values = append(values, guid)
		if len(values) > maxBCDBootEntries {
			return nil, errors.New("BCD object list exceeds the configured reference limit")
		}
		start = index + 1
	}
	if start < limit {
		return nil, errors.New("BCD object list has an unterminated entry")
	}
	return values, nil
}

// ValidateBCDBootConfigurationReport protects the typed desktop/report boundary.
func ValidateBCDBootConfigurationReport(report BCDBootConfigurationReport) error {
	switch report.Status {
	case BCDBootConfigurationAvailable, BCDBootConfigurationPartial, BCDBootConfigurationUnsupported, BCDBootConfigurationUnavailable:
	default:
		return errors.New("invalid BCD configuration status")
	}
	if report.SchemaVersion != BCDBootConfigurationSchemaVersion ||
		report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked ||
		len(report.DisplayOrder) > maxBCDBootEntries || len(report.Entries) > maxBCDBootEntries ||
		len(report.Warnings) > 16 || report.ScopeNote == "" {
		return errors.New("BCD configuration report violates bounded read-only invariants")
	}
	if _, _, err := normalizeBCDGUID(report.BootManager.ID); err != nil || report.BootManager.ID != bcdBootManagerGUID {
		return errors.New("BCD configuration report has an invalid Boot Manager identifier")
	}
	if report.BootManager.State != BCDObjectAvailable && report.BootManager.State != BCDObjectMissing && report.BootManager.State != BCDObjectPartial {
		return errors.New("BCD configuration report has an invalid Boot Manager state")
	}
	if report.BootManager.Description != "" && len(report.BootManager.Description) > 256 ||
		report.BootManager.ApplicationPath != "" && len(report.BootManager.ApplicationPath) > 256 {
		return errors.New("BCD Boot Manager string exceeds the output bound")
	}
	if report.BootManager.ObjectType != nil && *report.BootManager.ObjectType == 0 {
		return errors.New("BCD Boot Manager object type is invalid")
	}
	if err := validateBCDBootDeviceReference(report.BootManager.Device, bcdElementDevice); err != nil {
		return err
	}
	if err := validateBCDBootDeviceReference(report.BootManager.OSDevice, bcdElementOSDevice); err != nil {
		return err
	}
	if report.DefaultObjectGUID != "" {
		if _, _, err := normalizeBCDGUID(report.DefaultObjectGUID); err != nil {
			return errors.New("BCD default object identifier is invalid")
		}
	}
	for _, guid := range report.DisplayOrder {
		if _, _, err := normalizeBCDGUID(guid); err != nil {
			return errors.New("BCD display order contains an invalid identifier")
		}
	}
	for _, entry := range report.Entries {
		if _, _, err := normalizeBCDGUID(entry.ID); err != nil ||
			(entry.State != BCDObjectAvailable && entry.State != BCDObjectMissing && entry.State != BCDObjectPartial) ||
			entry.Description != "" && len(entry.Description) > 256 ||
			entry.ApplicationPath != "" && len(entry.ApplicationPath) > 256 {
			return errors.New("BCD entry metadata violates the output contract")
		}
		if err := validateBCDBootDeviceReference(entry.Device, bcdElementDevice); err != nil {
			return err
		}
		if err := validateBCDBootDeviceReference(entry.OSDevice, bcdElementOSDevice); err != nil {
			return err
		}
	}
	for _, warning := range report.Warnings {
		if warning.Code == "" || warning.Message == "" || len(warning.Message) > 512 {
			return errors.New("BCD configuration warning is invalid")
		}
	}
	return nil
}

func (report *BCDBootConfigurationReport) addBCDBootWarning(code, message string) {
	if report == nil || len(report.Warnings) >= 16 {
		return
	}
	for _, existing := range report.Warnings {
		if existing.Code == code {
			return
		}
	}
	if len(message) > 512 {
		message = message[:512]
	}
	report.Warnings = append(report.Warnings, BCDBootConfigurationWarning{Code: code, Message: message})
}

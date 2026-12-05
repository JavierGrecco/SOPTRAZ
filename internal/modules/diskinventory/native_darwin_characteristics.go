//go:build darwin

package diskinventory

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

const (
	darwinIOKitDeviceCharacteristicsKey   = "Device Characteristics"
	darwinIOKitProtocolCharacteristicsKey = "Protocol Characteristics"
	darwinIOKitVendorNameKey              = "Vendor Name"
	darwinIOKitProductNameKey             = "Product Name"
	darwinIOKitProductRevisionKey         = "Product Revision Level"
	darwinIOKitSerialNumberKey            = "Serial Number"
	darwinIOKitNVMeSMARTCapableKey        = "NVMe SMART Capable"
	darwinIOKitNamespaceIDKey             = "NamespaceID"
	darwinIOKitPhysicalInterconnectKey    = "Physical Interconnect"
	darwinIOKitInterconnectLocationKey    = "Physical Interconnect Location"
)

// darwinIOKitStringField distinguishes a missing dictionary key from a
// present value with an unexpected CF type or an incomplete UTF-8 conversion.
// Value is kept in-process only; callers must never write device identifiers
// or private device metadata to diagnostic logs or unredacted reports.
type darwinIOKitStringField struct {
	Present bool
	Valid   bool
	Value   string `json:"-"`
}

// String and GoString redact the raw field value by default so future
// fmt.Printf/fmt.Sprintf debug statements cannot emit private device data.
func (field darwinIOKitStringField) String() string {
	return fmt.Sprintf("darwinIOKitStringField{Present:%t, Valid:%t, Value:<redacted>}", field.Present, field.Valid)
}

func (field darwinIOKitStringField) GoString() string {
	return field.String()
}

type darwinIOKitDeviceCharacteristics struct {
	Present              bool
	IsDictionary         bool
	VendorName           darwinIOKitStringField
	ProductName          darwinIOKitStringField
	ProductRevisionLevel darwinIOKitStringField
	SerialNumber         darwinIOKitStringField
}

type darwinIOKitProtocolCharacteristics struct {
	Present                      bool
	IsDictionary                 bool
	PhysicalInterconnect         darwinIOKitStringField
	PhysicalInterconnectLocation darwinIOKitStringField
}

type darwinIOKitEUI64Field struct {
	Present bool
	Valid   bool
	Value   uint64 `json:"-"`
}

type darwinIOKitBooleanField struct {
	Present bool
	Valid   bool
	Value   bool `json:"-"`
}

type darwinIOKitNumberField struct {
	Present bool
	Valid   bool
	Value   uint64 `json:"-"`
}

func (field darwinIOKitNumberField) String() string {
	return fmt.Sprintf("darwinIOKitNumberField{Present:%t, Valid:%t, Value:<redacted>}", field.Present, field.Valid)
}

func (field darwinIOKitNumberField) GoString() string {
	return field.String()
}

// darwinIOKitMediaProperties stores direct IOMedia values in-process only.
// UUID is the optional UUID of this IOMedia object, not a transport or namespace ID.
type darwinIOKitMediaProperties struct {
	BSDName darwinIOKitStringField
	Content darwinIOKitStringField
	UUID    darwinIOKitStringField
	Whole   darwinIOKitBooleanField
	Size    darwinIOKitNumberField
}

// String and GoString prevent a device GUID from appearing in future debug output.
func (field darwinIOKitEUI64Field) String() string {
	return fmt.Sprintf("darwinIOKitEUI64Field{Present:%t, Valid:%t, Value:<redacted>}", field.Present, field.Valid)
}

func (field darwinIOKitEUI64Field) GoString() string {
	return field.String()
}

type darwinIOKitStorageCharacteristics struct {
	Device           darwinIOKitDeviceCharacteristics
	Protocol         darwinIOKitProtocolCharacteristics
	DeviceGUID       darwinIOKitEUI64Field
	NVMeSMARTCapable darwinIOKitBooleanField
	NamespaceID      darwinIOKitNumberField
}

// darwinIOKitStorageCharacteristicsSummary intentionally contains only safe
// availability/validity signals. Never add raw identifier or vendor/model values here.
type darwinIOKitStorageCharacteristicsSummary struct {
	DevicePropertyPresent       bool
	DeviceDictionaryValid       bool
	VendorNamePresent           bool
	VendorNameValid             bool
	ProductNamePresent          bool
	ProductNameValid            bool
	ProductRevisionPresent      bool
	ProductRevisionValid        bool
	SerialNumberPresent         bool
	SerialNumberValid           bool
	SerialFingerprintAvailable  bool
	DeviceGUIDPresent           bool
	DeviceGUIDValid             bool
	EUIFingerprintAvailable     bool
	NVMeSMARTCapablePresent     bool
	NVMeSMARTCapableValid       bool
	NVMeSMARTCapableValue       bool
	NamespaceIDPresent          bool
	NamespaceIDValid            bool
	ProtocolPropertyPresent     bool
	ProtocolDictionaryValid     bool
	PhysicalInterconnectPresent bool
	PhysicalInterconnectValid   bool
	InterconnectLocationPresent bool
	InterconnectLocationValid   bool
	VirtualInterface            bool
}

func summarizeDarwinIOKitStorageCharacteristics(
	characteristics darwinIOKitStorageCharacteristics,
) darwinIOKitStorageCharacteristicsSummary {
	device := characteristics.Device
	protocol := characteristics.Protocol
	summary := darwinIOKitStorageCharacteristicsSummary{
		DevicePropertyPresent:       device.Present,
		DeviceDictionaryValid:       device.Present && device.IsDictionary,
		VendorNamePresent:           device.VendorName.Present,
		VendorNameValid:             device.VendorName.Present && device.VendorName.Valid,
		ProductNamePresent:          device.ProductName.Present,
		ProductNameValid:            device.ProductName.Present && device.ProductName.Valid,
		ProductRevisionPresent:      device.ProductRevisionLevel.Present,
		ProductRevisionValid:        device.ProductRevisionLevel.Present && device.ProductRevisionLevel.Valid,
		SerialNumberPresent:         device.SerialNumber.Present,
		SerialNumberValid:           device.SerialNumber.Present && device.SerialNumber.Valid,
		DeviceGUIDPresent:           characteristics.DeviceGUID.Present,
		DeviceGUIDValid:             characteristics.DeviceGUID.Present && characteristics.DeviceGUID.Valid,
		NVMeSMARTCapablePresent:     characteristics.NVMeSMARTCapable.Present,
		NVMeSMARTCapableValid:       characteristics.NVMeSMARTCapable.Present && characteristics.NVMeSMARTCapable.Valid,
		NVMeSMARTCapableValue:       characteristics.NVMeSMARTCapable.Present && characteristics.NVMeSMARTCapable.Valid && characteristics.NVMeSMARTCapable.Value,
		NamespaceIDPresent:          characteristics.NamespaceID.Present,
		NamespaceIDValid:            characteristics.NamespaceID.Present && characteristics.NamespaceID.Valid,
		ProtocolPropertyPresent:     protocol.Present,
		ProtocolDictionaryValid:     protocol.Present && protocol.IsDictionary,
		PhysicalInterconnectPresent: protocol.PhysicalInterconnect.Present,
		PhysicalInterconnectValid:   protocol.PhysicalInterconnect.Present && protocol.PhysicalInterconnect.Valid,
		InterconnectLocationPresent: protocol.PhysicalInterconnectLocation.Present,
		InterconnectLocationValid:   protocol.PhysicalInterconnectLocation.Present && protocol.PhysicalInterconnectLocation.Valid,
	}
	if summary.SerialNumberValid && summary.VendorNameValid && summary.ProductNameValid {
		_, summary.SerialFingerprintAvailable = fingerprintPhysicalIdentity(
			"serial",
			device.SerialNumber.Value,
			device.VendorName.Value,
			device.ProductName.Value,
		)
	}
	if summary.DeviceGUIDValid && characteristics.DeviceGUID.Value != 0 &&
		characteristics.DeviceGUID.Value != ^uint64(0) {
		_, summary.EUIFingerprintAvailable = fingerprintPhysicalIdentity(
			"eui",
			fmt.Sprintf("%016x", characteristics.DeviceGUID.Value),
			"",
			"",
		)
	}
	if summary.PhysicalInterconnectValid {
		summary.VirtualInterface = strings.EqualFold(
			strings.TrimSpace(protocol.PhysicalInterconnect.Value),
			"Virtual Interface",
		)
	}
	return summary
}

// StorageCharacteristics reads the two dictionaries documented by
// IOStorageFamily from one IORegistry object. Missing dictionaries are normal
// for unrelated classes; present dictionaries or fields with unexpected CF
// types are reported as invalid, never coerced into identity material.
func (api *darwinStorageAPI) StorageCharacteristics(entry uint32) (darwinIOKitStorageCharacteristics, error) {
	if entry == 0 {
		return darwinIOKitStorageCharacteristics{}, errors.New("IOKit storage characteristics require a valid registry object")
	}
	deviceValues, devicePresent, deviceDictionary, err := api.readStringDictionaryProperty(
		entry,
		darwinIOKitDeviceCharacteristicsKey,
		[]string{
			darwinIOKitVendorNameKey,
			darwinIOKitProductNameKey,
			darwinIOKitProductRevisionKey,
			darwinIOKitSerialNumberKey,
		},
	)
	if err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}
	deviceGUID, err := api.DeviceGUID(entry)
	if err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}
	nvmeSMARTCapable, err := api.readBooleanProperty(entry, darwinIOKitNVMeSMARTCapableKey)
	if err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}
	namespaceID, err := api.optionalNumberProperty(entry, darwinIOKitNamespaceIDKey)
	if err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}
	protocolValues, protocolPresent, protocolDictionary, err := api.readStringDictionaryProperty(
		entry,
		darwinIOKitProtocolCharacteristicsKey,
		[]string{
			darwinIOKitPhysicalInterconnectKey,
			darwinIOKitInterconnectLocationKey,
		},
	)
	if err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}

	return darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present:              devicePresent,
			IsDictionary:         deviceDictionary,
			VendorName:           deviceValues[darwinIOKitVendorNameKey],
			ProductName:          deviceValues[darwinIOKitProductNameKey],
			ProductRevisionLevel: deviceValues[darwinIOKitProductRevisionKey],
			SerialNumber:         deviceValues[darwinIOKitSerialNumberKey],
		},
		Protocol: darwinIOKitProtocolCharacteristics{
			Present:                      protocolPresent,
			IsDictionary:                 protocolDictionary,
			PhysicalInterconnect:         protocolValues[darwinIOKitPhysicalInterconnectKey],
			PhysicalInterconnectLocation: protocolValues[darwinIOKitInterconnectLocationKey],
		},
		DeviceGUID:       deviceGUID,
		NVMeSMARTCapable: nvmeSMARTCapable,
		NamespaceID:      namespaceID,
	}, nil
}

// DeviceGUID mirrors the public Disk Arbitration lookup: start at the
// IOBlockStorageDevice and search parent entries recursively in IOService for
// "GUID". Apple documents this value as an IEEE EUI-64 and exports it as 8
// network-order bytes. We accept it only as a typed CFNumber converted to SInt64;
// absence and malformed values remain distinct. The raw number is never logged.
func (api *darwinStorageAPI) DeviceGUID(entry uint32) (darwinIOKitEUI64Field, error) {
	if entry == 0 || api.registrySearchCFProp == nil || api.cfNumberGetTypeID == nil ||
		api.cfNumberGetValue == nil || api.cfGetTypeID == nil || api.cfRelease == nil {
		return darwinIOKitEUI64Field{}, errors.New("IOKit device GUID APIs are unavailable")
	}
	key, err := api.createCFString("GUID")
	if err != nil {
		return darwinIOKitEUI64Field{}, err
	}
	defer api.cfRelease(key)

	plane := []byte("IOService\x00")
	property := api.registrySearchCFProp(entry, &plane[0], key, 0, 0x03)
	runtime.KeepAlive(plane)
	if property == 0 {
		return darwinIOKitEUI64Field{}, nil
	}
	defer api.cfRelease(property)

	field := darwinIOKitEUI64Field{Present: true}
	numberTypeID := api.cfNumberGetTypeID()
	if numberTypeID == 0 || api.cfGetTypeID(property) != numberTypeID {
		return field, nil
	}
	var value int64
	if api.cfNumberGetValue(property, 4, &value) == 0 { // kCFNumberSInt64Type
		return field, nil
	}
	field.Valid = true
	field.Value = uint64(value)
	return field, nil
}

func (api *darwinStorageAPI) readBooleanProperty(entry uint32, propertyName string) (darwinIOKitBooleanField, error) {
	if entry == 0 || propertyName == "" || api.registryCreateCFProp == nil ||
		api.cfStringCreate == nil || api.cfRelease == nil || api.cfGetTypeID == nil ||
		api.cfBooleanGetTypeID == nil || api.cfBooleanGetValue == nil ||
		api.cfNumberGetTypeID == nil || api.cfNumberGetValue == nil ||
		api.cfStringGetTypeID == nil || api.cfStringGetCString == nil {
		return darwinIOKitBooleanField{}, errors.New("Core Foundation typed capability-property APIs are unavailable")
	}
	key, err := api.createCFString(propertyName)
	if err != nil {
		return darwinIOKitBooleanField{}, err
	}
	defer api.cfRelease(key)
	property := api.registryCreateCFProp(entry, key, 0, 0)
	if property == 0 {
		return darwinIOKitBooleanField{}, nil
	}
	defer api.cfRelease(property)

	field := darwinIOKitBooleanField{Present: true}
	switch valueType := api.cfGetTypeID(property); valueType {
	case api.cfBooleanGetTypeID():
		field.Valid = true
		field.Value = api.cfBooleanGetValue(property) != 0
	case api.cfNumberGetTypeID():
		var number int64
		if api.cfNumberGetValue(property, 4, &number) != 0 { // kCFNumberSInt64Type
			field.Valid = true
			field.Value = number != 0
		}
	case api.cfStringGetTypeID():
		value, valid := api.stringValue(property)
		if valid {
			field.Value, field.Valid = parseDarwinNVMeSMARTCapabilityString(value)
		}
	}
	return field, nil
}

// parseDarwinNVMeSMARTCapabilityString accepts only explicit boolean tokens.
// Unknown strings remain invalid instead of being treated as truthy.
func parseDarwinNVMeSMARTCapabilityString(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes", "1":
		return true, true
	case "false", "no", "0":
		return false, true
	default:
		return false, false
	}
}

func (api *darwinStorageAPI) readStringDictionaryProperty(
	entry uint32,
	propertyName string,
	fieldNames []string,
) (map[string]darwinIOKitStringField, bool, bool, error) {
	values := make(map[string]darwinIOKitStringField, len(fieldNames))
	if entry == 0 || propertyName == "" || api.registryCreateCFProp == nil ||
		api.cfStringCreate == nil || api.cfRelease == nil ||
		api.cfDictionaryGetTypeID == nil || api.cfDictionaryGetValue == nil ||
		api.cfGetTypeID == nil || api.cfStringGetTypeID == nil ||
		api.cfStringGetCString == nil {
		return values, false, false, errors.New("Core Foundation dictionary APIs are unavailable")
	}

	propertyKey, err := api.createCFString(propertyName)
	if err != nil {
		return values, false, false, err
	}
	defer api.cfRelease(propertyKey)

	property := api.registryCreateCFProp(entry, propertyKey, 0, 0)
	runtime.KeepAlive(propertyName)
	if property == 0 {
		return values, false, false, nil
	}
	defer api.cfRelease(property)

	dictionaryTypeID := api.cfDictionaryGetTypeID()
	if dictionaryTypeID == 0 || api.cfGetTypeID(property) != dictionaryTypeID {
		return values, true, false, nil
	}
	stringTypeID := api.cfStringGetTypeID()
	if stringTypeID == 0 {
		return values, true, true, errors.New("Core Foundation CFString type ID is unavailable")
	}

	for _, fieldName := range fieldNames {
		fieldKey, keyErr := api.createCFString(fieldName)
		if keyErr != nil {
			return values, true, true, keyErr
		}
		value := api.cfDictionaryGetValue(property, fieldKey)
		api.cfRelease(fieldKey)
		if value == 0 {
			continue
		}

		field := darwinIOKitStringField{Present: true}
		if api.cfGetTypeID(value) == stringTypeID {
			field.Value, field.Valid = api.stringValue(value)
		}
		values[fieldName] = field
	}
	return values, true, true, nil
}

func (api *darwinStorageAPI) createCFString(value string) (uintptr, error) {
	if value == "" || len(value) > maxPhysicalIdentityComponentBytes || api.cfStringCreate == nil {
		return 0, errors.New("Core Foundation cannot create an empty, overlong or unavailable string key")
	}
	bytes := make([]byte, maxPhysicalIdentityComponentBytes+1)
	copy(bytes, value)
	key := api.cfStringCreate(0, &bytes[0], darwinCFStringEncodingUTF8)
	runtime.KeepAlive(bytes)
	if key == 0 {
		return 0, fmt.Errorf("Core Foundation could not create string key %q", value)
	}
	return key, nil
}

// stringValue reads a borrowed CFString value. It deliberately does not
// release the reference: CFDictionaryGetValue returns a non-owned pointer.
// Conversion is bounded to the same maximum component length accepted by the
// shared physical identity normalizer.
func (api *darwinStorageAPI) stringValue(value uintptr) (string, bool) {
	if value == 0 || api.cfStringGetCString == nil {
		return "", false
	}
	buffer := make([]byte, maxPhysicalIdentityComponentBytes+1)
	if api.cfStringGetCString(value, &buffer[0], int64(len(buffer)), darwinCFStringEncodingUTF8) == 0 {
		return "", false
	}
	runtime.KeepAlive(buffer)
	terminator := strings.IndexByte(string(buffer), 0)
	if terminator < 0 {
		return "", false
	}
	return string(buffer[:terminator]), true
}

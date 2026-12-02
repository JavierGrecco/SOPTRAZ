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
	darwinIOKitPhysicalInterconnectKey    = "Physical Interconnect"
	darwinIOKitInterconnectLocationKey    = "Physical Interconnect Location"
)

// darwinIOKitStringField distinguishes a missing dictionary key from a
// present value with an unexpected CF type or an incomplete UTF-8 conversion.
// Value is kept in-process only; callers must never write serial/vendor/model
// values to diagnostic logs or unredacted reports.
type darwinIOKitStringField struct {
	Present bool
	Valid   bool
	Value   string
}

// String and GoString redact the raw field value by default so a future
// fmt.Printf/fmt.Sprintf debug statement cannot accidentally emit device serials.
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

type darwinIOKitStorageCharacteristics struct {
	Device   darwinIOKitDeviceCharacteristics
	Protocol darwinIOKitProtocolCharacteristics
}

// darwinIOKitStorageCharacteristicsSummary intentionally contains only safe
// availability/validity signals. Never add raw identifier or vendor/model values here.
type darwinIOKitStorageCharacteristicsSummary struct {
	DevicePropertyPresent        bool
	DeviceDictionaryValid        bool
	VendorNamePresent            bool
	VendorNameValid              bool
	ProductNamePresent           bool
	ProductNameValid             bool
	ProductRevisionPresent       bool
	ProductRevisionValid         bool
	SerialNumberPresent          bool
	SerialNumberValid            bool
	SerialFingerprintAvailable   bool
	ProtocolPropertyPresent      bool
	ProtocolDictionaryValid      bool
	PhysicalInterconnectPresent  bool
	PhysicalInterconnectValid    bool
	InterconnectLocationPresent  bool
	InterconnectLocationValid    bool
	VirtualInterface             bool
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
	}, nil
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

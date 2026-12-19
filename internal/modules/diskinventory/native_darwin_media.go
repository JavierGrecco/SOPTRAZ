//go:build darwin

package diskinventory

import (
	"errors"
	"runtime"
)

const darwinIOKitMediaUUIDKey = "UUID"

// MediaProperties reads direct IOMedia properties. Missing keys remain absent;
// unexpected CF types and failed conversions remain present-but-invalid.
func (api *darwinStorageAPI) MediaProperties(entry uint32) (darwinIOKitMediaProperties, error) {
	if entry == 0 {
		return darwinIOKitMediaProperties{}, errors.New("IOMedia properties require a valid registry object")
	}
	bsdName, err := api.optionalStringProperty(entry, "BSD Name")
	if err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	content, err := api.optionalStringProperty(entry, "Content")
	if err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	mediaUUID, err := api.optionalStringProperty(entry, darwinIOKitMediaUUIDKey)
	if err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	whole, err := api.optionalBooleanProperty(entry, "Whole")
	if err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	size, err := api.optionalNumberProperty(entry, "Size")
	if err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	return darwinIOKitMediaProperties{
		BSDName: bsdName, Content: content, UUID: mediaUUID, Whole: whole, Size: size,
	}, nil
}

func (api *darwinStorageAPI) optionalStringProperty(entry uint32, name string) (darwinIOKitStringField, error) {
	field := darwinIOKitStringField{}
	if api.registryCreateCFProp == nil || api.cfGetTypeID == nil || api.cfStringGetTypeID == nil || api.cfRelease == nil {
		return field, errors.New("Core Foundation string-property APIs are unavailable")
	}
	key, err := api.createCFString(name)
	if err != nil {
		return field, err
	}
	defer api.cfRelease(key)
	property := api.registryCreateCFProp(entry, key, 0, 0)
	if property == 0 {
		return field, nil
	}
	defer api.cfRelease(property)
	field.Present = true
	stringTypeID := api.cfStringGetTypeID()
	if stringTypeID == 0 || api.cfGetTypeID(property) != stringTypeID {
		return field, nil
	}
	value, converted := api.stringValue(property)
	if !converted || value == "" {
		return field, nil
	}
	field.Valid, field.Value = true, value
	return field, nil
}

func (api *darwinStorageAPI) optionalBooleanProperty(entry uint32, name string) (darwinIOKitBooleanField, error) {
	field := darwinIOKitBooleanField{}
	if api.registryCreateCFProp == nil || api.cfGetTypeID == nil || api.cfBooleanGetTypeID == nil ||
		api.cfBooleanGetValue == nil || api.cfRelease == nil {
		return field, errors.New("Core Foundation boolean-property APIs are unavailable")
	}
	key, err := api.createCFString(name)
	if err != nil {
		return field, err
	}
	defer api.cfRelease(key)
	property := api.registryCreateCFProp(entry, key, 0, 0)
	if property == 0 {
		return field, nil
	}
	defer api.cfRelease(property)
	field.Present = true
	booleanTypeID := api.cfBooleanGetTypeID()
	if booleanTypeID == 0 || api.cfGetTypeID(property) != booleanTypeID {
		return field, nil
	}
	field.Value = api.cfBooleanGetValue(property) != 0
	field.Valid = true
	return field, nil
}

func (api *darwinStorageAPI) optionalNumberProperty(entry uint32, name string) (darwinIOKitNumberField, error) {
	field := darwinIOKitNumberField{}
	if api.registryCreateCFProp == nil || api.cfGetTypeID == nil || api.cfNumberGetTypeID == nil ||
		api.cfNumberGetValue == nil || api.cfRelease == nil {
		return field, errors.New("Core Foundation number-property APIs are unavailable")
	}
	key, err := api.createCFString(name)
	if err != nil {
		return field, err
	}
	defer api.cfRelease(key)
	property := api.registryCreateCFProp(entry, key, 0, 0)
	if property == 0 {
		return field, nil
	}
	defer api.cfRelease(property)
	field.Present = true
	numberTypeID := api.cfNumberGetTypeID()
	if numberTypeID == 0 || api.cfGetTypeID(property) != numberTypeID {
		return field, nil
	}
	var value int64
	if api.cfNumberGetValue(property, 4, &value) == 0 || value < 0 { // kCFNumberSInt64Type
		return field, nil
	}
	runtime.KeepAlive(&value)
	field.Value, field.Valid = uint64(value), true
	return field, nil
}

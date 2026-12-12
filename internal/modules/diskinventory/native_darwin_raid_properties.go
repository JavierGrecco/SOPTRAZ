//go:build darwin

package diskinventory

import (
	"errors"
	"fmt"
	"strings"
)

const (
	darwinAppleRAIDMemberUUIDKey   = "AppleRAID-MemberUUID"
	darwinAppleRAIDSetUUIDKey      = "AppleRAID-SetUUID"
	darwinAppleRAIDMembersKey      = "AppleRAID-Members"
	darwinAppleRAIDMemberStatusKey = "AppleRAID-MemberStatus"
	darwinAppleRAIDMissingUUID     = "FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF"
	darwinAppleRAIDDeletedUUID     = "00000000-0000-0000-0000-000000000000"
)

type darwinIOKitStringArrayField struct {
	Present bool
	Valid   bool
	Values  []string `json:"-"`
}

func (field darwinIOKitStringArrayField) String() string {
	return fmt.Sprintf("darwinIOKitStringArrayField{Present:%t, Valid:%t, Count:%d, Values:<redacted>}", field.Present, field.Valid, len(field.Values))
}

func (field darwinIOKitStringArrayField) GoString() string {
	return field.String()
}

type darwinIOKitRAIDProperties struct {
	MemberUUID          darwinIOKitStringField
	SetUUID             darwinIOKitStringField
	MemberStatus        darwinIOKitStringField
	ExpectedMemberUUIDs darwinIOKitStringArrayField
}

func (props darwinIOKitRAIDProperties) String() string {
	return fmt.Sprintf(
		"darwinIOKitRAIDProperties{MemberUUID:%s, SetUUID:%s, MemberStatus:%s, ExpectedMemberUUIDs:%s}",
		props.MemberUUID, props.SetUUID, props.MemberStatus, props.ExpectedMemberUUIDs,
	)
}

func (props darwinIOKitRAIDProperties) GoString() string {
	return props.String()
}

func isDarwinAppleRAIDServiceClass(class string) bool {
	switch class {
	case "AppleRAIDMember", "AppleRAIDSet", "AppleRAIDConcatSet",
		"AppleRAIDMirrorSet", "AppleRAIDStripeSet", "AppleLVMGroup":
		return true
	default:
		return false
	}
}

func isDarwinAppleRAIDSetClass(class string) bool {
	switch class {
	case "AppleRAIDSet", "AppleRAIDConcatSet", "AppleRAIDMirrorSet",
		"AppleRAIDStripeSet", "AppleLVMGroup":
		return true
	default:
		return false
	}
}

// RAIDProperties reads published IORegistry properties only. It does not open
// AppleRAIDUserClient, query the controller or alter storage state.
func (api *darwinStorageAPI) RAIDProperties(entry uint32, class string) (darwinIOKitRAIDProperties, error) {
	if entry == 0 {
		return darwinIOKitRAIDProperties{}, errors.New("AppleRAID properties require a valid registry object")
	}
	memberUUID, err := api.optionalStringProperty(entry, darwinAppleRAIDMemberUUIDKey)
	if err != nil {
		return darwinIOKitRAIDProperties{}, err
	}
	setUUID, err := api.optionalStringProperty(entry, darwinAppleRAIDSetUUIDKey)
	if err != nil {
		return darwinIOKitRAIDProperties{}, err
	}
	memberStatus, err := api.optionalStringProperty(entry, darwinAppleRAIDMemberStatusKey)
	if err != nil {
		return darwinIOKitRAIDProperties{}, err
	}
	expectedMembers := darwinIOKitStringArrayField{}
	if isDarwinAppleRAIDSetClass(class) {
		expectedMembers, err = api.optionalStringArrayProperty(entry, darwinAppleRAIDMembersKey)
		if err != nil {
			return darwinIOKitRAIDProperties{}, err
		}
	}
	return darwinIOKitRAIDProperties{
		MemberUUID:          memberUUID,
		SetUUID:             setUUID,
		MemberStatus:        memberStatus,
		ExpectedMemberUUIDs: expectedMembers,
	}, nil
}

func (api *darwinStorageAPI) optionalStringArrayProperty(entry uint32, name string) (darwinIOKitStringArrayField, error) {
	field := darwinIOKitStringArrayField{}
	if entry == 0 || name == "" || api.registryCreateCFProp == nil ||
		api.cfGetTypeID == nil || api.cfArrayGetTypeID == nil ||
		api.cfArrayGetCount == nil || api.cfArrayGetValueAtIndex == nil ||
		api.cfStringGetTypeID == nil || api.cfRelease == nil {
		return field, errors.New("Core Foundation string-array property APIs are unavailable")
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
	arrayTypeID := api.cfArrayGetTypeID()
	stringTypeID := api.cfStringGetTypeID()
	if arrayTypeID == 0 || stringTypeID == 0 || api.cfGetTypeID(property) != arrayTypeID {
		return field, nil
	}
	count := api.cfArrayGetCount(property)
	if count < 0 || count > int64(maxDarwinRegistryNodes) {
		return field, nil
	}
	values := make([]string, 0, int(count))
	for index := int64(0); index < count; index++ {
		value := api.cfArrayGetValueAtIndex(property, index)
		if value == 0 || api.cfGetTypeID(value) != stringTypeID {
			return field, nil
		}
		text, valid := api.stringValue(value)
		if !valid || strings.TrimSpace(text) == "" || strings.ContainsRune(text, '\x00') {
			return field, nil
		}
		values = append(values, text)
	}
	field.Valid = true
	field.Values = values
	return field, nil
}

func validDarwinAppleRAIDMemberUUID(value string) bool {
	normalized := strings.TrimSpace(value)
	if len(normalized) != 36 ||
		strings.EqualFold(normalized, darwinAppleRAIDMissingUUID) ||
		strings.EqualFold(normalized, darwinAppleRAIDDeletedUUID) {
		return false
	}
	for index, char := range normalized {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') ||
			(char >= 'a' && char <= 'f') ||
			(char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

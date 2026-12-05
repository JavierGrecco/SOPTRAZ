package diskinventory

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxPhysicalIdentityComponentBytes = 1024

// fingerprintPhysicalIdentity applies the one canonical SOPTRAZ identity
// scheme for all native storage adapters. Values must already be normalized
// by the platform adapter; raw hardware identifiers never leave this package.
func fingerprintPhysicalIdentity(kind, value, vendor, model string) (string, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	value = normalizeIdentityComponent(value)
	vendor = normalizeIdentityComponent(vendor)
	model = normalizeIdentityComponent(model)

	switch kind {
	case "wwid", "wwn", "nguid", "eui", "serial", "vpd83":
	default:
		return "", false
	}
	if value == "" {
		return "", false
	}
	if kind == "serial" && (vendor == "" || model == "") {
		return "", false
	}

	material := kind + "\x00"
	if kind == "serial" {
		material += vendor + "\x00" + model + "\x00"
	}
	material += value

	digest := sha256.Sum256([]byte("soptraz.physical-disk.v1\x00" + material))
	return "sha256:" + hex.EncodeToString(digest[:]), true
}

func isPlaceholderIdentity(value string) bool {
	switch value {
	case "unknown", "none", "null", "n/a", "na", "not available",
		"not specified", "not set", "default", "no serial",
		"to be filled by o.e.m.", "to be filled by oem":
		return true
	}
	compact := strings.Map(func(character rune) rune {
		if character >= '0' && character <= '9' || character >= 'a' && character <= 'f' {
			return character
		}
		return -1
	}, strings.TrimPrefix(value, "0x"))
	return compact != "" && strings.Trim(compact, "0") == ""
}

func normalizeIdentityComponent(value string) string {
	if value == "" || len(value) > maxPhysicalIdentityComponentBytes || !utf8.ValidString(value) {
		return ""
	}
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || isPlaceholderIdentity(value) {
		return ""
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return ""
		}
	}
	return value
}

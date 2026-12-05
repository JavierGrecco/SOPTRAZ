package diskinventory

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	ataIdentifyDeviceSize = 512
	nvmeIdentifyDataSize  = 4096
)

// storageIdentityEvidence is an in-memory, scope-labelled identity candidate.
// Value is deliberately excluded from JSON and redacted from default formatting.
type storageIdentityEvidence struct {
	Protocol string `json:"protocol"`
	Scope    string `json:"scope"`
	Kind     string `json:"kind"`
	Value    string `json:"-"`
}

func (e storageIdentityEvidence) String() string {
	return fmt.Sprintf(
		"storageIdentityEvidence{Protocol:%q, Scope:%q, Kind:%q, Value:<redacted>}",
		e.Protocol, e.Scope, e.Kind,
	)
}

func (e storageIdentityEvidence) GoString() string { return e.String() }

// physicalFingerprint accepts only an ATA device-scoped WWN. NVMe namespace
// identifiers and controller correlations must never be promoted to a
// PhysicalDevice stable_id by this helper.
func (e storageIdentityEvidence) physicalFingerprint() (string, bool) {
	if e.Protocol != "ATA" || e.Scope != "device" || e.Kind != "wwn" {
		return "", false
	}
	return fingerprintPhysicalIdentity("wwn", e.Value, "", "")
}

// parseATAIdentifyDevice extracts the device-level WWN from one ATA IDENTIFY
// DEVICE response. It follows the word-87 validity/support test used by
// smartmontools and keeps raw identity material inside this package.
func parseATAIdentifyDevice(data []byte) (storageIdentityEvidence, bool, error) {
	if len(data) != ataIdentifyDeviceSize {
		return storageIdentityEvidence{}, false, fmt.Errorf(
			"ATA IDENTIFY DEVICE data must be exactly %d bytes", ataIdentifyDeviceSize,
		)
	}

	word0 := binary.LittleEndian.Uint16(data[0:2])
	if word0 == 0 || (word0&0x8000 != 0 && word0 != 0x848a) {
		return storageIdentityEvidence{}, false, nil
	}

	word87 := binary.LittleEndian.Uint16(data[174:176])
	if word87&0xc100 != 0x4100 {
		return storageIdentityEvidence{}, false, nil
	}

	word108 := binary.LittleEndian.Uint16(data[216:218])
	word109 := binary.LittleEndian.Uint16(data[218:220])
	word110 := binary.LittleEndian.Uint16(data[220:222])
	word111 := binary.LittleEndian.Uint16(data[222:224])

	naa := word108 >> 12
	if naa == 0 || naa == 0x0f {
		return storageIdentityEvidence{}, false, nil
	}
	oui := uint64((word108&0x0fff)<<12) | uint64(word109>>4)
	unique := (uint64(word109&0x000f) << 32) |
		(uint64(word110) << 16) |
		uint64(word111)
	wwn := (uint64(naa) << 60) | (oui << 36) | unique
	if wwn == 0 || wwn == ^uint64(0) {
		return storageIdentityEvidence{}, false, nil
	}

	return storageIdentityEvidence{
		Protocol: "ATA",
		Scope:    "device",
		Kind:     "wwn",
		Value:    fmt.Sprintf("%016x", wwn),
	}, true, nil
}

// nvmeControllerIdentity contains controller-scoped Identify data. Serial and
// model are sensitive and therefore never serialized or printed by default.
type nvmeControllerIdentity struct {
	VendorID           uint16
	SubsystemVendorID  uint16
	IEEEOrganizationID uint32
	// MaximumValidNamespaceID is the Identify Controller NN field: the upper
	// bound of the valid NSID range, not the number of active namespaces.
	MaximumValidNamespaceID uint32
	SerialNumber            string `json:"-"`
	ModelNumber             string `json:"-"`
}

func (identity nvmeControllerIdentity) String() string {
	return fmt.Sprintf(
		"nvmeControllerIdentity{VendorID:0x%04x, SubsystemVendorID:0x%04x, IEEEOrganizationID:0x%06x, SerialNumber:<redacted>, ModelNumber:<redacted>}",
		identity.VendorID, identity.SubsystemVendorID, identity.IEEEOrganizationID,
	)
}

func (identity nvmeControllerIdentity) GoString() string { return identity.String() }

// parseNVMeIdentifyController parses the 4 KiB Identify Controller structure.
// The native macOS adapter calls GetIdentifyData with NSID=0 and this parser
// consumes that controller-scoped response only. It never parses Namespace
// Identify data or promotes controller fields to a physical-media identity.
func parseNVMeIdentifyController(data []byte) (nvmeControllerIdentity, error) {
	if len(data) != nvmeIdentifyDataSize {
		return nvmeControllerIdentity{}, fmt.Errorf(
			"NVMe Identify Controller data must be exactly %d bytes", nvmeIdentifyDataSize,
		)
	}
	return nvmeControllerIdentity{
		VendorID:                binary.LittleEndian.Uint16(data[0:2]),
		SubsystemVendorID:       binary.LittleEndian.Uint16(data[2:4]),
		SerialNumber:            parseNVMeASCIIField(data[4:24]),
		ModelNumber:             parseNVMeASCIIField(data[24:64]),
		IEEEOrganizationID:      uint32(data[73])<<16 | uint32(data[74])<<8 | uint32(data[75]),
		MaximumValidNamespaceID: binary.LittleEndian.Uint32(data[516:520]),
	}, nil
}

// controllerCorrelationFingerprint correlates namespaces reported by the
// same NVMe controller. It is intentionally in a separate hash domain and is
// not a physical-disk stable_id or proof that a controller is non-virtual.
func (identity nvmeControllerIdentity) controllerCorrelationFingerprint() (string, bool) {
	serial := normalizeIdentityComponent(identity.SerialNumber)
	model := normalizeIdentityComponent(identity.ModelNumber)
	if identity.VendorID == 0 || identity.VendorID == 0xffff || serial == "" || model == "" {
		return "", false
	}
	vendorContext := fmt.Sprintf(
		"vid:%04x/ssvid:%04x/oui:%06x",
		identity.VendorID, identity.SubsystemVendorID, identity.IEEEOrganizationID,
	)
	material := "soptraz.nvme.controller.v1\x00" +
		vendorContext + "\x00" + model + "\x00" + serial
	digest := sha256.Sum256([]byte(material))
	return "sha256:" + hex.EncodeToString(digest[:]), true
}

// nvmeNamespaceIdentifier is scoped to one NVMe namespace, not the controller
// or physical SSD. The raw identifier is never serialized or printed.
type nvmeNamespaceIdentifier struct {
	Kind  string `json:"kind"`
	Value string `json:"-"`
}

func (identity nvmeNamespaceIdentifier) String() string {
	return fmt.Sprintf("nvmeNamespaceIdentifier{Kind:%q, Value:<redacted>}", identity.Kind)
}

func (identity nvmeNamespaceIdentifier) GoString() string { return identity.String() }

func (identity nvmeNamespaceIdentifier) correlationFingerprint() (string, bool) {
	if identity.Kind != "nguid" && identity.Kind != "eui" {
		return "", false
	}
	expectedLength := 32
	if identity.Kind == "eui" {
		expectedLength = 16
	}
	value := strings.ToLower(strings.TrimSpace(identity.Value))
	if len(value) != expectedLength {
		return "", false
	}
	decoded, err := hex.DecodeString(value)
	if err != nil || allZeroBytes(decoded) {
		return "", false
	}
	digest := sha256.Sum256([]byte("soptraz.nvme.namespace.v1\x00" + identity.Kind + "\x00" + value))
	return "sha256:" + hex.EncodeToString(digest[:]), true
}

// parseNVMeIdentifyNamespace reads only the namespace-scoped NGUID and EUI-64
// fields from a 4 KiB Identify Namespace response. The bytes are big-endian
// identifiers. NGUID is preferred because it is 128 bits; EUI-64 is fallback.
// Neither value proves that two namespaces belong to different physical SSDs.
// parseNVMeIdentifyNamespaceResponse first checks fields that distinguish a
// plausible Identify Namespace structure from a 4 KiB buffer of another type.
// It is used only on native GetIdentifyData responses; the lower-level parser
// remains available for offline inspection of the identity fields alone.
func parseNVMeIdentifyNamespaceResponse(data []byte) (nvmeNamespaceIdentifier, bool, error) {
	if len(data) != nvmeIdentifyDataSize {
		return nvmeNamespaceIdentifier{}, false, fmt.Errorf(
			"NVMe Identify Namespace data must be exactly %d bytes", nvmeIdentifyDataSize,
		)
	}
	nsze := binary.LittleEndian.Uint64(data[0:8])
	ncap := binary.LittleEndian.Uint64(data[8:16])
	nuse := binary.LittleEndian.Uint64(data[16:24])
	nlbaf := data[25]
	lbaFormat := data[26] & 0x0f
	if nsze == 0 || ncap == 0 || ncap > nsze || nuse > ncap ||
		nlbaf > 63 || lbaFormat > nlbaf {
		return nvmeNamespaceIdentifier{}, false, fmt.Errorf(
			"NVMe Identify Namespace geometry or active LBA format is invalid",
		)
	}
	lbaFormatOffset := 128 + int(lbaFormat)*4
	lbaDataSizeExponent := data[lbaFormatOffset+2]
	if lbaDataSizeExponent == 0 || lbaDataSizeExponent > 63 {
		return nvmeNamespaceIdentifier{}, false, fmt.Errorf(
			"NVMe Identify Namespace active LBA data-size exponent is invalid",
		)
	}
	return parseNVMeIdentifyNamespace(data)
}

func parseNVMeIdentifyNamespace(data []byte) (nvmeNamespaceIdentifier, bool, error) {
	if len(data) != nvmeIdentifyDataSize {
		return nvmeNamespaceIdentifier{}, false, fmt.Errorf(
			"NVMe Identify Namespace data must be exactly %d bytes", nvmeIdentifyDataSize,
		)
	}
	nguid := data[104:120]
	if !allZeroBytes(nguid) {
		return nvmeNamespaceIdentifier{
			Kind:  "nguid",
			Value: hex.EncodeToString(nguid),
		}, true, nil
	}
	eui := data[120:128]
	if !allZeroBytes(eui) {
		return nvmeNamespaceIdentifier{
			Kind:  "eui",
			Value: hex.EncodeToString(eui),
		}, true, nil
	}
	return nvmeNamespaceIdentifier{}, false, nil
}

func parseNVMeASCIIField(data []byte) string {
	end := len(data)
	for end > 0 && (data[end-1] == 0 || data[end-1] == ' ') {
		end--
	}
	if end == 0 {
		return ""
	}
	for _, value := range data[:end] {
		if value < 0x20 || value > 0x7e {
			return ""
		}
	}
	return strings.TrimSpace(string(data[:end]))
}

func allZeroBytes(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

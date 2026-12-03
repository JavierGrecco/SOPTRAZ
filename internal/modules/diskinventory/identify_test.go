package diskinventory

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func putATAWord(data []byte, word int, value uint16) {
	binary.LittleEndian.PutUint16(data[word*2:word*2+2], value)
}

func TestParseATAIdentifyDeviceExtractsValidatedDeviceWWN(t *testing.T) {
	raw := make([]byte, ataIdentifyDeviceSize)
	putATAWord(raw, 0, 0x0040)
	putATAWord(raw, 87, 0x4100)
	putATAWord(raw, 108, 0x5001)
	putATAWord(raw, 109, 0x2345)
	putATAWord(raw, 110, 0x6789)
	putATAWord(raw, 111, 0xabcd)

	evidence, available, err := parseATAIdentifyDevice(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !available {
		t.Fatal("valid ATA WWN was not detected")
	}
	if evidence.Protocol != "ATA" || evidence.Scope != "device" ||
		evidence.Kind != "wwn" || evidence.Value != "500123456789abcd" {
		t.Fatalf("unexpected ATA identity evidence: %#v", evidence)
	}
	if _, ok := evidence.physicalFingerprint(); !ok {
		t.Fatal("device-scoped ATA WWN did not produce a physical fingerprint")
	}
	if strings.Contains(fmt.Sprint(evidence), evidence.Value) {
		t.Fatal("default formatting exposed the raw WWN")
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), evidence.Value) {
		t.Fatalf("JSON exposed raw WWN: %s", encoded)
	}
}

func TestParseATAIdentifyDeviceRequiresWord87ValidityAndWWNSupport(t *testing.T) {
	for name, word87 := range map[string]uint16{
		"invalid validity bits": 0x0100,
		"support bit absent":    0x4000,
		"reserved validity":     0xc100,
	} {
		t.Run(name, func(t *testing.T) {
			raw := make([]byte, ataIdentifyDeviceSize)
			putATAWord(raw, 0, 0x0040)
			putATAWord(raw, 87, word87)
			putATAWord(raw, 108, 0x5001)
			putATAWord(raw, 109, 0x2345)
			putATAWord(raw, 110, 0x6789)
			putATAWord(raw, 111, 0xabcd)
			if _, available, err := parseATAIdentifyDevice(raw); err != nil || available {
				t.Fatalf("invalid word 87 yielded identity: available=%t err=%v", available, err)
			}
		})
	}
}

func TestParseATAIdentifyDeviceRejectsNonATAAndReservedNAA(t *testing.T) {
	tests := map[string]struct {
		word0   uint16
		word108 uint16
	}{
		"ATAPI signature": {word0: 0x8000, word108: 0x5001},
		"empty device":    {word0: 0, word108: 0x5001},
		"reserved NAA":    {word0: 0x0040, word108: 0xf001},
		"missing NAA":     {word0: 0x0040, word108: 0x0001},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			raw := make([]byte, ataIdentifyDeviceSize)
			putATAWord(raw, 0, test.word0)
			putATAWord(raw, 87, 0x4100)
			putATAWord(raw, 108, test.word108)
			putATAWord(raw, 109, 0x2345)
			putATAWord(raw, 110, 0x6789)
			putATAWord(raw, 111, 0xabcd)
			if _, available, err := parseATAIdentifyDevice(raw); err != nil || available {
				t.Fatalf("invalid device/WWN yielded identity: available=%t err=%v", available, err)
			}
		})
	}
}

func TestParseATAIdentifyDeviceRejectsWrongLength(t *testing.T) {
	for _, size := range []int{0, 511, 513, 4096} {
		if _, _, err := parseATAIdentifyDevice(make([]byte, size)); err == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
}

func TestParseNVMeIdentifyNamespacePrefersNGUIDAndKeepsNamespaceScope(t *testing.T) {
	raw := make([]byte, nvmeIdentifyDataSize)
	copy(raw[104:120], []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe})
	copy(raw[120:128], []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88})

	identifier, available, err := parseNVMeIdentifyNamespace(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !available || identifier.Kind != "nguid" ||
		identifier.Value != "0123456789abcdef1032547698badcfe" {
		t.Fatalf("unexpected NVMe namespace identifier: %#v available=%t", identifier, available)
	}
	if _, ok := (storageIdentityEvidence{
		Protocol: "NVMe", Scope: "namespace", Kind: identifier.Kind, Value: identifier.Value,
	}).physicalFingerprint(); ok {
		t.Fatal("namespace-scoped NGUID was promoted to a physical-disk fingerprint")
	}
	if _, ok := identifier.correlationFingerprint(); !ok {
		t.Fatal("valid NGUID did not produce a namespace correlation fingerprint")
	}
	if strings.Contains(fmt.Sprint(identifier), identifier.Value) {
		t.Fatal("default formatting exposed raw NGUID")
	}
}

func TestParseNVMeIdentifyNamespaceFallsBackToEUI64(t *testing.T) {
	raw := make([]byte, nvmeIdentifyDataSize)
	copy(raw[120:128], []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef})
	identifier, available, err := parseNVMeIdentifyNamespace(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !available || identifier.Kind != "eui" || identifier.Value != "0123456789abcdef" {
		t.Fatalf("unexpected EUI-64 fallback: %#v available=%t", identifier, available)
	}
}

func TestParseNVMeIdentifyNamespaceLeavesZeroIdentifiersUnknown(t *testing.T) {
	identifier, available, err := parseNVMeIdentifyNamespace(make([]byte, nvmeIdentifyDataSize))
	if err != nil {
		t.Fatal(err)
	}
	if available || identifier.Kind != "" || identifier.Value != "" {
		t.Fatalf("zero identifiers were accepted: %#v available=%t", identifier, available)
	}
}

func TestParseNVMeIdentifyNamespaceRejectsWrongLength(t *testing.T) {
	for _, size := range []int{0, 4095, 4097, 512} {
		if _, _, err := parseNVMeIdentifyNamespace(make([]byte, size)); err == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
}

func TestParseNVMeIdentifyControllerKeepsControllerScopeAndRedactsSerial(t *testing.T) {
	raw := make([]byte, nvmeIdentifyDataSize)
	binary.LittleEndian.PutUint16(raw[0:2], 0x8086)
	binary.LittleEndian.PutUint16(raw[2:4], 0x1234)
	copy(raw[4:24], []byte("SN-PRIVATE-001       "))
	copy(raw[24:64], []byte("Example NVMe Controller                         "))
	raw[73], raw[74], raw[75] = 0x11, 0x22, 0x33

	identity, err := parseNVMeIdentifyController(raw)
	if err != nil {
		t.Fatal(err)
	}
	if identity.VendorID != 0x8086 || identity.SubsystemVendorID != 0x1234 ||
		identity.IEEEOrganizationID != 0x112233 ||
		identity.SerialNumber != "SN-PRIVATE-001" ||
		identity.ModelNumber != "Example NVMe Controller" {
		t.Fatalf("unexpected NVMe controller identity: %s", identity)
	}
	first, ok := identity.controllerCorrelationFingerprint()
	if !ok || !strings.HasPrefix(first, "sha256:") {
		t.Fatalf("controller correlation fingerprint unavailable: %q %t", first, ok)
	}
	second, ok := identity.controllerCorrelationFingerprint()
	if !ok || first != second {
		t.Fatalf("controller correlation fingerprint is not deterministic: %q / %q", first, second)
	}
	if strings.Contains(fmt.Sprint(identity), identity.SerialNumber) ||
		strings.Contains(fmt.Sprint(identity), identity.ModelNumber) {
		t.Fatal("default formatting exposed controller serial or model")
	}
	encoded, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), identity.SerialNumber) ||
		strings.Contains(string(encoded), identity.ModelNumber) {
		t.Fatalf("JSON exposed controller identity fields: %s", encoded)
	}
}

func TestNVMeControllerFingerprintRequiresStrongContext(t *testing.T) {
	tests := map[string]nvmeControllerIdentity{
		"missing serial": {VendorID: 0x8086, ModelNumber: "Example Model"},
		"missing model":  {VendorID: 0x8086, SerialNumber: "SERIAL-1"},
		"placeholder serial": {
			VendorID: 0x8086, SerialNumber: "unknown", ModelNumber: "Example Model",
		},
		"invalid vendor": {
			VendorID: 0xffff, SerialNumber: "SERIAL-1", ModelNumber: "Example Model",
		},
		"invalid control characters": {
			VendorID: 0x8086, SerialNumber: "SERIAL\n1", ModelNumber: "Example Model",
		},
	}
	for name, identity := range tests {
		t.Run(name, func(t *testing.T) {
			if fingerprint, ok := identity.controllerCorrelationFingerprint(); ok {
				t.Fatalf("weak controller identity produced fingerprint %q", fingerprint)
			}
		})
	}
}

func TestParseNVMeIdentifyControllerRejectsWrongLengthAndInvalidText(t *testing.T) {
	for _, size := range []int{0, 4095, 4097, 512} {
		if _, err := parseNVMeIdentifyController(make([]byte, size)); err == nil {
			t.Errorf("size %d was accepted", size)
		}
	}
	raw := make([]byte, nvmeIdentifyDataSize)
	copy(raw[4:24], []byte("SN-INVALID"))
	raw[9] = 0x01
	copy(raw[24:64], []byte("Example Model"))
	identity, err := parseNVMeIdentifyController(raw)
	if err != nil {
		t.Fatal(err)
	}
	if identity.SerialNumber != "" {
		t.Fatalf("control characters were accepted in the serial number: %s", identity)
	}
}

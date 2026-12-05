package darwinsmart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestNormalizeBSDNameAcceptsOnlyWholeDisks(t *testing.T) {
	for input, want := range map[string]string{
		"disk0":      "disk0",
		"disk12":     "disk12",
		"/dev/disk3": "disk3",
	} {
		got, err := normalizeBSDName(input)
		if err != nil || got != want {
			t.Errorf("normalizeBSDName(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestReadATAIdentifyRejectsPartitionsAndAliases(t *testing.T) {
	for _, input := range []string{"disk0s1", "rdisk0", "/dev/rdisk0"} {
		if _, err := normalizeBSDName(input); err == nil {
			t.Errorf("ATA IDENTIFY input %q unexpectedly accepted", input)
		}
	}
}

func TestNormalizeBSDNameRejectsPartitionsAndAliases(t *testing.T) {
	for _, input := range []string{
		"", "disk", "disk0s1", "disk1s2", "/dev/disk0s1",
		"rdisk0", "/dev/rdisk0", "/dev/disk0/../disk1",
		"disk-1", "disk１", "disk0\\n",
	} {
		if got, err := normalizeBSDName(input); err == nil {
			t.Errorf("normalizeBSDName(%q) unexpectedly accepted as %q", input, got)
		}
	}
}

func TestNativeSMARTBufferSizesAreNVMeAndATA512Bytes(t *testing.T) {
	if ATADataSize != 512 || NVMeDataSize != 512 || ATAIdentifyDataSize != 512 {
		t.Fatalf("native buffer sizes = ATA SMART %d / NVMe SMART %d / ATA IDENTIFY %d, want 512 each",
			ATADataSize, NVMeDataSize, ATAIdentifyDataSize)
	}
}

func TestATAIdentifyCaptureRedactsRawDeviceIdentity(t *testing.T) {
	var capture ATAIdentifyCapture
	copy(capture.Data[20:40], []byte("PRIVATE-ATA-SERIAL-001"))
	copy(capture.Data[54:74], []byte("PRIVATE-ATA-MODEL-001"))

	for name, formatted := range map[string]string{
		"string":    fmt.Sprint(capture),
		"detail":    fmt.Sprintf("%+v", capture),
		"go-syntax": fmt.Sprintf("%#v", capture),
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(formatted, "PRIVATE-ATA") ||
				!strings.Contains(formatted, "<redacted>") {
				t.Fatalf("capture formatting exposed raw IDENTIFY bytes: %s", formatted)
			}
		})
	}

	encoded, err := json.Marshal(capture)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-ATA") ||
		strings.Contains(string(encoded), "Data") {
		t.Fatalf("capture JSON exposed raw IDENTIFY bytes: %s", encoded)
	}
}

func TestReadATAIdentifyForProviderRequiresExpectedRegistryID(t *testing.T) {
	if _, err := ReadATAIdentifyForProvider(context.Background(), "disk4", 0); !errors.Is(err, ErrInvalidProviderRegistryID) {
		t.Fatalf("zero expected RegistryEntryID returned %v", err)
	}
}

func TestReadATAIdentifyForProviderValidatesBSDNameBeforeIOKit(t *testing.T) {
	for _, device := range []string{"disk4s2", "rdisk4", "/dev/rdisk4"} {
		if _, err := ReadATAIdentifyForProvider(context.Background(), device, 42); !errors.Is(err, ErrInvalidDevice) {
			t.Errorf("invalid device %q returned %v", device, err)
		}
	}
}

func TestReadATAIdentifyForProviderHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadATAIdentifyForProvider(ctx, "disk4", 42); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}
}

func TestReadATAIdentifyForProviderChecksCancellationBeforeProviderID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadATAIdentifyForProvider(ctx, "disk4", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request with invalid provider ID returned %v", err)
	}
}

func TestNativeNVMeControllerIdentifyBufferSizeIs4096Bytes(t *testing.T) {
	if NVMeIdentifyDataSize != 4096 {
		t.Fatalf("NVMe controller Identify size = %d, want 4096", NVMeIdentifyDataSize)
	}
}

func TestNVMeControllerIdentifyCaptureRedactsRawControllerIdentity(t *testing.T) {
	var capture NVMeControllerIdentifyCapture
	copy(capture.Data[4:24], []byte("PRIVATE-NVME-SERIAL"))
	copy(capture.Data[24:64], []byte("PRIVATE-NVME-CONTROLLER-MODEL"))
	for name, formatted := range map[string]string{
		"string":    fmt.Sprint(capture),
		"detail":    fmt.Sprintf("%+v", capture),
		"go-syntax": fmt.Sprintf("%#v", capture),
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(formatted, "PRIVATE-NVME") || !strings.Contains(formatted, "<redacted>") {
				t.Fatalf("capture formatting exposed controller Identify bytes: %s", formatted)
			}
		})
	}
	encoded, err := json.Marshal(capture)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-NVME") || strings.Contains(string(encoded), "Data") {
		t.Fatalf("capture JSON exposed controller Identify bytes: %s", encoded)
	}
}

func TestNVMeNamespaceIdentifyCaptureRedactsRawBytes(t *testing.T) {
	var capture NVMeNamespaceIdentifyCapture
	copy(capture.Data[104:120], []byte("PRIVATE-NS-GUID!"))
	for name, formatted := range map[string]string{
		"string":    fmt.Sprint(capture),
		"detail":    fmt.Sprintf("%+v", capture),
		"go-syntax": fmt.Sprintf("%#v", capture),
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(formatted, "PRIVATE-NS") || !strings.Contains(formatted, "<redacted>") {
				t.Fatalf("namespace Identify formatting exposed raw bytes: %s", formatted)
			}
		})
	}
	encoded, err := json.Marshal(capture)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-NS") || strings.Contains(string(encoded), "Data") {
		t.Fatalf("namespace Identify JSON exposed raw bytes: %s", encoded)
	}
}

func TestReadNVMeIdentifyNamespaceForProviderValidatesProviderDeviceAndNSID(t *testing.T) {
	if _, err := ReadNVMeIdentifyNamespaceForProvider(context.Background(), "disk4", 0, 7); !errors.Is(err, ErrInvalidProviderRegistryID) {
		t.Fatalf("zero expected RegistryEntryID returned %v", err)
	}
	if _, err := ReadNVMeIdentifyNamespaceForProvider(context.Background(), "disk4", 42, 0); !errors.Is(err, ErrInvalidNamespaceID) {
		t.Fatalf("zero namespace ID returned %v", err)
	}
	for _, device := range []string{"disk4s2", "rdisk4", "/dev/rdisk4"} {
		if _, err := ReadNVMeIdentifyNamespaceForProvider(context.Background(), device, 42, 7); !errors.Is(err, ErrInvalidDevice) {
			t.Errorf("invalid device %q returned %v", device, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadNVMeIdentifyNamespaceForProvider(ctx, "disk4", 42, 7); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled namespace request returned %v", err)
	}
	if _, err := ReadNVMeIdentifyNamespaceForProvider(ctx, "disk4", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request with invalid provider/NSID returned %v", err)
	}
}

func TestReadNVMeIdentifyControllerForProviderValidatesProviderAndDevice(t *testing.T) {
	if _, err := ReadNVMeIdentifyControllerForProvider(context.Background(), "disk4", 0); !errors.Is(err, ErrInvalidProviderRegistryID) {
		t.Fatalf("zero expected RegistryEntryID returned %v", err)
	}
	for _, device := range []string{"disk4s2", "rdisk4", "/dev/rdisk4"} {
		if _, err := ReadNVMeIdentifyControllerForProvider(context.Background(), device, 42); !errors.Is(err, ErrInvalidDevice) {
			t.Errorf("invalid device %q returned %v", device, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadNVMeIdentifyControllerForProvider(ctx, "disk4", 42); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}
	if _, err := ReadNVMeIdentifyControllerForProvider(ctx, "disk4", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request with invalid provider ID returned %v", err)
	}
}

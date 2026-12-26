package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func validDiskEnumeration() diskinventory.PhysicalDiskEnumeration {
	return diskinventory.PhysicalDiskEnumeration{
		CollectionStatus: diskinventory.CollectionOK,
		Disks: []diskinventory.PhysicalDiskCandidate{{
			DiskNumber: 0,
			Device: diskinventory.PhysicalDevice{
				Name: "PhysicalDrive0", DeviceInstanceID: "windows:physicaldrive:0",
				StableID:       "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				IdentitySource: "vpd83", CapacityBytes: 1 << 40,
			},
			Vendor: "NVMeVendor", Model: "NVMeModel", BusType: 17,
			IdentityVerified: true, PhysicalBusSupported: true,
		}},
		Findings: []diskinventory.Finding{},
	}
}

func runDiskListTest(args []string, report diskinventory.PhysicalDiskEnumeration, err error, stdout, stderr *bytes.Buffer) (int, bool) {
	called := false
	code := runDiskListWithEnumerator(args, stdout, stderr, func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
		called = true
		return report, err
	})
	return code, called
}

func TestRunDiskListRejectsUnknownArgumentsBeforeEnumeration(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, called := runDiskListTest([]string{"disk-list", "--number", "0"}, validDiskEnumeration(), nil, &stdout, &stderr)
	if code != 2 || called || !strings.Contains(stderr.String(), "opción no reconocida") {
		t.Fatalf("unexpected result: code=%d called=%t stdout=%q stderr=%q", code, called, stdout.String(), stderr.String())
	}
}

func TestRunDiskListJSONValidatesEnumerationContract(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, called := runDiskListTest([]string{"disk-list", "--json"}, validDiskEnumeration(), nil, &stdout, &stderr)
	if code != 0 || !called {
		t.Fatalf("unexpected result: code=%d called=%t stderr=%q", code, called, stderr.String())
	}
	var document map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document["collection_status"] != diskinventory.CollectionOK {
		t.Fatalf("unexpected collection status: %#v", document["collection_status"])
	}
	if strings.Contains(stdout.String(), "SerialNumber") || strings.Contains(stdout.String(), "raw-serial") {
		t.Fatal("raw storage serial leaked into disk enumeration")
	}
}

func TestRunDiskListPartialReportReturnsNonzeroButPreservesEvidence(t *testing.T) {
	report := validDiskEnumeration()
	report.CollectionStatus = diskinventory.CollectionPartial
	report.Findings = append(report.Findings, diskinventory.Finding{
		Code: "windows_disk_interface_open_failed", Severity: "blocker", Message: "Interfaz no disponible.",
	})
	var stdout, stderr bytes.Buffer
	code, called := runDiskListTest([]string{"disk-list"}, report, nil, &stdout, &stderr)
	if code != 1 || !called || !strings.Contains(stdout.String(), "PhysicalDrive0") ||
		!strings.Contains(stdout.String(), "partial") {
		t.Fatalf("partial evidence was not retained: code=%d called=%t stdout=%q stderr=%q", code, called, stdout.String(), stderr.String())
	}
}

func TestRunDiskListReportsUnsupportedPlatform(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, called := runDiskListTest([]string{"disk-list"}, diskinventory.PhysicalDiskEnumeration{}, diskinventory.ErrSourceUnsupported, &stdout, &stderr)
	if code != 1 || !called || !strings.Contains(stderr.String(), "solo en Windows") {
		t.Fatalf("unexpected unsupported result: code=%d called=%t stderr=%q", code, called, stderr.String())
	}
}

func TestRunDiskListReportsProviderFailureWithoutLeakingDetails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, called := runDiskListTest([]string{"disk-list"}, diskinventory.PhysicalDiskEnumeration{}, errors.New("secret path"), &stdout, &stderr)
	if code != 1 || !called || strings.Contains(stderr.String(), "secret path") {
		t.Fatalf("provider detail leaked or wrong status: code=%d called=%t stderr=%q", code, called, stderr.String())
	}
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

type fieldRescueTestFirmwareSource struct{}

func (fieldRescueTestFirmwareSource) FirmwareType(context.Context) (string, error) {
	return uefiboot.FirmwareBIOS, nil
}

func (fieldRescueTestFirmwareSource) ReadVariable(context.Context, string) ([]byte, error) {
	return nil, uefiboot.ErrVariableNotFound
}

type fieldRescueTestOfflineSource struct {
	snapshot windowsoffline.Snapshot
	err      error
}

func (source fieldRescueTestOfflineSource) Snapshot(context.Context) (windowsoffline.Snapshot, error) {
	return source.snapshot, source.err
}

func TestFieldRescueCaseEmitsPartialVersionedJSONAndKeepsMissingEvidenceExplicit(t *testing.T) {
	enumeration := validSelectionEnumeration()
	inventory := validPhysicalDiskPartitionInventory()
	var stdout, stderr bytes.Buffer
	code := runFieldRescueCaseWithProviders(
		[]string{
			"field-rescue-case", "--select",
			"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--json",
		},
		&stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return enumeration, nil
		},
		func(_ context.Context, number uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			if number != 2 {
				t.Fatalf("inspected disk number %d, want selected physical disk 2", number)
			}
			return inventory, nil
		},
		fieldRescueTestFirmwareSource{},
		fieldRescueTestOfflineSource{err: windowsoffline.ErrUnsupported},
	)
	if code != 0 {
		t.Fatalf("field-rescue-case failed: code=%d stderr=%q", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid case JSON: %v", err)
	}
	if report["schema_version"] != "1.0.0" || report["report_type"] != "soptraz-field-rescue-case" ||
		report["coverage_status"] != "partial" {
		t.Fatalf("unexpected case envelope: %#v", report)
	}
	target, ok := report["target"].(map[string]any)
	if !ok || target["stable_id"] != enumeration.Disks[0].Device.StableID ||
		target["partition_scheme"] != diskinventory.PartitionSchemeGPT {
		t.Fatalf("target was not bound to the selected physical disk: %#v", report["target"])
	}
	sections, ok := report["sections"].(map[string]any)
	if !ok {
		t.Fatalf("case sections missing: %#v", report["sections"])
	}
	ntfs, ok := sections["ntfs"].(map[string]any)
	if !ok || ntfs["status"] != "not_collected" {
		t.Fatalf("NTFS absence was not preserved as not_collected: %#v", sections["ntfs"])
	}
	offline, ok := sections["windows_offline"].(map[string]any)
	if !ok || offline["status"] != windowsoffline.StatusUnsupported {
		t.Fatalf("unsupported offline source was not explicit: %#v", sections["windows_offline"])
	}
	safety, ok := report["safety"].(map[string]any)
	if !ok || safety["case_collection_performed_disk_io"] != true ||
		safety["case_export_performed_disk_writes"] != false ||
		safety["physical_read_only_proven"] != false ||
		safety["exclusive_access_proven"] != false {
		t.Fatalf("case made unsafe guarantees or hid collection I/O: %#v", report["safety"])
	}
}

func TestFieldRescueCaseRejectsIncompleteEnumerationBeforeDiskInspection(t *testing.T) {
	enumeration := validSelectionEnumeration()
	enumeration.CollectionStatus = diskinventory.CollectionPartial
	inspected := false
	var stdout, stderr bytes.Buffer
	code := runFieldRescueCaseWithProviders(
		[]string{
			"field-rescue-case", "--select",
			"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--json",
		},
		&stdout, &stderr,
		func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
			return enumeration, nil
		},
		func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
			inspected = true
			return validPhysicalDiskPartitionInventory(), nil
		},
		fieldRescueTestFirmwareSource{},
		fieldRescueTestOfflineSource{err: windowsoffline.ErrUnsupported},
	)
	if code != 1 || inspected || !strings.Contains(stderr.String(), "cobertura incompleta") {
		t.Fatalf("incomplete inventory must prevent disk access: code=%d inspected=%t stderr=%q", code, inspected, stderr.String())
	}
}

func TestFieldRescueCaseRejectsUnknownAndDuplicateArguments(t *testing.T) {
	for _, args := range [][]string{
		{"field-rescue-case", "--select", "PhysicalDrive2", "--json"},
		{"field-rescue-case", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"field-rescue-case", "--select", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "--unexpected"},
	} {
		var stdout, stderr bytes.Buffer
		code := runFieldRescueCaseWithProviders(
			args, &stdout, &stderr,
			func(context.Context) (diskinventory.PhysicalDiskEnumeration, error) {
				return validSelectionEnumeration(), nil
			},
			func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error) {
				return validPhysicalDiskPartitionInventory(), nil
			},
			fieldRescueTestFirmwareSource{},
			fieldRescueTestOfflineSource{err: errors.New("not reached")},
		)
		if code != 2 {
			t.Fatalf("invalid arguments should return 2: args=%q code=%d stderr=%q", args, code, stderr.String())
		}
	}
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

type fakeDiskInventorySource struct {
	snapshot    diskinventory.Snapshot
	err         error
	called      bool
	source      string
	destination string
}

func (source *fakeDiskInventorySource) Inspect(_ context.Context, sourcePath, destinationPath string) (diskinventory.Snapshot, error) {
	source.called = true
	source.source = sourcePath
	source.destination = destinationPath
	return source.snapshot, source.err
}

func validDiskInventorySnapshot() diskinventory.Snapshot {
	return diskinventory.Snapshot{
		CollectionStatus:        diskinventory.CollectionOK,
		TopologyComplete:        true,
		SourceWholePhysicalDisk: true,
		DestinationLocalBlockFS: true,
		SourceUseCheckComplete:  true,
		Source: diskinventory.SourceDevice{
			Name:          "sda",
			MajorMinor:    "8:0",
			CapacityBytes: 1 << 40,
			PhysicalMedia: []diskinventory.PhysicalDevice{{
				Name: "sda", DeviceInstanceID: "linux:8:0", MajorMinor: "8:0", StableID: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
				IdentitySource: "wwid", CapacityBytes: 1 << 40,
			}},
		},
		Destination: diskinventory.DestinationVolume{
			Filesystem:    "ntfs3",
			MajorMinor:    "8:17",
			ReadOnlyKnown: true,
			PhysicalMedia: []diskinventory.PhysicalDevice{{
				Name: "sdb", DeviceInstanceID: "linux:8:16", MajorMinor: "8:16", StableID: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
				IdentitySource: "serial", CapacityBytes: 2 << 40,
			}},
		},
	}
}

func absoluteDiskInventoryPaths(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	source, err := filepath.Abs(filepath.Join(root, "source-device"))
	if err != nil {
		t.Fatal(err)
	}
	destination, err := filepath.Abs(filepath.Join(root, "destination"))
	if err != nil {
		t.Fatal(err)
	}
	return source, destination
}

func TestDiskInventoryCommandEmitsReviewOnlyJSON(t *testing.T) {
	sourcePath, destinationPath := absoluteDiskInventoryPaths(t)
	source := &fakeDiskInventorySource{snapshot: validDiskInventorySnapshot()}
	var stdout, stderr bytes.Buffer
	code := runDiskInventoryWithSource(
		[]string{"disk-inventory", "--source", sourcePath, "--destination", destinationPath, "--json"},
		&stdout, &stderr, source,
	)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !source.called || source.source != sourcePath || source.destination != destinationPath {
		t.Fatalf("unexpected source invocation: %#v", source)
	}
	var report diskinventory.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if err := contracts.ValidateDocument("disk-inventory-report", stdout.Bytes()); err != nil {
		t.Fatalf("CLI output did not satisfy the disk inventory report schema: %v", err)
	}
	if report.Assessment != diskinventory.AssessmentReviewRequired ||
		!report.MediaIndependenceConfirmed || report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("unexpected report: %#v", report)
	}
}

func TestDiskInventoryCommandBlocksSharedPhysicalMedia(t *testing.T) {
	sourcePath, destinationPath := absoluteDiskInventoryPaths(t)
	snapshot := validDiskInventorySnapshot()
	snapshot.Destination.PhysicalMedia[0].StableID = snapshot.Source.PhysicalMedia[0].StableID
	source := &fakeDiskInventorySource{snapshot: snapshot}
	var stdout, stderr bytes.Buffer
	code := runDiskInventoryWithSource(
		[]string{"disk-inventory", "--source", sourcePath, "--destination", destinationPath},
		&stdout, &stderr, source,
	)
	if code != 1 ||
		!strings.Contains(stdout.String(), "BLOQUEADO") ||
		!strings.Contains(stdout.String(), "comparten al menos un disco físico") {
		t.Fatalf("shared media not blocked: code=%d output=%q", code, stdout.String())
	}
}

func TestDiskInventoryCommandRejectsInvalidArgumentsBeforeCollection(t *testing.T) {
	for _, args := range [][]string{
		{"disk-inventory"},
		{"disk-inventory", "--source", "/dev/sda"},
		{"disk-inventory", "--source", "/dev/sda", "--source", "/dev/sdb", "--destination", "/mnt"},
		{"disk-inventory", "--source", "/dev/sda", "--destination", "/mnt", "--json", "--json"},
		{"disk-inventory", "--source", "/dev/sda", "--destination", "/mnt", "--execute"},
	} {
		source := &fakeDiskInventorySource{snapshot: validDiskInventorySnapshot()}
		var stdout, stderr bytes.Buffer
		if code := runDiskInventoryWithSource(args, &stdout, &stderr, source); code != 2 {
			t.Errorf("args %v code=%d, want 2", args, code)
		}
		if source.called {
			t.Errorf("invalid args %v reached adapter", args)
		}
	}
}

func TestDiskInventoryUnsupportedProviderEmitsSchemaValidBlockedJSON(t *testing.T) {
	sourcePath, destinationPath := absoluteDiskInventoryPaths(t)
	source := &fakeDiskInventorySource{err: diskinventory.ErrSourceUnsupported}
	var stdout, stderr bytes.Buffer
	code := runDiskInventoryWithSource(
		[]string{"disk-inventory", "--source", sourcePath, "--destination", destinationPath, "--json"},
		&stdout, &stderr, source,
	)
	if code != 1 {
		t.Fatalf("unsupported provider code=%d, want 1; stderr=%q", code, stderr.String())
	}
	if !source.called {
		t.Fatal("unsupported provider was not invoked")
	}
	if err := contracts.ValidateDocument("disk-inventory-report", stdout.Bytes()); err != nil {
		t.Fatalf("unsupported provider output violates report schema: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if decoded["assessment"] != diskinventory.AssessmentBlocked ||
		decoded["collection_status"] != diskinventory.CollectionUnsupported {
		t.Fatalf("unsupported provider was not explicitly blocked: %#v", decoded)
	}
	for _, field := range []string{"execution_enabled", "tool_invoked", "mutations_applied"} {
		if decoded[field] != false {
			t.Errorf("%s=%#v, want false", field, decoded[field])
		}
	}
	sourceObject, ok := decoded["source"].(map[string]any)
	if !ok {
		t.Fatalf("source has type %T, want object", decoded["source"])
	}
	destinationObject, ok := decoded["destination"].(map[string]any)
	if !ok {
		t.Fatalf("destination has type %T, want object", decoded["destination"])
	}
	for name, object := range map[string]map[string]any{"source": sourceObject, "destination": destinationObject} {
		media, ok := object["physical_media"].([]any)
		if !ok || media == nil || len(media) != 0 {
			t.Errorf("%s physical_media=%#v, want empty array", name, object["physical_media"])
		}
	}
	if destinationObject["read_only_known"] != false {
		t.Fatalf("unsupported destination read_only_known=%#v, want false", destinationObject["read_only_known"])
	}
}

func TestDiskInventoryNonOKSnapshotStatusIsBlockedAndSchemaValid(t *testing.T) {
	sourcePath, destinationPath := absoluteDiskInventoryPaths(t)
	snapshot := validDiskInventorySnapshot()
	snapshot.CollectionStatus = diskinventory.CollectionUnsupported
	source := &fakeDiskInventorySource{snapshot: snapshot}
	var stdout, stderr bytes.Buffer
	code := runDiskInventoryWithSource(
		[]string{"disk-inventory", "--source", sourcePath, "--destination", destinationPath, "--json"},
		&stdout, &stderr, source,
	)
	if code != 1 {
		t.Fatalf("non-ok snapshot status code=%d, want 1; stderr=%q", code, stderr.String())
	}
	if err := contracts.ValidateDocument("disk-inventory-report", stdout.Bytes()); err != nil {
		t.Fatalf("non-ok snapshot output violates report schema: %v", err)
	}
	var report diskinventory.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid report JSON: %v", err)
	}
	if report.CollectionStatus != diskinventory.CollectionUnsupported || report.Assessment != diskinventory.AssessmentBlocked {
		t.Fatalf("non-ok snapshot state not blocked: %#v", report)
	}
}

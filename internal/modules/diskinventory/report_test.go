package diskinventory

import (
	"context"
	"path/filepath"
	"testing"
)

type fakeSource struct {
	snapshot Snapshot
	err      error
	called   bool
}

func (source *fakeSource) Inspect(context.Context, string, string) (Snapshot, error) {
	source.called = true
	return source.snapshot, source.err
}

func validSnapshot() Snapshot {
	return Snapshot{
		CollectionStatus:        CollectionOK,
		TopologyComplete:        true,
		SourceWholePhysicalDisk: true,
		DestinationLocalBlockFS: true,
		SourceUseCheckComplete:  true,
		Source: SourceDevice{
			Name:          "sda",
			MajorMinor:    "8:0",
			CapacityBytes: 1 << 40,
			PhysicalMedia: []PhysicalDevice{{
				Name: "sda", MajorMinor: "8:0", StableID: "sha256:source",
				IdentitySource: "wwid", CapacityBytes: 1 << 40,
			}},
		},
		Destination: DestinationVolume{
			Filesystem: "ntfs3",
			MajorMinor: "8:17",
			PhysicalMedia: []PhysicalDevice{{
				Name: "sdb", MajorMinor: "8:16", StableID: "sha256:destination",
				IdentitySource: "serial", CapacityBytes: 2 << 40,
			}},
		},
	}
}

func absoluteInventoryPaths(t *testing.T) (string, string) {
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

func TestCollectConfirmsSeparateMediaButNeverEnablesExecution(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	source := &fakeSource{snapshot: validSnapshot()}
	report := Collect(context.Background(), source, sourcePath, destinationPath)
	if !source.called {
		t.Fatal("native source was not called")
	}
	if report.Assessment != AssessmentReviewRequired {
		t.Fatalf("assessment=%q findings=%#v", report.Assessment, report.Findings)
	}
	if !report.NativeIdentityVerified || !report.MediaIndependenceConfirmed || report.PhysicalMediaOverlap {
		t.Fatalf("independence not established: %#v", report)
	}
	if report.ExecutionEnabled || report.ToolInvoked || report.MutationsApplied {
		t.Fatalf("execution or mutation enabled: %#v", report)
	}
}

func TestCollectBlocksSharedPhysicalMedia(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	snapshot := validSnapshot()
	snapshot.Destination.PhysicalMedia[0].StableID = snapshot.Source.PhysicalMedia[0].StableID
	report := Collect(context.Background(), &fakeSource{snapshot: snapshot}, sourcePath, destinationPath)
	if report.Assessment != AssessmentBlocked || !report.PhysicalMediaOverlap || report.MediaIndependenceConfirmed {
		t.Fatalf("shared media not blocked: %#v", report)
	}
}

func TestCollectBlocksMountedOrBusySource(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	for _, snapshot := range []Snapshot{
		func() Snapshot { s := validSnapshot(); s.SourceMounted = true; return s }(),
		func() Snapshot { s := validSnapshot(); s.SourceBusy = true; return s }(),
	} {
		report := Collect(context.Background(), &fakeSource{snapshot: snapshot}, sourcePath, destinationPath)
		if report.Assessment != AssessmentBlocked {
			t.Fatalf("unsafe source state not blocked: %#v", report)
		}
	}
}

func TestCollectBlocksUnknownIdentityOrIncompleteEvidence(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	for _, snapshot := range []Snapshot{
		func() Snapshot { s := validSnapshot(); s.TopologyComplete = false; return s }(),
		func() Snapshot { s := validSnapshot(); s.Source.PhysicalMedia[0].StableID = ""; return s }(),
		func() Snapshot { s := validSnapshot(); s.SourceUseCheckComplete = false; return s }(),
		func() Snapshot { s := validSnapshot(); s.Destination.ReadOnly = true; return s }(),
	} {
		report := Collect(context.Background(), &fakeSource{snapshot: snapshot}, sourcePath, destinationPath)
		if report.Assessment != AssessmentBlocked {
			t.Fatalf("incomplete or unsafe evidence not blocked: %#v", report)
		}
	}
}

func TestCollectRejectsRelativePathsBeforeCallingAdapter(t *testing.T) {
	_, destinationPath := absoluteInventoryPaths(t)
	source := &fakeSource{snapshot: validSnapshot()}
	report := Collect(context.Background(), source, "sda", destinationPath)
	if source.called || report.Assessment != AssessmentBlocked {
		t.Fatalf("relative path reached adapter: %#v", report)
	}
}

func TestCollectRejectsUnsupportedAdapter(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	report := Collect(context.Background(), &fakeSource{err: ErrSourceUnsupported}, sourcePath, destinationPath)
	if report.CollectionStatus != CollectionUnsupported || report.Assessment != AssessmentBlocked {
		t.Fatalf("unsupported adapter not blocked: %#v", report)
	}
}

func TestCollectHonorsCancelledContext(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &fakeSource{snapshot: validSnapshot()}
	report := Collect(ctx, source, sourcePath, destinationPath)
	if source.called || report.Assessment != AssessmentBlocked || report.CollectionStatus != CollectionTimedOut {
		t.Fatalf("cancel not handled: %#v", report)
	}
}

func TestStableIdentitiesRejectDuplicateIdentifiersAcrossDevices(t *testing.T) {
	devices := []PhysicalDevice{
		{Name: "sda", MajorMinor: "8:0", StableID: "sha256:duplicate", CapacityBytes: 100},
		{Name: "sdb", MajorMinor: "8:16", StableID: "sha256:duplicate", CapacityBytes: 200},
	}
	if _, ok := stableIdentities(devices); ok {
		t.Fatal("duplicate stable IDs across different physical devices were accepted")
	}
}

func TestPhysicalMediaOverlapChecksBothIdentityAndKernelDeviceNumber(t *testing.T) {
	left := []PhysicalDevice{{Name: "sda", MajorMinor: "8:0", StableID: "sha256:source"}}
	for _, right := range [][]PhysicalDevice{
		{{Name: "alias", MajorMinor: "8:0", StableID: "sha256:different"}},
		{{Name: "same", MajorMinor: "8:16", StableID: "sha256:source"}},
	} {
		if !physicalMediaOverlap(left, right) {
			t.Errorf("overlap was not detected for %#v", right)
		}
	}
}

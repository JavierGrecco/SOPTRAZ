package diskinventory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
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
				Name: "sda", MajorMinor: "8:0", StableID: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
				IdentitySource: "wwid", CapacityBytes: 1 << 40,
			}},
		},
		Destination: DestinationVolume{
			Filesystem:    "ntfs3",
			MajorMinor:    "8:17",
			ReadOnlyKnown: true,
			PhysicalMedia: []PhysicalDevice{{
				Name: "sdb", MajorMinor: "8:16", StableID: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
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
	if report.SchemaVersion != "1.1.0" {
		t.Fatalf("schema_version=%q, want 1.1.0", report.SchemaVersion)
	}
	if !source.called {
		t.Fatal("native source was not called")
	}
	if report.Assessment != AssessmentReviewRequired {
		t.Fatalf("assessment=%q findings=%#v", report.Assessment, report.Findings)
	}
	if report.Source.PhysicalMedia[0].DeviceInstanceID != "linux:8:0" {
		t.Fatalf("source device instance ID = %q, want linux:8:0", report.Source.PhysicalMedia[0].DeviceInstanceID)
	}
	if report.Destination.PhysicalMedia[0].DeviceInstanceID != "linux:8:16" {
		t.Fatalf("destination device instance ID = %q, want linux:8:16", report.Destination.PhysicalMedia[0].DeviceInstanceID)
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
		func() Snapshot { s := validSnapshot(); s.Destination.ReadOnlyKnown = false; return s }(),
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
		{Name: "sda", MajorMinor: "8:0", StableID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CapacityBytes: 100},
		{Name: "sdb", MajorMinor: "8:16", StableID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CapacityBytes: 200},
	}
	if _, ok := stableIdentities(devices); ok {
		t.Fatal("duplicate stable IDs across different physical devices were accepted")
	}
}

func TestPhysicalMediaOverlapChecksBothIdentityAndKernelDeviceNumber(t *testing.T) {
	left := []PhysicalDevice{{Name: "sda", MajorMinor: "8:0", StableID: "sha256:1111111111111111111111111111111111111111111111111111111111111111"}}
	for _, right := range [][]PhysicalDevice{
		{{Name: "alias", MajorMinor: "8:0", StableID: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		{{Name: "same", MajorMinor: "8:16", StableID: "sha256:1111111111111111111111111111111111111111111111111111111111111111"}},
	} {
		if !physicalMediaOverlap(left, right) {
			t.Errorf("overlap was not detected for %#v", right)
		}
	}
}

func TestFingerprintPhysicalIdentityIsStableAcrossDevicePaths(t *testing.T) {
	first, ok := fingerprintPhysicalIdentity("wwid", " NAA.6000ABCDEF ", "", "")
	if !ok {
		t.Fatal("valid WWID was rejected")
	}
	second, ok := fingerprintPhysicalIdentity("WWID", "naa.6000abcdef", "", "")
	if !ok {
		t.Fatal("normalized WWID was rejected")
	}
	if first != second {
		t.Fatalf("same normalized hardware identity produced different hashes: %q != %q", first, second)
	}
	if !strings.HasPrefix(first, "sha256:") {
		t.Fatalf("unexpected fingerprint format %q", first)
	}
}

func TestFingerprintPhysicalIdentitySeparatesIdentityNamespaces(t *testing.T) {
	wwid, ok := fingerprintPhysicalIdentity("wwid", "device-123", "", "")
	if !ok {
		t.Fatal("valid WWID was rejected")
	}
	eui, ok := fingerprintPhysicalIdentity("eui", "device-123", "", "")
	if !ok {
		t.Fatal("valid EUI was rejected")
	}
	if wwid == eui {
		t.Fatal("different identifier namespaces produced the same fingerprint")
	}
}

func TestFingerprintSerialRequiresVendorAndModel(t *testing.T) {
	for _, fields := range [][4]string{
		{"serial", "ABC123", "", "Model"},
		{"serial", "ABC123", "Vendor", ""},
		{"serial", "", "Vendor", "Model"},
	} {
		if _, ok := fingerprintPhysicalIdentity(fields[0], fields[1], fields[2], fields[3]); ok {
			t.Errorf("incomplete identity tuple was accepted: %#v", fields)
		}
	}
}

func TestFingerprintSerialSeparatesVendorAndModel(t *testing.T) {
	first, ok := fingerprintPhysicalIdentity("serial", "ABC123", "Vendor A", "Model 1")
	if !ok {
		t.Fatal("complete serial identity was rejected")
	}
	second, ok := fingerprintPhysicalIdentity("serial", "ABC123", "Vendor B", "Model 1")
	if !ok {
		t.Fatal("complete serial identity was rejected")
	}
	third, ok := fingerprintPhysicalIdentity("serial", "ABC123", "Vendor A", "Model 2")
	if !ok {
		t.Fatal("complete serial identity was rejected")
	}
	if first == second || first == third {
		t.Fatal("serial fingerprint omitted vendor/model context")
	}
}

func TestFingerprintPhysicalIdentityRejectsInvalidOrUnknownValues(t *testing.T) {
	for _, fields := range [][4]string{
		{"uuid", "volume-uuid", "", ""},
		{"wwid", "   ", "", ""},
		{"wwid", "id\x00suffix", "", ""},
		{"wwid", "id\nsuffix", "", ""},
		{"wwid", string([]byte{0xff}), "", ""},
		{"wwid", strings.Repeat("x", maxPhysicalIdentityComponentBytes+1), "", ""},
		{"serial", "ABC123", " ", "Model"},
	} {
		if _, ok := fingerprintPhysicalIdentity(fields[0], fields[1], fields[2], fields[3]); ok {
			t.Errorf("invalid identity was accepted: kind=%q", fields[0])
		}
	}
}

func TestStableIdentitiesAcceptPlatformSpecificDeviceInstanceID(t *testing.T) {
	devices := []PhysicalDevice{{
		Name: "disk2", DeviceInstanceID: "darwin:iomedia:1234",
		StableID: "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", IdentitySource: "wwn", CapacityBytes: 100,
	}}
	if _, ok := stableIdentities(devices); !ok {
		t.Fatal("platform instance ID without Linux major:minor was rejected")
	}
}

func TestStableIdentitiesRejectOneFingerprintForDifferentInstances(t *testing.T) {
	devices := []PhysicalDevice{
		{Name: "disk2", DeviceInstanceID: "darwin:iomedia:1234", StableID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CapacityBytes: 100},
		{Name: "disk3", DeviceInstanceID: "darwin:iomedia:5678", StableID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CapacityBytes: 100},
	}
	if _, ok := stableIdentities(devices); ok {
		t.Fatal("same physical fingerprint was accepted for distinct device instances")
	}
}

func TestPhysicalMediaOverlapUsesPlatformInstanceIDs(t *testing.T) {
	left := []PhysicalDevice{{Name: "disk2", DeviceInstanceID: "darwin:iomedia:1234", StableID: "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}}
	right := []PhysicalDevice{{Name: "disk3", DeviceInstanceID: "darwin:iomedia:1234", StableID: "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}}
	if !physicalMediaOverlap(left, right) {
		t.Fatal("same native device instance was not detected as overlap")
	}
}

func TestPhysicalMediaOverlapDoesNotMatchMissingLinuxDeviceNumbers(t *testing.T) {
	left := []PhysicalDevice{{Name: "disk2", StableID: "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}}
	right := []PhysicalDevice{{Name: "disk3", StableID: "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}}
	if physicalMediaOverlap(left, right) {
		t.Fatal("two missing major:minor values were treated as the same device")
	}
}

func TestFingerprintPhysicalIdentityRejectsHardwarePlaceholderValues(t *testing.T) {
	for _, value := range []string{
		"unknown", "UNKNOWN", "none", "null", "n/a", "not available",
		"not specified", "not set", "default", "no serial",
		"to be filled by o.e.m.", "00000000", "0000-0000", "0x00000000",
	} {
		if _, ok := fingerprintPhysicalIdentity("wwid", value, "", ""); ok {
			t.Errorf("placeholder hardware identity %q was accepted", value)
		}
	}
}

func TestStableIdentitiesRejectsInconsistentInstanceAndFingerprintPairs(t *testing.T) {
	tests := map[string][]PhysicalDevice{
		"one instance with two fingerprints": {
			{Name: "disk2", DeviceInstanceID: "darwin:iomedia:1", StableID: "sha256:" + strings.Repeat("a", 64), CapacityBytes: 100},
			{Name: "disk2", DeviceInstanceID: "darwin:iomedia:1", StableID: "sha256:" + strings.Repeat("b", 64), CapacityBytes: 100},
		},
		"one fingerprint with inconsistent capacities": {
			{Name: "sda", DeviceInstanceID: "linux:8:0", StableID: "sha256:" + strings.Repeat("c", 64), CapacityBytes: 100},
			{Name: "sda", DeviceInstanceID: "linux:8:0", StableID: "sha256:" + strings.Repeat("c", 64), CapacityBytes: 200},
		},
	}
	for name, devices := range tests {
		t.Run(name, func(t *testing.T) {
			if _, ok := stableIdentities(devices); ok {
				t.Fatal("inconsistent physical identity mapping was accepted")
			}
		})
	}
}

func TestStableIdentitiesRejectsMalformedFingerprint(t *testing.T) {
	for _, value := range []string{"", "sha256:short", "sha256:" + strings.Repeat("g", 64), "sha1:" + strings.Repeat("a", 40)} {
		devices := []PhysicalDevice{{
			Name: "disk2", DeviceInstanceID: "darwin:iomedia:1",
			StableID: value, CapacityBytes: 100,
		}}
		if _, ok := stableIdentities(devices); ok {
			t.Errorf("malformed fingerprint %q was accepted", value)
		}
	}
}

func TestCollectUnsupportedReportSerializesUnknownStorageFieldsExplicitly(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	report := Collect(context.Background(), &fakeSource{err: ErrSourceUnsupported}, sourcePath, destinationPath)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	source, ok := decoded["source"].(map[string]any)
	if !ok {
		t.Fatalf("source has type %T, want object", decoded["source"])
	}
	destination, ok := decoded["destination"].(map[string]any)
	if !ok {
		t.Fatalf("destination has type %T, want object", decoded["destination"])
	}
	for name, object := range map[string]map[string]any{"source": source, "destination": destination} {
		media, ok := object["physical_media"].([]any)
		if !ok || media == nil || len(media) != 0 {
			t.Errorf("%s physical_media = %#v, want empty array", name, object["physical_media"])
		}
	}
	if destination["read_only_known"] != false {
		t.Fatalf("read_only_known = %#v, want false for an unsupported provider", destination["read_only_known"])
	}
	if destination["read_only"] != false {
		t.Fatalf("read_only = %#v, want default false paired with read_only_known=false", destination["read_only"])
	}
	if report.Assessment != AssessmentBlocked || report.CollectionStatus != CollectionUnsupported {
		t.Fatalf("unsupported provider was not blocked: %#v", report)
	}
}

func TestCollectBlocksEveryNonOKSnapshotCollectionStatus(t *testing.T) {
	sourcePath, destinationPath := absoluteInventoryPaths(t)
	statuses := []string{
		CollectionPartial,
		CollectionUnsupported,
		CollectionUnavailable,
		CollectionTimedOut,
	}
	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			snapshot := validSnapshot()
			snapshot.CollectionStatus = status
			report := Collect(context.Background(), &fakeSource{snapshot: snapshot}, sourcePath, destinationPath)
			if report.Assessment != AssessmentBlocked {
				t.Fatalf("non-ok collection status %q was allowed to reach %q: %#v", status, report.Assessment, report)
			}
			if report.CollectionStatus != status {
				t.Fatalf("collection_status=%q, want %q", report.CollectionStatus, status)
			}
		})
	}
}

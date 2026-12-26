package windowsoffline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const testVolumeRef = "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"

type fakeSource struct {
	snapshot Snapshot
	err      error
	called   bool
}

func (source *fakeSource) Snapshot(context.Context) (Snapshot, error) {
	source.called = true
	return source.snapshot, source.err
}

func TestCollectRecognizesProbableWindowsInstallationWithoutAssumingDriveLetter(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		InspectedVolumes: 1,
		Volumes: []Volume{{
			Ref: testVolumeRef, FileSystem: "ntfs",
			DriveLetters: []string{}, InspectionStatus: VolumeAvailable,
			RootEntriesInspected: 12,
		}},
		Installations: []Installation{{
			VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
			KernelImagePresent: true, CoreLibraryPresent: true,
		}},
	}}
	report := Collect(context.Background(), source)
	if !source.called {
		t.Fatal("source was not queried")
	}
	if report.Status != StatusAvailable || report.VolumeCount != 1 || report.InstallationCount != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
	installation := report.Installations[0]
	if installation.Status != InstallProbable || !validSelectionID(installation.ID) {
		t.Fatalf("installation was not classified as probable: %#v", installation)
	}
	if len(report.Volumes[0].DriveLetters) != 0 {
		t.Fatalf("a drive letter was invented: %#v", report.Volumes[0].DriveLetters)
	}
	if report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked {
		t.Fatal("discovery must never mutate, write disks, or invoke tools")
	}
}

func TestCollectPreservesPartialAndUnknownEvidence(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusPartial,
		InspectedVolumes: 1,
		Volumes: []Volume{{
			Ref: testVolumeRef, FileSystem: "unknown",
			InspectionStatus: VolumeUnavailable,
		}},
		Installations: []Installation{{
			VolumeRef: testVolumeRef, WindowsDirectory: "Windows.old",
			SystemHivePresent: true,
		}},
		Warnings: []Warning{{Code: "volume_locked", Message: "El volumen no está accesible."}},
	}})
	if report.Status != StatusPartial || report.InstallationCount != 1 {
		t.Fatalf("partial evidence was lost: %#v", report)
	}
	if report.Installations[0].Status != InstallPartial {
		t.Fatalf("incomplete installation was upgraded: %#v", report.Installations[0])
	}
	if report.Volumes[0].FileSystem != "unknown" || report.Volumes[0].InspectionStatus != VolumeUnavailable {
		t.Fatalf("unknown volume state was changed: %#v", report.Volumes[0])
	}
}

func TestCollectRejectsUnsafeVolumeReferencesAndDirectoryNames(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		Volumes: []Volume{
			{Ref: "C:\\\\", FileSystem: "NTFS", InspectionStatus: VolumeAvailable},
			{Ref: testVolumeRef, FileSystem: "NTFS", InspectionStatus: VolumeAvailable},
		},
		Installations: []Installation{
			{VolumeRef: "C:\\\\", WindowsDirectory: "Windows", SystemHivePresent: true},
			{VolumeRef: testVolumeRef, WindowsDirectory: "..\\\\Windows", SystemHivePresent: true},
			{VolumeRef: testVolumeRef, WindowsDirectory: "Windows", SystemHivePresent: true},
		},
	}})
	if report.VolumeCount != 1 || report.InstallationCount != 1 {
		t.Fatalf("unsafe values were not rejected: %#v", report)
	}
	if report.Status != StatusPartial || len(report.Warnings) == 0 {
		t.Fatalf("rejected values must be visible as partial coverage: %#v", report)
	}
}

func TestCollectBoundsVolumesInstallationsAndWarnings(t *testing.T) {
	volumes := make([]Volume, MaxVolumes+2)
	for index := range volumes {
		volumes[index] = Volume{
			Ref: testVolumeRef, FileSystem: "NTFS",
			InspectionStatus: VolumeAvailable,
		}
	}
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable, Volumes: volumes,
		Installations: make([]Installation, MaxInstallations+5),
		Warnings: func() []Warning {
			values := make([]Warning, MaxWarnings+10)
			for index := range values {
				values[index] = Warning{Code: "warning", Message: "Aviso de prueba."}
			}
			return values
		}(),
	}})
	if !report.Truncated {
		t.Fatal("report should be truncated when source exceeds output bounds")
	}
	if report.VolumeCount > MaxVolumes || report.InstallationCount > MaxInstallations || len(report.Warnings) > MaxWarnings {
		t.Fatalf("output bounds exceeded: volumes=%d installations=%d warnings=%d", report.VolumeCount, report.InstallationCount, len(report.Warnings))
	}
}

func TestCollectFailsClosedForUnavailableAndCanceledSource(t *testing.T) {
	unavailable := Collect(context.Background(), nil)
	if unavailable.Status != StatusUnavailable || unavailable.MutationsApplied || unavailable.DiskWritesEnabled {
		t.Fatalf("unexpected unavailable report: %#v", unavailable)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &fakeSource{}
	canceled := Collect(ctx, source)
	if source.called || canceled.Status != StatusUnavailable || len(canceled.Warnings) == 0 {
		t.Fatalf("canceled discovery called the source or lost its warning: %#v", canceled)
	}
}

func TestCollectDoesNotExposeHiveContentsOrSecrets(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		Volumes:          []Volume{{Ref: testVolumeRef, FileSystem: "NTFS", InspectionStatus: VolumeAvailable}},
		Installations: []Installation{{
			VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
		}},
	}})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	encoded := strings.ToLower(string(raw))
	for _, forbidden := range []string{
		"bitlocker_key", "recovery_key", "serial_number", "username",
		"registry_values", "event_data", "command_line", "hive_contents",
	} {
		if strings.Contains(encoded, forbidden) {
			t.Errorf("report exposes forbidden field %q", forbidden)
		}
	}
	if report.PrivacyNotice == "" || report.ScopeNote == "" {
		t.Fatal("report must explain privacy and scope")
	}
}

func TestValidVolumeReferenceIsStrict(t *testing.T) {
	if !validVolumeRef(testVolumeRef) {
		t.Fatal("canonical volume GUID path rejected")
	}
	for _, value := range []string{
		"C:\\\\", "\\\\\\\\?\\\\Volume{}\\\\",
		"\\\\\\\\?\\\\Volume{0123456789ab-cdef-0123-456789abcdef}\\\\",
		"\\\\\\\\?\\\\Volume{01234567-89ab-cdef-0123-456789abcdeg}\\\\",
		"\\\\\\\\?\\\\Volume{01234567-89ab-cdef-0123-456789abcdef}",
	} {
		if validVolumeRef(value) {
			t.Errorf("invalid volume reference accepted: %q", value)
		}
	}
}

func TestStableInstallationIDSurvivesInventoryOrderingAndCaseChanges(t *testing.T) {
	first := Installation{
		VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
	}
	second := Installation{
		VolumeRef: strings.ToLower(testVolumeRef), WindowsDirectory: "windows",
	}
	firstID := stableInstallationID(first)
	if firstID != stableInstallationID(second) {
		t.Fatalf("equivalent volume and directory produced different IDs: %q / %q", firstID, stableInstallationID(second))
	}
	if !validSelectionID(firstID) || validSelectionID("win-001") || validSelectionID("win-xyz") {
		t.Fatalf("selection ID validation is not strict: %q", firstID)
	}
	other := Installation{VolumeRef: testVolumeRef, WindowsDirectory: "Windows.old"}
	if firstID == stableInstallationID(other) {
		t.Fatal("different installation directory reused a selection ID")
	}
}

func TestSelectInstallationRescansAndReturnsExactCandidate(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusPartial,
		InspectedVolumes: 1,
		Volumes: []Volume{{
			Ref: testVolumeRef, FileSystem: "NTFS",
			DriveLetters: []string{"E:"}, InspectionStatus: VolumeAvailable,
		}},
		Installations: []Installation{{
			VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
			SystemHivePresent: true, SoftwareHivePresent: true,
		}},
	}}
	inventory := Collect(context.Background(), source)
	if inventory.InstallationCount != 1 {
		t.Fatalf("expected one installation, got %d", inventory.InstallationCount)
	}
	selected := SelectInstallation(context.Background(), source, inventory.Installations[0].ID)
	if !source.called || !selected.Selected || selected.Status != StatusPartial {
		t.Fatalf("selection did not preserve current partial coverage: %#v", selected)
	}
	if selected.Installation.ID != inventory.Installations[0].ID ||
		selected.Installation.WindowsDirectory != "Windows" ||
		selected.Volume.Ref != testVolumeRef {
		t.Fatalf("selection returned another candidate: %#v", selected)
	}
	if selected.MutationsApplied || selected.DiskWritesEnabled || selected.ToolsInvoked {
		t.Fatal("selection must remain non-mutating")
	}
}

func TestSelectInstallationRejectsMalformedAndStaleIDs(t *testing.T) {
	malformed := SelectInstallation(context.Background(), &fakeSource{}, "win-001")
	if malformed.Selected || len(malformed.Warnings) == 0 || malformed.Status != StatusUnavailable {
		t.Fatalf("malformed selection was accepted: %#v", malformed)
	}
	staleID := stableInstallationID(Installation{
		VolumeRef: testVolumeRef, WindowsDirectory: "Windows",
	})
	stale := SelectInstallation(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		Volumes: []Volume{{
			Ref: testVolumeRef, FileSystem: "NTFS", InspectionStatus: VolumeAvailable,
		}},
	}}, staleID)
	if stale.Selected || stale.Status != StatusUnavailable || len(stale.Warnings) == 0 {
		t.Fatalf("stale selection was accepted: %#v", stale)
	}
}

func TestSelectInstallationHandlesMissingVolumeAndUnavailableSource(t *testing.T) {
	id := stableInstallationID(Installation{VolumeRef: testVolumeRef, WindowsDirectory: "Windows"})
	missingVolume := SelectInstallation(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusAvailable,
		Installations: []Installation{{
			ID: id, VolumeRef: testVolumeRef, WindowsDirectory: "Windows", SystemHivePresent: true,
		}},
	}}, id)
	if missingVolume.Selected || missingVolume.Status != StatusPartial {
		t.Fatalf("selection without its inspected volume should fail closed: %#v", missingVolume)
	}
	unavailable := SelectInstallation(context.Background(), nil, id)
	if unavailable.Selected || unavailable.Status != StatusUnavailable || len(unavailable.Warnings) == 0 {
		t.Fatalf("unavailable discovery source was hidden: %#v", unavailable)
	}
}


func backingJSONForTest(volumeRef, status string, mutations bool) []byte {
	value := struct {
		SchemaVersion          string `json:"schema_version"`
		VolumeRef              string `json:"volume_ref"`
		Status                 string `json:"status"`
		MutationsApplied       bool   `json:"mutations_applied"`
		DiskWritesEnabled      bool   `json:"disk_writes_enabled"`
		PhysicalReadOnlyProven bool   `json:"physical_read_only_proven"`
		ExclusiveAccessProven  bool   `json:"exclusive_access_proven"`
		ToolsInvoked           bool   `json:"tools_invoked"`
	}{
		SchemaVersion:    "1.0.0",
		VolumeRef:        volumeRef,
		Status:           status,
		MutationsApplied: mutations,
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

func TestCollectPreservesValidPhysicalBackingJSON(t *testing.T) {
	backing := backingJSONForTest(testVolumeRef, "unavailable", false)
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: StatusPartial,
		Volumes: []Volume{{
			Ref:              testVolumeRef,
			FileSystem:       "NTFS",
			InspectionStatus: VolumeAvailable,
			PhysicalBacking:  backing,
		}},
	}})
	if report.VolumeCount != 1 || string(report.Volumes[0].PhysicalBacking) != string(backing) {
		t.Fatalf("bounded physical backing JSON was lost: %#v", report.Volumes)
	}
}

func TestCollectRejectsInvalidOrMismatchedPhysicalBackingJSON(t *testing.T) {
	cases := []struct {
		name    string
		backing []byte
	}{
		{name: "invalid JSON", backing: []byte(`{"status":`)},
		{name: "wrong volume", backing: backingJSONForTest("\\\\?\\Volume{aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee}\\", "unavailable", false)},
		{name: "claims mutation", backing: backingJSONForTest(testVolumeRef, "partial", true)},
		{name: "oversized payload", backing: make([]byte, (1<<20)+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
				CollectionStatus: StatusAvailable,
				Volumes: []Volume{{
					Ref:              testVolumeRef,
					FileSystem:       "NTFS",
					InspectionStatus: VolumeAvailable,
					PhysicalBacking:  tc.backing,
				}},
			}})
			if len(report.Volumes) != 1 || len(report.Volumes[0].PhysicalBacking) != 0 {
				t.Fatalf("invalid physical backing JSON was retained: %#v", report.Volumes)
			}
			found := false
			for _, warning := range report.Warnings {
				if warning.Code == "windows_volume_backing_report_rejected" {
					found = true
				}
			}
			if !found || report.Status != StatusPartial {
				t.Fatalf("discarded backing JSON must be visible as partial coverage: %#v", report)
			}
		})
	}
}

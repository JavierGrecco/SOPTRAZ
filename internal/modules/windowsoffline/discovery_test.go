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
	if installation.Status != InstallProbable || installation.ID != "win-001" {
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

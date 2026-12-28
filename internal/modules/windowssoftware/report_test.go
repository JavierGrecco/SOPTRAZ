package windowssoftware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeSource struct {
	snapshot Snapshot
	err      error
}

func (source fakeSource) Snapshot(context.Context) (Snapshot, error) {
	return source.snapshot, source.err
}

func validEntry(name string) Entry {
	return Entry{
		DisplayName:      name,
		DisplayVersion:   "1.0",
		Publisher:        "Example Publisher",
		InstallScope:     ScopeMachine,
		RegistryView:     RegistryView64,
		InstallerType:    InstallerMSI,
		RestoreReadiness: "ready",
	}
}

func TestCollectSortsDeduplicatesAndKeepsInventoryOnly(t *testing.T) {
	report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
		CollectionStatus:      "available",
		InspectedKeys:         4,
		InspectedApplications: 3,
		Entries: []Entry{
			validEntry("Zeta"),
			validEntry("Alpha"),
			validEntry("Alpha"),
		},
	}})
	if report.Status != "available" || report.EntryCount != 2 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if report.Entries[0].DisplayName != "Alpha" || report.Entries[1].DisplayName != "Zeta" {
		t.Fatalf("entries are not sorted: %#v", report.Entries)
	}
	if report.Entries[0].RestoreReadiness != RestoreReadinessInventoryOnly {
		t.Fatal("source promoted an inventory entry to restorable")
	}
	if report.InstallerArtifactsCaptured || report.AutomaticRestoreEnabled || report.ExecutionEnabled || report.MutationsApplied || report.SecretsCollected {
		t.Fatal("read-only report exposed mutation or restore capabilities")
	}
}

func TestCollectRejectsUntrustedMetadata(t *testing.T) {
	report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries:          []Entry{validEntry("Spoof\u202e.exe")},
	}})
	if report.EntryCount != 0 || report.Status != "partial" || len(report.Warnings) == 0 {
		t.Fatalf("invalid metadata was not rejected: %#v", report)
	}
}

func TestCollectCapsEntriesAndWarnings(t *testing.T) {
	entries := make([]Entry, MaxEntries+2)
	for index := range entries {
		entries[index] = validEntry(fmt.Sprintf("Application-%04d", index))
	}
	warnings := make([]Warning, MaxWarnings+4)
	for index := range warnings {
		warnings[index] = Warning{
			Code:    fmt.Sprintf("warning_%02d", index),
			Message: "Partial registry coverage.",
		}
	}
	report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries:          entries,
		Warnings:         warnings,
	}})
	if report.EntryCount != MaxEntries || !report.Truncated || report.Status != "partial" {
		t.Fatalf("entry cap was not enforced: %#v", report)
	}
	if len(report.Warnings) != MaxWarnings {
		t.Fatalf("warning cap = %d, want %d", len(report.Warnings), MaxWarnings)
	}
}

func TestCollectRejectsUnknownEnumsAndOversizedFields(t *testing.T) {
	unknown := validEntry("Unknown")
	unknown.InstallScope = "other_user"
	large := validEntry(strings.Repeat("A", 257))
	report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries:          []Entry{unknown, large},
	}})
	if report.EntryCount != 0 || report.Status != "partial" {
		t.Fatalf("invalid entries were accepted: %#v", report)
	}
}

func TestCollectFailsClosedOnMissingSourceFailureOrCancellation(t *testing.T) {
	if report := Collect(context.Background(), nil); report.Status != "unavailable" || report.ExecutionEnabled {
		t.Fatalf("missing source: %#v", report)
	}
	if report := Collect(context.Background(), fakeSource{err: errors.New("registry failed")}); report.Status != "unavailable" || report.MutationsApplied {
		t.Fatalf("source failure: %#v", report)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report := Collect(ctx, fakeSource{snapshot: Snapshot{CollectionStatus: "available"}}); report.Status != "unavailable" || len(report.Warnings) == 0 {
		t.Fatalf("cancelled collection: %#v", report)
	}
}

func TestJSONExcludesInstallerCommandsPathsAndSecrets(t *testing.T) {
	report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries:          []Entry{validEntry("Office Suite")},
	}})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	output := strings.ToLower(string(raw))
	for _, forbidden := range []string{
		"uninstallstring",
		"quietuninstallstring",
		"install_location",
		"install_source",
		"product_code",
		"product_key",
		"license_key",
		"command_line",
		"executable_path",
		"credentials",
		"password",
	} {
		if strings.Contains(output, forbidden) {
			t.Errorf("report contains forbidden field %q", forbidden)
		}
	}
}

func FuzzCollectNormalizesRegistryMetadata(f *testing.F) {
	f.Add("Example App", "1.0", "Example Publisher")
	f.Add("App\u202e.exe", "1.0", "Publisher")
	f.Add(strings.Repeat("x", 300), "1.0", "Publisher")
	f.Fuzz(func(t *testing.T, name, version, publisher string) {
		report := Collect(context.Background(), fakeSource{snapshot: Snapshot{
			CollectionStatus: "available",
			Entries: []Entry{{
				DisplayName:    name,
				DisplayVersion: version,
				Publisher:      publisher,
				InstallScope:   ScopeMachine,
				RegistryView:   RegistryView64,
				InstallerType:  InstallerUnknown,
			}},
		}})
		if report.EntryCount > MaxEntries || len(report.Warnings) > MaxWarnings {
			t.Fatalf("report exceeded limits: %#v", report)
		}
		for _, entry := range report.Entries {
			if entry.RestoreReadiness != RestoreReadinessInventoryOnly {
				t.Fatal("fuzzed source promoted an entry")
			}
		}
	})
}

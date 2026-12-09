package windowsstartup

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type fakeSource struct {
	snapshot Snapshot
	err      error
	called   bool
}

func (source *fakeSource) Snapshot(context.Context) (Snapshot, error) {
	source.called = true
	return source.snapshot, source.err
}

func TestCollectNormalizesEntriesAndPreservesReadOnlyContract(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		InspectedKeys:    4,
		MissingKeys:      2,
		InspectedFolders:     2,
		MissingFolders:       0,
		InspectedTaskFolders: 1,
		InspectedTasks:       8,
		ScheduledTasks: []ScheduledTask{{
			Name:                     "SystemStartup",
			TaskEnabled:              true,
			TaskEnabledKnown:         true,
			BootTriggerCount:         1,
			EnabledBootTriggerCount:  1,
			LogonTriggerCount:        1,
			EnabledLogonTriggerCount: 0,
			BootTriggerEnabledKnown:  true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:         true,
		}},
		Entries: []Entry{
			{Name: "Updater", Kind: "run", Scope: "machine", RegistryView: "64_bit", ValueType: "REG_EXPAND_SZ"},
			{Name: "Cleaner", Kind: "run_once", Scope: "current_user", RegistryView: "shared", ValueType: "REG_SZ"},
			{Name: "Browser.lnk", Source: "startup_folder", Kind: "startup_shortcut", Scope: "current_user", RegistryView: "not_applicable", ValueType: "not_applicable"},
		},
	}}
	report := Collect(context.Background(), source)
	if !source.called {
		t.Fatal("source was not queried")
	}
	if report.Status != "available" || report.EntryCount != 3 || report.ScheduledTaskCount != 1 || report.InspectedTasks != 8 || report.InspectedTaskFolders != 1 || report.InspectedKeys != 4 || report.MissingKeys != 2 || report.InspectedFolders != 2 {
		t.Fatalf("unexpected report: %#v", report)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("startup report must never execute or mutate")
	}
	if report.Entries[0].Kind != "run_once" || report.Entries[1].Scope != "machine" || report.Entries[2].Source != "startup_folder" {
		t.Fatalf("entries were not normalized/sorted: %#v", report.Entries)
	}
}

func TestCollectRedactsControlAndFormatCharactersFromEntryNames(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries: []Entry{{
			Name:         "Up\u202edater\nService",
			Kind:         "run",
			Scope:        "current_user",
			RegistryView: "shared",
			ValueType:    "REG_SZ",
		}},
	}}
	report := Collect(context.Background(), source)
	if report.EntryCount != 1 || report.Entries[0].Name != "UpdaterService" {
		t.Fatalf("entry name was not sanitized: %#v", report.Entries)
	}
	if !strings.Contains(report.PrivacyNotice, "información personal") {
		t.Fatal("privacy notice must warn that registry value names can contain personal information")
	}
}

func TestCollectRejectsUnknownEntryMetadataAndBoundsOutput(t *testing.T) {
	entries := make([]Entry, MaxEntries+2)
	entries[0] = Entry{Name: "Bad", Kind: "process", Scope: "machine", RegistryView: "native", ValueType: "REG_SZ"}
	for index := 1; index < len(entries); index++ {
		entries[index] = Entry{
			Name:         fmt.Sprintf("Entry-%04d", index),
			Kind:         "run",
			Scope:        "machine",
			RegistryView: "native",
			ValueType:    "REG_SZ",
		}
	}
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries:          entries,
	}})
	if report.EntryCount != MaxEntries || !report.Truncated || report.Status != "partial" {
		t.Fatalf("output cap not enforced: status=%s count=%d truncated=%v", report.Status, report.EntryCount, report.Truncated)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("rejected metadata should be disclosed")
	}
}

func TestCollectUnavailableSourceFailsClosed(t *testing.T) {
	report := Collect(context.Background(), nil)
	if report.Status != "unavailable" || report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("unexpected unavailable report: %#v", report)
	}
}

func TestCollectNormalizesScheduledTaskMetadata(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		ScheduledTasks: []ScheduledTask{{
			Name:                     "Updater\u202eTask",
			TaskEnabled:              true,
			TaskEnabledKnown:         true,
			BootTriggerCount:         2,
			EnabledBootTriggerCount:  1,
			LogonTriggerCount:        1,
			EnabledLogonTriggerCount: 1,
			BootTriggerEnabledKnown:  true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:         true,
		}},
	}}
	report := Collect(context.Background(), source)
	if report.ScheduledTaskCount != 1 || report.ScheduledTasks[0].Name != "UpdaterTask" {
		t.Fatalf("scheduled task name was not normalized: %#v", report.ScheduledTasks)
	}
	task := report.ScheduledTasks[0]
	if !task.TaskEnabledKnown || !task.TaskEnabled || !task.BootTriggerEnabledKnown || !task.LogonTriggerEnabledKnown || task.BootTriggerCount != 2 || task.EnabledBootTriggerCount != 1 || task.LogonTriggerCount != 1 || task.EnabledLogonTriggerCount != 1 {
		t.Fatalf("scheduled task flags/counts were not preserved: %#v", task)
	}
}

func TestCollectRejectsContradictoryScheduledTaskCounts(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		ScheduledTasks: []ScheduledTask{{
			Name:                    "Invalid",
			TaskEnabledKnown:        true,
			BootTriggerCount:        1,
			EnabledBootTriggerCount: 2,
			BootTriggerEnabledKnown: true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:        true,
		}},
	}})
	if report.ScheduledTaskCount != 0 || report.Status != "partial" || len(report.Warnings) == 0 {
		t.Fatalf("invalid task counts were not rejected: %#v", report)
	}
}

func TestCollectNormalizesScheduledTaskMetadata(t *testing.T) {
	source := &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		ScheduledTasks: []ScheduledTask{{
			Name:                     "Updater\u202eTask",
			TaskEnabled:              true,
			TaskEnabledKnown:         true,
			BootTriggerCount:         2,
			EnabledBootTriggerCount:  1,
			LogonTriggerCount:        1,
			EnabledLogonTriggerCount: 1,
			BootTriggerEnabledKnown:  true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:         true,
		}},
	}}
	report := Collect(context.Background(), source)
	if report.ScheduledTaskCount != 1 || report.ScheduledTasks[0].Name != "UpdaterTask" {
		t.Fatalf("scheduled task name was not normalized: %#v", report.ScheduledTasks)
	}
	task := report.ScheduledTasks[0]
	if !task.TaskEnabledKnown || !task.TaskEnabled || !task.BootTriggerEnabledKnown || !task.LogonTriggerEnabledKnown || task.BootTriggerCount != 2 || task.EnabledBootTriggerCount != 1 || task.LogonTriggerCount != 1 || task.EnabledLogonTriggerCount != 1 {
		t.Fatalf("scheduled task flags/counts were not preserved: %#v", task)
	}
}

func TestCollectPreservesUnknownTaskAndTriggerStates(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus:  "partial",
		UnclassifiedTasks: 2,
		ScheduledTasks: []ScheduledTask{{
			Name:             "PartiallyReadable",
			BootTriggerCount: 1,
			TriggersComplete: false,
		}},
	}})
	if report.UnclassifiedTasks != 2 || report.ScheduledTaskCount != 1 || report.Status != "partial" {
		t.Fatalf("unknown task coverage was not preserved: %#v", report)
	}
	if report.ScheduledTasks[0].BootTriggerEnabledKnown || report.ScheduledTasks[0].LogonTriggerEnabledKnown {
		t.Fatalf("unknown trigger state was converted to known: %#v", report.ScheduledTasks[0])
	}
}

func TestCollectRejectsContradictoryScheduledTaskCounts(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		ScheduledTasks: []ScheduledTask{{
			Name:                    "Invalid",
			TaskEnabledKnown:        true,
			BootTriggerCount:        1,
			EnabledBootTriggerCount: 2,
			BootTriggerEnabledKnown: true,
			LogonTriggerEnabledKnown: true,
			TriggersComplete:        true,
		}},
	}})
	if report.ScheduledTaskCount != 0 || report.Status != "partial" || len(report.Warnings) == 0 {
		t.Fatalf("invalid task counts were not rejected: %#v", report)
	}
}

func TestJSONDoesNotContainCommandDataFields(t *testing.T) {
	report := Collect(context.Background(), &fakeSource{snapshot: Snapshot{
		CollectionStatus: "available",
		Entries: []Entry{{
			Name:         "CloudSync",
			Kind:         "run",
			Scope:        "current_user",
			RegistryView: "shared",
			ValueType:    "REG_EXPAND_SZ",
		}},
	}})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(raw))
	for _, forbidden := range []string{"command_line", "commandline", "arguments", "executable_path", "environment", "user_name", "value_data", "task_xml", "task_actions", "principal_name"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("report exposes forbidden field %q", forbidden)
		}
	}
}

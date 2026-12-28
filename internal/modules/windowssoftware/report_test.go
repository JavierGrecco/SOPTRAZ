package windowssoftware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeSource struct { snapshot Snapshot; err error }
func (s fakeSource) Snapshot(context.Context) (Snapshot,error) { return s.snapshot,s.err }

func validEntry(name string) Entry {
	return Entry{
		DisplayName:name, DisplayVersion:"1.0", Publisher:"Example Publisher",
		InstallScope:ScopeMachine, RegistryView:RegistryView64,
		InstallerType:InstallerMSI, RestoreReadiness:"ready",
	}
}

func TestCollectSortsDeduplicatesAndKeepsInventoryOnly(t *testing.T) {
	report:=Collect(context.Background(),fakeSource{snapshot:Snapshot{
		CollectionStatus:"available",InspectedKeys:4,InspectedApplications:3,
		Entries:[]Entry{validEntry("Zeta"),validEntry("Alpha"),validEntry("Alpha")},
	}})
	if report.Status!="available"||report.EntryCount!=2 { t.Fatalf("unexpected report: %#v",report) }
	if report.Entries[0].DisplayName!="Alpha"||report.Entries[1].DisplayName!="Zeta" { t.Fatalf("not sorted: %#v",report.Entries) }
	if report.Entries[0].RestoreReadiness!=RestoreReadinessInventoryOnly { t.Fatal("source promoted inventory entry to restorable") }
	if report.InstallerArtifactsCaptured||report.AutomaticRestoreEnabled||report.ExecutionEnabled||report.MutationsApplied||report.SecretsCollected { t.Fatal("read-only report exposed capabilities") }
}

func TestCollectRejectsUntrustedMetadataAndCapsOutput(t *testing.T) {
	entries:=make([]Entry,MaxEntries+2)
	for i:=range entries { entries[i]=validEntry(fmt.Sprintf("App-%04d",i)) }
	entries[0]=validEntry("Spoof\u202e.exe")
	report:=Collect(context.Background(),fakeSource{snapshot:Snapshot{CollectionStatus:"available",Entries:entries}})
	if report.EntryCount!=MaxEntries||!report.Truncated||report.Status!="partial"||len(report.Warnings)==0 { t.Fatalf("limits or invalid metadata not enforced: %#v",report) }
}

func TestCollectRejectsUnknownEnumsAndOversizedFields(t *testing.T) {
	unknown:=validEntry("Unknown");unknown.InstallScope="other_user"
	large:=validEntry(strings.Repeat("A",257))
	report:=Collect(context.Background(),fakeSource{snapshot:Snapshot{CollectionStatus:"available",Entries:[]Entry{unknown,large}}})
	if report.EntryCount!=0||report.Status!="partial" { t.Fatalf("invalid entries were accepted: %#v",report) }
}

func TestCollectFailsClosedOnMissingSourceFailureOrCancellation(t *testing.T) {
	if got:=Collect(context.Background(),nil);got.Status!="unavailable"||got.ExecutionEnabled { t.Fatalf("missing source: %#v",got) }
	if got:=Collect(context.Background(),fakeSource{err:errors.New("registry failed")});got.Status!="unavailable"||got.MutationsApplied { t.Fatalf("source failure: %#v",got) }
	ctx,cancel:=context.WithCancel(context.Background());cancel()
	if got:=Collect(ctx,fakeSource{snapshot:Snapshot{CollectionStatus:"available"}});got.Status!="unavailable"||len(got.Warnings)==0 { t.Fatalf("cancellation: %#v",got) }
}

func TestJSONExcludesInstallerCommandsPathsAndSecrets(t *testing.T) {
	report:=Collect(context.Background(),fakeSource{snapshot:Snapshot{CollectionStatus:"available",Entries:[]Entry{validEntry("Office Suite")}}})
	raw,err:=json.Marshal(report);if err!=nil { t.Fatal(err) }
	text:=strings.ToLower(string(raw))
	for _,forbidden:=range []string{"uninstallstring","quietuninstallstring","install_location","install_source","product_code","product_key","license_key","command_line","executable_path","credentials","password"} {
		if strings.Contains(text,forbidden) { t.Errorf("report contains forbidden field %q",forbidden) }
	}
}

func FuzzCollectNormalizesRegistryMetadata(f *testing.F) {
	f.Add("Example App","1.0","Example Publisher")
	f.Add("App\u202e.exe","1.0","Publisher")
	f.Add(strings.Repeat("x",300),"1.0","Publisher")
	f.Fuzz(func(t *testing.T,name,version,publisher string) {
		report:=Collect(context.Background(),fakeSource{snapshot:Snapshot{CollectionStatus:"available",Entries:[]Entry{{
			DisplayName:name,DisplayVersion:version,Publisher:publisher,
			InstallScope:ScopeMachine,RegistryView:RegistryView64,InstallerType:InstallerUnknown,
		}}}})
		if report.EntryCount>MaxEntries||len(report.Warnings)>MaxWarnings { t.Fatalf("report exceeded limits: %#v",report) }
		for _,entry:=range report.Entries { if entry.RestoreReadiness!=RestoreReadinessInventoryOnly { t.Fatal("fuzzed source promoted an entry") } }
	})
}

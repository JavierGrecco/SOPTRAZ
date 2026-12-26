package securityevidence

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseLogonSuccessUsesNamedFields(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4624</EventID><EventRecordID>42</EventRecordID><TimeCreated SystemTime="2026-12-11T10:00:00.000Z"/><Channel>Security</Channel></System><EventData><Data Name="TargetUserSid">S-1-5-21-1</Data><Data Name="TargetUserName">tecnico</Data><Data Name="TargetDomainName">EMPRESA</Data><Data Name="TargetLogonId">0x1234</Data><Data Name="LogonType">10</Data><Data Name="IpAddress">192.0.2.15</Data><Data Name="WorkstationName">NOTEBOOK-01</Data><Data Name="CommandLine">should-not-be-copied</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	event := parsed.Event
	if parsed.Provider != "Microsoft-Windows-Security-Auditing" || parsed.Channel != "Security" || event.Provider != parsed.Provider {
		t.Fatalf("bad event provenance: %#v", parsed)
	}
	if event.EventID != 4624 || event.RecordID != 42 || event.Target == nil || event.Target.Name != "tecnico" || event.Target.Domain != "EMPRESA" {
		t.Fatalf("unexpected normalized event: %#v", event)
	}
	if event.LogonType == nil || *event.LogonType != 10 || event.SourceAddress != "192.0.2.15" {
		t.Fatalf("missing logon metadata: %#v", event)
	}
	encoded, _ := json.Marshal(event)
	if strings.Contains(string(encoded), "should-not-be-copied") || strings.Contains(string(encoded), "CommandLine") {
		t.Fatalf("unapproved event data leaked: %s", encoded)
	}
}

func TestParseSecurityLogClearedReadsOnlyLogFileClearedUserData(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Eventlog"/><EventID>1102</EventID><EventRecordID>9</EventRecordID><TimeCreated SystemTime="2026-12-11T09:00:00Z"/><Channel>Security</Channel></System><UserData><LogFileCleared xmlns="http://manifests.microsoft.com/win/2004/08/windows/eventlog"><SubjectUserSid>S-1-5-21-2</SubjectUserSid><SubjectUserName>admin</SubjectUserName><SubjectDomainName>EMPRESA</SubjectDomainName><SubjectLogonId>0x55</SubjectLogonId><OtherPrivateField>do-not-copy</OtherPrivateField></LogFileCleared></UserData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Actor == nil || parsed.Event.Actor.Name != "admin" || parsed.Event.SubjectLogonID != "0x55" {
		t.Fatalf("1102 actor not extracted: %#v", parsed.Event)
	}
	encoded, _ := json.Marshal(parsed.Event)
	if strings.Contains(string(encoded), "do-not-copy") {
		t.Fatalf("non-allowlisted UserData leaked: %s", encoded)
	}
}

func TestParseProcessCreationNeverReadsCommandLine(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4688</EventID><EventRecordID>77</EventRecordID><TimeCreated SystemTime="2026-12-11T08:00:00Z"/><Channel>Security</Channel></System><EventData><Data Name="SubjectUserSid">S-1-5-21-3</Data><Data Name="SubjectUserName">tecnico</Data><Data Name="SubjectLogonId">0x333</Data><Data Name="NewProcessId">0x2bc</Data><Data Name="NewProcessName">C:\Windows\Temp\winword.exe</Data><Data Name="ParentProcessName">C:\Windows\explorer.exe</Data><Data Name="ProcessId">0xe74</Data><Data Name="TokenElevationType">%%1938</Data><Data Name="CommandLine">--password secret-value</Data></EventData></Event>`
	if _, err := parseWindowsSecurityEventXML(raw, false); err == nil {
		t.Fatal("4688 should require explicit process opt-in")
	}
	parsed, err := parseWindowsSecurityEventXML(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.ProcessName == "" || parsed.Event.ParentProcessName == "" || parsed.Event.ProcessID != "0x2bc" || parsed.Event.CreatorProcessID != "0xe74" || parsed.Event.TokenElevationType != "%%1938" || parsed.Event.TokenElevationLabel != "Limitado" {
		t.Fatalf("process metadata missing: %#v", parsed.Event)
	}
	encoded, _ := json.Marshal(parsed.Event)
	if strings.Contains(string(encoded), "secret-value") || strings.Contains(string(encoded), "CommandLine") {
		t.Fatalf("command line leaked: %s", encoded)
	}
}

func TestParseAuditMessageLossIsCriticalAndDoesNotCopyUnapprovedPayload(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4612</EventID><EventRecordID>11</EventRecordID><TimeCreated SystemTime="2026-12-11T09:30:00Z"/><Channel>Security</Channel></System><EventData><Data Name="UnapprovedDiagnosticPayload">private-audit-count</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Category != "audit_events_lost" || parsed.Event.Severity != "critical" || parsed.Event.Actor != nil {
		t.Fatalf("audit loss was not classified conservatively: %#v", parsed.Event)
	}
	encoded, _ := json.Marshal(parsed.Event)
	if strings.Contains(string(encoded), "private-audit-count") || strings.Contains(string(encoded), "UnapprovedDiagnosticPayload") {
		t.Fatalf("unapproved audit loss payload leaked: %s", encoded)
	}
}

func TestParseSystemTimeChangePreservesOldNewTimeAndProcess(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4616</EventID><EventRecordID>12</EventRecordID><TimeCreated SystemTime="2026-12-11T09:31:00Z"/><Channel>Security</Channel></System><EventData><Data Name="SubjectUserSid">S-1-5-19</Data><Data Name="SubjectUserName">LOCAL SERVICE</Data><Data Name="SubjectDomainName">NT AUTHORITY</Data><Data Name="SubjectLogonId">0x3e5</Data><Data Name="PreviousTime">2026-12-11T09:30:00.000000000Z</Data><Data Name="NewTime">2026-12-11T09:30:01.250000000Z</Data><Data Name="ProcessId">0x1074</Data><Data Name="ProcessName">C:\Windows\System32\svchost.exe</Data><Data Name="CommandLine">must-not-be-copied</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Category != "system_time_changed" || parsed.Event.Severity != "review" {
		t.Fatalf("clock change event classification mismatch: %#v", parsed.Event)
	}
	if parsed.Event.Actor == nil || parsed.Event.Actor.Name != "LOCAL SERVICE" || parsed.Event.SubjectLogonID != "0x3e5" {
		t.Fatalf("clock change actor missing: %#v", parsed.Event)
	}
	if parsed.Event.PreviousTime == nil || parsed.Event.NewTime == nil {
		t.Fatalf("clock adjustment values missing: %#v", parsed.Event)
	}
	if !parsed.Event.PreviousTime.Equal(time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)) ||
		!parsed.Event.NewTime.Equal(time.Date(2026, 12, 11, 9, 30, 1, 250000000, time.UTC)) {
		t.Fatalf("clock adjustment times are wrong: %#v", parsed.Event)
	}
	if parsed.Event.ProcessID != "0x1074" || parsed.Event.ProcessName == "" || parsed.Event.CreatorProcessID != "" {
		t.Fatalf("clock change process attribution mismatch: %#v", parsed.Event)
	}
	encoded, _ := json.Marshal(parsed.Event)
	if strings.Contains(string(encoded), "must-not-be-copied") || strings.Contains(string(encoded), "CommandLine") {
		t.Fatalf("unapproved clock change payload leaked: %s", encoded)
	}
}
func TestParseRejectsNonSecurityChannelsAndUntrustedProviders(t *testing.T) {
	valid := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4624</EventID><EventRecordID>1</EventRecordID><TimeCreated SystemTime="2026-12-11T10:00:00Z"/><Channel>Security</Channel></System><EventData/></Event>`
	if _, err := parseWindowsSecurityEventXML(strings.Replace(valid, "<Channel>Security</Channel>", "<Channel>System</Channel>", 1), false); err == nil {
		t.Fatal("System channel must be rejected")
	}
	if _, err := parseWindowsSecurityEventXML(strings.Replace(valid, "Microsoft-Windows-Security-Auditing", "unexpected-provider", 1), false); err == nil {
		t.Fatal("unexpected provider must be rejected")
	}
	if _, err := parseWindowsSecurityEventXML(strings.Replace(valid, "<EventID>4624</EventID>", "<EventID>9999</EventID>", 1), false); err == nil {
		t.Fatal("unexpected event ID must be rejected")
	}
}

func TestParseDuplicateFieldIsNotTrusted(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4624</EventID><EventRecordID>1</EventRecordID><TimeCreated SystemTime="2026-12-11T10:00:00Z"/><Channel>Security</Channel></System><EventData><Data Name="TargetUserName">first</Data><Data Name="TargetUserName">second</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Target != nil && parsed.Event.Target.Name != "" {
		t.Fatalf("duplicate value was trusted: %#v", parsed.Event.Target)
	}
}

func FuzzParseWindowsSecurityEventXML(f *testing.F) {
	f.Add(`<Event><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4624</EventID></System><EventData/></Event>`, false)
	f.Add(`<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Eventlog"/><EventID>1102</EventID><Channel>Security</Channel></System><UserData><LogFileCleared/></UserData></Event>`, false)
	f.Fuzz(func(t *testing.T, raw string, includeProcesses bool) {
		if len(raw) > maxSecurityEventXMLBytes {
			return
		}
		_, _ = parseWindowsSecurityEventXML(raw, includeProcesses)
	})
}
func TestParseExplicitCredentialsIncludesTargetServerButNotOtherPayload(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4648</EventID><EventRecordID>88</EventRecordID><TimeCreated SystemTime="2026-12-11T08:10:00Z"/><Channel>Security</Channel></System><EventData><Data Name="SubjectUserSid">S-1-5-21-9</Data><Data Name="SubjectUserName">tecnico</Data><Data Name="SubjectDomainName">EMPRESA</Data><Data Name="SubjectLogonId">0x9</Data><Data Name="TargetUserName">administrador</Data><Data Name="TargetDomainName">EMPRESA</Data><Data Name="TargetServerName">fileserver-01</Data><Data Name="ProcessId">0x100</Data><Data Name="ProcessName">C:\Windows\System32\runas.exe</Data><Data Name="TargetInfo">private-extra-data</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Actor == nil || parsed.Event.Actor.Name != "tecnico" {
		t.Fatalf("actor not parsed: %#v", parsed.Event.Actor)
	}
	if parsed.Event.Target == nil || parsed.Event.Target.Name != "administrador" || parsed.Event.TargetServer != "fileserver-01" {
		t.Fatalf("target not parsed: %#v", parsed.Event)
	}
	if parsed.Event.ProcessID != "0x100" || parsed.Event.ProcessName == "" {
		t.Fatalf("process context missing: %#v", parsed.Event)
	}
	encoded, _ := json.Marshal(parsed.Event)
	if strings.Contains(string(encoded), "private-extra-data") {
		t.Fatalf("non-allowlisted data leaked: %s", encoded)
	}
}

func TestParseLocalGroupMemberChangeSeparatesActorGroupAndMember(t *testing.T) {
	raw := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4732</EventID><EventRecordID>99</EventRecordID><TimeCreated SystemTime="2026-12-11T08:20:00Z"/><Channel>Security</Channel></System><EventData><Data Name="SubjectUserSid">S-1-5-21-1</Data><Data Name="SubjectUserName">admin</Data><Data Name="SubjectDomainName">EMPRESA</Data><Data Name="SubjectLogonId">0x1</Data><Data Name="MemberSid">S-1-5-21-8</Data><Data Name="MemberName">nuevo-usuario</Data><Data Name="TargetUserName">Administrators</Data><Data Name="TargetDomainName">BUILTIN</Data><Data Name="TargetSid">S-1-5-32-544</Data></EventData></Event>`
	parsed, err := parseWindowsSecurityEventXML(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Event.Actor == nil || parsed.Event.Actor.Name != "admin" {
		t.Fatalf("actor not parsed: %#v", parsed.Event.Actor)
	}
	if parsed.Event.Target == nil || parsed.Event.Target.Name != "Administrators" {
		t.Fatalf("group target not parsed: %#v", parsed.Event.Target)
	}
	if parsed.Event.Member == nil || parsed.Event.Member.Name != "nuevo-usuario" || parsed.Event.Member.SID != "S-1-5-21-8" {
		t.Fatalf("member not parsed: %#v", parsed.Event.Member)
	}
}

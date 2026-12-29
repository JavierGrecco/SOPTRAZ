package windowsoffline

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func eventXML(provider, eventID, level, data string) []byte {
	return []byte("<Event xmlns=\"http://schemas.microsoft.com/win/2004/08/events/event\"><System><Provider Name=\"" +
		provider + "\"/><EventID>" + eventID + "</EventID><Level>" + level +
		"</Level><TimeCreated SystemTime=\"2026-12-29T18:30:00.1234567Z\"/><EventRecordID>42</EventRecordID></System>" +
		data + "</Event>")
}

func TestParseOfflineEVTXEventXMLNormalizesBootEvent(t *testing.T) {
	summary, matched, err := ParseOfflineEVTXEventXML(EVTXChannelSystem, eventXML("Microsoft-Windows-Kernel-Power", "41", "1", ""))
	if err != nil || !matched {
		t.Fatalf("parse result matched=%t err=%v", matched, err)
	}
	if summary.Category != "unexpected_shutdown" || summary.Provider != "Microsoft-Windows-Kernel-Power" ||
		summary.EventID != 41 || summary.Level != "critical" ||
		summary.Timestamp != "2026-12-29T18:30:00.1234567Z" || summary.RecordID != 42 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestParseOfflineEVTXEventXMLExtractsOnlyBugcheckCode(t *testing.T) {
	xmlData := "<EventData><Data Name=\"BugcheckCode\">0x0000007e</Data><Data Name=\"Param1\">0xfffffff</Data><Data Name=\"User\">sensitive-user</Data></EventData>"
	summary, matched, err := ParseOfflineEVTXEventXML(EVTXChannelSystem,
		eventXML("Microsoft-Windows-WER-SystemErrorReporting", "1001", "2", xmlData))
	if err != nil || !matched {
		t.Fatalf("parse result matched=%t err=%v", matched, err)
	}
	if summary.Category != "bugcheck" || summary.BugcheckCode != "0x0000007E" {
		t.Fatalf("bugcheck summary missing: %+v", summary)
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "sensitive-user") || strings.Contains(string(raw), "Param1") {
		t.Fatal("summary exposed data outside the explicit allowlist")
	}
}

func TestParseOfflineEVTXEventXMLIgnoresEventsOutsideAllowlist(t *testing.T) {
	summary, matched, err := ParseOfflineEVTXEventXML(EVTXChannelSystem, eventXML("Security-Auditing", "4624", "0", ""))
	if err != nil || matched || summary != (OfflineEVTXEventSummary{}) {
		t.Fatalf("unlisted event was not ignored: summary=%+v matched=%t err=%v", summary, matched, err)
	}
	_, matched, err = ParseOfflineEVTXEventXML(EVTXChannelApplication,
		eventXML("Microsoft-Windows-Kernel-Power", "41", "1", ""))
	if err != nil || matched {
		t.Fatalf("System event was accepted from Application channel: matched=%t err=%v", matched, err)
	}
}

func TestParseOfflineEVTXEventXMLRejectsMalformedAndUnsafeInput(t *testing.T) {
	valid := eventXML("EventLog", "6008", "2", "")
	cases := [][]byte{
		nil,
		[]byte("<Event><System><EventID>6008</EventID></System></Event><Event/>"),
		[]byte("<!DOCTYPE Event [<!ENTITY x \"boom\">]><Event><System/></Event>"),
		[]byte(strings.Repeat("x", EVTXEventAnalysisMaxXMLBytes+1)),
		eventXML("EventLog", "not-an-id", "2", ""),
		valid[:len(valid)-5],
	}
	for index, candidate := range cases {
		if _, _, err := ParseOfflineEVTXEventXML(EVTXChannelSystem, candidate); !errors.Is(err, ErrEVTXEventXMLInvalid) {
			t.Errorf("case %d error=%v, want ErrEVTXEventXMLInvalid", index, err)
		}
	}
}

func TestParseOfflineEVTXEventXMLRejectsAmbiguousBugcheckFields(t *testing.T) {
	data := "<EventData><Data Name=\"BugcheckCode\">126</Data><Data Name=\"BugcheckCode\">127</Data></EventData>"
	if _, _, err := ParseOfflineEVTXEventXML(EVTXChannelSystem,
		eventXML("Microsoft-Windows-WER-SystemErrorReporting", "1001", "2", data)); !errors.Is(err, ErrEVTXEventXMLInvalid) {
		t.Fatalf("duplicate fields were not rejected: %v", err)
	}
}

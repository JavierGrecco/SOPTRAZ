package windowsoffline

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	EVTXEventAnalysisMaxXMLBytes   = 64 << 10
	EVTXEventAnalysisMaxDataFields = 128
)

const windowsEventXMLNamespace = "http://schemas.microsoft.com/win/2004/08/events/event"

var ErrEVTXEventXMLInvalid = errors.New("offline EVTX event XML is invalid")

// OfflineEVTXEventSummary intentionally contains only normalized, low-risk
// fields. It never exposes raw XML, rendered messages, usernames, command
// lines, file paths, computer names, SIDs or arbitrary EventData values.
type OfflineEVTXEventSummary struct {
	Timestamp    string "json:\"timestamp,omitempty\""
	Category     string "json:\"category\""
	Provider     string "json:\"provider\""
	EventID      uint16 "json:\"event_id\""
	Level        string "json:\"level\""
	RecordID     uint64 "json:\"record_id,omitempty\""
	BugcheckCode string "json:\"bugcheck_code,omitempty\""
}

type offlineEVTXEventXML struct {
	XMLName xml.Name "xml:\"Event\""
	System  struct {
		Provider struct {
			Name string "xml:\"Name,attr\""
		} "xml:\"Provider\""
		EventID       string "xml:\"EventID\""
		Level         string "xml:\"Level\""
		TimeCreated struct {
			SystemTime string "xml:\"SystemTime,attr\""
		} "xml:\"TimeCreated\""
		EventRecordID string "xml:\"EventRecordID\""
	} "xml:\"System\""
	EventData struct {
		Data []struct {
			Name  string "xml:\"Name,attr\""
			Value string "xml:\",chardata\""
		} "xml:\"Data\""
	} "xml:\"EventData\""
}

type offlineEVTXEventRule struct {
	provider string
	eventID  uint16
	category string
}

var offlineEVTXSystemRules = []offlineEVTXEventRule{
	{"Microsoft-Windows-Kernel-General", 12, "boot"},
	{"Microsoft-Windows-Kernel-General", 13, "shutdown"},
	{"EventLog", 6005, "boot"},
	{"EventLog", 6006, "shutdown"},
	{"EventLog", 6008, "unexpected_shutdown"},
	{"Microsoft-Windows-Kernel-Power", 41, "unexpected_shutdown"},
	{"Microsoft-Windows-WER-SystemErrorReporting", 1001, "bugcheck"},
	{"Service Control Manager", 7000, "service_failure"},
	{"Service Control Manager", 7001, "service_dependency_failure"},
	{"Service Control Manager", 7009, "service_timeout"},
	{"Service Control Manager", 7011, "service_timeout"},
	{"Service Control Manager", 7023, "service_failure"},
	{"Service Control Manager", 7024, "service_failure"},
	{"Service Control Manager", 7031, "service_terminated"},
	{"Service Control Manager", 7034, "service_terminated"},
	{"Disk", 7, "storage_error"},
	{"Disk", 11, "storage_error"},
	{"Disk", 51, "storage_io_warning"},
	{"Disk", 153, "storage_retry"},
	{"Disk", 157, "storage_removed"},
	{"storahci", 129, "storage_reset"},
	{"stornvme", 129, "storage_reset"},
	{"Microsoft-Windows-StorPort", 129, "storage_reset"},
	{"Ntfs", 55, "filesystem_error"},
	{"Ntfs", 98, "filesystem_check"},
	{"Ntfs", 140, "filesystem_error"},
	{"Microsoft-Windows-Kernel-PnP", 219, "driver_load_warning"},
}

var offlineEVTXApplicationRules = []offlineEVTXEventRule{
	{"Application Error", 1000, "application_crash"},
	{"Windows Error Reporting", 1001, "application_error_report"},
	{"Application Hang", 1002, "application_hang"},
}

// ParseOfflineEVTXEventXML accepts one rendered Windows Event XML document.
// Events outside the explicit provider/ID allowlist are ignored. Parsing is
// bounded and rejects DTDs, entities, unexpected roots and duplicate data
// names; no arbitrary event payload is returned.
func ParseOfflineEVTXEventXML(channel string, raw []byte) (OfflineEVTXEventSummary, bool, error) {
	var summary OfflineEVTXEventSummary
	if len(raw) == 0 || len(raw) > EVTXEventAnalysisMaxXMLBytes {
		return summary, false, fmt.Errorf("%w: event size outside bounds", ErrEVTXEventXMLInvalid)
	}
	upper := bytes.ToUpper(raw)
	if bytes.Contains(upper, []byte("<!DOCTYPE")) || bytes.Contains(upper, []byte("<!ENTITY")) {
		return summary, false, fmt.Errorf("%w: DTD and entity declarations are forbidden", ErrEVTXEventXMLInvalid)
	}

	canonicalChannel, _, err := normalizeEVTXChannel(channel)
	if err != nil {
		return summary, false, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = true
	var event offlineEVTXEventXML
	if err := decoder.Decode(&event); err != nil {
		return summary, false, fmt.Errorf("%w: decode: %v", ErrEVTXEventXMLInvalid, err)
	}
	if event.XMLName.Local != "Event" ||
		(event.XMLName.Space != "" && event.XMLName.Space != windowsEventXMLNamespace) {
		return summary, false, fmt.Errorf("%w: unexpected event root or namespace", ErrEVTXEventXMLInvalid)
	}
	for {
		token, tokenErr := decoder.Token()
		if tokenErr == io.EOF {
			break
		}
		if tokenErr != nil {
			return summary, false, fmt.Errorf("%w: trailing XML: %v", ErrEVTXEventXMLInvalid, tokenErr)
		}
		switch value := token.(type) {
		case xml.StartElement, xml.Directive:
			return summary, false, fmt.Errorf("%w: extra document content is forbidden", ErrEVTXEventXMLInvalid)
		case xml.CharData:
			if strings.TrimSpace(string(value)) != "" {
				return summary, false, fmt.Errorf("%w: trailing character data is forbidden", ErrEVTXEventXMLInvalid)
			}
		}
	}

	provider := strings.TrimSpace(event.System.Provider.Name)
	if provider == "" || len(provider) > 128 {
		return summary, false, fmt.Errorf("%w: provider is missing or too long", ErrEVTXEventXMLInvalid)
	}
	eventIDValue, err := strconv.ParseUint(strings.TrimSpace(event.System.EventID), 10, 16)
	if err != nil || eventIDValue == 0 {
		return summary, false, fmt.Errorf("%w: event ID is invalid", ErrEVTXEventXMLInvalid)
	}
	eventID := uint16(eventIDValue)

	rule, matched := matchOfflineEVTXRule(canonicalChannel, provider, eventID)
	if !matched {
		return OfflineEVTXEventSummary{}, false, nil
	}

	summary = OfflineEVTXEventSummary{
		Category: rule.category,
		Provider: rule.provider,
		EventID:  eventID,
		Level:    parseOfflineEVTXLevel(strings.TrimSpace(event.System.Level)),
	}
	if rawTime := strings.TrimSpace(event.System.TimeCreated.SystemTime); rawTime != "" {
		parsed, parseErr := time.Parse(time.RFC3339Nano, rawTime)
		if parseErr != nil {
			return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: timestamp is invalid", ErrEVTXEventXMLInvalid)
		}
		summary.Timestamp = parsed.UTC().Format(time.RFC3339Nano)
	}
	if rawRecordID := strings.TrimSpace(event.System.EventRecordID); rawRecordID != "" {
		recordID, parseErr := strconv.ParseUint(rawRecordID, 10, 64)
		if parseErr != nil {
			return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: record ID is invalid", ErrEVTXEventXMLInvalid)
		}
		summary.RecordID = recordID
	}

	if rule.category == "bugcheck" {
		if len(event.EventData.Data) > EVTXEventAnalysisMaxDataFields {
			return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: too many event data fields", ErrEVTXEventXMLInvalid)
		}
		seen := make(map[string]struct{}, len(event.EventData.Data))
		for _, field := range event.EventData.Data {
			name := strings.TrimSpace(field.Name)
			if name == "" || len(name) > 128 {
				return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: event data field name invalid", ErrEVTXEventXMLInvalid)
			}
			if _, duplicate := seen[name]; duplicate {
				return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: duplicate event data field", ErrEVTXEventXMLInvalid)
			}
			seen[name] = struct{}{}
			if strings.EqualFold(name, "BugcheckCode") || strings.EqualFold(name, "BugCheckCode") {
				value := strings.TrimSpace(field.Value)
				if value == "" || len(value) > 16 {
					return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: bugcheck code invalid", ErrEVTXEventXMLInvalid)
				}
				code, parseErr := strconv.ParseUint(value, 0, 32)
				if parseErr != nil {
					return OfflineEVTXEventSummary{}, false, fmt.Errorf("%w: bugcheck code invalid", ErrEVTXEventXMLInvalid)
				}
				summary.BugcheckCode = fmt.Sprintf("0x%08X", code)
			}
		}
	}
	return summary, true, nil
}

func matchOfflineEVTXRule(channel, provider string, eventID uint16) (offlineEVTXEventRule, bool) {
	rules := offlineEVTXSystemRules
	if channel == EVTXChannelApplication {
		rules = offlineEVTXApplicationRules
	} else if channel != EVTXChannelSystem {
		return offlineEVTXEventRule{}, false
	}
	for _, rule := range rules {
		if rule.eventID == eventID && strings.EqualFold(rule.provider, provider) {
			return rule, true
		}
	}
	return offlineEVTXEventRule{}, false
}

func parseOfflineEVTXLevel(value string) string {
	switch value {
	case "1":
		return "critical"
	case "2":
		return "error"
	case "3":
		return "warning"
	case "4":
		return "information"
	case "5":
		return "verbose"
	case "0":
		return "log_always"
	default:
		return "unknown"
	}
}

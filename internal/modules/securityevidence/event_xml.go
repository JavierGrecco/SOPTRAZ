package securityevidence

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

const maxSecurityEventXMLBytes = 96 * 1024

type parsedSecurityEvent struct {
	Event    Event
	Provider string
	Channel  string
}

func parseWindowsSecurityEventXML(raw string, includeProcesses bool) (parsedSecurityEvent, error) {
	if len(raw) == 0 || len(raw) > maxSecurityEventXMLBytes {
		return parsedSecurityEvent{}, errors.New("security event XML is outside the accepted size")
	}
	decoder := xml.NewDecoder(strings.NewReader(raw))
	decoder.Strict = true
	result := parsedSecurityEvent{}
	var systemTime string
	var eventIDText string
	var recordIDText string
	inSystem := false
	inEventData := false
	inUserData := false
	inLogFileCleared := false
	fields := make(map[string]string)
	duplicates := make(map[string]bool)

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return parsedSecurityEvent{}, errors.New("security event XML is malformed")
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "System":
				inSystem = true
			case "EventData":
				inEventData = true
			case "UserData":
				inUserData = true
			case "LogFileCleared":
				if inUserData && parseUint32(eventIDText) == 1102 {
					inLogFileCleared = true
				}
			case "Provider":
				if inSystem {
					result.Provider = xmlAttribute(value.Attr, "Name")
				}
			case "TimeCreated":
				if inSystem {
					systemTime = xmlAttribute(value.Attr, "SystemTime")
				}
			case "EventID":
				if inSystem {
					if err := decoder.DecodeElement(&eventIDText, &value); err != nil {
						return parsedSecurityEvent{}, errors.New("security event ID is malformed")
					}
				}
			case "EventRecordID":
				if inSystem {
					if err := decoder.DecodeElement(&recordIDText, &value); err != nil {
						return parsedSecurityEvent{}, errors.New("security record ID is malformed")
					}
				}
			case "Channel":
				if inSystem {
					var channel string
					if err := decoder.DecodeElement(&channel, &value); err != nil {
						return parsedSecurityEvent{}, errors.New("security channel is malformed")
					}
					result.Channel = strings.TrimSpace(channel)
				}
			case "Data":
				if inEventData {
					name := xmlAttribute(value.Attr, "Name")
					if err := captureAllowedSecurityField(decoder, &value, name, parseUint32(eventIDText), includeProcesses, fields, duplicates); err != nil {
						return parsedSecurityEvent{}, err
					}
				}
			default:
				if inUserData && inLogFileCleared {
					if err := captureAllowedSecurityField(decoder, &value, value.Name.Local, parseUint32(eventIDText), includeProcesses, fields, duplicates); err != nil {
						return parsedSecurityEvent{}, err
					}
				} else if inUserData && value.Name.Local != "LogFileCleared" {
					if err := decoder.Skip(); err != nil {
						return parsedSecurityEvent{}, errors.New("security event UserData could not be skipped")
					}
				}
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "System":
				inSystem = false
			case "EventData":
				inEventData = false
			case "LogFileCleared":
				inLogFileCleared = false
			case "UserData":
				inUserData = false
			}
		}
	}

	if result.Channel != "Security" {
		return parsedSecurityEvent{}, errors.New("event is outside the Security channel")
	}
	eventID := parseUint32(eventIDText)
	if !IsSupportedEventID(eventID, includeProcesses) {
		return parsedSecurityEvent{}, errors.New("event ID is outside the allowlist")
	}
	created, err := time.Parse(time.RFC3339Nano, systemTime)
	if err != nil {
		return parsedSecurityEvent{}, errors.New("security event timestamp is invalid")
	}
	recordID, err := strconv.ParseUint(strings.TrimSpace(recordIDText), 10, 64)
	if err != nil && strings.TrimSpace(recordIDText) != "" {
		return parsedSecurityEvent{}, errors.New("security event record ID is invalid")
	}

	if err := validateSecurityEventXMLProvider(result.Provider, eventID); err != nil {
		return parsedSecurityEvent{}, err
	}
	event := eventFromFields(eventID, recordID, created, fields)
	event.Provider = result.Provider
	result.Event = normalizeEvent(event)
	if result.Provider == "" {
		result.Provider = "unknown"
	}
	return result, nil
}

func captureAllowedSecurityField(decoder *xml.Decoder, element *xml.StartElement, name string, eventID uint32, includeProcesses bool, fields map[string]string, duplicates map[string]bool) error {
	allowed := allowedSecurityEventFields(eventID, includeProcesses)
	if _, keep := allowed[name]; !keep {
		if err := decoder.Skip(); err != nil {
			return errors.New("security event field could not be skipped")
		}
		return nil
	}
	var fieldValue string
	if err := decoder.DecodeElement(&fieldValue, element); err != nil {
		return errors.New("security event field is malformed")
	}
	if _, duplicate := fields[name]; duplicate {
		duplicates[name] = true
		delete(fields, name)
	} else if !duplicates[name] {
		fields[name] = sanitize(fieldValue, 512)
	}
	return nil
}
func eventFromFields(eventID uint32, recordID uint64, created time.Time, fields map[string]string) Event {
	category, severity, summary, recommendation := EventDefinition(eventID)
	event := Event{
		EventID:              eventID,
		RecordID:             recordID,
		TimeCreated:          created.UTC().Round(0),
		PreviousTime:         parseEventTime(fields["PreviousTime"]),
		NewTime:              parseEventTime(fields["NewTime"]),
		Category:             category,
		Severity:             severity,
		Summary:              summary,
		Recommendation:       recommendation,
		Actor:                identityFromFields(fields, "Subject"),
		SubjectLogonID:       fields["SubjectLogonId"],
		TargetLogonID:        fields["TargetLogonId"],
		Target:               identityFromFields(fields, "Target"),
		TargetServer:         fields["TargetServerName"],
		Member:               memberIdentityFromFields(fields),
		LogonType:            parseLogonType(fields["LogonType"]),
		SourceAddress:        fields["IpAddress"],
		Workstation:          fields["WorkstationName"],
		FailureStatus:        fields["Status"],
		FailureSubStatus:     fields["SubStatus"],
		ProcessID:            fields["NewProcessId"],
		CreatorProcessID:     fields["ProcessId"],
		ProcessName:          fields["NewProcessName"],
		ParentProcessName:    fields["ParentProcessName"],
		TokenElevationType:   fields["TokenElevationType"],
		AuditCategory:        fields["CategoryId"],
		AuditSubcategory:     fields["SubcategoryName"],
		AuditSubcategoryGUID: fields["SubcategoryGuid"],
		AuditChanges:         fields["AuditPolicyChanges"],
	}
	if eventID == 4688 && event.ParentProcessName == "" {
		event.ParentProcessName = fields["CreatorProcessName"]
	}
	if eventID == 4616 {
		event.ProcessID = fields["ProcessId"]
		event.CreatorProcessID = ""
		event.ProcessName = fields["ProcessName"]
	}
	if eventID == 4648 {
		event.Target = &Identity{Name: fields["TargetUserName"], Domain: fields["TargetDomainName"]}
		event.ProcessID = fields["ProcessId"]
		event.CreatorProcessID = ""
		event.ProcessName = fields["ProcessName"]
	}
	if eventID == 4732 || eventID == 4733 {
		event.Target = &Identity{SID: fields["TargetSid"], Name: fields["TargetUserName"], Domain: fields["TargetDomainName"]}
	}
	if eventID == 4624 || eventID == 4625 || eventID == 4634 {
		if event.Target == nil {
			event.Target = identityFromFields(fields, "Target")
		}
	}
	return event
}

func identityFromFields(fields map[string]string, prefix string) *Identity {
	identity := &Identity{
		SID:    fields[prefix+"UserSid"],
		Name:   fields[prefix+"UserName"],
		Domain: fields[prefix+"DomainName"],
	}
	if identity.SID == "" && identity.Name == "" && identity.Domain == "" {
		return nil
	}
	return identity
}

func memberIdentityFromFields(fields map[string]string) *Identity {
	identity := &Identity{
		SID:  fields["MemberSid"],
		Name: fields["MemberName"],
	}
	if identity.SID == "" && identity.Name == "" {
		return nil
	}
	return identity
}

func allowedSecurityEventFields(eventID uint32, includeProcesses bool) map[string]struct{} {
	fields := make(map[string]struct{}, 24)
	add := func(names ...string) {
		for _, name := range names {
			fields[name] = struct{}{}
		}
	}
	subject := []string{"SubjectUserSid", "SubjectUserName", "SubjectDomainName", "SubjectLogonId"}
	targetUser := []string{"TargetUserSid", "TargetUserName", "TargetDomainName", "TargetLogonId"}
	switch eventID {
	case 4608:
		add(subject...)
	case 4616:
		add(subject...)
		add("PreviousTime", "NewTime", "ProcessId", "ProcessName")
	case 4624:
		add(subject...)
		add(targetUser...)
		add("LogonType", "IpAddress", "WorkstationName")
	case 4625:
		add(subject...)
		add("TargetUserSid", "TargetUserName", "TargetDomainName")
		add("LogonType", "IpAddress", "WorkstationName", "Status", "SubStatus")
	case 4634:
		add("TargetUserSid", "TargetUserName", "TargetDomainName", "TargetLogonId", "LogonType")
	case 4647, 4672, 1102:
		add(subject...)
	case 4648:
		add(subject...)
		add("TargetUserName", "TargetDomainName", "TargetServerName", "ProcessId", "ProcessName", "IpAddress")
	case 4719:
		add(subject...)
		add("CategoryId", "SubcategoryGuid", "SubcategoryName", "AuditPolicyChanges")
	case 4720, 4722, 4725, 4726:
		add(subject...)
		add("TargetUserSid", "TargetUserName", "TargetDomainName")
	case 4732, 4733:
		add(subject...)
		add("MemberName", "MemberSid", "TargetUserName", "TargetDomainName", "TargetSid")
	case 4688:
		if includeProcesses {
			add(subject...)
			add(targetUser...)
			add("NewProcessId", "NewProcessName", "ProcessId", "ParentProcessName", "CreatorProcessName", "TokenElevationType")
		}
	}
	return fields
}

func xmlAttribute(attributes []xml.Attr, name string) string {
	for _, attribute := range attributes {
		if attribute.Name.Local == name {
			return attribute.Value
		}
	}
	return ""
}

func parseUint32(value string) uint32 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(parsed)
}

func validateSecurityEventXMLProvider(provider string, eventID uint32) error {
	provider = strings.TrimSpace(provider)
	if eventID == 1100 || eventID == 1102 {
		if provider != "Microsoft-Windows-Eventlog" {
			return errors.New("event provider is not the Windows Event Log provider")
		}
		return nil
	}
	if provider != "Microsoft-Windows-Security-Auditing" {
		return errors.New("event provider is not Windows Security Auditing")
	}
	return nil
}

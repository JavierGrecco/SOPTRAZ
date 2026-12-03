package eventlogreport

import (
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
	"time"
)

const maxEventXMLBytes = 256 * 1024

type windowsEventXML struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		} `xml:"Provider"`
		EventID       uint32 `xml:"EventID"`
		Level         uint32 `xml:"Level"`
		EventRecordID string `xml:"EventRecordID"`
		Channel       string `xml:"Channel"`
		TimeCreated   struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
}

// parseEventXML extracts only the System envelope and deliberately ignores
// EventData and UserData fields, which can contain identifiers or personal data.
func parseEventXML(raw string) (RawEvent, error) {
	if len(raw) == 0 || len(raw) > maxEventXMLBytes {
		return RawEvent{}, errors.New("event XML size is outside the accepted range")
	}
	var envelope windowsEventXML
	if err := xml.Unmarshal([]byte(raw), &envelope); err != nil {
		return RawEvent{}, err
	}
	channel := strings.TrimSpace(envelope.System.Channel)
	if channel != "System" && channel != "Application" {
		return RawEvent{}, errors.New("event channel outside accepted set")
	}
	provider := strings.TrimSpace(envelope.System.Provider.Name)
	if provider == "" || envelope.System.TimeCreated.SystemTime == "" {
		return RawEvent{}, errors.New("event XML missing provider or timestamp")
	}
	created, err := time.Parse(time.RFC3339Nano, envelope.System.TimeCreated.SystemTime)
	if err != nil {
		return RawEvent{}, errors.New("invalid event timestamp")
	}
	recordID := uint64(0)
	if envelope.System.EventRecordID != "" {
		recordID, err = strconv.ParseUint(envelope.System.EventRecordID, 10, 64)
		if err != nil {
			return RawEvent{}, errors.New("invalid event record ID")
		}
	}
	return RawEvent{Channel: channel, Provider: sanitizeText(provider, 128), EventID: envelope.System.EventID, Level: envelope.System.Level, RecordID: recordID, TimeCreated: &created}, nil
}

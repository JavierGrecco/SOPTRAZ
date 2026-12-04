package eventlogreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxDiagnosticReportFileBytes   = 4 << 20
	maxDiagnosticReportHeaderBytes = 64 << 10
)

var errInvalidDiagnosticReport = errors.New("invalid macOS diagnostic report")

type darwinIPSMetadata struct {
	BugType   json.RawMessage `json:"bug_type"`
	Platform  json.Number     `json:"platform"`
	Name      string          `json:"name"`
	Timestamp string          `json:"timestamp"`
	OSVersion string          `json:"os_version"`
}

type darwinIPSException struct {
	Type   string `json:"type"`
	Signal string `json:"signal"`
}

type darwinIPSBody struct {
	ProcName    string             `json:"procName"`
	CaptureTime string             `json:"captureTime"`
	Exception   darwinIPSException `json:"exception"`
}

type darwinIPSKernelPanicBody struct {
	AppleSiliconPanicString string `json:"panicString"`
	IntelPanicString        string `json:"macOSPanicString"`
	Date                    string `json:"date"`
}

// parseDarwinCrashReportIPS parses allowlisted two-object macOS .ips formats.
// It retains neither application payloads nor kernel panic strings/backtraces.
func parseDarwinCrashReportIPS(data []byte) (RawEvent, bool, error) {
	if len(data) == 0 || len(data) > maxDiagnosticReportFileBytes || !utf8.Valid(data) {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	lineEnd := bytes.IndexByte(data, '\n')
	if lineEnd <= 0 || lineEnd > maxDiagnosticReportHeaderBytes {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	header := bytes.TrimSpace(data[:lineEnd])
	bodyData := bytes.TrimSpace(data[lineEnd+1:])
	if len(header) == 0 || len(bodyData) == 0 {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	var metadata darwinIPSMetadata
	if !decodeOneJSON(header, &metadata) {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	bugType := jsonScalarString(metadata.BugType)
	if bugType == "210" {
		platform := metadata.Platform.String()
		if platform != "" && platform != "1" {
			return RawEvent{}, false, nil
		}
		if platform == "" && !isMacOSDiagnosticVersion(metadata.OSVersion) {
			return RawEvent{}, false, nil
		}
		var body darwinIPSKernelPanicBody
		if !decodeOneJSON(bodyData, &body) {
			return RawEvent{}, false, errInvalidDiagnosticReport
		}
		panicText := body.AppleSiliconPanicString
		if strings.TrimSpace(panicText) == "" {
			panicText = body.IntelPanicString
		}
		if strings.TrimSpace(panicText) == "" {
			return RawEvent{}, false, errInvalidDiagnosticReport
		}
		created, ok := parseDarwinCrashTimestamp(metadata.Timestamp)
		if !ok {
			created, ok = parseDarwinCrashTimestamp(body.Date)
		}
		if !ok {
			return RawEvent{}, false, errInvalidDiagnosticReport
		}
		return RawEvent{
			Channel:        ChannelDiagnosticReports,
			Provider:       "kernel",
			NativeCategory: "kernel_panic",
			Severity:       "critical",
			TimeCreated:    &created,
		}, true, nil
	}
	if bugType != "309" || metadata.Platform.String() != "1" {
		return RawEvent{}, false, nil
	}
	var body darwinIPSBody
	if !decodeOneJSON(bodyData, &body) {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	processName := safeDiagnosticProcessName(body.ProcName)
	if processName == "" {
		processName = safeDiagnosticProcessName(metadata.Name)
	}
	if processName == "" {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	created, ok := parseDarwinCrashTimestamp(body.CaptureTime)
	if !ok {
		created, ok = parseDarwinCrashTimestamp(metadata.Timestamp)
	}
	if !ok {
		return RawEvent{}, false, errInvalidDiagnosticReport
	}
	exceptionParts := make([]string, 0, 2)
	if value := safeDiagnosticToken(body.Exception.Type); value != "" {
		exceptionParts = append(exceptionParts, value)
	}
	if value := safeDiagnosticToken(body.Exception.Signal); value != "" {
		exceptionParts = append(exceptionParts, value)
	}
	return RawEvent{
		Channel:        ChannelDiagnosticReports,
		Provider:       processName,
		NativeCategory: strings.Join(exceptionParts, " / "),
		Severity:       "error",
		TimeCreated:    &created,
	}, true, nil
}

func decodeOneJSON(data []byte, target any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return false
	}
	var trailing json.RawMessage
	return errors.Is(decoder.Decode(&trailing), io.EOF)
}

func jsonScalarString(value json.RawMessage) string {
	if len(value) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(value, &text); err == nil {
		return text
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err == nil {
		return number.String()
	}
	return ""
}

func isMacOSDiagnosticVersion(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(value, "macos ") || strings.HasPrefix(value, "mac os x ")
}

func parseDarwinCrashTimestamp(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999 -0700",
		"2006-01-02 15:04:05 -0700",
	} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed.UTC().Round(0), true
		}
	}
	return time.Time{}, false
}

func safeDiagnosticProcessName(value string) string {
	value = truncateDiagnosticUTF8(sanitizeText(value, 128), 128)
	if value == "" || strings.ContainsAny(value, "/\\") {
		return ""
	}
	return value
}

func safeDiagnosticToken(value string) string {
	value = truncateDiagnosticUTF8(sanitizeText(value, 64), 64)
	var builder strings.Builder
	for _, character := range value {
		if unicode.IsLetter(character) || unicode.IsDigit(character) || character == '_' || character == '-' || character == '.' || character == '+' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

func truncateDiagnosticUTF8(value string, maximum int) string {
	if maximum <= 0 {
		return ""
	}
	if len(value) <= maximum {
		return value
	}
	value = value[:maximum]
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

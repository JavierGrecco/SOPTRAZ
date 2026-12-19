package eventlogreport

import (
	"sort"
	"strings"
	"time"
)

const (
	windowsBootSequenceSource         = "windows-event-log-api"
	WindowsBootSequenceAvailable      = "available"
	WindowsBootSequencePartial        = "partial"
	WindowsBootSequenceInsufficient   = "insufficient_evidence"
	WindowsBootSequenceUnavailable    = "unavailable"
	windowsRestartPairWindow          = 2 * time.Minute
	windowsRestartCorrelationWindow   = 30 * time.Minute
	windowsRepeatedRestartWindow      = 24 * time.Hour
	maxWindowsRestartMarkers          = 12
	maxWindowsRelatedSignalsPerMarker = 5
)

type WindowsBootSequenceSummary struct {
	Status                           string                 "json:\"status\""
	WindowHours                      int                    "json:\"window_hours\""
	BootStartMarkers                 int                    "json:\"boot_start_markers\""
	NormalShutdownMarkers            int                    "json:\"normal_shutdown_markers\""
	PlannedShutdownRequests          int                    "json:\"planned_shutdown_requests\""
	UnexpectedShutdownMarkers        int                    "json:\"unexpected_shutdown_markers\""
	BugcheckMarkers                  int                    "json:\"bugcheck_markers\""
	RepeatedUnexpectedRestartPattern bool                   "json:\"repeated_unexpected_restart_pattern\""
	RestartMarkers                   []WindowsRestartMarker "json:\"restart_markers\""
	Summary                          string                 "json:\"summary\""
	InterpretationNote               string                 "json:\"interpretation_note\""
}

type WindowsRestartMarker struct {
	TimeCreated             time.Time                     "json:\"time_created\""
	Kind                    string                        "json:\"kind\""
	Provider                string                        "json:\"provider\""
	EventID                 uint32                        "json:\"event_id,omitempty\""
	RelatedSignalCount      int                           "json:\"related_signal_count\""
	RelatedSignals          []WindowsRestartRelatedSignal "json:\"related_signals\""
	RelatedSignalsTruncated bool                          "json:\"related_signals_truncated\""
}

type WindowsRestartRelatedSignal struct {
	TimeCreated time.Time "json:\"time_created\""
	Category    string    "json:\"category\""
	Provider    string    "json:\"provider\""
	EventID     uint32    "json:\"event_id,omitempty\""
}

type windowsBootMarker struct {
	timeCreated time.Time
	kind        string
	provider    string
	eventID     uint32
}

// AnalyzeWindowsBootSequence summarizes only allowlisted Windows System event
// metadata. It never reads raw event payloads and never treats temporal
// proximity as proof of cause or as confirmation of a boot loop.
func AnalyzeWindowsBootSequence(source, collectionStatus string, windowHours int, truncated bool, events []Event) *WindowsBootSequenceSummary {
	if source != windowsBootSequenceSource {
		return nil
	}
	summary := &WindowsBootSequenceSummary{
		Status:             WindowsBootSequenceUnavailable,
		WindowHours:        windowHours,
		RestartMarkers:     []WindowsRestartMarker{},
		InterpretationNote: "La secuencia usa únicamente proveedor, canal, ID numérico y marcas temporales. Los registros cercanos son señales para revisar, no una relación causal demostrada. La presencia de varios reinicios inesperados no confirma por sí sola un bucle de inicio; la ausencia de marcadores tampoco lo descarta.",
	}
	if collectionStatus != CollectionOK && collectionStatus != CollectionPartial {
		summary.Summary = "No se pudo obtener una captura utilizable de los registros Windows para reconstruir la secuencia de inicio."
		return summary
	}
	if collectionStatus == CollectionPartial || truncated {
		summary.Status = WindowsBootSequencePartial
	} else {
		summary.Status = WindowsBootSequenceAvailable
	}

	markers := make([]windowsBootMarker, 0, len(events))
	for _, event := range events {
		if event.Channel != ChannelSystem || event.TimeCreated == nil || event.TimeCreated.IsZero() {
			continue
		}
		kind := windowsBootMarkerKind(event)
		if kind == "" {
			continue
		}
		markers = append(markers, windowsBootMarker{
			timeCreated: event.TimeCreated.UTC(),
			kind:        kind,
			provider:    sanitizeText(event.Provider, 128),
			eventID:     event.EventID,
		})
	}
	sort.SliceStable(markers, func(i, j int) bool {
		if markers[i].timeCreated.Equal(markers[j].timeCreated) {
			if markers[i].kind != markers[j].kind {
				return markers[i].kind < markers[j].kind
			}
			return markers[i].eventID < markers[j].eventID
		}
		return markers[i].timeCreated.Before(markers[j].timeCreated)
	})

	unexpected := make([]windowsBootMarker, 0)
	restartAnchors := make([]windowsBootMarker, 0)
	bootStarts := make([]windowsBootMarker, 0)
	normalShutdowns := make([]windowsBootMarker, 0)
	for _, marker := range markers {
		switch marker.kind {
		case "boot_started":
			bootStarts = append(bootStarts, marker)
		case "normal_shutdown":
			normalShutdowns = append(normalShutdowns, marker)
		case "planned_shutdown_request":
			summary.PlannedShutdownRequests++
		case "unexpected_shutdown":
			unexpected = append(unexpected, marker)
		case "bugcheck":
			summary.BugcheckMarkers++
			restartAnchors = append(restartAnchors, marker)
		}
	}
	summary.BootStartMarkers = len(deduplicateWindowsMarkerPairs(bootStarts, 12, 6005))
	summary.NormalShutdownMarkers = len(deduplicateWindowsMarkerPairs(normalShutdowns, 13, 6006))

	unexpected = deduplicateWindowsMarkerPairs(unexpected, 41, 6008)
	summary.UnexpectedShutdownMarkers = len(unexpected)
	restartAnchors = append(restartAnchors, unexpected...)
	sort.SliceStable(restartAnchors, func(i, j int) bool {
		if restartAnchors[i].timeCreated.Equal(restartAnchors[j].timeCreated) {
			return restartAnchors[i].kind < restartAnchors[j].kind
		}
		return restartAnchors[i].timeCreated.Before(restartAnchors[j].timeCreated)
	})
	summary.RepeatedUnexpectedRestartPattern = hasRepeatedUnexpectedRestarts(unexpected)

	for _, anchor := range restartAnchors {
		if len(summary.RestartMarkers) >= maxWindowsRestartMarkers {
			break
		}
		summary.RestartMarkers = append(summary.RestartMarkers, correlateWindowsRestartMarker(anchor, events))
	}

	if summary.BootStartMarkers == 0 && summary.NormalShutdownMarkers == 0 &&
		summary.PlannedShutdownRequests == 0 && summary.UnexpectedShutdownMarkers == 0 &&
		summary.BugcheckMarkers == 0 {
		if summary.Status == WindowsBootSequenceAvailable {
			summary.Status = WindowsBootSequenceInsufficient
		}
		summary.Summary = "La ventana consultada no contiene marcadores suficientes de inicio, apagado o reinicio Windows. Esto no descarta un bucle ni demuestra que el sistema esté sano."
		return summary
	}
	switch {
	case summary.RepeatedUnexpectedRestartPattern:
		summary.Summary = "Se observaron señales de reinicio inesperado repetidas dentro de una ventana de 24 horas. Esto justifica revisar la cronología, pero no confirma un bucle de inicio ni identifica su causa."
	case summary.UnexpectedShutdownMarkers > 0:
		summary.Summary = "Se observaron señales de apagado o reinicio inesperado. Revisar los marcadores y eventos cercanos antes de atribuir una causa."
	case summary.BugcheckMarkers > 0:
		summary.Summary = "Se observaron marcadores BugCheck. Revisar el código y la evidencia disponible; el registro no identifica por sí solo un controlador o componente culpable."
	default:
		summary.Summary = "Se observaron transiciones de inicio y apagado. La secuencia ayuda a ordenar la revisión, pero no demuestra que exista un bucle de inicio."
	}
	if summary.Status == WindowsBootSequencePartial {
		summary.Summary += " La captura es parcial o está truncada; pueden faltar eventos."
	}
	return summary
}

func windowsBootMarkerKind(event Event) string {
	provider := strings.ToLower(strings.TrimSpace(event.Provider))
	switch {
	case strings.Contains(provider, "microsoft-windows-kernel-general") && event.EventID == 12:
		return "boot_started"
	case strings.EqualFold(event.Provider, "EventLog") && event.EventID == 6005:
		return "boot_started"
	case strings.Contains(provider, "microsoft-windows-kernel-general") && event.EventID == 13:
		return "normal_shutdown"
	case strings.EqualFold(event.Provider, "EventLog") && event.EventID == 6006:
		return "normal_shutdown"
	case strings.EqualFold(event.Provider, "User32") && event.EventID == 1074:
		return "planned_shutdown_request"
	case event.Category == CategoryUnexpectedShutdown &&
		((strings.Contains(provider, "kernel-power") && event.EventID == 41) ||
			(strings.EqualFold(event.Provider, "EventLog") && event.EventID == 6008)):
		return "unexpected_shutdown"
	case event.Category == CategoryBugcheck && strings.Contains(provider, "wer-systemerrorreporting") && event.EventID == 1001:
		return "bugcheck"
	default:
		return ""
	}
}

func deduplicateWindowsMarkerPairs(markers []windowsBootMarker, preferredEventID, secondaryEventID uint32) []windowsBootMarker {
	if len(markers) < 2 {
		return markers
	}
	result := make([]windowsBootMarker, 0, len(markers))
	for _, marker := range markers {
		if len(result) > 0 {
			previous := result[len(result)-1]
			complementaryPair := (previous.eventID == preferredEventID && marker.eventID == secondaryEventID) ||
				(previous.eventID == secondaryEventID && marker.eventID == preferredEventID)
			if complementaryPair && marker.timeCreated.Sub(previous.timeCreated) <= windowsRestartPairWindow {
				if marker.eventID == preferredEventID {
					result[len(result)-1] = marker
				}
				continue
			}
		}
		result = append(result, marker)
	}
	return result
}

func hasRepeatedUnexpectedRestarts(markers []windowsBootMarker) bool {
	if len(markers) < 2 {
		return false
	}
	for index := 1; index < len(markers); index++ {
		if markers[index].timeCreated.Sub(markers[index-1].timeCreated) <= windowsRepeatedRestartWindow {
			return true
		}
	}
	return false
}

func correlateWindowsRestartMarker(anchor windowsBootMarker, events []Event) WindowsRestartMarker {
	related := make([]WindowsRestartRelatedSignal, 0)
	for _, event := range events {
		if event.Channel != ChannelSystem || event.TimeCreated == nil || !isWindowsRestartRelatedCategory(event.Category) {
			continue
		}
		created := event.TimeCreated.UTC()
		delta := created.Sub(anchor.timeCreated)
		if delta < -windowsRestartCorrelationWindow || delta > windowsRestartCorrelationWindow {
			continue
		}
		if event.EventID == anchor.eventID && strings.EqualFold(event.Provider, anchor.provider) && created.Equal(anchor.timeCreated) {
			continue
		}
		related = append(related, WindowsRestartRelatedSignal{
			TimeCreated: created,
			Category:    event.Category,
			Provider:    sanitizeText(event.Provider, 128),
			EventID:     event.EventID,
		})
	}
	sort.SliceStable(related, func(i, j int) bool {
		left := related[i].TimeCreated.Sub(anchor.timeCreated)
		right := related[j].TimeCreated.Sub(anchor.timeCreated)
		if left < 0 {
			left = -left
		}
		if right < 0 {
			right = -right
		}
		if left == right {
			return related[i].TimeCreated.Before(related[j].TimeCreated)
		}
		return left < right
	})
	result := WindowsRestartMarker{
		TimeCreated:             anchor.timeCreated,
		Kind:                    anchor.kind,
		Provider:                anchor.provider,
		EventID:                 anchor.eventID,
		RelatedSignalCount:      len(related),
		RelatedSignals:          []WindowsRestartRelatedSignal{},
		RelatedSignalsTruncated: len(related) > maxWindowsRelatedSignalsPerMarker,
	}
	if len(related) > maxWindowsRelatedSignalsPerMarker {
		related = related[:maxWindowsRelatedSignalsPerMarker]
	}
	result.RelatedSignals = append(result.RelatedSignals, related...)
	return result
}

func isWindowsRestartRelatedCategory(category string) bool {
	switch category {
	case CategoryServiceFailure, CategoryDeviceDriver, CategoryStorageIO, CategoryHardware, CategorySystemUpdate, CategoryApplicationCrash:
		return true
	default:
		return false
	}
}

package windowsoffline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

type SelectionReport struct {
	SchemaVersion     string       "json:\"schema_version\""
	GeneratedAt       time.Time    "json:\"generated_at\""
	Status            string       "json:\"status\""
	Selected          bool          "json:\"selected\""
	SelectionID       string       "json:\"selection_id\""
	Installation      Installation "json:\"installation\""
	Volume            Volume        "json:\"volume\""
	Warnings          []Warning     "json:\"warnings\""
	MutationsApplied  bool          "json:\"mutations_applied\""
	DiskWritesEnabled bool          "json:\"disk_writes_enabled\""
	ToolsInvoked      bool          "json:\"tools_invoked\""
	PrivacyNotice     string        "json:\"privacy_notice\""
	ScopeNote         string        "json:\"scope_note\""
}

func stableInstallationID(item Installation) string {
	identity := strings.ToUpper(strings.TrimSpace(item.VolumeRef)) + "\x00" +
		strings.ToLower(strings.TrimSpace(item.WindowsDirectory))
	sum := sha256.Sum256([]byte(identity))
	return "win-" + hex.EncodeToString(sum[:])
}

func validSelectionID(value string) bool {
	if len(value) != len("win-")+sha256.Size*2 || !strings.HasPrefix(value, "win-") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "win-"))
	return err == nil
}

// SelectInstallation re-enumerates the currently visible volumes before
// resolving a selection token. A token is stable for the same Volume GUID and
// Windows directory, but is not a physical-disk identity or a persistent case ID.
func SelectInstallation(ctx context.Context, source Source, selectionID string) SelectionReport {
	report := SelectionReport{
		SchemaVersion:     SchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            StatusUnavailable,
		SelectionID:       safeText(selectionID, 80),
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		PrivacyNotice:     "La selección no lee contenido de hives/EVTX ni datos de usuarios. El identificador se deriva de la referencia Volume GUID y el nombre normalizado de la carpeta Windows; no identifica físicamente el disco.",
		ScopeNote:         "La selección vuelve a enumerar volúmenes en el entorno actual y solo confirma que el candidato sigue presente. No lee el Registro offline, no inspecciona eventos, no desbloquea ni monta volúmenes y no modifica el equipo. La selección no autoriza acciones de reparación.",
	}
	if !validSelectionID(selectionID) {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "windows_installation_selection_id_invalid",
			Message: "El identificador de selección no tiene el formato esperado; volvé a examinar los volúmenes.",
		})
		return report
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.Warnings = append(report.Warnings, Warning{
			Code:    "windows_installation_selection_interrupted",
			Message: "La selección se interrumpió antes de confirmar la instalación.",
		})
		return report
	}

	inventory := Collect(ctx, source)
	report.Warnings = append(report.Warnings, inventory.Warnings...)
	if inventory.Status == StatusUnsupported || inventory.Status == StatusUnavailable {
		report.Status = inventory.Status
		return report
	}

	var selected *Installation
	for index := range inventory.Installations {
		if inventory.Installations[index].ID == selectionID {
			item := inventory.Installations[index]
			selected = &item
			break
		}
	}
	if selected == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "windows_installation_selection_stale",
			Message: "La instalación ya no aparece en el inventario actual; volvé a examinar los volúmenes y seleccioná un candidato vigente.",
		})
		if inventory.Status == StatusPartial {
			report.Status = StatusPartial
		}
		return report
	}

	var selectedVolume *Volume
	for index := range inventory.Volumes {
		if strings.EqualFold(inventory.Volumes[index].Ref, selected.VolumeRef) {
			volume := inventory.Volumes[index]
			selectedVolume = &volume
			break
		}
	}
	if selectedVolume == nil {
		report.Status = StatusPartial
		report.Warnings = append(report.Warnings, Warning{
			Code:    "windows_installation_selection_volume_missing",
			Message: "La instalación aparece en el inventario, pero su volumen no está disponible en la misma captura.",
		})
		return report
	}

	report.Selected = true
	report.Installation = *selected
	report.Volume = *selectedVolume
	report.Status = inventory.Status
	return report
}

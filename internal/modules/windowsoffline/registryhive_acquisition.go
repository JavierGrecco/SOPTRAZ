package windowsoffline

import (
	"context"
	"errors"
	"time"
)

// ErrRegistryHiveSnapshotUnsupported identifies platforms that do not provide
// a native, handle-relative offline hive reader.
var ErrRegistryHiveSnapshotUnsupported = errors.New("native Windows offline hive capture is unsupported")

// RegistryHiveSnapshotSource captures one allowlisted hive from an installation
// selected and revalidated by SelectInstallation.
type RegistryHiveSnapshotSource interface {
	CaptureRegistryHiveSnapshot(ctx context.Context, installation Installation, hive string) (*RegistryHiveSnapshot, error)
}

// SelectedRegistryMetadataReport ties one allowlisted hive report to the
// installation selection that was freshly revalidated before acquisition.
type SelectedRegistryMetadataReport struct {
	SchemaVersion     string                 `json:"schema_version"`
	GeneratedAt       time.Time              `json:"generated_at"`
	Status            string                 `json:"status"`
	Selection         SelectionReport        `json:"selection"`
	Metadata          RegistryMetadataReport `json:"metadata"`
	Warnings          []Warning              `json:"warnings"`
	MutationsApplied  bool                   `json:"mutations_applied"`
	DiskWritesEnabled bool                   `json:"disk_writes_enabled"`
	ToolsInvoked      bool                   `json:"tools_invoked"`
	ScopeNote         string                 `json:"scope_note"`
}

// ReadSelectedRegistryMetadata re-enumerates visible Windows installations,
// revalidates selectionID, captures only SOFTWARE or SYSTEM through the supplied
// native source, and then invokes the allowlisted in-memory parser.
func ReadSelectedRegistryMetadata(
	ctx context.Context,
	discovery Source,
	snapshotSource RegistryHiveSnapshotSource,
	selectionID string,
	hive string,
) SelectedRegistryMetadataReport {
	if ctx == nil {
		ctx = context.Background()
	}
	report := SelectedRegistryMetadataReport{
		SchemaVersion:     RegistryMetadataSchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            RegistryMetadataUnavailable,
		Metadata:          ReadRegistryMetadataSnapshot(nil, hive),
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "Revalida la instalación antes de adquirir una hive allowlisted. La captura nativa de Windows debe abrir cada componente relativo a un handle padre y mantener la hive sin compartir escritura/borrado durante la copia. No procesa LOG/LOG1/LOG2, no recupera hives sucias y no habilita reparaciones.",
	}
	report.Selection = SelectInstallation(ctx, discovery, selectionID)
	report.Warnings = append(report.Warnings, report.Selection.Warnings...)
	if !report.Selection.Selected {
		report.Status = RegistryMetadataUnavailable
		return report
	}
	if snapshotSource == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "registry_metadata_snapshot_source_unavailable",
			Message: "No está disponible el adaptador nativo para capturar la hive seleccionada.",
		})
		return report
	}
	snapshot, err := snapshotSource.CaptureRegistryHiveSnapshot(ctx, report.Selection.Installation, hive)
	if err != nil {
		switch {
		case errors.Is(err, ErrRegistryHiveSnapshotUnsupported):
			report.Status = RegistryMetadataUnsupported
			report.Warnings = append(report.Warnings, Warning{
				Code:    "registry_metadata_capture_unsupported",
				Message: "La adquisición nativa de hives no está disponible en esta plataforma.",
			})
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			report.Status = RegistryMetadataUnavailable
			report.Warnings = append(report.Warnings, Warning{
				Code:    "registry_metadata_capture_interrupted",
				Message: "La captura de la hive se interrumpió antes de completar la copia.",
			})
		default:
			report.Status = RegistryMetadataUnavailable
			report.Warnings = append(report.Warnings, Warning{
				Code:    "registry_metadata_capture_failed",
				Message: "No se pudo abrir y capturar la hive de la instalación seleccionada; no se intentó una ruta alternativa.",
			})
		}
		return report
	}

	defer snapshot.Close()
	report.Metadata = ReadRegistryMetadataSnapshot(snapshot, hive)
	report.Warnings = append(report.Warnings, report.Metadata.Warnings...)
	report.Status = report.Metadata.Status
	if report.Selection.Status == StatusPartial && report.Status == RegistryMetadataAvailable {
		report.Status = RegistryMetadataPartial
	}
	return report
}

// NewNativeRegistryHiveSnapshotSource returns the native source for the current
// operating system. Non-Windows platforms return an explicit unsupported source.
func NewNativeRegistryHiveSnapshotSource() RegistryHiveSnapshotSource {
	return nativeRegistryHiveSnapshotSource{}
}

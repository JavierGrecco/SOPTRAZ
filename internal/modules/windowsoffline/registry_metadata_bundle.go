package windowsoffline

import (
	"context"
	"errors"
	"time"
)

// SelectedRegistryMetadataBundleReport combines the fixed SOFTWARE and SYSTEM
// allowlists from one freshly revalidated Windows installation.
type SelectedRegistryMetadataBundleReport struct {
	SchemaVersion     string                 `json:"schema_version"`
	GeneratedAt       time.Time              `json:"generated_at"`
	Status            string                 `json:"status"`
	Selection         SelectionReport        `json:"selection"`
	Software          RegistryMetadataReport `json:"software"`
	System            RegistryMetadataReport `json:"system"`
	Warnings          []Warning              `json:"warnings"`
	MutationsApplied  bool                   `json:"mutations_applied"`
	DiskWritesEnabled bool                   `json:"disk_writes_enabled"`
	ToolsInvoked      bool                   `json:"tools_invoked"`
	ScopeNote         string                 `json:"scope_note"`
}

// ReadSelectedRegistryMetadataBundle re-enumerates visible volumes once,
// revalidates the selection, then captures only SOFTWARE and SYSTEM through
// the native source. Each hive is independently bounded and parsed; dirty,
// corrupt, missing, or unsupported hives are never repaired or replayed.
func ReadSelectedRegistryMetadataBundle(
	ctx context.Context,
	discovery Source,
	snapshotSource RegistryHiveSnapshotSource,
	selectionID string,
) SelectedRegistryMetadataBundleReport {
	if ctx == nil {
		ctx = context.Background()
	}
	report := SelectedRegistryMetadataBundleReport{
		SchemaVersion:     RegistryMetadataSchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            RegistryMetadataUnavailable,
		Software:          ReadRegistryMetadataSnapshot(nil, "SOFTWARE"),
		System:            ReadRegistryMetadataSnapshot(nil, "SYSTEM"),
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "La instalación se vuelve a enumerar y seleccionar antes de adquirir ambas hives. Solo se exponen nueve campos allowlisted: seis de SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion y tres de SYSTEM\\Select. La captura usa handles relativos y bloquea escrituras/borrados concurrentes sobre el hive abierto; cada copia tiene presupuesto de 256 MiB y comprueba identidad/tamaño/tiempos antes y después. No se leen LOG/LOG1/LOG2, perfiles, credenciales ni otras claves; no se monta, desbloquea, repara ni escribe el disco. CI no sustituye las pruebas con instalaciones y WinPE reales.",
	}
	report.Selection = SelectInstallation(ctx, discovery, selectionID)
	report.Warnings = append(report.Warnings, report.Selection.Warnings...)
	if !report.Selection.Selected {
		return report
	}
	if snapshotSource == nil {
		report.Warnings = append(report.Warnings, Warning{
			Code:    "registry_metadata_snapshot_source_unavailable",
			Message: "No está disponible el adaptador nativo para capturar las hives seleccionadas.",
		})
		return report
	}

	report.Software = captureSelectedRegistryMetadata(ctx, snapshotSource, report.Selection.Installation, "SOFTWARE")
	if err := ctx.Err(); err != nil {
		report.System = registryMetadataCaptureFailure("SYSTEM", err)
	} else {
		report.System = captureSelectedRegistryMetadata(ctx, snapshotSource, report.Selection.Installation, "SYSTEM")
	}
	report.Warnings = append(report.Warnings, report.Software.Warnings...)
	report.Warnings = append(report.Warnings, report.System.Warnings...)
	report.Status = combineRegistryMetadataBundleStatus(report.Selection.Status, report.Software.Status, report.System.Status)
	return report
}

func captureSelectedRegistryMetadata(
	ctx context.Context,
	source RegistryHiveSnapshotSource,
	installation Installation,
	hive string,
) RegistryMetadataReport {
	if err := ctx.Err(); err != nil {
		return registryMetadataCaptureFailure(hive, err)
	}
	snapshot, err := source.CaptureRegistryHiveSnapshot(ctx, installation, hive)
	if err != nil {
		return registryMetadataCaptureFailure(hive, err)
	}
	defer snapshot.Close()
	return ReadRegistryMetadataSnapshot(snapshot, hive)
}

func registryMetadataCaptureFailure(hive string, cause error) RegistryMetadataReport {
	report := ReadRegistryMetadataSnapshot(nil, hive)
	code := "registry_metadata_capture_failed"
	message := "No se pudo abrir y capturar la hive seleccionada; no se intentó una ruta alternativa."
	switch {
	case errors.Is(cause, ErrRegistryHiveSnapshotUnsupported):
		report.Status = RegistryMetadataUnsupported
		code = "registry_metadata_capture_unsupported"
		message = "La adquisición nativa de hives no está disponible en esta plataforma."
	case errors.Is(cause, context.Canceled), errors.Is(cause, context.DeadlineExceeded):
		code = "registry_metadata_capture_interrupted"
		message = "La captura de la hive se interrumpió; no se presentaron valores parciales como completos."
	}
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: hive + ": " + message})
	return report
}

func combineRegistryMetadataBundleStatus(selectionStatus, softwareStatus, systemStatus string) string {
	if softwareStatus == RegistryMetadataAvailable &&
		systemStatus == RegistryMetadataAvailable &&
		selectionStatus == StatusAvailable {
		return RegistryMetadataAvailable
	}
	if softwareStatus == RegistryMetadataUnsupported && systemStatus == RegistryMetadataUnsupported {
		return RegistryMetadataUnsupported
	}
	if softwareStatus == RegistryMetadataAvailable || softwareStatus == RegistryMetadataPartial ||
		systemStatus == RegistryMetadataAvailable || systemStatus == RegistryMetadataPartial ||
		selectionStatus == StatusPartial {
		return RegistryMetadataPartial
	}
	return RegistryMetadataUnavailable
}

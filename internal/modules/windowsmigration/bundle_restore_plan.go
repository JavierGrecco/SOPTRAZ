package windowsmigration

import (
	"context"
	"fmt"
)

const (
	MigrationRestorePlanVerifiedReviewRequired = "verified_review_required"

	MigrationRestoreDispositionSupportingManifest = "supporting_manifest"
	MigrationRestoreDispositionReferenceOnly      = "reference_only"
	MigrationRestoreDispositionReviewDriver       = "manual_review_required"
	MigrationRestoreDispositionBlockedInstaller   = "blocked_manual_installer_review"
	MigrationRestoreDispositionDataReview         = "copy_candidate_requires_selection"
)

type MigrationRestorePlanItem struct {
	ArtifactID      string   `json:"artifact_id"`
	Category        string   `json:"category"`
	RelativePath    string   `json:"relative_path"`
	SizeBytes       uint64   `json:"size_bytes"`
	SHA256          string   `json:"sha256"`
	SignatureStatus string   `json:"signature_status"`
	LicenseStatus   string   `json:"license_status"`
	Disposition     string   `json:"disposition"`
	Blockers        []string `json:"blockers"`
	TechnicianNext  string   `json:"technician_next_step"`
}

type MigrationRestorePlanReport struct {
	Status                  string                     `json:"status"`
	ManifestSchemaVersion   string                     `json:"manifest_schema_version"`
	BundleCreatedAt         string                     `json:"bundle_created_at"`
	SourceDiskFingerprint   string                     `json:"source_disk_fingerprint"`
	DestinationScope        string                     `json:"destination_scope"`
	DestinationDiskCount    int                        `json:"destination_disk_count"`
	ArtifactsVerified       int                        `json:"artifacts_verified"`
	BytesVerified           uint64                     `json:"bytes_verified"`
	DriverFiles             int                        `json:"driver_files"`
	InstallerFiles          int                        `json:"installer_files"`
	UserDataFiles           int                        `json:"user_data_files"`
	InventoryReports        int                        `json:"inventory_reports"`
	Items                   []MigrationRestorePlanItem `json:"items"`
	TargetCompatibility     string                     `json:"target_compatibility"`
	ExecutionEnabled        bool                       `json:"execution_enabled"`
	AutomaticRestoreEnabled bool                       `json:"automatic_restore_enabled"`
	MutationsApplied        bool                       `json:"mutations_applied"`
	Warnings                []Warning                  `json:"warnings"`
}

// BuildMigrationRestorePlan verifies the complete bundle on disk and produces
// a technician review plan. It never executes an artifact or writes to the
// destination Windows installation.
func BuildMigrationRestorePlan(
	ctx context.Context,
	directory string,
	files BundleFileSystem,
) (MigrationRestorePlanReport, error) {
	report := MigrationRestorePlanReport{
		Status:                  "blocked",
		Items:                   []MigrationRestorePlanItem{},
		Warnings:                []Warning{},
		TargetCompatibility:     "not_assessed",
		ExecutionEnabled:        false,
		AutomaticRestoreEnabled: false,
		MutationsApplied:        false,
	}
	manifest, err := VerifyMigrationBundleDirectory(ctx, directory, files)
	if err != nil {
		return report, err
	}

	report.Status = MigrationRestorePlanVerifiedReviewRequired
	report.ManifestSchemaVersion = manifest.SchemaVersion
	report.BundleCreatedAt = manifest.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	report.SourceDiskFingerprint = manifest.SourcePhysicalDiskFingerprint
	report.DestinationScope = manifest.DestinationScope
	report.DestinationDiskCount = len(manifest.DestinationPhysicalDiskFingerprints)
	report.ArtifactsVerified = len(manifest.Artifacts)

	for _, artifact := range manifest.Artifacts {
		if artifact.SizeBytes > MaxBundleTotalBytes-report.BytesVerified {
			return MigrationRestorePlanReport{Status: "blocked", Items: []MigrationRestorePlanItem{}, Warnings: []Warning{}},
				fmt.Errorf("%w: verified byte total exceeded bundle limit", ErrBundleManifestInvalid)
		}
		report.BytesVerified += artifact.SizeBytes
		item := planMigrationRestoreArtifact(artifact)
		report.Items = append(report.Items, item)
		switch artifact.Category {
		case BundleCategoryDriverFile:
			report.DriverFiles++
		case BundleCategoryOEMInstaller, BundleCategoryApplicationInstaller:
			report.InstallerFiles++
		case BundleCategoryUserSelectedData:
			report.UserDataFiles++
		case BundleCategoryInventoryReport:
			report.InventoryReports++
		}
	}

	report.Warnings = append(report.Warnings, Warning{
		Code:    "target_hardware_and_windows_compatibility_not_assessed",
		Message: "No se comparó el bundle con Hardware IDs, arquitectura, edición/build ni controladores ya presentes en el Windows destino.",
	})
	report.Warnings = append(report.Warnings, Warning{
		Code:    "execution_requires_separate_technician_approval",
		Message: "El plan no ejecuta instaladores, no restaura perfiles y no escribe en Windows. Cada operación deberá usar un ejecutor allowlisted y una aprobación independiente.",
	})
	return report, nil
}

func planMigrationRestoreArtifact(artifact MigrationBundleArtifact) MigrationRestorePlanItem {
	item := MigrationRestorePlanItem{
		ArtifactID:      artifact.ArtifactID,
		Category:        artifact.Category,
		RelativePath:    artifact.Path,
		SizeBytes:       artifact.SizeBytes,
		SHA256:          artifact.SHA256,
		SignatureStatus: artifact.SignatureStatus,
		LicenseStatus:   artifact.LicenseStatus,
		Blockers:        []string{},
	}
	switch artifact.Category {
	case BundleCategoryDriverManifest:
		item.Disposition = MigrationRestoreDispositionSupportingManifest
		item.TechnicianNext = "Conservar como evidencia de procedencia y volver a validar el bundle de drivers antes de seleccionar un INF."
	case BundleCategoryDriverFile:
		item.Disposition = MigrationRestoreDispositionReviewDriver
		item.Blockers = append(item.Blockers,
			"La firma del paquete INF/CAT no está validada independientemente por el manifiesto de migración.",
			"No se verificó Hardware ID, arquitectura, versión/build ni ranking frente al Windows destino.",
		)
		item.TechnicianNext = "Revisar INF/CAT y publicador; comparar Hardware IDs, arquitectura y build. Solo después usar la restauración offline de un INF exacto con DISM y confirmar por separado."
	case BundleCategoryOEMInstaller, BundleCategoryApplicationInstaller:
		item.Disposition = MigrationRestoreDispositionBlockedInstaller
		item.Blockers = append(item.Blockers,
			"La identidad del publicador esperado, licencia/activación y dependencias no están verificadas.",
			"Los parámetros de instalación y la compatibilidad con el Windows destino no están documentados por este bundle.",
		)
		if artifact.SignatureStatus != BundleSignatureTrusted {
			item.Blockers = append(item.Blockers, "La firma no figura como trusted en el inventario de origen.")
		} else {
			item.Blockers = append(item.Blockers, "El estado de firma trusted no demuestra que el publicador sea el fabricante esperado ni que el instalador sea compatible.")
		}
		item.TechnicianNext = "Revisar manualmente fabricante, versión, firma, licencia y dependencias; usar solo el instalador oficial con instrucciones documentadas. SOPTRAZ no lo ejecuta desde este plan."
	case BundleCategoryUserSelectedData:
		item.Disposition = MigrationRestoreDispositionDataReview
		item.Blockers = append(item.Blockers,
			"No hay una selección de destino ni una política de combinación/conflictos para estos datos.",
			"No se validó que el perfil de usuario destino exista ni que ACL, ADS, reparse points y metadatos deban preservarse.",
			"El contenido no fue inspeccionado para detectar credenciales o información sensible; el técnico debe revisar la selección antes de transferirlo.",
			"El bundle conserva bytes y ruta relativa, no permisos/ACL/SID, ADS, marcas de tiempo ni atributos originales.",
		)
		item.TechnicianNext = "Seleccionar explícitamente el directorio de destino, revisar el contenido sensible y decidir cómo resolver colisiones y permisos antes de una futura copia controlada."
	case BundleCategoryInventoryReport:
		item.Disposition = MigrationRestoreDispositionReferenceOnly
		item.TechnicianNext = "Usar como referencia para comparar el Windows nuevo; no se instala ni se copia como software."
	default:
		item.Disposition = "blocked_unknown_category"
		item.Blockers = append(item.Blockers, "Categoría no reconocida por el planificador de restauración.")
	}
	return item
}

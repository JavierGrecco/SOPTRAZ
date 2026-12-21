package bcdinspection

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/efifs"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

const (
	SchemaVersion     = "1.0.0"
	StatusAvailable   = "available"
	StatusPartial     = "partial"
	StatusCorrupt     = "corrupt"
	StatusUnsupported = "unsupported"
	StatusUnavailable = "unavailable"

	WindowsBCDPath   = `\EFI\Microsoft\Boot\BCD`
	maxBCDStoreBytes = uint64(64 << 20)
	maxFindings      = 16
)

type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Report describes the bytes read from the Windows BCD path and the
// structural REGF checks performed on that bounded snapshot. "available"
// means the REGF structure passed the implemented checks; it does not mean
// the BCD objects, device references or bootability were validated.
type Report struct {
	SchemaVersion      string                                     `json:"schema_version"`
	GeneratedAt        time.Time                                  `json:"generated_at"`
	Status             string                                     `json:"status"`
	Path               string                                     `json:"path"`
	FileSizeBytes      uint32                                     `json:"file_size_bytes,omitempty"`
	SnapshotSHA256     string                                     `json:"snapshot_sha256,omitempty"`
	RegistryHiveStatus string                                     `json:"registry_hive_status"`
	Configuration      *windowsoffline.BCDBootConfigurationReport `json:"configuration,omitempty"`
	Findings           []Finding                                  `json:"findings"`
	MutationsApplied   bool                                       `json:"mutations_applied"`
	DiskWritesEnabled  bool                                       `json:"disk_writes_enabled"`
	ToolsInvoked       bool                                       `json:"tools_invoked"`
	ScopeNote          string                                     `json:"scope_note"`
}
}

// InspectWindowsBCDStore reads only the fixed Windows BCD path from a
// caller-delimited FAT volume, captures no more than 64 MiB, and validates the
// captured bytes with the bounded REGF structural validator. It never mounts,
// repairs, replays transaction logs, modifies or executes anything.
func InspectWindowsBCDStore(
	ctx context.Context,
	reader io.ReaderAt,
	partitionBytes uint64,
) Report {
	report := Report{
		SchemaVersion:      SchemaVersion,
		GeneratedAt:        time.Now().UTC().Round(0),
		Status:             StatusUnavailable,
		Path:               WindowsBCDPath,
		RegistryHiveStatus: windowsoffline.RegistryHiveUnavailable,
		Findings:           []Finding{},
		MutationsApplied:   false,
		DiskWritesEnabled:  false,
		ToolsInvoked:       false,
		ScopeNote:          "Lectura acotada del archivo BCD de Windows desde el volumen FAT ya delimitado y validación estructural REGF de una copia en memoria. No interpreta objetos/elementos BCD ni comprueba que sus referencias apunten a una instalación arrancable. No reproduce LOG/LOG1/LOG2, no monta, repara, escribe ni ejecuta archivos. El hash identifica los bytes capturados, no autentica su procedencia ni demuestra una lectura atómica frente a escritores externos.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("bcd_store_inspection_cancelled", "La consulta se canceló antes de leer el archivo BCD.")
		return report
	}

	content, artifact, err := efifs.ReadEFIFileContent(
		ctx, reader, partitionBytes, WindowsBCDPath, maxBCDStoreBytes,
	)
	report.FileSizeBytes = artifact.SizeBytes
	if err != nil {
		report.setReadFailure(err, artifact.Status)
		return report
	}
	defer clear(content)

	snapshot, err := windowsoffline.CaptureRegistryHiveSnapshot(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		if len(content) < 4096 {
			report.Status = StatusCorrupt
			report.RegistryHiveStatus = windowsoffline.RegistryHiveCorrupt
			report.addFinding("bcd_store_too_small", "El archivo BCD es menor que el bloque base mínimo de una hive REGF.")
		} else {
			report.Status = StatusUnsupported
			report.RegistryHiveStatus = windowsoffline.RegistryHiveUnsupported
			report.addFinding("bcd_store_snapshot_unavailable", "No se pudo crear una captura REGF dentro de los límites admitidos.")
		}
		return report
	}
	defer snapshot.Close()

	inspection := snapshot.Inspect()
	report.RegistryHiveStatus = inspection.Status
	digest, ok := snapshot.VerifiedSHA256()
	if ok {
		report.SnapshotSHA256 = hex.EncodeToString(digest[:])
	}
	for _, warning := range inspection.Warnings {
		report.addFinding(warning.Code, warning.Message)
	}
	switch inspection.Status {
	case windowsoffline.RegistryHiveClean:
		configuration := windowsoffline.ReadBCDBootConfigurationSnapshot(snapshot)
		report.Configuration = &configuration
		for _, warning := range configuration.Warnings {
			report.addFinding(warning.Code, warning.Message)
		}
		if configuration.Status == windowsoffline.BCDBootConfigurationAvailable {
			report.Status = StatusAvailable
		} else {
			report.Status = StatusPartial
		}
	case windowsoffline.RegistryHivePartial, windowsoffline.RegistryHiveDirtyUnreplayed:
		report.Status = StatusPartial
	case windowsoffline.RegistryHiveCorrupt:
		report.Status = StatusCorrupt
	case windowsoffline.RegistryHiveUnsupported:
		report.Status = StatusUnsupported
	default:
		report.Status = StatusUnavailable
	}
	if err := ctx.Err(); err != nil {
		Downgrade(&report, "bcd_store_inspection_interrupted", "La consulta se interrumpió durante la validación del BCD; el resultado queda parcial.")
	}
	return report
}

// Downgrade marks a previously observed report partial when the caller cannot
// prove that its underlying source stayed unchanged for the full operation.
func Downgrade(report *Report, code, message string) {
	if report == nil {
		return
	}
	report.Status = StatusPartial
	report.RegistryHiveStatus = windowsoffline.RegistryHivePartial
	report.addFinding(code, message)
}

func (report *Report) setReadFailure(err error, artifactStatus string) {
	switch {
	case errors.Is(err, efifs.ErrEFIFileTooLarge), errors.Is(err, efifs.ErrUnsupportedVolume):
		report.Status = StatusUnsupported
		report.RegistryHiveStatus = windowsoffline.RegistryHiveUnsupported
		report.addFinding("bcd_store_read_unsupported", "El archivo BCD o el formato FAT excede los límites de inspección admitidos.")
	case errors.Is(err, efifs.ErrInvalidVolume), errors.Is(err, efifs.ErrEFIFileIsDirectory):
		report.Status = StatusCorrupt
		report.RegistryHiveStatus = windowsoffline.RegistryHiveCorrupt
		report.addFinding("bcd_store_path_invalid", "La ruta o estructura FAT del BCD no es válida.")
	case errors.Is(err, efifs.ErrVolumeReadFailed),
		errors.Is(err, efifs.ErrEFIFileIncomplete),
		errors.Is(err, efifs.ErrEFIFileAmbiguous),
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		report.Status = StatusPartial
		report.RegistryHiveStatus = windowsoffline.RegistryHivePartial
		report.addFinding("bcd_store_read_incomplete", "No se pudo completar una lectura inequívoca del archivo BCD.")
	case errors.Is(err, efifs.ErrEFIFileNotFound):
		report.Status = StatusUnavailable
		report.addFinding("bcd_store_not_found", "No se encontró el archivo BCD en la ruta Windows esperada dentro de esta partición EFI.")
	default:
		report.Status = StatusUnavailable
		report.addFinding("bcd_store_unavailable", "No se pudo capturar el archivo BCD para su inspección.")
	}
	if artifactStatus == efifs.ArtifactCorrupt {
		report.Status = StatusCorrupt
		report.RegistryHiveStatus = windowsoffline.RegistryHiveCorrupt
	}
}

func (report *Report) addFinding(code, message string) {
	if report == nil || len(report.Findings) >= maxFindings {
		return
	}
	for _, finding := range report.Findings {
		if finding.Code == code {
			return
		}
	}
	if len(message) > 512 {
		message = message[:512]
	}
	report.Findings = append(report.Findings, Finding{Code: code, Message: message})
}

// ValidateReport protects the typed Desktop/CLI boundary from claims of
// mutation, unbounded output or an invented structural state.
func ValidateReport(report Report) error {
	switch report.Status {
	case StatusAvailable, StatusPartial, StatusCorrupt, StatusUnsupported, StatusUnavailable:
	default:
		return errors.New("invalid BCD inspection status")
	}
	switch report.RegistryHiveStatus {
	case windowsoffline.RegistryHiveClean, windowsoffline.RegistryHiveDirtyUnreplayed,
		windowsoffline.RegistryHivePartial, windowsoffline.RegistryHiveCorrupt,
		windowsoffline.RegistryHiveUnsupported, windowsoffline.RegistryHiveUnavailable:
	default:
		return errors.New("invalid BCD registry hive status")
	}
	if report.SchemaVersion != SchemaVersion || report.Path != WindowsBCDPath ||
		report.MutationsApplied || report.DiskWritesEnabled || report.ToolsInvoked ||
		len(report.Findings) > maxFindings || report.FileSizeBytes > uint32(maxBCDStoreBytes) {
		return errors.New("BCD inspection report violates bounded read-only invariants")
	}
	if report.Configuration != nil && windowsoffline.ValidateBCDBootConfigurationReport(*report.Configuration) != nil {
		return errors.New("invalid BCD semantic configuration report")
	}
	if report.SnapshotSHA256 != "" {
		digest, err := hex.DecodeString(report.SnapshotSHA256)
		if err != nil || len(digest) != 32 || strings.ToLower(report.SnapshotSHA256) != report.SnapshotSHA256 {
			return errors.New("invalid BCD snapshot digest")
		}
	}
	for _, finding := range report.Findings {
		if finding.Code == "" || finding.Message == "" || len(finding.Message) > 512 {
			return errors.New("invalid BCD inspection finding")
		}
	}
	if report.Status == StatusAvailable &&
		(report.RegistryHiveStatus != windowsoffline.RegistryHiveClean || report.SnapshotSHA256 == "" || report.FileSizeBytes < 4096 ||
			report.Configuration == nil || report.Configuration.Status != windowsoffline.BCDBootConfigurationAvailable) {
		return errors.New("available BCD inspection lacks a clean REGF snapshot and interpreted boot configuration")
	}
	return nil
}

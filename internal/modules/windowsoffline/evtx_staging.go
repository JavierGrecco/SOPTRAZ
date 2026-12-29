package windowsoffline

import (
	"context"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	EVTXChannelSystem      = "System"
	EVTXChannelApplication = "Application"
	EVTXStagedFileName     = "soptraz-staged.evtx"
	EVTXStagedMaxFileBytes = 64 << 20
)

var (
	ErrEVTXStagingUnsupported               = errors.New("native offline EVTX staging is unsupported")
	ErrEVTXChannelUnsupported               = errors.New("offline EVTX channel is not allowlisted")
	ErrEVTXStagingSourceVolumeConflict      = errors.New("EVTX staging volume matches selected source volume")
	ErrEVTXStagingVolumeIdentityUnavailable = errors.New("EVTX staging volume identity is unavailable")
)

// EVTXStagedFile owns a private staging copy. Its path is deliberately private:
// callers pass this object to the native probe and cannot choose an arbitrary path.
type EVTXStagedFile struct {
	path      string
	info      EVTXStagedFileInfo
	closeFn   func() error
	closeOnce sync.Once
	closeErr  error
}

type EVTXStagedFileInfo struct {
	Channel        string `json:"channel"`
	SourceFileName string `json:"source_file_name"`
	FileSizeBytes  int64  `json:"file_size_bytes"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

func (staged *EVTXStagedFile) Info() EVTXStagedFileInfo {
	if staged == nil {
		return EVTXStagedFileInfo{}
	}
	return staged.info
}

// Close releases the held file/directory handles and removes the staged objects.
// It is safe to call more than once.
func (staged *EVTXStagedFile) Close() error {
	if staged == nil {
		return nil
	}
	staged.closeOnce.Do(func() {
		if staged.closeFn != nil {
			staged.closeErr = staged.closeFn()
		}
		staged.path = ""
		staged.closeFn = nil
	})
	return staged.closeErr
}

type EVTXStagingSource interface {
	Stage(context.Context, Installation, string) (*EVTXStagedFile, error)
}

type EVTXStagedProbeSource interface {
	ProbeStaged(context.Context, *EVTXStagedFile) EVTXProbeReport
}

type SelectedOfflineEVTXProbeReport struct {
	SchemaVersion             string             `json:"schema_version"`
	GeneratedAt               time.Time          `json:"generated_at"`
	Status                    string             `json:"status"`
	Selection                 SelectionReport    `json:"selection"`
	Channel                   string             `json:"channel"`
	StagedFile                EVTXStagedFileInfo `json:"staged_file"`
	Probe                     EVTXProbeReport    `json:"probe"`
	Warnings                  []Warning          `json:"warnings"`
	MutationsApplied          bool               `json:"mutations_applied"`
	DiskWritesEnabled         bool               `json:"disk_writes_enabled"`
	SourceVolumeWritesEnabled bool               `json:"source_volume_writes_enabled"`
	StagingCopyCreated        bool               `json:"staging_copy_created"`
	ToolsInvoked              bool               `json:"tools_invoked"`
	ScopeNote                 string             `json:"scope_note"`
}

func NewNativeEVTXStagingSource() EVTXStagingSource {
	return nativeEVTXStagingSource{}
}

// ProbeSelectedOfflineEVTX revalidates the installation, stages exactly one
// allowlisted log, and analyzes a bounded sample from the staged copy. Only
// allowlisted normalized event summaries survive; raw XML is discarded.
func ProbeSelectedOfflineEVTX(
	ctx context.Context,
	discovery Source,
	stagingSource EVTXStagingSource,
	probeSource EVTXStagedProbeSource,
	selectionID string,
	channel string,
) SelectedOfflineEVTXProbeReport {
	if ctx == nil {
		ctx = context.Background()
	}
	canonicalChannel, sourceFileName, channelErr := normalizeEVTXChannel(channel)
	report := SelectedOfflineEVTXProbeReport{
		SchemaVersion:             EVTXProbeSchemaVersion,
		GeneratedAt:               time.Now().UTC().Round(0),
		Status:                    EVTXProbeUnavailable,
		Channel:                   canonicalChannel,
		StagedFile:                EVTXStagedFileInfo{},
		Probe:                     newEVTXProbeReport(),
		Warnings:                  []Warning{},
		MutationsApplied:          false,
		DiskWritesEnabled:         false,
		SourceVolumeWritesEnabled: false,
		StagingCopyCreated:        false,
		ToolsInvoked:              false,
		ScopeNote:                 "Revalida la instalación y copia solo System.evtx o Application.evtx a un directorio temporal con ACL restringida, cuyo Volume GUID debe ser distinto del volumen fuente. La copia temporal implica escrituras en el entorno de rescate; el volumen fuente se abre read-only y no recibe escrituras. EvtQueryFilePath consulta exclusivamente la copia privada y analiza hasta 128 eventos recientes o 8 MiB de XML renderizado. Solo se exportan resúmenes de proveedores/IDs allowlisted; no XML, mensajes, usuarios, rutas ni comandos. La muestra no reconstruye causalidad ni demuestra ausencia de otros fallos. Un Volume GUID distinto no demuestra por sí mismo que sea otro dispositivo físico.",
	}
	if channelErr != nil {
		report.addWarning("evtx_channel_rejected", "Solo se admiten los canales System y Application.")
		return report
	}
	report.Selection = SelectInstallation(ctx, discovery, selectionID)
	report.Warnings = append(report.Warnings, report.Selection.Warnings...)
	if !report.Selection.Selected {
		switch report.Selection.Status {
		case StatusUnsupported:
			report.Status = EVTXProbeUnsupported
		case StatusPartial:
			report.Status = EVTXProbePartial
		default:
			report.Status = EVTXProbeUnavailable
		}
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.addWarning("evtx_staging_interrupted", "La operación se canceló antes de crear la copia privada.")
		return report
	}
	if stagingSource == nil || probeSource == nil {
		report.Status = EVTXProbeUnsupported
		report.addWarning("evtx_staging_provider_unavailable", "No está disponible el proveedor nativo de staging o consulta EVTX.")
		return report
	}

	// Staging is the only write performed by this workflow. Keep it explicit
	// and distinguish it from any write to the selected source volume.
	report.DiskWritesEnabled = true
	staged, err := stagingSource.Stage(ctx, report.Selection.Installation, canonicalChannel)
	if err != nil {
		switch {
		case errors.Is(err, ErrEVTXStagingUnsupported):
			report.DiskWritesEnabled = false
			report.Status = EVTXProbeUnsupported
			report.addWarning("evtx_staging_unsupported", "El staging nativo de EVTX no está disponible en este entorno.")
		case errors.Is(err, ErrEVTXStagingSourceVolumeConflict):
			report.DiskWritesEnabled = false
			report.Status = EVTXProbeUnavailable
			report.addWarning("evtx_staging_source_volume_conflict", "El directorio temporal está en el mismo volumen que la instalación seleccionada; no se escribió ninguna copia.")
		case errors.Is(err, ErrEVTXStagingVolumeIdentityUnavailable):
			report.DiskWritesEnabled = false
			report.Status = EVTXProbeUnavailable
			report.addWarning("evtx_staging_volume_identity_unavailable", "No se pudo confirmar que el volumen temporal sea distinto del volumen fuente; no se escribió ninguna copia.")
		case errors.Is(err, ErrEVTXChannelUnsupported):
			report.DiskWritesEnabled = false
			report.Status = EVTXProbeUnavailable
			report.addWarning("evtx_channel_rejected", "El canal solicitado no está permitido.")
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			report.Status = EVTXProbePartial
			report.addWarning("evtx_staging_interrupted", "La captura del log se interrumpió; no se consultó una copia incompleta.")
		default:
			report.Status = EVTXProbeUnavailable
			report.addWarning("evtx_staging_failed", "No se pudo crear y verificar la copia privada del log seleccionado; no se intentó una ruta alternativa.")
		}
		return report
	}
	if staged == nil || staged.path == "" {
		if staged != nil {
			_ = staged.Close()
		}
		report.Status = EVTXProbeUnavailable
		report.addWarning("evtx_staging_invalid_result", "El proveedor no devolvió una copia privada utilizable.")
		return report
	}

	report.StagingCopyCreated = true
	report.StagedFile = staged.Info()
	if err := validateEVTXStagedInfo(report.StagedFile, canonicalChannel, sourceFileName); err != nil {
		closeErr := staged.Close()
		report.Status = EVTXProbeUnavailable
		report.addWarning("evtx_staging_evidence_invalid", "La copia privada no presentó tamaño, canal o hash válidos; no se consultó.")
		if closeErr != nil {
			report.Status = EVTXProbePartial
			report.addWarning("evtx_staging_cleanup_failed", "No se pudo confirmar la eliminación de todos los archivos temporales de staging.")
		}
		return report
	}
	report.Probe = ProbeStagedOfflineEVTX(ctx, probeSource, staged)
	closeErr := staged.Close()
	report.Status = report.Probe.Status
	report.Warnings = append(report.Warnings, report.Probe.Warnings...)
	if report.Selection.Status == StatusPartial && report.Status == EVTXProbeAvailable {
		report.Status = EVTXProbePartial
		report.addWarning("evtx_selection_partial", "La selección se revalidó con advertencias; el resultado no se declara completo.")
	}
	if closeErr != nil {
		report.Status = EVTXProbePartial
		report.addWarning("evtx_staging_cleanup_failed", "No se pudo confirmar la eliminación de todos los archivos temporales de staging.")
	}
	if report.Status == "" {
		report.Status = EVTXProbeUnavailable
	}
	return report
}

func ProbeStagedOfflineEVTX(ctx context.Context, source EVTXStagedProbeSource, staged *EVTXStagedFile) EVTXProbeReport {
	report := newEVTXProbeReport()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		report.Status = EVTXProbePartial
		report.ErrorStage = "cancelled"
		report.addProbeWarning("evtx_probe_interrupted", "La consulta se canceló antes de usar la copia privada.")
		return report
	}
	if staged == nil || staged.path == "" {
		report.ErrorStage = "staging_missing"
		report.addProbeWarning("evtx_probe_staging_missing", "No hay una copia privada vigente para consultar.")
		return report
	}
	if source == nil {
		report.Status = EVTXProbeUnsupported
		report.ErrorStage = "provider_unavailable"
		report.addProbeWarning("evtx_probe_provider_unsupported", "No hay un proveedor nativo de Event Log offline en esta plataforma.")
		return report
	}
	if _, fileName, err := normalizeEVTXChannel(staged.info.Channel); err != nil ||
		validateEVTXStagedInfo(staged.info, staged.info.Channel, fileName) != nil {
		report.ErrorStage = "staging_evidence_invalid"
		report.addProbeWarning("evtx_probe_staging_evidence_invalid", "La copia privada no contiene evidencia verificable de canal, tamaño y SHA-256.")
		return report
	}
	return normalizeEVTXProbeReport(source.ProbeStaged(ctx, staged))
}

func normalizeEVTXChannel(channel string) (canonical, fileName string, err error) {
	switch {
	case strings.EqualFold(strings.TrimSpace(channel), EVTXChannelSystem):
		return EVTXChannelSystem, "System.evtx", nil
	case strings.EqualFold(strings.TrimSpace(channel), EVTXChannelApplication):
		return EVTXChannelApplication, "Application.evtx", nil
	default:
		return "", "", ErrEVTXChannelUnsupported
	}
}

func validateEVTXStagedPath(path string) error {
	if path == "" || len(path) > EVTXProbeMaxPathBytes ||
		strings.ContainsAny(path, "*\x00\r\n") ||
		filepath.Clean(path) != path ||
		!filepath.IsAbs(path) ||
		!strings.EqualFold(filepath.Base(path), EVTXStagedFileName) {
		return errors.New("invalid private EVTX staging path")
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(path, `\\`) {
		volumePath := strings.HasPrefix(lower, `\\?\volume{`)
		extendedDrivePath := len(lower) >= 7 &&
			strings.HasPrefix(lower, `\\?\`) &&
			lower[4] >= 'a' && lower[4] <= 'z' &&
			lower[5] == ':' && lower[6] == '\\'
		if !volumePath && !extendedDrivePath {
			return errors.New("private EVTX staging path must be local")
		}
	} else if len(lower) < 3 || lower[1] != ':' || lower[2] != '\\' {
		return errors.New("private EVTX staging path must be a local drive path")
	}
	return nil
}

func (report *SelectedOfflineEVTXProbeReport) addWarning(code, message string) {
	if report == nil || len(report.Warnings) >= MaxWarnings {
		return
	}
	report.Warnings = append(report.Warnings, Warning{
		Code:    safeText(code, 64),
		Message: safeText(message, 240),
	})
}

func validateEVTXStagedInfo(info EVTXStagedFileInfo, channel, fileName string) error {
	if info.Channel != channel || info.SourceFileName != fileName ||
		info.FileSizeBytes < 4096 || info.FileSizeBytes > EVTXStagedMaxFileBytes {
		return errors.New("EVTX staging metadata does not match the requested channel or size budget")
	}
	digest, err := hex.DecodeString(info.SnapshotSHA256)
	if err != nil || len(digest) != 32 {
		return errors.New("EVTX staging SHA-256 is invalid")
	}
	return nil
}

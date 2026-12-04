package diskinventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

const SchemaVersion = "1.1.0"

const (
	CollectionOK          = "ok"
	CollectionPartial     = "partial"
	CollectionUnavailable = "unavailable"
	CollectionUnsupported = "unsupported"
	CollectionTimedOut    = "timed_out"

	AssessmentBlocked        = "blocked"
	AssessmentReviewRequired = "review_required"
)

var (
	ErrSourceUnsupported      = errors.New("disk inventory source unsupported")
	ErrSourceUnavailable      = errors.New("disk inventory source unavailable")
	ErrSourcePermissionDenied = errors.New("disk inventory permission denied")
	ErrInvalidInput           = errors.New("disk inventory input invalid")
	ErrNotBlockDevice         = errors.New("disk inventory source is not a block device")
)

// PhysicalDevice contains a one-way identifier. Raw WWN, serial, EUI and
// NGUID values are never included in a report.
type PhysicalDevice struct {
	Name             string `json:"name"`
	DeviceInstanceID string `json:"device_instance_id,omitempty"`
	MajorMinor       string `json:"major_minor,omitempty"`
	StableID         string `json:"stable_id"`
	IdentitySource   string `json:"identity_source"`
	CapacityBytes    uint64 `json:"capacity_bytes"`
}

type SourceDevice struct {
	Name          string           `json:"name,omitempty"`
	MajorMinor    string           `json:"major_minor,omitempty"`
	CapacityBytes uint64           `json:"capacity_bytes,omitempty"`
	PhysicalMedia []PhysicalDevice `json:"physical_media"`
}

type DestinationVolume struct {
	Filesystem    string           `json:"filesystem,omitempty"`
	MajorMinor    string           `json:"major_minor,omitempty"`
	ReadOnly      bool             `json:"read_only"`
	ReadOnlyKnown bool             `json:"read_only_known"`
	PhysicalMedia []PhysicalDevice `json:"physical_media"`
}

type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type Snapshot struct {
	CollectionStatus        string
	Source                  SourceDevice
	Destination             DestinationVolume
	TopologyComplete        bool
	SourceWholePhysicalDisk bool
	DestinationLocalBlockFS bool
	SourceMounted           bool
	SourceBusy              bool
	SourceUseCheckComplete  bool
	Findings                []Finding
}

// Source must use native, read-only operating-system interfaces. It must not
// read device sectors, write to block devices, or invoke external commands.
// A platform may open shared query-only handles for metadata IOCTLs.
type Source interface {
	Inspect(context.Context, string, string) (Snapshot, error)
}

// Report is advisory. Even review_required never authorizes a rescue.
type Report struct {
	SchemaVersion              string            `json:"schema_version"`
	GeneratedAt                time.Time         `json:"generated_at"`
	CollectionStatus           string            `json:"collection_status"`
	Assessment                 string            `json:"assessment"`
	Source                     SourceDevice      `json:"source"`
	Destination                DestinationVolume `json:"destination"`
	TopologyComplete           bool              `json:"topology_complete"`
	NativeIdentityVerified     bool              `json:"native_identity_verified"`
	MediaIndependenceConfirmed bool              `json:"media_independence_confirmed"`
	PhysicalMediaOverlap       bool              `json:"physical_media_overlap"`
	SourceMounted              bool              `json:"source_mounted_in_current_namespace"`
	SourceBusy                 bool              `json:"source_busy_observed"`
	SourceUseCheckComplete     bool              `json:"source_use_check_complete"`
	ExecutionEnabled           bool              `json:"execution_enabled"`
	ToolInvoked                bool              `json:"tool_invoked"`
	MutationsApplied           bool              `json:"mutations_applied"`
	Findings                   []Finding         `json:"findings"`
	PrivacyNotice              string            `json:"privacy_notice"`
	ScopeNote                  string            `json:"scope_note"`
}

func Collect(ctx context.Context, source Source, sourcePath, destinationPath string) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC(),
		CollectionStatus: CollectionUnavailable,
		Assessment:       AssessmentBlocked,
		Source:           SourceDevice{PhysicalMedia: []PhysicalDevice{}},
		Destination:      DestinationVolume{PhysicalMedia: []PhysicalDevice{}},
		Findings:         []Finding{},
		ExecutionEnabled: false,
		ToolInvoked:      false,
		MutationsApplied: false,
		PrivacyNotice:    "Los identificadores WWN/serial/EUI/NGUID se pseudonimizan con SHA-256 determinista. No se publican sus valores originales; la huella sigue siendo correlacionable entre informes y debe tratarse como dato sensible.",
		ScopeNote:        "Inventario local de solo lectura. Linux resuelve relaciones sysfs/mountinfo; macOS usa getfsstat(MNT_NOWAIT) y recorre antecesores IOKit de fuentes BSD montadas; Windows enumera Volume GUID, extents y descriptores mediante IOCTL con handles compartidos de consulta sin escritura. Windows no lee sectores y deja desconocido el estado de escritura del destino y la ausencia de handles/escritores. La captura macOS sigue sin resolver todo el backing físico APFS/RAID. No lee datos de sectores, no escribe discos, no desmonta volúmenes, no reserva espacio y no ejecuta GNU ddrescue. Una búsqueda negativa no demuestra exclusividad.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !filepath.IsAbs(sourcePath) || !filepath.IsAbs(destinationPath) {
		report.addFinding("invalid_paths", "blocker", "El origen y el destino deben indicarse con rutas absolutas.")
		return report
	}
	if source == nil {
		report.addFinding("inventory_source_unavailable", "blocker", "No hay un adaptador nativo de inventario físico para este sistema.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.CollectionStatus = CollectionTimedOut
		report.addFinding("collection_interrupted", "blocker", "La inspección fue interrumpida antes de completar el inventario.")
		return report
	}

	snapshot, err := source.Inspect(ctx, sourcePath, destinationPath)
	if err != nil {
		switch {
		case errors.Is(err, ErrSourceUnsupported):
			report.CollectionStatus = CollectionUnsupported
			report.addFinding("inventory_unsupported", "blocker", "Este sistema todavía no dispone de un adaptador de inventario físico revisado.")
		case errors.Is(err, ErrSourcePermissionDenied):
			report.CollectionStatus = CollectionPartial
			report.addFinding("inventory_permission_denied", "blocker", "El sistema denegó permisos para completar el inventario de almacenamiento.")
		case errors.Is(err, context.DeadlineExceeded):
			report.CollectionStatus = CollectionTimedOut
			report.addFinding("inventory_timeout", "blocker", "Se agotó el tiempo límite de la inspección de almacenamiento.")
		case errors.Is(err, ErrNotBlockDevice):
			report.CollectionStatus = CollectionPartial
			report.addFinding("source_not_block_device", "blocker", "El origen indicado no es un dispositivo de bloques físico reconocido.")
		case errors.Is(err, ErrInvalidInput):
			report.CollectionStatus = CollectionPartial
			report.addFinding("invalid_inventory_input", "blocker", "No se pudo validar el dispositivo de origen o el directorio de destino.")
		default:
			report.CollectionStatus = CollectionUnavailable
			report.addFinding("inventory_unavailable", "blocker", "No se pudo completar el inventario nativo de almacenamiento.")
		}
		return report
	}

	report.CollectionStatus = validCollectionStatus(snapshot.CollectionStatus)
	report.Source = snapshot.Source
	if report.Source.PhysicalMedia == nil {
		report.Source.PhysicalMedia = []PhysicalDevice{}
	}
	report.Destination = snapshot.Destination
	if report.Destination.PhysicalMedia == nil {
		report.Destination.PhysicalMedia = []PhysicalDevice{}
	}
	normalizePhysicalDeviceInstances(report.Source.PhysicalMedia)
	normalizePhysicalDeviceInstances(report.Destination.PhysicalMedia)
	report.TopologyComplete = snapshot.TopologyComplete
	report.SourceMounted = snapshot.SourceMounted
	report.SourceBusy = snapshot.SourceBusy
	report.SourceUseCheckComplete = snapshot.SourceUseCheckComplete
	for _, finding := range snapshot.Findings {
		if finding.Code == "" || finding.Message == "" {
			continue
		}
		if finding.Severity != "blocker" && finding.Severity != "warning" {
			finding.Severity = "warning"
		}
		report.Findings = append(report.Findings, finding)
	}

	_, sourceOK := stableIdentities(report.Source.PhysicalMedia)
	_, destinationOK := stableIdentities(report.Destination.PhysicalMedia)
	report.NativeIdentityVerified = snapshot.TopologyComplete &&
		snapshot.SourceWholePhysicalDisk && snapshot.DestinationLocalBlockFS &&
		sourceOK && destinationOK
	report.PhysicalMediaOverlap = physicalMediaOverlap(report.Source.PhysicalMedia, report.Destination.PhysicalMedia)
	report.MediaIndependenceConfirmed = report.NativeIdentityVerified && !report.PhysicalMediaOverlap

	if !snapshot.TopologyComplete {
		report.addFinding("physical_topology_incomplete", "blocker", "No se pudieron resolver todos los dispositivos físicos que respaldan el origen y el destino.")
	}
	if !snapshot.SourceWholePhysicalDisk {
		report.addFinding("source_not_whole_physical_disk", "blocker", "El origen debe ser un disco físico completo, no una partición, volumen lógico, dispositivo virtual ni conjunto de discos.")
	}
	if !snapshot.DestinationLocalBlockFS {
		report.addFinding("destination_not_supported_local_volume", "blocker", "El destino no está en un sistema de archivos local compatible con respaldo físico identificable.")
	}
	if !sourceOK || !destinationOK {
		report.addFinding("stable_identity_unavailable", "blocker", "Falta una identidad física estable para uno o más discos; no se puede demostrar independencia.")
	}
	if report.PhysicalMediaOverlap {
		report.addFinding("source_destination_share_physical_media", "blocker", "El origen y el destino comparten al menos un disco físico; no se puede utilizar ese destino.")
	}
	if !report.SourceUseCheckComplete {
		report.addFinding("source_use_state_incomplete", "blocker", "No se completó la comprobación de montajes, swap y dispositivos dependientes del origen.")
	}
	if report.SourceMounted {
		report.addFinding("source_mounted", "blocker", "Se observó el origen o una partición montada en el namespace actual; no debe iniciarse un rescate.")
	}
	if report.SourceBusy {
		report.addFinding("source_has_active_dependents", "blocker", "Se observó el origen en uso por swap o por otro dispositivo dependiente.")
	}
	if !report.Destination.ReadOnlyKnown {
		report.addFinding("destination_read_only_state_unverified", "blocker", "No se pudo verificar si el volumen de destino está montado en solo lectura.")
	} else if report.Destination.ReadOnly {
		report.addFinding("destination_read_only", "blocker", "El volumen de destino está montado en solo lectura.")
	}
	switch report.CollectionStatus {
	case CollectionOK:
	case CollectionPartial:
		report.addFinding("inventory_partial", "blocker", "La captura nativa quedó incompleta; los datos ausentes no se interpretan como una condición segura.")
	case CollectionUnsupported:
		report.addFinding("inventory_unsupported", "blocker", "El adaptador no soporta esta plataforma o el dispositivo consultado.")
	case CollectionUnavailable:
		report.addFinding("inventory_unavailable", "blocker", "El inventario físico no estuvo disponible para completar la inspección.")
	case CollectionTimedOut:
		report.addFinding("inventory_timeout", "blocker", "La inspección de almacenamiento agotó su límite de tiempo.")
	default:
		report.addFinding("inventory_status_invalid", "blocker", "El estado de recolección no es reconocido; no puede interpretarse como una revisión válida.")
	}
	for _, finding := range report.Findings {
		if finding.Severity == "blocker" {
			return report
		}
	}
	report.Assessment = AssessmentReviewRequired
	report.addFinding("execution_still_disabled", "warning", "La independencia física observada no autoriza la ejecución: faltan apertura exclusiva del origen en solo lectura, revalidación de handles y pruebas de laboratorio.")
	return report
}

func (report *Report) addFinding(code, severity, message string) {
	report.Findings = append(report.Findings, Finding{Code: code, Severity: severity, Message: message})
}

func validCollectionStatus(value string) string {
	switch value {
	case CollectionOK, CollectionPartial, CollectionUnavailable, CollectionUnsupported, CollectionTimedOut:
		return value
	default:
		return CollectionPartial
	}
}

func physicalDeviceInstanceID(device PhysicalDevice) string {
	if device.DeviceInstanceID != "" {
		return device.DeviceInstanceID
	}
	// MajorMinor remains a compatibility fallback for Linux reports produced
	// before schema 1.1.0 and for fixtures that model the Linux provider.
	if device.MajorMinor != "" {
		return "linux:" + device.MajorMinor
	}
	return ""
}

func normalizePhysicalDeviceInstances(devices []PhysicalDevice) {
	for index := range devices {
		if devices[index].DeviceInstanceID == "" && devices[index].MajorMinor != "" {
			devices[index].DeviceInstanceID = "linux:" + devices[index].MajorMinor
		}
	}
}

func validPhysicalFingerprint(value string) bool {
	if len(value) != len("sha256:")+hex.EncodedLen(sha256.Size) || !strings.HasPrefix(value, "sha256:") || value != strings.ToLower(value) {
		return false
	}
	decoded := make([]byte, hex.DecodedLen(len(value)-len("sha256:")))
	if _, err := hex.Decode(decoded, []byte(value[len("sha256:"):])); err != nil {
		return false
	}
	return true
}

func stableIdentities(devices []PhysicalDevice) (map[string]struct{}, bool) {
	if len(devices) == 0 {
		return nil, false
	}
	result := make(map[string]struct{}, len(devices))
	instanceByIdentity := make(map[string]string, len(devices))
	identityByInstance := make(map[string]string, len(devices))
	capacityByIdentity := make(map[string]uint64, len(devices))
	for _, device := range devices {
		instanceID := physicalDeviceInstanceID(device)
		if !validPhysicalFingerprint(device.StableID) || instanceID == "" || device.CapacityBytes == 0 {
			return nil, false
		}
		if existing, exists := instanceByIdentity[device.StableID]; exists && existing != instanceID {
			return nil, false
		}
		if existing, exists := identityByInstance[instanceID]; exists && existing != device.StableID {
			return nil, false
		}
		if existing, exists := capacityByIdentity[device.StableID]; exists && existing != device.CapacityBytes {
			return nil, false
		}
		instanceByIdentity[device.StableID] = instanceID
		identityByInstance[instanceID] = device.StableID
		capacityByIdentity[device.StableID] = device.CapacityBytes
		result[device.StableID] = struct{}{}
	}
	return result, true
}

func physicalMediaOverlap(source, destination []PhysicalDevice) bool {
	for _, left := range source {
		for _, right := range destination {
			leftInstance := physicalDeviceInstanceID(left)
			rightInstance := physicalDeviceInstanceID(right)
			if leftInstance != "" && leftInstance == rightInstance ||
				left.MajorMinor != "" && left.MajorMinor == right.MajorMinor ||
				left.StableID != "" && left.StableID == right.StableID {
				return true
			}
		}
	}
	return false
}

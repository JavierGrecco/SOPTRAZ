// Package recoveryplan validates an operator-authored disk recovery plan.
// It deliberately does not discover devices, open block devices, or execute tools.
package recoveryplan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	SchemaVersion      = "1.0.0"
	StatusBlocked      = "blocked"
	StatusReviewOnly   = "review_required"
	ModeNew            = "new"
	ModeResume         = "resume"
	MinimumFreeReserve = uint64(1 << 30)
	ReservePercent     = uint64(1)
)

// Request is an operator-authored description. Stable IDs and free-space values
// are declarations until native inventory adapters replace this input contract.
type Request struct {
	SchemaVersion               string      `json:"schema_version"`
	Mode                        string      `json:"mode"`
	Source                      Source      `json:"source"`
	Destination                 Destination `json:"destination"`
	ImagePath                   string      `json:"image_path"`
	MapfilePath                 string      `json:"mapfile_path"`
	ExpectedSourceStableID      string      `json:"expected_source_stable_id,omitempty"`
	ExpectedDestinationStableID string      `json:"expected_destination_stable_id,omitempty"`
}

type Source struct {
	StableID      string `json:"stable_id"`
	DevicePath    string `json:"device_path"`
	CapacityBytes uint64 `json:"capacity_bytes"`
}

type Destination struct {
	StableID       string `json:"stable_id"`
	RootPath       string `json:"root_path"`
	AvailableBytes uint64 `json:"available_bytes"`
}

type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type Plan struct {
	SchemaVersion          string    `json:"schema_version"`
	Status                 string    `json:"status"`
	Mode                   string    `json:"mode,omitempty"`
	RequiredFreeBytes      uint64    `json:"required_free_bytes,omitempty"`
	SafetyReserveBytes     uint64    `json:"safety_reserve_bytes,omitempty"`
	DeclaredAvailableBytes uint64    `json:"declared_available_bytes,omitempty"`
	NativeIdentityVerified bool      `json:"native_identity_verified"`
	FreeSpaceVerified      bool      `json:"free_space_verified"`
	ResumeCandidate        bool      `json:"resume_candidate"`
	ExecutionEnabled       bool      `json:"execution_enabled"`
	ToolInvoked            bool      `json:"tool_invoked"`
	MutationsApplied       bool      `json:"mutations_applied"`
	Findings               []Finding `json:"findings"`
	ScopeNote              string    `json:"scope_note"`
}

type validator struct {
	plan Plan
}

func Build(request Request) Plan {
	v := validator{plan: Plan{
		SchemaVersion:          SchemaVersion,
		Status:                 StatusReviewOnly,
		Mode:                   request.Mode,
		DeclaredAvailableBytes: request.Destination.AvailableBytes,
		NativeIdentityVerified: false,
		FreeSpaceVerified:      false,
		ExecutionEnabled:       false,
		ToolInvoked:            false,
		MutationsApplied:       false,
		Findings:               make([]Finding, 0, 8),
		ScopeNote: "Prevalidación documental. Las identidades y el espacio libre fueron declarados por el operador; " +
			"SOPTRAZ no consultó el hardware, no abrió discos y no ejecutó GNU ddrescue. No autoriza un rescate.",
	}}

	v.review("native_identity_not_verified",
		"Las identidades estables de origen y destino son declaraciones del operador, no lecturas de adaptadores nativos.")
	v.review("destination_space_not_verified",
		"El espacio libre informado no fue medido por SOPTRAZ ni reservado en el sistema de archivos.")
	v.review("execution_disabled",
		"La ejecución está deshabilitada hasta integrar inventario nativo, apertura de solo lectura y revisión de seguridad por plataforma.")

	if request.SchemaVersion != SchemaVersion {
		v.block("unsupported_schema", "La versión del contrato no es compatible.")
	}
	if request.Mode != ModeNew && request.Mode != ModeResume {
		v.block("invalid_mode", "El modo debe ser new o resume.")
	}

	sourceID := strings.TrimSpace(request.Source.StableID)
	destinationID := strings.TrimSpace(request.Destination.StableID)
	if !validIdentifier(sourceID) {
		v.block("source_identity_missing", "Falta un identificador estable de origen válido.")
	}
	if !validIdentifier(destinationID) {
		v.block("destination_identity_missing", "Falta un identificador estable del destino válido.")
	}
	if validIdentifier(sourceID) && validIdentifier(destinationID) && strings.EqualFold(sourceID, destinationID) {
		v.block("source_destination_identity_collision", "Origen y destino declaran la misma identidad; no se puede continuar.")
	}

	sourcePath, sourcePathOK := cleanAbsolutePath(request.Source.DevicePath)
	if !sourcePathOK {
		v.block("source_path_invalid", "La ruta del dispositivo de origen debe ser absoluta y válida.")
	}
	if request.Source.CapacityBytes == 0 {
		v.block("source_capacity_unknown", "La capacidad del origen debe ser mayor que cero.")
	}

	root, rootOK := cleanAbsolutePath(request.Destination.RootPath)
	if !rootOK {
		v.block("destination_root_invalid", "La carpeta raíz del destino debe ser una ruta absoluta y válida.")
	} else {
		info, err := os.Lstat(root)
		if err != nil {
			v.block("destination_root_unavailable", "No se pudo inspeccionar la carpeta raíz declarada del destino.")
		} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			v.block("destination_root_not_real_directory", "La raíz del destino debe ser un directorio real, no un enlace simbólico ni un archivo.")
		}
	}

	image, imageOK := cleanAbsolutePath(request.ImagePath)
	mapfile, mapfileOK := cleanAbsolutePath(request.MapfilePath)
	if !imageOK {
		v.block("image_path_invalid", "La ruta de la imagen debe ser absoluta y válida.")
	}
	if !mapfileOK {
		v.block("mapfile_path_invalid", "La ruta del mapfile debe ser absoluta y válida.")
	}
	if rootOK && imageOK && !pathWithin(root, image) {
		v.block("image_outside_destination", "La imagen debe guardarse dentro de la carpeta del destino independiente.")
	}
	if rootOK && mapfileOK && !pathWithin(root, mapfile) {
		v.block("mapfile_outside_destination", "El mapfile debe guardarse dentro de la carpeta del destino independiente.")
	}
	if imageOK && mapfileOK && samePath(image, mapfile) {
		v.block("image_mapfile_collision", "La imagen y el mapfile no pueden ser el mismo archivo.")
	}
	if sourcePathOK && imageOK && samePath(sourcePath, image) {
		v.block("source_image_collision", "La ruta de la imagen coincide con la ruta declarada del origen.")
	}
	if sourcePathOK && mapfileOK && samePath(sourcePath, mapfile) {
		v.block("source_mapfile_collision", "La ruta del mapfile coincide con la ruta declarada del origen.")
	}
	if imageOK && mapfileOK && samePath(mapfile, image+".bak") {
		v.block("mapfile_image_backup_collision", "El mapfile no puede ocupar la ruta de copia de seguridad de la imagen.")
	}
	if mapfileOK && imageOK && samePath(image, mapfile+".bak") {
		v.block("image_mapfile_backup_collision", "La imagen no puede ocupar la ruta de copia de seguridad del mapfile.")
	}

	if request.Source.CapacityBytes > 0 {
		required, reserve, ok := calculateRequiredFreeBytes(request.Source.CapacityBytes)
		if !ok {
			v.block("capacity_overflow", "La capacidad del origen supera el rango admitido para calcular la imagen y su reserva.")
		} else {
			v.plan.RequiredFreeBytes = required
			v.plan.SafetyReserveBytes = reserve
			if request.Destination.AvailableBytes < v.plan.RequiredFreeBytes {
				v.block("destination_space_insufficient", "El espacio libre declarado no alcanza para la imagen completa y la reserva calculada.")
			}
		}
	}

	if imageOK && mapfileOK {
		if rootOK {
			v.checkOutputParent(root, image)
			v.checkOutputParent(root, mapfile)
		}
		v.checkModePaths(request.Mode, image, mapfile)
	}

	if request.Mode == ModeResume {
		if !sameIdentifier(request.ExpectedSourceStableID, sourceID) {
			v.block("resume_source_identity_mismatch", "Para reanudar, la identidad de origen debe coincidir con la registrada antes del primer intento.")
		}
		if !sameIdentifier(request.ExpectedDestinationStableID, destinationID) {
			v.block("resume_destination_identity_mismatch", "Para reanudar, la identidad del destino debe coincidir con la registrada antes del primer intento.")
		}
		if mapfileOK {
			if info, err := os.Lstat(mapfile); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				v.plan.ResumeCandidate = true
				v.review("mapfile_contents_not_verified",
					"El mapfile existente no fue analizado con ddrescuelog ni vinculado criptográficamente a la imagen y al origen.")
			}
		}
	}

	for _, finding := range v.plan.Findings {
		if finding.Severity == "blocker" {
			v.plan.Status = StatusBlocked
			v.plan.ResumeCandidate = false
			break
		}
	}
	return v.plan
}

func (v *validator) block(code, message string) {
	v.plan.Findings = append(v.plan.Findings, Finding{Code: code, Severity: "blocker", Message: message})
}

func (v *validator) review(code, message string) {
	v.plan.Findings = append(v.plan.Findings, Finding{Code: code, Severity: "review", Message: message})
}

func (v *validator) checkOutputParent(root, path string) {
	parent := filepath.Dir(path)
	rel, err := filepath.Rel(root, parent)
	if err != nil {
		v.block("output_parent_unavailable", "No se pudo resolver la carpeta que contendrá la imagen o el mapfile.")
		return
	}
	current := root
	if rel == "." {
		return
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			v.block("output_parent_unavailable", "La carpeta que contendrá la imagen o el mapfile debe existir antes de crear el plan.")
			return
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			v.block("output_parent_not_real_directory", "Cada componente de la carpeta de salida debe ser un directorio real y no un enlace simbólico.")
			return
		}
	}
}

func (v *validator) checkModePaths(mode, image, mapfile string) {
	backup := mapfile + ".bak"
	for _, path := range []string{image, mapfile, backup} {
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				if mode == ModeResume && (path == image || path == mapfile) {
					v.block("resume_file_missing", "Para reanudar deben existir la imagen y el mapfile originales.")
				}
				continue
			}
			v.block("output_path_unavailable", "No se pudo inspeccionar una ruta de salida.")
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			v.block("output_path_not_regular", "La imagen, el mapfile y su copia deben ser archivos regulares, nunca enlaces ni dispositivos.")
			continue
		}
		if mode == ModeNew {
			v.block("output_exists", "El modo new no permite sobrescribir archivos existentes; elegí otra carpeta de caso.")
		}
		if mode == ModeResume && path == mapfile && info.Size() == 0 {
			v.block("resume_mapfile_empty", "El mapfile existente está vacío y no puede servir como estado de reanudación.")
		}
		if mode == ModeResume && path == image && info.Size() == 0 {
			v.block("resume_image_empty", "La imagen existente está vacía y no puede servir como destino de reanudación.")
		}
	}
}


// calculateRequiredFreeBytes adds a conservative planning reserve to the
// declared source capacity. It is not a substitute for measuring the target
// filesystem or monitoring mapfile growth during a future rescue.
func calculateRequiredFreeBytes(capacity uint64) (required, reserve uint64, ok bool) {
	reserve = capacity / ReservePercent
	if capacity%ReservePercent != 0 {
		reserve++
	}
	if reserve < MinimumFreeReserve {
		reserve = MinimumFreeReserve
	}
	if capacity > ^uint64(0)-reserve {
		return 0, reserve, false
	}
	return capacity + reserve, reserve, true
}

func validIdentifier(value string) bool {
	if value == "" || len(value) > 256 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func sameIdentifier(left, right string) bool {
	return validIdentifier(left) && validIdentifier(right) && strings.EqualFold(left, right)
}

func cleanAbsolutePath(value string) (string, bool) {
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsRune(value, '\x00') || !filepath.IsAbs(value) {
		return "", false
	}
	return filepath.Clean(value), true
}

func pathWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func samePath(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func (p Plan) Summary() string {
	if p.Status == StatusBlocked {
		return fmt.Sprintf("El plan quedó bloqueado: %d condición(es) impiden continuar.", countSeverity(p.Findings, "blocker"))
	}
	return "El plan requiere revisión nativa antes de cualquier rescate; la ejecución permanece deshabilitada."
}

func countSeverity(findings []Finding, severity string) int {
	count := 0
	for _, finding := range findings {
		if finding.Severity == severity {
			count++
		}
	}
	return count
}

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/securityposture"
)

const (
	MaxOrganizationProfileRecords = 250
	organizationProfileFileMode   = 0o600
	organizationProfileDirMode    = 0o700
)

var (
	ErrOrganizationProfileStoreUnavailable = errors.New("la biblioteca local de perfiles empresariales no está disponible")
	ErrOrganizationProfileVersionConflict  = errors.New("esa versión del perfil ya existe con otro contenido; incrementá la versión")
	ErrOrganizationProfileRecordNotFound   = errors.New("no se encontró la versión del perfil empresarial")
	ErrOrganizationProfileStoreLimit       = errors.New("la biblioteca local alcanzó el límite de perfiles")
)

// OrganizationProfileRecord is an immutable, locally stored profile version.
// UpdatedAt is the file modification time, not an approval timestamp.
type OrganizationProfileRecord struct {
	Profile   securityposture.OrganizationProfile `json:"profile"`
	UpdatedAt time.Time                           `json:"updated_at"`
}

// OrganizationProfileStore stores reusable company declarations on this device.
// Each ID/version pair is immutable; a changed profile requires a new SemVer.
type OrganizationProfileStore struct {
	mu  sync.Mutex
	dir string
}

func NewOrganizationProfileStore() (*OrganizationProfileStore, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo resolver el directorio del usuario: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	return NewOrganizationProfileStoreAt(filepath.Join(root, "SOPTRAZ", "organization-profiles"))
}

// NewOrganizationProfileStoreAt is exported for tests and managed deployments.
func NewOrganizationProfileStoreAt(directory string) (*OrganizationProfileStore, error) {
	if strings.TrimSpace(directory) == "" {
		return nil, fmt.Errorf("%w: directorio vacío", ErrOrganizationProfileStoreUnavailable)
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, fmt.Errorf("%w: ruta inválida: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	if err := os.MkdirAll(absolute, organizationProfileDirMode); err != nil {
		return nil, fmt.Errorf("%w: no se pudo crear el directorio: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo inspeccionar el directorio: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: la ubicación no es un directorio válido", ErrOrganizationProfileStoreUnavailable)
	}
	if err := os.Chmod(absolute, organizationProfileDirMode); err != nil {
		return nil, fmt.Errorf("%w: no se pudieron limitar los permisos del directorio: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	return &OrganizationProfileStore{dir: absolute}, nil
}

// List returns all stored versions, sorted by ID and descending numeric SemVer.
// Corrupt or unexpected JSON entries fail closed instead of silently vanishing.
func (store *OrganizationProfileStore) List() ([]OrganizationProfileRecord, error) {
	if store == nil || store.dir == "" {
		return nil, ErrOrganizationProfileStoreUnavailable
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	entries, err := os.ReadDir(store.dir)
	if err != nil {
		return nil, fmt.Errorf("%w: no se pudo leer el directorio: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	records := make([]OrganizationProfileRecord, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id, version, ok := parseOrganizationProfileFilename(entry.Name())
		if !ok {
			return nil, fmt.Errorf("archivo inesperado en la biblioteca empresarial: %q", entry.Name())
		}
		if len(records) >= MaxOrganizationProfileRecords {
			return nil, ErrOrganizationProfileStoreLimit
		}
		record, _, err := store.readLocked(id, version)
		if err != nil {
			return nil, fmt.Errorf("el perfil local %q no pudo validarse: %w", entry.Name(), err)
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool {
		left, right := records[i].Profile, records[j].Profile
		if left.ID != right.ID {
			return left.ID < right.ID
		}
		return compareOrganizationVersions(left.Version, right.Version) > 0
	})
	return records, nil
}

func (store *OrganizationProfileStore) Get(id, version string) (OrganizationProfileRecord, error) {
	if store == nil || store.dir == "" {
		return OrganizationProfileRecord{}, ErrOrganizationProfileStoreUnavailable
	}
	if !validStoredOrganizationProfileKey(id, version) {
		return OrganizationProfileRecord{}, ErrOrganizationProfileRecordNotFound
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	record, _, err := store.readLocked(id, version)
	if errors.Is(err, os.ErrNotExist) {
		return OrganizationProfileRecord{}, ErrOrganizationProfileRecordNotFound
	}
	return record, err
}

// Save is idempotent for identical content and rejects mutations under an
// existing version. A new version is required to alter a stored declaration.
func (store *OrganizationProfileStore) Save(profile securityposture.OrganizationProfile) (OrganizationProfileRecord, error) {
	if store == nil || store.dir == "" {
		return OrganizationProfileRecord{}, ErrOrganizationProfileStoreUnavailable
	}
	if err := profile.Validate(); err != nil {
		return OrganizationProfileRecord{}, err
	}
	raw, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo serializar el perfil empresarial: %w", err)
	}
	raw = append(raw, '\n')
	if len(raw) > securityposture.MaxOrganizationProfileBytes {
		return OrganizationProfileRecord{}, fmt.Errorf("el perfil empresarial supera el límite de %d bytes", securityposture.MaxOrganizationProfileBytes)
	}

	store.mu.Lock()
	defer store.mu.Unlock()

	if err := store.ensureDirectoryLocked(); err != nil {
		return OrganizationProfileRecord{}, err
	}
	filename := organizationProfileFilename(profile.ID, profile.Version)
	path := filepath.Join(store.dir, filename)
	if existing, existingRaw, readErr := store.readLocked(profile.ID, profile.Version); readErr == nil {
		if bytes.Equal(existingRaw, raw) {
			return existing, nil
		}
		return OrganizationProfileRecord{}, ErrOrganizationProfileVersionConflict
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return OrganizationProfileRecord{}, readErr
	}

	entries, err := os.ReadDir(store.dir)
	if err != nil {
		return OrganizationProfileRecord{}, fmt.Errorf("%w: no se pudo consultar el límite: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			count++
		}
	}
	if count >= MaxOrganizationProfileRecords {
		return OrganizationProfileRecord{}, ErrOrganizationProfileStoreLimit
	}

	temp, err := os.CreateTemp(store.dir, ".profile-*.tmp")
	if err != nil {
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo crear el archivo temporal del perfil: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if err := temp.Chmod(organizationProfileFileMode); err != nil {
		_ = temp.Close()
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudieron limitar los permisos del perfil: %w", err)
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo escribir el perfil: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo sincronizar el perfil: %w", err)
	}
	if err := temp.Close(); err != nil {
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo cerrar el perfil: %w", err)
	}
	if err := os.Link(tempPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			existing, existingRaw, readErr := store.readLocked(profile.ID, profile.Version)
			if readErr == nil && bytes.Equal(existingRaw, raw) {
				return existing, nil
			}
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				return OrganizationProfileRecord{}, readErr
			}
			return OrganizationProfileRecord{}, ErrOrganizationProfileVersionConflict
		}
		return OrganizationProfileRecord{}, fmt.Errorf("no se pudo publicar la versión del perfil sin sobrescribir otra: %w", err)
	}
	store.syncDirectoryLocked()
	return OrganizationProfileRecord{
		Profile:   profile,
		UpdatedAt: time.Now().UTC(),
	}, nil
}

// Import validates strict JSON, including duplicate-key and trailing-value
// rejection, before converting and storing the profile.
func (store *OrganizationProfileStore) Import(raw []byte) (OrganizationProfileRecord, error) {
	if len(raw) == 0 || len(raw) > securityposture.MaxOrganizationProfileBytes {
		return OrganizationProfileRecord{}, fmt.Errorf("el archivo debe tener entre 1 y %d bytes", securityposture.MaxOrganizationProfileBytes)
	}
	profile, err := decodeStoredOrganizationProfile(raw)
	if err != nil {
		return OrganizationProfileRecord{}, err
	}
	return store.Save(profile)
}

// Delete removes only the selected ID/version. Other versions are preserved.
func (store *OrganizationProfileStore) Delete(id, version string) error {
	if store == nil || store.dir == "" {
		return ErrOrganizationProfileStoreUnavailable
	}
	if !validStoredOrganizationProfileKey(id, version) {
		return ErrOrganizationProfileRecordNotFound
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	path := filepath.Join(store.dir, organizationProfileFilename(id, version))
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrOrganizationProfileRecordNotFound
	}
	if err != nil {
		return fmt.Errorf("no se pudo inspeccionar el perfil: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("la entrada seleccionada no es un archivo regular")
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("no se pudo eliminar la versión del perfil: %w", err)
	}
	store.syncDirectoryLocked()
	return nil
}

func (store *OrganizationProfileStore) readLocked(id, version string) (OrganizationProfileRecord, []byte, error) {
	path := filepath.Join(store.dir, organizationProfileFilename(id, version))
	info, err := os.Lstat(path)
	if err != nil {
		return OrganizationProfileRecord{}, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return OrganizationProfileRecord{}, nil, fmt.Errorf("la entrada no es un archivo regular")
	}
	file, err := os.Open(path)
	if err != nil {
		return OrganizationProfileRecord{}, nil, err
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, securityposture.MaxOrganizationProfileBytes+1))
	if err != nil {
		return OrganizationProfileRecord{}, nil, fmt.Errorf("no se pudo leer el perfil: %w", err)
	}
	if len(raw) == 0 || len(raw) > securityposture.MaxOrganizationProfileBytes {
		return OrganizationProfileRecord{}, nil, fmt.Errorf("el perfil guardado tiene un tamaño inválido")
	}
	profile, err := decodeStoredOrganizationProfile(raw)
	if err != nil {
		return OrganizationProfileRecord{}, nil, err
	}
	if profile.ID != id || profile.Version != version {
		return OrganizationProfileRecord{}, nil, fmt.Errorf("el nombre del archivo no coincide con el ID y versión del perfil")
	}
	return OrganizationProfileRecord{
		Profile:   profile,
		UpdatedAt: info.ModTime().UTC(),
	}, raw, nil
}

func (store *OrganizationProfileStore) ensureDirectoryLocked() error {
	info, err := os.Lstat(store.dir)
	if err != nil {
		return fmt.Errorf("%w: no se pudo consultar la ubicación: %v", ErrOrganizationProfileStoreUnavailable, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: la ubicación dejó de ser un directorio seguro", ErrOrganizationProfileStoreUnavailable)
	}
	return nil
}


func decodeStoredOrganizationProfile(raw []byte) (securityposture.OrganizationProfile, error) {
	if len(raw) == 0 || len(raw) > securityposture.MaxOrganizationProfileBytes {
		return securityposture.OrganizationProfile{}, fmt.Errorf("el perfil empresarial debe tener entre 1 y %d bytes", securityposture.MaxOrganizationProfileBytes)
	}
	document, err := strictjson.Decode(raw)
	if err != nil {
		return securityposture.OrganizationProfile{}, fmt.Errorf("JSON inválido: %w", err)
	}
	if err := validateStoredOrganizationProfileKeys(document); err != nil {
		return securityposture.OrganizationProfile{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var profile securityposture.OrganizationProfile
	if err := decoder.Decode(&profile); err != nil {
		return securityposture.OrganizationProfile{}, fmt.Errorf("no se pudo decodificar el perfil empresarial: %w", err)
	}
	if err := profile.Validate(); err != nil {
		return securityposture.OrganizationProfile{}, err
	}
	return profile, nil
}

func validateStoredOrganizationProfileKeys(document any) error {
	root, ok := document.(map[string]any)
	if !ok {
		return fmt.Errorf("el perfil empresarial debe ser un objeto JSON")
	}
	if err := requireStoredProfileKeys(root, "schema_version", "id", "name", "version", "base_profile", "context"); err != nil {
		return err
	}
	if err := rejectStoredProfileKeys(root, "schema_version", "id", "name", "version", "base_profile", "context", "controls"); err != nil {
		return err
	}
	contextValue, ok := root["context"].(map[string]any)
	if !ok {
		return fmt.Errorf("context debe ser un objeto JSON")
	}
	if err := requireStoredProfileKeys(contextValue, "data_sensitivity", "removable_media_policy", "shared_resource_role", "central_log_strategy", "target_central_retention_days"); err != nil {
		return err
	}
	if err := rejectStoredProfileKeys(contextValue, "data_sensitivity", "removable_media_policy", "shared_resource_role", "central_log_strategy", "target_central_retention_days"); err != nil {
		return err
	}
	if controlsValue, exists := root["controls"]; exists {
		controls, ok := controlsValue.([]any)
		if !ok {
			return fmt.Errorf("controls debe ser un arreglo JSON")
		}
		for index, rawControl := range controls {
			control, ok := rawControl.(map[string]any)
			if !ok {
				return fmt.Errorf("controls[%d] debe ser un objeto JSON", index)
			}
			if err := requireStoredProfileKeys(control, "control_id", "intent", "rationale"); err != nil {
				return fmt.Errorf("controls[%d]: %w", index, err)
			}
			if err := rejectStoredProfileKeys(control, "control_id", "intent", "rationale", "scope_reference"); err != nil {
				return fmt.Errorf("controls[%d]: %w", index, err)
			}
		}
	}
	return nil
}

func requireStoredProfileKeys(object map[string]any, required ...string) error {
	for _, key := range required {
		if _, ok := object[key]; !ok {
			return fmt.Errorf("falta la propiedad requerida %q en el perfil empresarial", key)
		}
	}
	return nil
}

func rejectStoredProfileKeys(object map[string]any, allowed ...string) error {
	allowedKeys := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allowedKeys[key] = struct{}{}
	}
	for key := range object {
		if _, ok := allowedKeys[key]; !ok {
			return fmt.Errorf("propiedad desconocida en el perfil empresarial: %q", key)
		}
	}
	return nil
}

func (store *OrganizationProfileStore) syncDirectoryLocked() {
	directory, err := os.Open(store.dir)
	if err != nil {
		return
	}
	_ = directory.Sync()
	_ = directory.Close()
}

func organizationProfileFilename(id, version string) string {
	return id + "--" + version + ".json"
}

func parseOrganizationProfileFilename(filename string) (string, string, bool) {
	if !strings.HasSuffix(filename, ".json") {
		return "", "", false
	}
	parts := strings.Split(strings.TrimSuffix(filename, ".json"), "--")
	if len(parts) != 2 || !validStoredOrganizationProfileKey(parts[0], parts[1]) {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func validStoredOrganizationProfileKey(id, version string) bool {
	if len(id) < 3 || len(id) > 80 {
		return false
	}
	previousSeparator := true
	for index := 0; index < len(id); index++ {
		character := id[index]
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9':
			previousSeparator = false
		case (character == '-' || character == '.') && !previousSeparator && index < len(id)-1:
			previousSeparator = true
		default:
			return false
		}
	}
	if previousSeparator || len(version) == 0 || len(version) > 32 {
		return false
	}
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return false
		}
		for _, character := range part {
			if character < '0' || character > '9' {
				return false
			}
		}
	}
	return true
}

func compareOrganizationVersions(left, right string) int {
	leftParts, rightParts := strings.Split(left, "."), strings.Split(right, ".")
	for index := range leftParts {
		leftPart, rightPart := strings.TrimLeft(leftParts[index], "0"), strings.TrimLeft(rightParts[index], "0")
		if leftPart == "" {
			leftPart = "0"
		}
		if rightPart == "" {
			rightPart = "0"
		}
		if len(leftPart) < len(rightPart) {
			return -1
		}
		if len(leftPart) > len(rightPart) {
			return 1
		}
		if leftPart < rightPart {
			return -1
		}
		if leftPart > rightPart {
			return 1
		}
	}
	return 0
}

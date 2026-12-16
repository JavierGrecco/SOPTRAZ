package contracts

import (
	"encoding/json"
	"fmt"
	"regexp"
)

var (
	rescueMediaBindingIDPattern      = regexp.MustCompile("^soptraz\\.field\\.media\\.[a-z0-9]+([.-][a-z0-9]+)*$")
	rescueMediaBindingVersionPattern = regexp.MustCompile("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)(-((0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)(\\.(0|[1-9][0-9]*|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*))*))?(\\+[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?$")
)

// rescueMediaTargetBinding is the typed shape expected in the signed TUF
// custom field of an image target. Validation checks only the envelope; it
// does not authenticate TUF metadata, fetch targets, or prove that both
// referenced targets exist in the same trusted generation.
type rescueMediaTargetBinding struct {
	SchemaVersion string `json:"schemaVersion"`
	MediaID       string `json:"mediaId"`
	Version       string `json:"version"`
	ManifestPath  string `json:"manifestPath"`
}

func validateRescueMediaTargetBinding(document any) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return fmt.Errorf("serializar vínculo de targets: %w", err)
	}

	var binding rescueMediaTargetBinding
	if err := json.Unmarshal(raw, &binding); err != nil {
		return fmt.Errorf("decodificar vínculo de targets: %w", err)
	}

	if !rescueMediaBindingIDPattern.MatchString(binding.MediaID) {
		return fmt.Errorf("mediaId no respeta el identificador canónico de Field Rescue")
	}
	if !rescueMediaBindingVersionPattern.MatchString(binding.Version) {
		return fmt.Errorf("version debe usar SemVer")
	}
	if err := validateToolPackTargetPath(binding.ManifestPath); err != nil {
		return fmt.Errorf("manifestPath no es una ruta canónica: %w", err)
	}

	expectedPath := fmt.Sprintf("rescue/media/manifests/%s/%s.json", binding.MediaID, binding.Version)
	if binding.ManifestPath != expectedPath {
		return fmt.Errorf("manifestPath no coincide con mediaId y version")
	}
	return nil
}

package contracts

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

type toolPackManifest struct {
	Tools []toolPackTool `json:"tools"`
}

type toolPackTool struct {
	ID                string               `json:"toolId"`
	LicenseExpression string               `json:"licenseExpression"`
	Assets            []toolPackAsset      `json:"assets"`
	Profiles          []toolPackProfileRef `json:"profiles"`
}

type toolPackAsset struct {
	TargetPath string `json:"targetPath"`
	Kind       string `json:"kind"`
}

type toolPackProfileRef struct {
	ProfileID  string `json:"profileId"`
	TargetPath string `json:"targetPath"`
}

func validateToolPackManifest(document any) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return fmt.Errorf("serializar manifiesto de Tool Pack: %w", err)
	}

	var manifest toolPackManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("decodificar manifiesto de Tool Pack: %w", err)
	}

	seenTools := make(map[string]struct{}, len(manifest.Tools))
	for _, tool := range manifest.Tools {
		if _, exists := seenTools[tool.ID]; exists {
			return fmt.Errorf("Tool Pack contiene toolId duplicado %q", tool.ID)
		}
		seenTools[tool.ID] = struct{}{}

		assetKinds := make(map[string]string, len(tool.Assets))
		var binaries, licenses, sourceBundles, sboms int
		for _, asset := range tool.Assets {
			if err := validateToolPackTargetPath(asset.TargetPath); err != nil {
				return fmt.Errorf("herramienta %q: %w", tool.ID, err)
			}
			if _, exists := assetKinds[asset.TargetPath]; exists {
				return fmt.Errorf("herramienta %q repite targetPath %q", tool.ID, asset.TargetPath)
			}
			assetKinds[asset.TargetPath] = asset.Kind

			switch asset.Kind {
			case "binary":
				binaries++
			case "license":
				licenses++
			case "source":
				sourceBundles++
			case "sbom":
				sboms++
			}
		}
		if binaries == 0 {
			return fmt.Errorf("herramienta %q no declara ningún binario", tool.ID)
		}
		if licenses == 0 {
			return fmt.Errorf("herramienta %q no incluye archivos de licencia", tool.ID)
		}
		if sboms == 0 {
			return fmt.Errorf("herramienta %q no incluye SBOM", tool.ID)
		}
		if strings.Contains(strings.ToUpper(tool.LicenseExpression), "GPL-") && sourceBundles == 0 {
			return fmt.Errorf("herramienta %q declara licencia GPL pero no incluye fuente correspondiente", tool.ID)
		}

		seenProfiles := make(map[string]struct{}, len(tool.Profiles))
		for _, profile := range tool.Profiles {
			if _, exists := seenProfiles[profile.ProfileID]; exists {
				return fmt.Errorf("herramienta %q repite profileId %q", tool.ID, profile.ProfileID)
			}
			seenProfiles[profile.ProfileID] = struct{}{}

			kind, exists := assetKinds[profile.TargetPath]
			if !exists || kind != "process-profile" {
				return fmt.Errorf("perfil %q de herramienta %q no referencia un asset process-profile", profile.ProfileID, tool.ID)
			}
		}
	}

	return nil
}

// validateToolPackTargetPath applies a conservative, portable TUF target path
// policy. It rejects absolute paths, traversal, empty segments and Windows
// device names even when the manifest is validated on another operating system.
func validateToolPackTargetPath(targetPath string) error {
	if targetPath == "" || strings.Contains(targetPath, `\\`) || strings.HasPrefix(targetPath, "/") || path.Clean(targetPath) != targetPath {
		return fmt.Errorf("targetPath no es una ruta relativa canónica: %q", targetPath)
	}
	for _, segment := range strings.Split(targetPath, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.TrimRight(segment, " .") != segment {
			return fmt.Errorf("targetPath contiene un segmento no permitido: %q", targetPath)
		}
		for _, character := range segment {
			if character < 0x20 || strings.ContainsRune(`<>":|?*`, character) {
				return fmt.Errorf("targetPath contiene caracteres no portables: %q", targetPath)
			}
		}
		device := strings.ToUpper(strings.SplitN(segment, ".", 2)[0])
		switch device {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
			return fmt.Errorf("targetPath contiene un nombre de dispositivo Windows: %q", targetPath)
		}
		if len(device) == 4 && (strings.HasPrefix(device, "COM") || strings.HasPrefix(device, "LPT")) && device[3] >= '1' && device[3] <= '9' {
			return fmt.Errorf("targetPath contiene un nombre de dispositivo Windows: %q", targetPath)
		}
	}
	return nil
}

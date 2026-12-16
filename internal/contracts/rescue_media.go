package contracts

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)


var (
	rescueMediaBindingIDComponentPattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*package contracts

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

)
	rescueMediaAssetNamePattern          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,254}package contracts

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

)
)

type rescueMediaManifest struct {
	MediaID       string                   `json:"mediaId"`
	TargetPath    string                   `json:"targetPath"`
	Upstream      rescueMediaUpstream      `json:"upstream"`
	Compatibility rescueMediaCompatibility `json:"compatibility"`
	Provenance    rescueMediaProvenance    `json:"provenance"`
	License       rescueMediaLicense       `json:"license"`
	CatalogState  string                   `json:"catalogState"`
	BlockReasons  []string                 `json:"blockReasons"`
}

type rescueMediaUpstream struct {
	ProjectURL string `json:"projectUrl"`
	ReleaseURL string `json:"releaseUrl"`
	AssetName  string `json:"assetName"`
	AssetURL   string `json:"assetUrl"`
}

type rescueMediaCompatibility struct {
	TargetOperatingSystems []string `json:"targetOperatingSystems"`
	BootArchitectures      []string `json:"bootArchitectures"`
	FirmwareModes          []string `json:"firmwareModes"`
	MinimumRAMMiB          int64    `json:"minimumRAMMiB"`
	MinimumUSBBytes        int64    `json:"minimumUSBBytes"`
	EvidenceURL            string   `json:"evidenceUrl"`
}

type rescueMediaProvenance struct {
	UpstreamChecksum  *rescueMediaChecksum  `json:"upstreamChecksum"`
	UpstreamSignature *rescueMediaSignature `json:"upstreamSignature"`
}

type rescueMediaChecksum struct {
	Algorithm string `json:"algorithm"`
	Digest    string `json:"digest"`
	SourceURL string `json:"sourceUrl"`
}

type rescueMediaSignature struct {
	SignatureURL   string `json:"signatureUrl"`
	TrustAnchorURL string `json:"trustAnchorUrl"`
	SignerIdentity string `json:"signerIdentity"`
}

type rescueMediaLicense struct {
	LicenseURL        string `json:"licenseUrl"`
	Distribution      string `json:"distribution"`
	ReviewedAt        string `json:"reviewedAt"`
	ReviewEvidenceURL string `json:"reviewEvidenceUrl"`
}

func validateRescueMediaManifest(document any) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return fmt.Errorf("serializar manifiesto: %w", err)
	}
	var manifest rescueMediaManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("decodificar manifiesto: %w", err)
	}

	if err := validateRescueMediaImageTargetPath(manifest.TargetPath); err != nil {
		return fmt.Errorf("targetPath debe identificar una imagen dentro de rescue/media/images/: %w", err)
	}
	for _, reference := range []struct {
		name  string
		value string
	}{
		{"projectUrl", manifest.Upstream.ProjectURL},
		{"releaseUrl", manifest.Upstream.ReleaseURL},
		{"assetUrl", manifest.Upstream.AssetURL},
		{"compatibility.evidenceUrl", manifest.Compatibility.EvidenceURL},
		{"license.licenseUrl", manifest.License.LicenseURL},
	} {
		if err := validateRescueHTTPSURL(reference.value); err != nil {
			return fmt.Errorf("%s: %w", reference.name, err)
		}
	}
	if strings.ContainsAny(manifest.Upstream.AssetName, "/\\") ||
		manifest.Upstream.AssetName == "." || manifest.Upstream.AssetName == ".." ||
		strings.TrimSpace(manifest.Upstream.AssetName) != manifest.Upstream.AssetName {
		return fmt.Errorf("assetName debe ser un nombre de archivo, no una ruta")
	}
	if manifest.Compatibility.MinimumRAMMiB < 0 || manifest.Compatibility.MinimumUSBBytes < 0 {
		return fmt.Errorf("los requisitos mínimos no pueden ser negativos")
	}
	if hasDuplicateRescueValue(manifest.Compatibility.TargetOperatingSystems) {
		return fmt.Errorf("targetOperatingSystems contiene valores duplicados")
	}
	if hasDuplicateRescueValue(manifest.Compatibility.BootArchitectures) {
		return fmt.Errorf("bootArchitectures contiene valores duplicados")
	}
	if hasDuplicateRescueValue(manifest.Compatibility.FirmwareModes) {
		return fmt.Errorf("firmwareModes contiene valores duplicados")
	}
	if hasUnknownRescueValueWithSpecificValues(manifest.Compatibility.TargetOperatingSystems) ||
		hasUnknownRescueValueWithSpecificValues(manifest.Compatibility.BootArchitectures) ||
		hasUnknownRescueValueWithSpecificValues(manifest.Compatibility.FirmwareModes) {
		return fmt.Errorf("el valor unknown debe declararse solo, no junto con compatibilidades específicas")
	}

	if checksum := manifest.Provenance.UpstreamChecksum; checksum != nil {
		if err := validateRescueHTTPSURL(checksum.SourceURL); err != nil {
			return fmt.Errorf("provenance.upstreamChecksum.sourceUrl: %w", err)
		}
		expectedLength := 64
		if checksum.Algorithm == "sha512" {
			expectedLength = 128
		}
		if len(checksum.Digest) != expectedLength || checksum.Digest != strings.ToLower(checksum.Digest) {
			return fmt.Errorf("checksum %s debe contener %d caracteres hexadecimales minúsculos", checksum.Algorithm, expectedLength)
		}
		if _, err := hex.DecodeString(checksum.Digest); err != nil {
			return fmt.Errorf("checksum inválido: %w", err)
		}
	}
	if signature := manifest.Provenance.UpstreamSignature; signature != nil {
		for _, reference := range []struct {
			name  string
			value string
		}{
			{"signatureUrl", signature.SignatureURL},
			{"trustAnchorUrl", signature.TrustAnchorURL},
		} {
			if err := validateRescueHTTPSURL(reference.value); err != nil {
				return fmt.Errorf("provenance.upstreamSignature.%s: %w", reference.name, err)
			}
		}
		if strings.TrimSpace(signature.SignerIdentity) == "" {
			return fmt.Errorf("la identidad del firmante no puede estar vacía")
		}
	}

	if manifest.License.Distribution == "redistribution_allowed" {
		if strings.TrimSpace(manifest.License.ReviewEvidenceURL) == "" || strings.TrimSpace(manifest.License.ReviewedAt) == "" {
			return fmt.Errorf("la redistribución requiere evidencia y fecha de revisión de licencia")
		}
		if err := validateRescueHTTPSURL(manifest.License.ReviewEvidenceURL); err != nil {
			return fmt.Errorf("license.reviewEvidenceUrl: %w", err)
		}
		if _, err := time.Parse(time.RFC3339, manifest.License.ReviewedAt); err != nil {
			return fmt.Errorf("license.reviewedAt inválido: %w", err)
		}
	}
	if manifest.License.Distribution == "prohibited" && manifest.CatalogState != "blocked" {
		return fmt.Errorf("un medio con distribución prohibida debe permanecer blocked")
	}
	if manifest.CatalogState == "blocked" && len(manifest.BlockReasons) == 0 {
		return fmt.Errorf("un medio bloqueado debe explicar sus motivos")
	}
	return nil
}


func validateRescueMediaImageTargetPath(targetPath string) error {
	const prefix = "rescue/media/images/"
	if !strings.HasPrefix(targetPath, prefix) {
		return fmt.Errorf("se requiere el prefijo %q", prefix)
	}
	if err := validateToolPackTargetPath(targetPath); err != nil {
		return err
	}
	parts := strings.Split(strings.TrimPrefix(targetPath, prefix), "/")
	if len(parts) != 2 {
		return fmt.Errorf("se requiere exactamente un identificador de origen y un nombre de asset")
	}
	if !rescueMediaBindingIDComponentPattern.MatchString(parts[0]) {
		return fmt.Errorf("source debe ser un identificador canónico")
	}
	if !rescueMediaAssetNamePattern.MatchString(parts[1]) {
		return fmt.Errorf("asset debe ser un nombre portable y no una ruta")
	}
	return nil
}

func validateRescueHTTPSURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return fmt.Errorf("se requiere una URL HTTPS válida sin credenciales")
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("la URL no puede contener espacios externos")
	}
	return nil
}

func hasDuplicateRescueValue(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func hasUnknownRescueValueWithSpecificValues(values []string) bool {
	if len(values) < 2 {
		return false
	}
	for _, value := range values {
		if value == "unknown" {
			return true
		}
	}
	return false
}

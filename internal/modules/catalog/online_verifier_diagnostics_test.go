package catalog

import (
	"context"
	"net/http"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type onlineVerifierDiagnosticCapture struct {
	events []diagnostics.Event
}

func (capture *onlineVerifierDiagnosticCapture) Record(event diagnostics.Event) error {
	capture.events = append(capture.events, event)
	return nil
}

func TestOnlineVerifierOperationFailureClassifiesAndRedacts(t *testing.T) {
	recorder := &onlineVerifierDiagnosticCapture{}
	verifier := &OnlineCatalogVerifier{diagnostics: recorder}
	descriptor := artifact.Descriptor{
		SchemaVersion: artifact.ArtifactDescriptorSchemaVersion,
		ID:            "soptraz.test-artifact",
		Version:       "1.2.3",
		OS:            artifact.CurrentPlatform().OS,
		Architecture:  artifact.CurrentPlatform().Architecture,
		RelativePath:  "tools/test.bin",
		SHA256:        strings.Repeat("a", 64),
		SizeBytes:     8,
		License:       "Apache-2.0",
		SourceURI:     "https://example.invalid/releases/test.bin",
	}
	if err := descriptor.Validate(); err != nil {
		t.Fatalf("test descriptor invalid: %v", err)
	}

	privatePath := filepath.Join(t.TempDir(), "private", "repository.sqlite")
	privateURL := "https://user:secret@example.invalid/metadata?token=do-not-log"
	rawFailure := "private OS error: " + privatePath + " " + privateURL
	cases := []struct {
		name     string
		err      error
		severity diagnostics.Severity
		code     string
		message  string
	}{
		{
			name:     "metadata chain rejected",
			err:      errors.Join(ErrOnlineCatalogVerification, errors.New(rawFailure)),
			severity: diagnostics.SeverityCritical,
			code:     "tuf.online.verification_rejected",
			message:  "La cadena de confianza o el binding del catálogo TUF fue rechazado.",
		},
		{
			name:     "metadata expired",
			err:      errors.Join(ErrMetadataExpiredAtOrBefore, errors.New(rawFailure)),
			severity: diagnostics.SeverityCritical,
			code:     "tuf.online.metadata_expired",
			message:  "La metadata TUF venció o alcanzó el límite de expiración aceptado.",
		},
		{
			name:     "target changed",
			err:      errors.Join(ErrOnlineTargetChanged, errors.New(rawFailure)),
			severity: diagnostics.SeverityCritical,
			code:     "tuf.online.target_changed",
			message:  "El target TUF cambió respecto de la evidencia materializada.",
		},
		{
			name:     "trusted time unavailable",
			err:      errors.Join(ErrOnlineTrustedTimeUnavailable, errors.New(rawFailure)),
			severity: diagnostics.SeverityError,
			code:     "tuf.online.trusted_time_unavailable",
			message:  "No se pudo aceptar o persistir tiempo confiable para la operación TUF.",
		},
		{
			name:     "repository HTTP unavailable",
			err:      errors.Join(ErrOnlineCatalogVerification, &metadata.ErrDownloadHTTP{StatusCode: http.StatusServiceUnavailable, URL: privateURL}),
			severity: diagnostics.SeverityError,
			code:     "tuf.online.repository_unavailable",
			message:  "No se pudo obtener metadata del repositorio TUF.",
		},
		{
			name:     "transport or other failure",
			err:      errors.New(rawFailure),
			severity: diagnostics.SeverityError,
			code:     "tuf.online.operation_failed",
			message:  "No se pudo completar la operación TUF online.",
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			recorder.events = nil
			verifier.recordOperationFailure("verify", descriptor, test.err)
			if len(recorder.events) != 1 {
				t.Fatalf("diagnostic event count = %d, want 1", len(recorder.events))
			}
			event := recorder.events[0]
			if event.Severity != test.severity ||
				event.Component != "catalog.tuf" ||
				event.Operation != "verify" ||
				event.Code != test.code ||
				event.Message != test.message ||
				event.Cause != "artefacto="+descriptor.ID {
				t.Fatalf("unexpected diagnostic event: %#v", event)
			}
			for _, sensitive := range []string{privatePath, privateURL, "secret", "do-not-log", "private OS error"} {
				if strings.Contains(event.Message, sensitive) || strings.Contains(event.Cause, sensitive) {
					t.Fatalf("diagnostic exposed sensitive data %q: %#v", sensitive, event)
				}
			}
		})
	}
}

func TestOnlineVerifierOperationFailureIgnoresExpectedErrors(t *testing.T) {
	recorder := &onlineVerifierDiagnosticCapture{}
	verifier := &OnlineCatalogVerifier{diagnostics: recorder}
	expected := []error{
		context.Canceled,
		context.DeadlineExceeded,
		ErrInvalidOnlineCatalogVerifier,
		ErrInvalidTargetDescriptor,
		artifact.ErrInvalidDescriptor,
		artifact.ErrArtifactAlreadyInstalled,
		artifact.ErrArtifactIntegrity, // The artifact resolver owns its specific incident.
		artifact.ErrArtifactMaterializerUnavailable,
	}
	for _, err := range expected {
		verifier.recordOperationFailure("download_materialize", artifact.Descriptor{}, err)
	}
	if len(recorder.events) != 0 {
		t.Fatalf("expected errors generated TUF diagnostics: %#v", recorder.events)
	}
}

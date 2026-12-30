package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/cleanup"
)

func TestCleanupReportRejectsUnsupportedArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"cleanup-report", "--delete"},
		{"cleanup-report", "/tmp"},
		{"cleanup-report", "--json", "--json"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runCleanupReport(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v returned %d, want usage error 2", args, code)
		}
	}
}

func TestCleanupReportJSONUsesInjectedReadOnlySource(t *testing.T) {
	source := cleanupSourceFunc(func(context.Context) cleanup.SourceSnapshot {
		return cleanup.SourceSnapshot{
			Platform: "test",
			Status:   "unavailable",
			Roots:    []cleanup.Root{},
			Warnings: []cleanup.Warning{{Code: "not_available", Message: "root no disponible"}},
		}
	})
	var stdout, stderr bytes.Buffer
	if code := runCleanupReportWithSource([]string{"cleanup-report", "--json"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("cleanup-report returned %d, stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"\"platform\": \"test\"", "\"execution_enabled\": false", "\"mutations_applied\": false", "\"candidate_count\": 0"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("JSON report missing %q: %s", expected, stdout.String())
		}
	}
}

func TestCleanupReportTextExplainsReadOnlyScope(t *testing.T) {
	var stdout bytes.Buffer
	writeCleanupReportText(&stdout, cleanup.Report{
		SchemaVersion: cleanup.SchemaVersion,
		GeneratedAt:   time.Now().UTC(),
		Platform:      "test",
		Status:        "unavailable",
		Roots:         []cleanup.RootSummary{},
		Candidates:    []cleanup.Candidate{},
		Warnings:      []cleanup.Warning{},
		ScopeNote:     "No lee el contenido.",
		PrivacyNote:   "Revisar nombres.",
	})
	for _, expected := range []string{"INSPECCIÓN DE LIMPIEZA", "solo lectura", "Contenido de archivos leído: no", "No lee el contenido.", "Revisar nombres."} {
		if !strings.Contains(strings.ToLower(stdout.String()), strings.ToLower(expected)) {
			t.Errorf("text report missing %q: %s", expected, stdout.String())
		}
	}
}

type cleanupSourceFunc func(context.Context) cleanup.SourceSnapshot

func (source cleanupSourceFunc) Snapshot(ctx context.Context) cleanup.SourceSnapshot {
	return source(ctx)
}

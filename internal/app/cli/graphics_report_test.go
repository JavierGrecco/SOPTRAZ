package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/graphics"
)

type graphicsFixtureSource struct {
	snapshot graphics.Snapshot
	err      error
}

func (source graphicsFixtureSource) Snapshot(context.Context) (graphics.Snapshot, error) {
	return source.snapshot, source.err
}

func TestGraphicsReportJSONKeepsUnknownAcceleration(t *testing.T) {
	source := graphicsFixtureSource{snapshot: graphics.Snapshot{
		Source:   "fixture",
		Adapters: []graphics.Adapter{{Name: "Apple GPU", Vendor: "Apple", APIs: []string{"Metal"}}},
	}}
	var stdout, stderr bytes.Buffer
	if code := runGraphicsReportWithSource([]string{"graphics-report", "--json"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	var report graphics.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.AdapterCount != 1 || report.AccelerationStatus != graphics.AccelerationUnknown {
		t.Fatalf("unexpected report: %#v", report)
	}
	if strings.Contains(stdout.String(), "utilization_percent") || strings.Contains(stdout.String(), "vram_used_bytes") {
		t.Fatalf("report invented usage metrics: %s", stdout.String())
	}
}

func TestGraphicsReportTextMakesUnknownValuesVisible(t *testing.T) {
	source := graphicsFixtureSource{snapshot: graphics.Snapshot{
		Adapters: []graphics.Adapter{{Name: "Test GPU", APIs: []string{}}},
	}}
	var stdout, stderr bytes.Buffer
	if code := runGraphicsReportWithSource([]string{"graphics-report"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Aceleración gráfica: unknown") ||
		!strings.Contains(stdout.String(), "Memoria unificada: desconocida") ||
		!strings.Contains(stdout.String(), "Cambios aplicados: no") {
		t.Fatalf("unexpected text output: %q", stdout.String())
	}
}

func TestGraphicsReportRejectsUnknownAndRepeatedArguments(t *testing.T) {
	for _, args := range [][]string{
		{"graphics-report", "--stress"},
		{"graphics-report", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runGraphicsReportWithSource(args, &stdout, &stderr, graphicsFixtureSource{}); code != 2 {
			t.Fatalf("args=%v code=%d stderr=%q", args, code, stderr.String())
		}
	}
}

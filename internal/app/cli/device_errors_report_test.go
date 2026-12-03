package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/deviceerrors"
)

type deviceErrorsTestSource struct {
	snapshot deviceerrors.Snapshot
	err      error
}

func (source deviceErrorsTestSource) Snapshot(context.Context, int) (deviceerrors.Snapshot, error) {
	return source.snapshot, source.err
}

func TestDeviceErrorsReportTextAndJSON(t *testing.T) {
	source := deviceErrorsTestSource{snapshot: deviceerrors.Snapshot{
		Source: "test-pnp", CollectionStatus: deviceerrors.CollectionOK, InspectedCount: 7,
		Issues: []deviceerrors.DeviceIssue{{Name: "Controlador de audio", Class: "Media", ProblemCode: 10}},
	}}
	var stdout, stderr bytes.Buffer
	if code := runDeviceErrorsReportWithSource([]string{"device-errors-report"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("text code=%d stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"INFORME DE ERRORES DE DISPOSITIVOS", "Controlador de audio", "CM_PROB_FAILED_START", "Cambios aplicados: no"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("text report missing %q: %s", expected, stdout.String())
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := runDeviceErrorsReportWithSource([]string{"device-errors-report", "--json"}, &stdout, &stderr, source); code != 0 {
		t.Fatalf("json code=%d stderr=%q", code, stderr.String())
	}
	var report deviceerrors.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if report.ReturnedCount != 1 || report.MutationsApplied {
		t.Fatalf("unexpected JSON report: %+v", report)
	}
}

func TestDeviceErrorsReportRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{"device-errors-report", "--limit"}, {"device-errors-report", "--limit", "0"},
		{"device-errors-report", "--limit", "101"}, {"device-errors-report", "--json", "--json"},
		{"device-errors-report", "--mutate"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runDeviceErrorsReportWithSource(args, &stdout, &stderr, deviceErrorsTestSource{}); code != 2 {
			t.Errorf("args=%v code=%d, want 2; stderr=%q", args, code, stderr.String())
		}
	}
}

func TestDeviceErrorsReportCommandDispatches(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"device-errors-report"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "INFORME DE ERRORES DE DISPOSITIVOS") || !strings.Contains(stdout.String(), "Cambios aplicados: no") {
		t.Fatalf("unexpected command output: %q", stdout.String())
	}
}

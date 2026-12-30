package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

func TestWindowsOfflineEVTXProbeRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"windows-offline-evtx-probe"},
		{"windows-offline-evtx-probe", "--fixture"},
		{"windows-offline-evtx-probe", "--fixture", "sample.evtx", "--fixture", "other.evtx"},
		{"windows-offline-evtx-probe", "--fixture", "sample.evtx", "--json", "--json"},
		{"windows-offline-evtx-probe", "--unknown"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runWindowsOfflineEVTXProbeWithSource(args, &stdout, &stderr, nil); code != 2 {
			t.Errorf("args %v code=%d, want 2", args, code)
		}
	}
}

func TestWindowsOfflineEVTXProbeIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runtime API probe is exercised by the Windows lab with a benign EVTX fixture")
	}
	var stdout, stderr bytes.Buffer
	code := runWindowsOfflineEVTXProbeWithSource(
		[]string{"windows-offline-evtx-probe", "--fixture", "/tmp/soptraz-probe.evtx"},
		&stdout, &stderr, nil,
	)
	if code != 2 || !strings.Contains(stderr.String(), "Windows o WinPE") {
		t.Fatalf("unexpected result code=%d error=%q", code, stderr.String())
	}
}

func TestWindowsOfflineEVTXProbeTextDoesNotExposeEventXML(t *testing.T) {
	report := windowsoffline.EVTXProbeReport{
		Status:         windowsoffline.EVTXProbePartial,
		Platform:       "windows",
		Architecture:   "amd64",
		FileSizeBytes:  65536,
		APIAvailable:   true,
		QuerySucceeded: true,
		EventRetrieved: true,
		EventRendered:  false,
		Warnings:       []windowsoffline.Warning{{Code: "render", Message: "No se renderizó."}},
		ScopeNote:      "No se exporta XML.",
	}
	var stdout bytes.Buffer
	writeWindowsOfflineEVTXProbeText(&stdout, report)
	output := stdout.String()
	for _, expected := range []string{
		"Estado: partial", "EvtQueryFilePath: sí", "EvtRender: no",
		"No se exporta XML.", "Cambios aplicados: false",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("report does not contain %q: %s", expected, output)
		}
	}
	if strings.Contains(output, "<Event>") || strings.Contains(output, "EventData") {
		t.Fatalf("probe report exposed event XML/data: %s", output)
	}
}

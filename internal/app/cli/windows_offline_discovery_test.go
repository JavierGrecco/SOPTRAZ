package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

func TestWindowsOfflineDiscoveryRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"windows-offline-discovery", "--unknown"},
		{"windows-offline-discovery", "--json", "--json"},
		{"windows-offline-discovery", "--select"},
		{"windows-offline-discovery", "--select", "win-0000000000000000000000000000000000000000000000000000000000000000", "--select", "win-002"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runWindowsOfflineDiscovery(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v code = %d, want 2", args, code)
		}
	}
}

func TestWindowsOfflineDiscoveryIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native volume discovery is exercised by Windows CI")
	}
	var stdout, stderr bytes.Buffer
	if code := runWindowsOfflineDiscovery([]string{"windows-offline-discovery"}, &stdout, &stderr); code != 2 {
		t.Fatalf("non-Windows code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "Windows o WinPE") {
		t.Fatalf("unexpected error: %q", stderr.String())
	}
}

func TestWindowsOfflineDiscoveryTextPreservesUnknownAndReadOnlyState(t *testing.T) {
	ref := "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\"
	report := windowsoffline.Report{
		Status: "partial", InspectedVolumes: 1, VolumeCount: 1, InstallationCount: 1,
		Volumes: []windowsoffline.Volume{{
			Ref: ref, FileSystem: "unknown", InspectionStatus: windowsoffline.VolumeUnavailable,
		}},
		Installations: []windowsoffline.Installation{{
			ID: "win-0000000000000000000000000000000000000000000000000000000000000000", VolumeRef: ref,
			WindowsDirectory: "Windows", Status: windowsoffline.InstallPartial, SystemHivePresent: true,
		}},
		PrivacyNotice: "No se exportan claves.",
		ScopeNote:     "Solo se comprueba presencia de archivos.",
	}
	var output bytes.Buffer
	writeWindowsOfflineDiscoveryText(&output, report)
	for _, expected := range []string{
		"DESCUBRIMIENTO WINDOWS OFFLINE", "unknown", "win-0000000000000000000000000000000000000000000000000000000000000000",
		"clasificación: partial", "Cambios aplicados: false",
		"No se exportan claves.", "sin letra asignada",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("text report does not explain %q: %s", expected, output.String())
		}
	}
}

func TestWindowsOfflineSelectionTextExplainsRevalidationWithoutRepair(t *testing.T) {
	var output bytes.Buffer
	writeWindowsOfflineSelectionText(&output, windowsoffline.SelectionReport{
		Status:      "partial",
		Selected:    true,
		SelectionID: "win-0000000000000000000000000000000000000000000000000000000000000000",
		Installation: windowsoffline.Installation{
			ID:               "win-0000000000000000000000000000000000000000000000000000000000000000",
			WindowsDirectory: "Windows", Status: windowsoffline.InstallCandidate,
			SystemHivePresent: true, SoftwareHivePresent: true,
		},
		Volume: windowsoffline.Volume{
			Ref:        "\\\\\\\\?\\\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\\\",
			FileSystem: "NTFS", DriveLetters: []string{"E:"},
		},
		ScopeNote: "Solo se confirma la selección.",
	})
	for _, expected := range []string{
		"SELECCIÓN DE INSTALACIÓN WINDOWS", "selección confirmada: sí",
		"no se leyó versión, edición", "Cambios aplicados: false",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("selection report does not explain %q: %s", expected, output.String())
		}
	}
}

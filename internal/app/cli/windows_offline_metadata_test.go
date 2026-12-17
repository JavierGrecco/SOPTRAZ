package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/windowsoffline"
)

func TestWindowsOfflineMetadataRequiresSelectionAndRejectsInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{
		{"windows-offline-metadata"},
		{"windows-offline-metadata", "--select"},
		{"windows-offline-metadata", "--select", "win-abc", "--select", "win-def"},
		{"windows-offline-metadata", "--json", "--json", "--select", "win-abc"},
		{"windows-offline-metadata", "--unknown", "--select", "win-abc"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runWindowsOfflineMetadata(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v code=%d, want 2", args, code)
		}
	}
}

func TestWindowsOfflineMetadataIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native volume and hive acquisition is exercised by Windows CI")
	}
	var stdout, stderr bytes.Buffer
	code := runWindowsOfflineMetadata([]string{"windows-offline-metadata", "--select", "win-0000000000000000000000000000000000000000000000000000000000000000"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "Windows o WinPE") {
		t.Fatalf("unexpected result code=%d error=%q", code, stderr.String())
	}
}

func TestWindowsOfflineMetadataTextKeepsHiveCoverageSeparate(t *testing.T) {
	value := uint32(1)
	report := windowsoffline.SelectedRegistryMetadataBundleReport{
		Status: windowsoffline.RegistryMetadataPartial,
		Selection: windowsoffline.SelectionReport{
			Selected: true,
			Installation: windowsoffline.Installation{
				ID: "win-123", VolumeRef: "volume", WindowsDirectory: "Windows",
			},
		},
		Software: windowsoffline.RegistryMetadataReport{
			Hive: "SOFTWARE", Status: windowsoffline.RegistryMetadataAvailable,
			StructuralStatus: windowsoffline.RegistryHiveClean,
			Fields: []windowsoffline.RegistryMetadataField{
				{Name: "CurrentBuild", State: windowsoffline.RegistryMetadataPresent, StringValue: "26100"},
			},
		},
		System: windowsoffline.RegistryMetadataReport{
			Hive: "SYSTEM", Status: windowsoffline.RegistryMetadataPartial,
			StructuralStatus: windowsoffline.RegistryHiveDirtyUnreplayed,
			Fields: []windowsoffline.RegistryMetadataField{
				{Name: "Current", State: windowsoffline.RegistryMetadataNotRead},
				{Name: "Default", State: windowsoffline.RegistryMetadataPresent, DWordValue: &value},
			},
		},
		ScopeNote: "Solo allowlist fija.",
	}
	var output bytes.Buffer
	writeWindowsOfflineMetadataText(&output, report)
	for _, expected := range []string{
		"Estado global: partial", "SOFTWARE | estado: available", "CurrentBuild",
		"SYSTEM | estado: partial", "Estructura REGF", "No leído", "Solo allowlist fija.",
		"Cambios aplicados: false",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("text report does not explain %q: %s", expected, output.String())
		}
	}
}

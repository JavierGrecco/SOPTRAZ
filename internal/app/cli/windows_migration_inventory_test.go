package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestWindowsMigrationInventoryHelpListsOptionalEvidenceSources(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"windows-migration-inventory", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help returned %d: %q", code, stderr.String())
	}
	for _, expected := range []string{"--driver-bundle", "--installer-directory", "--json", "No copia ni ejecuta"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("migration inventory help does not include %q: %q", expected, stdout.String())
		}
	}
}

func TestWindowsMigrationInventoryRejectsMalformedArguments(t *testing.T) {
	tests := [][]string{
		{"windows-migration-inventory", "--unknown"},
		{"windows-migration-inventory", "--driver-bundle"},
		{"windows-migration-inventory", "--installer-directory", "relative-folder"},
		{"windows-migration-inventory", "--driver-bundle", "relative-folder"},
		{"windows-migration-inventory", "--json", "--json"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(args, &stdout, &stderr); code != 2 {
				t.Fatalf("Run(%v) = %d, want 2; stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
			}
			if strings.TrimSpace(stderr.String()) == "" {
				t.Fatalf("Run(%v) did not explain malformed input", args)
			}
		})
	}
}

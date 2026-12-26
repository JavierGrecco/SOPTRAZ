package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunNTFSUSNScanHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-usn-scan", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() exit code = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "--max-bytes") || !strings.Contains(stdout.String(), "--since") {
		t.Fatalf("help does not describe bounded options: %q", stdout.String())
	}
}

func TestRunNTFSUSNScanRequiresExplicitSourceAndSize(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-usn-scan"}, &stdout, &stderr); code != 2 {
		t.Fatalf("Run() exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "--source") || !strings.Contains(stderr.String(), "--size") {
		t.Fatalf("missing required-selection guidance: %q", stderr.String())
	}
}

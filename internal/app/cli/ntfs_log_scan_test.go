package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunNTFSLogScanHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-log-scan", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("Run() exit code = %d, stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"$LogFile", "--max-bytes", "--max-records", "LSN"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Errorf("help lacks %q: %q", expected, stdout.String())
		}
	}
}

func TestRunNTFSLogScanRequiresExplicitSourceAndSize(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-log-scan"}, &stdout, &stderr); code != 2 {
		t.Fatalf("Run() exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "--source") || !strings.Contains(stderr.String(), "--size") {
		t.Fatalf("missing required-selection guidance: %q", stderr.String())
	}
}

func TestRunNTFSLogScanRejectsDuplicateBudget(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"ntfs-log-scan", "--source", "disk.img", "--size", "1024", "--max-bytes", "1024", "--max-bytes", "2048"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("Run() exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "--max-bytes") {
		t.Fatalf("duplicate-option error is missing: %q", stderr.String())
	}
}

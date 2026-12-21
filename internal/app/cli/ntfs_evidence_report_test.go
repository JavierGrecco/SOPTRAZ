package cli

import (
	"bytes"
	"testing"
)

func TestRunNTFSEvidenceReportHelpAndInvalidArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"ntfs-evidence-report", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help exit code = %d, stderr=%q", code, stderr.String())
	}
	if !bytes.Contains(stdout.Bytes(), []byte("MFT + $I30 + USN + $LogFile")) {
		t.Fatalf("help does not describe all evidence sources: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"ntfs-evidence-report", "--source", "disk.img"}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing size exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"ntfs-evidence-report", "--source", "disk.img", "--size", "0"}, &stdout, &stderr); code != 2 {
		t.Fatalf("zero size exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"ntfs-evidence-report", "--source", "disk.img", "--size", "512", "--max-usn-records", "25001"}, &stdout, &stderr); code != 2 {
		t.Fatalf("USN maximum above report policy exit code = %d, want 2; stderr=%q", code, stderr.String())
	}
}

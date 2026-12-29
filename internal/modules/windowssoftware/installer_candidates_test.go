package windowssoftware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyInstallerSignatureHRESULTFailsClosed(t *testing.T) {
	tests := []struct {
		name    string
		hresult uint32
		want    string
	}{
		{name: "untrusted publisher", hresult: 0x800B0109, want: SignatureVerificationFailed},
		{name: "explicit distrust", hresult: 0x800B0111, want: SignatureVerificationFailed},
		{name: "revocation not checked", hresult: 0x80092012, want: SignatureIndeterminate},
		{name: "revocation offline", hresult: 0x80092013, want: SignatureIndeterminate},
		{name: "revocation provider failure", hresult: 0x800B010E, want: SignatureIndeterminate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, code := classifyInstallerSignatureHRESULT(tt.hresult)
			if got != tt.want || code != fmt.Sprintf("0x%08X", tt.hresult) {
				t.Fatalf("classifyInstallerSignatureHRESULT(%#08x) = (%q, %q), want (%q, code)", tt.hresult, got, code, tt.want)
			}
		})
	}
}

func TestClassifyWinTrustResultUsesCapturedLastError(t *testing.T) {
	tests := []struct {
		name       string
		result     uint32
		lastError  uint32
		wantStatus string
	}{
		{name: "trust no signature detail", result: 0x800B0100, lastError: 0x800B0100, wantStatus: SignatureNotSigned},
		{name: "unknown subject format detail", result: 0x800B0100, lastError: 0x800B0003, wantStatus: SignatureNotSigned},
		{name: "unknown provider detail", result: 0x800B0100, lastError: 0x800B0001, wantStatus: SignatureNotSigned},
		{name: "ambiguous missing detail", result: 0x800B0100, lastError: 0, wantStatus: SignatureVerificationFailed},
		{name: "different last error", result: 0x800B0100, lastError: 0x80070005, wantStatus: SignatureVerificationFailed},
		{name: "revocation unavailable", result: 0x80092013, lastError: 0x80092013, wantStatus: SignatureIndeterminate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, statusCode, lastErrorCode := classifyWinTrustResult(tt.result, tt.lastError)
			if status != tt.wantStatus {
				t.Fatalf("classifyWinTrustResult(%#08x, %#08x) = %q, want %q", tt.result, tt.lastError, status, tt.wantStatus)
			}
			if statusCode != fmt.Sprintf("0x%08X", tt.result) {
				t.Fatalf("HRESULT = %q", statusCode)
			}
			wantLastError := ""
			if tt.lastError != 0 {
				wantLastError = fmt.Sprintf("0x%08X", tt.lastError)
			}
			if lastErrorCode != wantLastError {
				t.Fatalf("last-error code = %q, want %q", lastErrorCode, wantLastError)
			}
		})
	}
}

func TestScanInstallerCandidatesHashesSupportedFilesWithoutCopying(t *testing.T) {
	root := t.TempDir()
	payloads := map[string][]byte{
		"OfficeSetup.MSI":   []byte("msi fixture bytes"),
		"Patch.msp":         []byte("msp bytes"),
		"Vendor.exe":        []byte("exe bytes"),
		"Store.msix":        []byte("msix bytes"),
		"Bundle.msixbundle": []byte("bundle bytes"),
		"Driver.cab":        []byte("cab bytes"),
		"Update.msu":        []byte("update bytes"),
		"Photo.jpg":         []byte("not an installer"),
	}
	for name, data := range payloads {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	report := ScanInstallerCandidates(context.Background(), root)
	if report.Status != "partial" || report.CandidatesHashed != 7 || report.CandidatesSkipped != 0 {
		t.Fatalf("unexpected scan result: %#v", report)
	}
	if report.FilesCopied || report.ExecutionEnabled || report.MutationsApplied || report.SourcePathExposed ||
		report.SignatureVerification != installerCandidateSignaturePolicy() || report.LicenseReview != LicenseNotReviewed {
		t.Fatalf("scan reported a prohibited capability: %#v", report)
	}
	if report.RestoreReadiness != RestoreReadinessInventoryOnly {
		t.Fatalf("readiness = %q", report.RestoreReadiness)
	}
	for _, candidate := range report.Candidates {
		data := payloads[candidate.FileName]
		sum := sha256.Sum256(data)
		if candidate.SHA256 != hex.EncodeToString(sum[:]) || candidate.SizeBytes != uint64(len(data)) {
			t.Errorf("bad hash/size for %s: %#v", candidate.FileName, candidate)
		}
		if candidate.RestoreReadiness != RestoreReadinessInventoryOnly || candidate.SignatureStatus == SignatureNotChecked || candidate.LicenseStatus != LicenseNotReviewed {
			t.Errorf("candidate was promoted or its signature state was omitted: %#v", candidate)
		}
		if candidate.SignatureStatus == SignatureTrusted {
			t.Errorf("synthetic fixture unexpectedly passed Authenticode trust: %#v", candidate)
		}
		switch candidate.SignatureStatus {
		case SignatureNotSigned, SignatureVerificationFailed, SignatureIndeterminate, SignatureUnsupported:
		default:
			t.Errorf("unknown signature status %q", candidate.SignatureStatus)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(payloads)+1 {
		t.Fatalf("scanner changed directory contents: got %d entries", len(entries))
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), root) {
		t.Fatal("report exposed the selected source path")
	}
}

func TestScanInstallerCandidatesRejectsRelativeAndSymlinkRoots(t *testing.T) {
	relative := ScanInstallerCandidates(context.Background(), "relative/installers")
	if relative.Status != "blocked" || len(relative.Warnings) == 0 {
		t.Fatalf("relative path accepted: %#v", relative)
	}
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	report := ScanInstallerCandidates(context.Background(), link)
	if report.Status != "blocked" {
		t.Fatalf("symlink root accepted: %#v", report)
	}
}

func TestScanInstallerCandidatesSkipsSymlinkFiles(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.bin")
	if err := os.WriteFile(target, []byte("not an installer"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "Injected.exe")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	report := ScanInstallerCandidates(context.Background(), root)
	if report.CandidatesHashed != 0 || report.CandidatesSkipped != 1 || report.Status != "partial" {
		t.Fatalf("symlink candidate was not skipped: %#v", report)
	}
}

func TestScanInstallerCandidatesEnforcesFileTotalAndDirectoryLimits(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string][]byte{
		"A.msi": []byte("1234"),
		"B.exe": []byte("5678"),
		"C.zip": []byte("9012"),
	} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := defaultInstallerCandidateLimits
	base.maxCandidates = 1
	report := scanInstallerCandidates(context.Background(), root, base)
	if report.CandidatesHashed != 1 || report.Status != "partial" {
		t.Fatalf("candidate limit not applied: %#v", report)
	}

	base = defaultInstallerCandidateLimits
	base.maxFileBytes = 3
	report = scanInstallerCandidates(context.Background(), root, base)
	if report.CandidatesHashed != 0 || report.CandidatesSkipped != 3 || report.Status != "partial" {
		t.Fatalf("file size limit not applied: %#v", report)
	}

	base = defaultInstallerCandidateLimits
	base.maxTotalBytes = 4
	report = scanInstallerCandidates(context.Background(), root, base)
	if report.BytesHashed > 4 || report.Status != "partial" {
		t.Fatalf("total size limit not applied: %#v", report)
	}

	base = defaultInstallerCandidateLimits
	base.maxDirectoryEntries = 2
	report = scanInstallerCandidates(context.Background(), root, base)
	if report.DirectoryEntriesInspected != 2 || report.Status != "partial" {
		t.Fatalf("directory limit not applied: %#v", report)
	}
}

func TestScanInstallerCandidatesHonorsCancellation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "A.msi"), []byte("msi"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := ScanInstallerCandidates(ctx, root)
	if report.CandidatesHashed != 0 || report.Status != "blocked" || len(report.Warnings) == 0 {
		t.Fatalf("cancelled scan continued: %#v", report)
	}
}

package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWinPEStartupExecutableMatchesImageLayout(t *testing.T) {
	_, sourcePath, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller did not return the test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourcePath), "..", "..", ".."))

	startnet, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "winpe", "Startnet.cmd"))
	if err != nil {
		t.Fatalf("read WinPE Startnet.cmd: %v", err)
	}
	builder, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "winpe", "build-soptraz-winpe.ps1"))
	if err != nil {
		t.Fatalf("read WinPE ISO builder: %v", err)
	}

	startnetText := strings.ToLower(string(startnet))
	builderText := strings.ToLower(string(builder))
	if !strings.Contains(startnetText, `%systemdrive%\soptraz\soptraz.exe`) {
		t.Fatal("Startnet.cmd must launch the CLI from %SystemDrive%\\SOPTRAZ\\soptraz.exe")
	}
	if !strings.Contains(startnetText, `wpeinit`) || !strings.Contains(startnetText, `rescue-console`) {
		t.Fatal("Startnet.cmd must initialize WinPE and launch rescue-console")
	}
	if !strings.Contains(builderText, `join-path $mountdirectory "soptraz"`) {
		t.Fatal("the builder must inject SOPTRAZ at the WinPE image root")
	}
	if !strings.Contains(builderText, `join-path $soptrazdirectory "soptraz.exe"`) {
		t.Fatal("the builder must copy the CLI into the injected SOPTRAZ directory")
	}
	if strings.Contains(builderText, `join-path $mountdirectory "windows\soptraz"`) {
		t.Fatal("the builder must not inject the CLI below Windows\\SOPTRAZ; that path does not match Startnet.cmd")
	}
}

func TestWinPEBuilderCreatesISOWithoutWritingUSB(t *testing.T) {
	_, sourcePath, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller did not return the test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourcePath), "..", "..", ".."))
	builder, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "winpe", "build-soptraz-winpe.ps1"))
	if err != nil {
		t.Fatalf("read WinPE ISO builder: %v", err)
	}

	builderText := strings.ToLower(string(builder))
	if !strings.Contains(builderText, `('/iso "`) {
		t.Fatal("the builder must invoke MakeWinPEMedia in ISO mode")
	}
	if strings.Contains(builderText, "/ufd") || strings.Contains(builderText, "diskpart") {
		t.Fatal("the ISO builder must not contain USB-writing or disk-partitioning commands")
	}
}

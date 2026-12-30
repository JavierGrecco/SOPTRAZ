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
	if !strings.Contains(startnetText, "set \"soptraz_home=%systemdrive%\\soptraz\"") ||
		!strings.Contains(startnetText, "set \"soptraz_exe=%soptraz_home%\\soptraz.exe\"") ||
		!strings.Contains(startnetText, "\"%soptraz_exe%\" rescue-console") {
		t.Fatal("Startnet.cmd must resolve and launch the CLI from %SystemDrive%\\SOPTRAZ\\soptraz.exe")
	}
	if !strings.Contains(startnetText, "wpeinit") {
		t.Fatal("Startnet.cmd must initialize WinPE before launching the rescue console")
	}
	if !strings.Contains(builderText, "join-path $mountdirectory \"soptraz\"") {
		t.Fatal("the builder must inject SOPTRAZ at the WinPE image root")
	}
	if !strings.Contains(builderText, "join-path $soptrazdirectory \"soptraz.exe\"") {
		t.Fatal("the builder must copy the CLI into the injected SOPTRAZ directory")
	}
	if strings.Contains(builderText, "join-path $mountdirectory \"windows\\soptraz\"") {
		t.Fatal("the builder must not inject the CLI below Windows\\SOPTRAZ; that path does not match Startnet.cmd")
	}
	if !strings.Contains(builderText, "call \"' + $environmentscript + '\" && call \"' + $scriptpath + '\"") {
		t.Fatal("ADK tools must run after DandISetEnv.bat in the same cmd.exe process")
	}
	if !strings.Contains(builderText, "invoke-adkcmdscript -environmentscript $adkenvironment -scriptpath $copype") ||
		!strings.Contains(builderText, "invoke-adkcmdscript -environmentscript $adkenvironment -scriptpath $makemedia") {
		t.Fatal("both copype and MakeWinPEMedia must use the initialized ADK environment")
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
	if !strings.Contains(builderText, "('/iso \"") {
		t.Fatal("the builder must invoke MakeWinPEMedia in ISO mode")
	}
	if strings.Contains(builderText, "/ufd") || strings.Contains(builderText, "diskpart") {
		t.Fatal("the ISO builder must not contain USB-writing or disk-partitioning commands")
	}
}

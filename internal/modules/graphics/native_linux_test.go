//go:build linux

package graphics

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxSnapshotReadsOnlyDRMCardDevices(t *testing.T) {
	root := t.TempDir()
	cardDevice := filepath.Join(root, "card0", "device")
	if err := os.MkdirAll(cardDevice, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{
		filepath.Join(cardDevice, "vendor"):       "0x8086\n",
		filepath.Join(cardDevice, "device"):       "0x9a49\n",
		filepath.Join(cardDevice, "product_name"): "Intel Test Graphics\n",
	} {
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	driverTarget := filepath.Join(root, "drivers", "i915")
	if err := os.MkdirAll(filepath.Join(driverTarget, "module"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(driverTarget, "module", "version"), []byte("1.2.3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(driverTarget, filepath.Join(cardDevice, "driver")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "card0-HDMI-A-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "renderD128"), 0o755); err != nil {
		t.Fatal(err)
	}

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != "linux-drm-sysfs" || len(snapshot.Adapters) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	got := snapshot.Adapters[0]
	if got.Vendor != "Intel" || got.VendorID != "8086" || got.DeviceID != "9a49" {
		t.Fatalf("unexpected PCI inventory: %#v", got)
	}
	if got.Name != "Intel Test Graphics" || got.DriverName != "i915" || got.DriverVersion != "1.2.3" || got.DriverLayer != "kernel" {
		t.Fatalf("unexpected name/driver inventory: %#v", got)
	}
	if len(got.APIs) != 0 || got.UnifiedMemory != nil || got.ProblemCode != nil {
		t.Fatalf("collector invented unsupported telemetry: %#v", got)
	}
}

func TestLinuxSnapshotDoesNotExposePathsOrGuessWithoutPCIIDs(t *testing.T) {
	root := t.TempDir()
	cardDevice := filepath.Join(root, "card2", "device")
	if err := os.MkdirAll(cardDevice, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cardDevice, "product_name"), []byte("Apple AGX"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if len(snapshot.Adapters) != 1 || snapshot.Adapters[0].VendorID != "" || snapshot.Adapters[0].DeviceID != "" {
		t.Fatalf("missing identifiers were guessed: %#v", snapshot.Adapters)
	}
	for _, value := range []string{snapshot.Adapters[0].Name, snapshot.Adapters[0].DriverName, snapshot.Source} {
		if filepath.IsAbs(value) {
			t.Fatalf("filesystem path leaked into report: %q", value)
		}
	}
	if len(snapshot.Warnings) < 2 {
		t.Fatalf("missing PCI identifiers should be visible in warnings: %#v", snapshot.Warnings)
	}
}

func TestLinuxSnapshotRejectsConnectorAsCard(t *testing.T) {
	for _, name := range []string{"card", "card0-DP-1", "renderD128", "controlD64", "card-1"} {
		if isDRMCardName(name) {
			t.Errorf("isDRMCardName(%q) = true", name)
		}
	}
	for _, name := range []string{"card0", "card12"} {
		if !isDRMCardName(name) {
			t.Errorf("isDRMCardName(%q) = false", name)
		}
	}
}

func TestLinuxSnapshotUnsupportedWhenDRMIsAbsent(t *testing.T) {
	_, err := (linuxSource{root: filepath.Join(t.TempDir(), "missing")}).Snapshot(context.Background())
	if err != ErrSourceUnsupported {
		t.Fatalf("error = %v, want ErrSourceUnsupported", err)
	}
}

func TestLinuxPCIIdentifierIsStrict(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{input: "0x8086", want: "8086"},
		{input: "10DE", want: "10de"},
		{input: " 0x1002\n", want: "1002"},
		{input: "0x10020"},
		{input: "-001"},
		{input: "nvidia"},
		{input: ""},
	} {
		if got := parseLinuxPCIIdentifier(test.input); got != test.want {
			t.Errorf("parseLinuxPCIIdentifier(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

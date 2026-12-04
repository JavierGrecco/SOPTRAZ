//go:build linux

package batteryreport

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writePowerFixture(t *testing.T, root, device, name, value string) {
	t.Helper()
	directory := filepath.Join(root, device)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, name), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxBatterySnapshotReportsChargeAndExternalPower(t *testing.T) {
	root := t.TempDir()
	writePowerFixture(t, root, "BAT0", "type", "Battery")
	writePowerFixture(t, root, "BAT0", "status", "Charging")
	writePowerFixture(t, root, "BAT0", "energy_now", "4500000")
	writePowerFixture(t, root, "BAT0", "energy_full", "5000000")
	writePowerFixture(t, root, "AC", "type", "Mains")
	writePowerFixture(t, root, "AC", "online", "1")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != linuxBatterySource || snapshot.PowerSource != PowerSourceAC {
		t.Fatalf("source/power = %q/%q", snapshot.Source, snapshot.PowerSource)
	}
	if snapshot.BatteryPresent == nil || !*snapshot.BatteryPresent || len(snapshot.Batteries) != 1 {
		t.Fatalf("battery presence/list = %#v / %#v", snapshot.BatteryPresent, snapshot.Batteries)
	}
	battery := snapshot.Batteries[0]
	if battery.State != StateCharging || battery.IsCharging == nil || !*battery.IsCharging {
		t.Fatalf("battery state = %#v", battery)
	}
	if battery.ChargePercent == nil || *battery.ChargePercent != 90 {
		t.Fatalf("charge percent = %#v, want 90", battery.ChargePercent)
	}
}

func TestLinuxBatterySnapshotDoesNotInferACWhenSupplyIsMissing(t *testing.T) {
	root := t.TempDir()
	writePowerFixture(t, root, "BAT0", "type", "Battery")
	writePowerFixture(t, root, "BAT0", "status", "Discharging")
	writePowerFixture(t, root, "BAT0", "capacity", "42")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.PowerSource != PowerSourceUnknown {
		t.Fatalf("power source = %q, want unknown without an external-source observation", snapshot.PowerSource)
	}
	if snapshot.Batteries[0].ChargePercent == nil || *snapshot.Batteries[0].ChargePercent != 42 {
		t.Fatalf("battery = %#v", snapshot.Batteries[0])
	}
}

func TestLinuxBatterySnapshotMarksObservedOfflineSupplyAsBatteryPower(t *testing.T) {
	root := t.TempDir()
	writePowerFixture(t, root, "BAT0", "type", "Battery")
	writePowerFixture(t, root, "BAT0", "status", "Discharging")
	writePowerFixture(t, root, "BAT0", "capacity", "67")
	writePowerFixture(t, root, "AC", "type", "Mains")
	writePowerFixture(t, root, "AC", "online", "0")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.PowerSource != PowerSourceBattery {
		t.Fatalf("power source = %q, want battery", snapshot.PowerSource)
	}
}

func TestLinuxBatterySnapshotHandlesInvalidChargeConservatively(t *testing.T) {
	root := t.TempDir()
	writePowerFixture(t, root, "BAT0", "type", "Battery")
	writePowerFixture(t, root, "BAT0", "status", "unknown")
	writePowerFixture(t, root, "BAT0", "capacity", "255")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	report := Collect(context.Background(), staticSource{snapshot: snapshot})
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("collection status = %q, want partial", report.CollectionStatus)
	}
	if report.Batteries[0].ChargePercent != nil || report.Batteries[0].State != StateUnknown {
		t.Fatalf("battery = %#v", report.Batteries[0])
	}
}

func TestLinuxBatterySnapshotRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (linuxSource{root: t.TempDir()}).Snapshot(ctx); err == nil {
		t.Fatal("Snapshot() error = nil, want cancellation")
	}
}

func TestLinuxBatteryPresenceStaysUnknownWhenTypeEnumerationIsIncomplete(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "unreadable-type"), 0o700); err != nil {
		t.Fatal(err)
	}
	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.BatteryPresent != nil {
		t.Fatalf("battery presence = %#v, want unknown after a classification failure", snapshot.BatteryPresent)
	}
	report := Collect(context.Background(), staticSource{snapshot: snapshot})
	if report.CollectionStatus != CollectionPartial {
		t.Fatalf("collection status = %q, want partial", report.CollectionStatus)
	}
}

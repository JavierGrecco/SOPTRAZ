//go:build linux

package thermalreport

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeThermalFixture(t *testing.T, root, zone, name, value string) {
	t.Helper()
	directory := filepath.Join(root, zone)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, name), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxThermalSnapshotReadsKernelThermalZones(t *testing.T) {
	root := t.TempDir()
	writeThermalFixture(t, root, "thermal_zone0", "type", "x86_pkg_temp")
	writeThermalFixture(t, root, "thermal_zone0", "temp", "72500")
	writeThermalFixture(t, root, "thermal_zone1", "type", "acpitz")
	writeThermalFixture(t, root, "thermal_zone1", "temp", "44000")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if snapshot.Source != linuxThermalSource || len(snapshot.Sensors) != 2 {
		t.Fatalf("snapshot source/sensors = %q/%#v", snapshot.Source, snapshot.Sensors)
	}
	if snapshot.Sensors[0].TemperatureC != 72.5 || snapshot.Sensors[1].TemperatureC != 44 {
		t.Fatalf("unexpected thermal readings: %#v", snapshot.Sensors)
	}
}

func TestLinuxThermalSnapshotSkipsInvalidTemperatureAndKeepsWarning(t *testing.T) {
	root := t.TempDir()
	writeThermalFixture(t, root, "thermal_zone0", "type", "cpu")
	writeThermalFixture(t, root, "thermal_zone0", "temp", "not-a-temperature")
	writeThermalFixture(t, root, "thermal_zone1", "type", "gpu")
	writeThermalFixture(t, root, "thermal_zone1", "temp", "51000")

	snapshot, err := (linuxSource{root: root}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	report := Collect(context.Background(), staticThermalSource{snapshot: snapshot})
	if report.CollectionStatus != CollectionPartial || report.SensorCount != 1 {
		t.Fatalf("report status/count = %q/%d", report.CollectionStatus, report.SensorCount)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("invalid zone did not produce a warning")
	}
}

func TestLinuxThermalSnapshotRejectsUnboundedNames(t *testing.T) {
	root := t.TempDir()
	writeThermalFixture(t, root, "thermal_zone_bad", "type", "ignored")
	writeThermalFixture(t, root, "cooling_device0", "type", "ignored")
	if _, err := (linuxSource{root: root}).Snapshot(context.Background()); err != ErrSourceUnsupported {
		t.Fatalf("Snapshot() error = %v, want unsupported", err)
	}
}

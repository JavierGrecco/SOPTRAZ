package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
)

func TestTelemetrySnapshotCommandEmitsValidatedV1JSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runTelemetry([]string{"telemetry", "snapshot", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("runTelemetry(snapshot) = %d, stderr = %s", code, stderr.String())
	}
	var snapshot fieldinventory.TelemetrySnapshot
	if err := json.Unmarshal(stdout.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode telemetry snapshot: %v", err)
	}
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("snapshot.Validate() error = %v", err)
	}
	if snapshot.SchemaVersion != fieldinventory.TelemetrySchemaV1 || len(snapshot.Metrics) != 11 {
		t.Fatalf("unexpected telemetry contract: schema=%q metrics=%d", snapshot.SchemaVersion, len(snapshot.Metrics))
	}
	if strings.Contains(stdout.String(), "mount_point") || strings.Contains(stdout.String(), "addresses") ||
		strings.Contains(stdout.String(), "process_name") || strings.Contains(stdout.String(), "hostname") {
		t.Fatalf("telemetry snapshot contains a forbidden host detail: %s", stdout.String())
	}
}

func TestTelemetryCommandRejectsUnknownModesAndOutOfRangeIntervals(t *testing.T) {
	tests := [][]string{
		{"unknown"},
		{"snapshot"},
		{"snapshot", "--repair"},
		{"watch", "--format", "json"},
		{"watch", "--interval", "9s"},
		{"watch", "--interval", "1h1m"},
		{"watch", "unexpected"},
	}
	for _, args := range tests {
		var stdout, stderr bytes.Buffer
		if code := runTelemetry(args, &stdout, &stderr); code != 2 {
			t.Errorf("runTelemetry(%v) = %d, want 2; stderr = %s", args, code, stderr.String())
		}
	}
}

func TestTelemetryWatchEmitsImmediateAndPeriodicNDJSONUntilCancelled(t *testing.T) {
	snapshot := fieldinventory.CollectTelemetry(context.Background())
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("fixture snapshot invalid: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ticks := make(chan time.Time, 2)
	ticks <- time.Now()
	ticks <- time.Now()

	var output bytes.Buffer
	emissions := 0
	emit := func() error {
		emissions++
		if err := json.NewEncoder(&output).Encode(snapshot); err != nil {
			return err
		}
		if emissions == 3 {
			cancel()
		}
		return nil
	}
	if err := runTelemetryWatchWithTicks(ctx, ticks, emit); err != nil {
		t.Fatalf("runTelemetryWatchWithTicks() error = %v", err)
	}
	if emissions != 3 {
		t.Fatalf("emissions = %d, want immediate sample plus two ticks", emissions)
	}

	scanner := bufio.NewScanner(&output)
	records := 0
	for scanner.Scan() {
		var decoded fieldinventory.TelemetrySnapshot
		if err := json.Unmarshal(scanner.Bytes(), &decoded); err != nil {
			t.Fatalf("NDJSON line %d is invalid: %v", records+1, err)
		}
		if err := decoded.Validate(); err != nil {
			t.Fatalf("NDJSON line %d violates v1: %v", records+1, err)
		}
		records++
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan NDJSON: %v", err)
	}
	if records != 3 {
		t.Fatalf("NDJSON records = %d, want 3", records)
	}
}

func TestTelemetryWatchLoopRequiresContextAndDependencies(t *testing.T) {
	if err := runTelemetryWatchLoop(nil, MinTelemetryWatchInterval, &bytes.Buffer{}, fieldinventory.CollectTelemetry); err == nil {
		t.Fatal("runTelemetryWatchLoop() accepted nil context")
	}
	if err := runTelemetryWatchLoop(context.Background(), MinTelemetryWatchInterval, nil, fieldinventory.CollectTelemetry); err == nil {
		t.Fatal("runTelemetryWatchLoop() accepted nil output")
	}
	if err := runTelemetryWatchLoop(context.Background(), MinTelemetryWatchInterval, &bytes.Buffer{}, nil); err == nil {
		t.Fatal("runTelemetryWatchLoop() accepted nil collector")
	}
}

package fieldinventory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCollectTelemetryReturnsValidatedStablePrivacyMinimizedSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snapshot := CollectTelemetry(ctx)
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("CollectTelemetry() returned invalid snapshot: %v", err)
	}
	if snapshot.SchemaVersion != TelemetrySchemaV1 {
		t.Fatalf("schema_version = %q", snapshot.SchemaVersion)
	}
	if snapshot.MutationsApplied {
		t.Fatal("telemetry snapshot must remain read-only")
	}
	if len(snapshot.Metrics) != len(telemetryMetricDefinitions) {
		t.Fatalf("metrics = %d, want %d", len(snapshot.Metrics), len(telemetryMetricDefinitions))
	}
	for index, definition := range telemetryMetricDefinitions {
		metric := snapshot.Metrics[index]
		if metric.Name != definition.name || metric.Unit != definition.unit {
			t.Fatalf("metric[%d] = %+v, want %s (%s)", index, metric, definition.name, definition.unit)
		}
		if !metric.ObservedAt.Equal(snapshot.GeneratedAt) {
			t.Errorf("%s observed_at = %s, want snapshot time %s", metric.Name, metric.ObservedAt, snapshot.GeneratedAt)
		}
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	for _, forbidden := range []string{
		"hostname", "host_id", "serial_number", "addresses", "mount_point",
		"process_name", "process_id", "event_logs", "findings", "volumes", "network",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("telemetry export unexpectedly contains %q: %s", forbidden, encoded)
		}
	}
}

func TestTelemetrySnapshotValidateRejectsMutationAndIncorrectAvailability(t *testing.T) {
	snapshot := CollectTelemetry(context.Background())

	mutated := snapshot
	mutated.MutationsApplied = true
	if err := mutated.Validate(); err == nil {
		t.Fatal("Validate() accepted mutations_applied=true")
	}

	mismatch := snapshot
	mismatch.Metrics = append([]TelemetryMetric(nil), snapshot.Metrics...)
	for index := range mismatch.Metrics {
		if mismatch.Metrics[index].Availability == TelemetryMetricUnavailable ||
			mismatch.Metrics[index].Availability == TelemetryMetricUnsupported {
			mismatch.Metrics[index].Value = json.RawMessage("0")
			break
		}
	}
	if err := mismatch.Validate(); err == nil {
		t.Fatal("Validate() accepted a non-null value for unavailable/unsupported metric")
	}

	unsorted := snapshot
	unsorted.Metrics = append([]TelemetryMetric(nil), snapshot.Metrics...)
	unsorted.Metrics[0], unsorted.Metrics[1] = unsorted.Metrics[1], unsorted.Metrics[0]
	if err := unsorted.Validate(); err == nil {
		t.Fatal("Validate() accepted metrics outside deterministic contract order")
	}
}

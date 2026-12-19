package fieldinventory

import (
	"context"
	"encoding/json"
	"math"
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

func TestTelemetryPercentAvailableRequiresNonZeroCapacity(t *testing.T) {
	tests := []struct {
		name        string
		totalBytes  uint64
		percent     float64
		want        bool
	}{
		{name: "zero capacity has no defined percentage", totalBytes: 0, percent: 0, want: false},
		{name: "zero use with capacity", totalBytes: 1024, percent: 0, want: true},
		{name: "full use with capacity", totalBytes: 1024, percent: 100, want: true},
		{name: "percentage above range", totalBytes: 1024, percent: 100.1, want: false},
		{name: "negative percentage", totalBytes: 1024, percent: -0.1, want: false},
		{name: "not a number", totalBytes: 1024, percent: math.NaN(), want: false},
		{name: "infinite", totalBytes: 1024, percent: math.Inf(1), want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := telemetryPercentAvailable(test.totalBytes, test.percent); got != test.want {
				t.Fatalf("telemetryPercentAvailable(%d, %v) = %t, want %t", test.totalBytes, test.percent, got, test.want)
			}
		})
	}
}

func TestTelemetrySnapshotValidateRequiresUTCNumericValuesAndScopeNote(t *testing.T) {
	base := CollectTelemetry(context.Background())
	if err := base.Validate(); err != nil {
		t.Fatalf("base snapshot is invalid: %v", err)
	}

	withAvailableValue := func(metricName, rawValue string) TelemetrySnapshot {
		snapshot := base
		snapshot.Metrics = append([]TelemetryMetric(nil), base.Metrics...)
		found := false
		availableCount := 0
		for index := range snapshot.Metrics {
			if snapshot.Metrics[index].Name == metricName {
				snapshot.Metrics[index].Availability = TelemetryMetricAvailable
				snapshot.Metrics[index].Value = json.RawMessage(rawValue)
				found = true
			}
			if snapshot.Metrics[index].Availability == TelemetryMetricAvailable {
				availableCount++
			}
		}
		if !found {
			t.Fatalf("metric %q not found in fixture", metricName)
		}
		switch {
		case availableCount == 0:
			snapshot.CollectionStatus = TelemetryCollectionUnavailable
		case availableCount == len(snapshot.Metrics):
			snapshot.CollectionStatus = TelemetryCollectionOK
		default:
			snapshot.CollectionStatus = TelemetryCollectionPartial
		}
		return snapshot
	}

	invalidValues := []struct {
		name       string
		metricName string
		value      string
	}{
		{name: "counter string", metricName: "system.cpu.logical_cores", value: "\"8\""},
		{name: "counter boolean", metricName: "system.cpu.logical_cores", value: "true"},
		{name: "fractional counter", metricName: "system.cpu.logical_cores", value: "8.5"},
		{name: "negative counter", metricName: "system.cpu.logical_cores", value: "-1"},
		{name: "percentage over 100", metricName: "system.memory.used_percent", value: "100.1"},
		{name: "negative percentage", metricName: "system.memory.used_percent", value: "-0.1"},
	}
	for _, test := range invalidValues {
		t.Run(test.name, func(t *testing.T) {
			snapshot := withAvailableValue(test.metricName, test.value)
			if err := snapshot.Validate(); err == nil {
				t.Fatalf("Validate() accepted %s for %s", test.value, test.metricName)
			}
		})
	}

	nonUTCSnapshot := base
	nonUTCSnapshot.GeneratedAt = base.GeneratedAt.In(time.FixedZone("UTC+1", 3600))
	if err := nonUTCSnapshot.Validate(); err == nil {
		t.Fatal("Validate() accepted a non-UTC generated_at timestamp")
	}

	nonUTCMetric := base
	nonUTCMetric.Metrics = append([]TelemetryMetric(nil), base.Metrics...)
	nonUTCMetric.Metrics[0].ObservedAt = base.Metrics[0].ObservedAt.In(time.FixedZone("UTC+1", 3600))
	if err := nonUTCMetric.Validate(); err == nil {
		t.Fatal("Validate() accepted a non-UTC observed_at timestamp")
	}

	blankScope := base
	blankScope.ScopeNote = "  "
	if err := blankScope.Validate(); err == nil {
		t.Fatal("Validate() accepted an empty scope_note")
	}

	oversizedScope := base
	oversizedScope.ScopeNote = strings.Repeat("x", 1025)
	if err := oversizedScope.Validate(); err == nil {
		t.Fatal("Validate() accepted a scope_note larger than 1024 bytes")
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
	mismatch.Metrics[0].Availability = TelemetryMetricUnavailable
	mismatch.Metrics[0].Value = json.RawMessage("0")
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

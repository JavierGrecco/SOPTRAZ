package gpuactivity

import (
	"errors"
	"strings"
	"testing"
)

const validLinuxFDInfo = "drm-driver: i915\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 42\ndrm-engine-render: 1200 ns\ndrm-engine-capacity-render: 2\ndrm-engine-copy: 300 ns\ni915-engine-other: ignored\n"

func TestParseLinuxFDInfoIdentifiesNonDRMDescriptors(t *testing.T) {
	input := "pos:\t0\nflags:\t02000002\nmnt_id:\t23\nino:\t12345\n"
	_, err := ParseLinuxFDInfo([]byte(input))
	if !errors.Is(err, ErrLinuxFDInfoNotDRM) {
		t.Fatalf("non-DRM fdinfo error = %v, want ErrLinuxFDInfoNotDRM", err)
	}
}

func TestParseLinuxFDInfoReadsStandardEngineCounters(t *testing.T) {
	info, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	if info.Driver != "i915" || info.Identity.PCIAddress != "0000:03:00.0" || info.Identity.ClientID != 42 {
		t.Fatalf("unexpected identity: %#v", info)
	}
	if got := info.Engines["render"]; got.BusyNanoseconds != 1200 || got.Capacity != 2 {
		t.Fatalf("render engine = %#v", got)
	}
	if got := info.Engines["copy"]; got.BusyNanoseconds != 300 || got.Capacity != 1 {
		t.Fatalf("copy engine = %#v; missing capacity must default to one", got)
	}
}

func TestParseLinuxFDInfoAcceptsOptionalClientAndEngineFields(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		wantClientID bool
		wantEngines  int
	}{
		{"driver only", "drm-driver: i915\n", false, 0},
		{"client without engine metrics", "drm-driver: i915\ndrm-client-id: 7\n", true, 0},
		{"engine metrics without client identity", "drm-driver: i915\ndrm-engine-render: 10 ns\n", false, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info, err := ParseLinuxFDInfo([]byte(test.input))
			if err != nil {
				t.Fatal(err)
			}
			if info.clientIDPresent != test.wantClientID || len(info.Engines) != test.wantEngines {
				t.Fatalf("parsed optional fields = clientID:%v engines:%d", info.clientIDPresent, len(info.Engines))
			}
		})
	}
}

func TestAggregateLinuxFDObservationsDoesNotAttributeWithoutClientID(t *testing.T) {
	info, err := ParseLinuxFDInfo([]byte("drm-driver: i915\ndrm-engine-render: 10 ns\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{{
		Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100},
		Info:    info,
	}})
	if result.UnidentifiableObservations != 1 || len(result.Clients) != 0 {
		t.Fatalf("client without identity was attributed: %#v", result)
	}
}

func TestAggregateLinuxFDObservationsKeepsClientWithoutEngineMetrics(t *testing.T) {
	info, err := ParseLinuxFDInfo([]byte("drm-driver: i915\ndrm-client-id: 7\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{{
		Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100},
		Info:    info,
	}})
	if result.NoEngineObservations != 1 || len(result.Clients) != 1 || len(result.Clients[0].Engines) != 0 {
		t.Fatalf("client without activity counters was treated as parse failure or zero use: %#v", result)
	}
}

func TestParseLinuxFDInfoAcceptsGlobalClientIDWithoutPCIAddress(t *testing.T) {
	input := "drm-driver: panfrost\ndrm-client-id: 0\ndrm-engine-fragment: 10 ns\n"
	info, err := ParseLinuxFDInfo([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if info.Identity.Key() != "global-client:0" {
		t.Fatalf("identity key = %q", info.Identity.Key())
	}
}

func TestParseLinuxFDInfoRejectsMalformedOrAmbiguousStandardFields(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  error
	}{
		{"missing driver", "drm-client-id: 1\ndrm-engine-render: 1 ns\n", ErrLinuxFDInfoMissingDriver},
		{"invalid PCI address", "drm-driver: i915\ndrm-pdev: 0000:03:00.0junk\ndrm-client-id: 1\ndrm-engine-render: 1 ns\n", ErrLinuxFDInfoMalformed},
		{"capacity zero", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: 1 ns\ndrm-engine-capacity-render: 0\n", ErrLinuxFDInfoMalformed},
		{"capacity without engine", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-capacity-render: 2\ndrm-engine-copy: 1 ns\n", ErrLinuxFDInfoMalformed},
		{"wrong unit", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: 1 ms\n", ErrLinuxFDInfoMalformed},
		{"duplicate counter", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: 1 ns\ndrm-engine-render: 2 ns\n", ErrLinuxFDInfoMalformed},
		{"overflow", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: 18446744073709551616 ns\n", ErrLinuxFDInfoMalformed},
		{"invalid engine key", "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render/0: 1 ns\n", ErrLinuxFDInfoMalformed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseLinuxFDInfo([]byte(test.input))
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want errors.Is(_, %v)", err, test.want)
			}
		})
	}
}

func TestParseLinuxFDInfoEnforcesInputBoundsAndEncoding(t *testing.T) {
	if _, err := ParseLinuxFDInfo(make([]byte, LinuxFDInfoMaxBytes+1)); !errors.Is(err, ErrLinuxFDInfoTooLarge) {
		t.Fatalf("oversized input error = %v", err)
	}
	if _, err := ParseLinuxFDInfo([]byte{0xff, 0xfe}); !errors.Is(err, ErrLinuxFDInfoInvalidUTF8) {
		t.Fatalf("invalid UTF-8 error = %v", err)
	}
	longUnknown := "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: 1 ns\nvendor-extension: " + strings.Repeat("x", 700) + "\n"
	if _, err := ParseLinuxFDInfo([]byte(longUnknown)); err != nil {
		t.Fatalf("long unrelated field should be ignored within the total file bound: %v", err)
	}
	longDRM := "drm-driver: i915\ndrm-client-id: 1\ndrm-engine-render: " + strings.Repeat("9", 600) + " ns\n"
	if _, err := ParseLinuxFDInfo([]byte(longDRM)); !errors.Is(err, ErrLinuxFDInfoMalformed) {
		t.Fatalf("oversized standard DRM field error = %v", err)
	}
}

func TestAggregateLinuxFDObservationsDeduplicatesAndMarksSharedClients(t *testing.T) {
	infoA, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	infoB, err := ParseLinuxFDInfo([]byte("drm-driver: i915\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 42\ndrm-engine-render: 1100 ns\ndrm-engine-capacity-render: 2\ndrm-engine-copy: 500 ns\n"))
	if err != nil {
		t.Fatal(err)
	}
	processA := LinuxProcessIdentity{PID: 100, StartTimeUnixNano: 1000}
	processB := LinuxProcessIdentity{PID: 200, StartTimeUnixNano: 2000}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{
		{Process: processA, Info: infoA},
		{Process: processA, Info: infoB}, // duplicate descriptor/client in one process
		{Process: processB, Info: infoB}, // same client shared into another process
	})
	if len(result.Clients) != 1 {
		t.Fatalf("client count = %d, want 1", len(result.Clients))
	}
	client := result.Clients[0]
	if !client.Shared || len(client.Processes) != 2 {
		t.Fatalf("shared ownership not detected: %#v", client)
	}
	if got := client.Engines["render"].BusyNanoseconds; got != 1200 {
		t.Fatalf("duplicate descriptors were summed or lower value won: %d", got)
	}
	if got := client.Engines["copy"].BusyNanoseconds; got != 500 {
		t.Fatalf("engine maximum = %d, want 500", got)
	}
}

func TestAggregateLinuxFDObservationsRejectsConflictingEngineCapacity(t *testing.T) {
	first, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	second, err := ParseLinuxFDInfo([]byte("drm-driver: i915\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 42\ndrm-engine-render: 1300 ns\ndrm-engine-capacity-render: 3\ndrm-engine-copy: 600 ns\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{
		{Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}, Info: first},
		{Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}, Info: second},
	})
	if len(result.Clients) != 1 {
		t.Fatalf("client count = %d", len(result.Clients))
	}
	client := result.Clients[0]
	if _, exists := client.Engines["render"]; exists {
		t.Fatalf("conflicting render capacity must be unavailable: %#v", client.Engines)
	}
	if got := client.Engines["copy"].BusyNanoseconds; got != 600 {
		t.Fatalf("unaffected copy engine = %d, want 600", got)
	}
	if !containsLinuxWarning(client.Warnings, "engine_capacity_conflict") {
		t.Fatalf("missing capacity conflict warning: %#v", client.Warnings)
	}
}

func TestAggregateLinuxFDObservationsRejectsDriverConflictWithoutMetrics(t *testing.T) {
	first, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	second, err := ParseLinuxFDInfo([]byte("drm-driver: amdgpu\ndrm-pdev: 0000:03:00.0\ndrm-client-id: 42\ndrm-engine-render: 1300 ns\ndrm-engine-capacity-render: 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{
		{Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100}, Info: first},
		{Process: LinuxProcessIdentity{PID: 20, StartTimeUnixNano: 200}, Info: second},
	})
	if len(result.Clients) != 1 {
		t.Fatalf("client count = %d", len(result.Clients))
	}
	client := result.Clients[0]
	if client.Driver != "" || len(client.Engines) != 0 || !containsLinuxWarning(client.Warnings, "driver_conflict") {
		t.Fatalf("contradictory driver metadata must invalidate activity: %#v", client)
	}
}

func TestAggregateLinuxFDObservationsAcceptsZeroClientID(t *testing.T) {
	info, err := ParseLinuxFDInfo([]byte("drm-driver: panfrost\ndrm-client-id: 0\ndrm-engine-fragment: 10 ns\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{{
		Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100},
		Info:    info,
	}})
	if result.InvalidObservations != 0 || len(result.Clients) != 1 {
		t.Fatalf("zero client ID was rejected: %#v", result)
	}
	if result.Clients[0].Identity.Key() != "global-client:0" {
		t.Fatalf("identity = %q", result.Clients[0].Identity.Key())
	}
}

func TestAggregateLinuxFDObservationsRejectsUnparsedClientIdentity(t *testing.T) {
	result := AggregateLinuxFDObservations([]LinuxFDObservation{{
		Process: LinuxProcessIdentity{PID: 10, StartTimeUnixNano: 100},
		Info: LinuxFDInfo{
			Driver: "i915",
			Engines: map[string]LinuxEngineUsage{
				"render": {BusyNanoseconds: 100, Capacity: 1},
			},
		},
	}})
	if result.InvalidObservations != 0 || result.UnidentifiableObservations != 1 || len(result.Clients) != 0 {
		t.Fatalf("unparsed identity was attributed: %#v", result)
	}
}

func containsLinuxWarning(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func TestAggregateLinuxFDObservationsSeparatesPerDeviceClientIDs(t *testing.T) {
	first, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	second, err := ParseLinuxFDInfo([]byte("drm-driver: amdgpu\ndrm-pdev: 0000:04:00.0\ndrm-client-id: 42\ndrm-engine-gfx: 1 ns\n"))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{
		{Process: LinuxProcessIdentity{PID: 1, StartTimeUnixNano: 1}, Info: first},
		{Process: LinuxProcessIdentity{PID: 2, StartTimeUnixNano: 2}, Info: second},
	})
	if len(result.Clients) != 2 || result.Clients[0].Identity.Key() == result.Clients[1].Identity.Key() {
		t.Fatalf("per-device identities collided: %#v", result.Clients)
	}
}

func TestAggregateLinuxFDObservationsRejectsMissingProcessIdentity(t *testing.T) {
	info, err := ParseLinuxFDInfo([]byte(validLinuxFDInfo))
	if err != nil {
		t.Fatal(err)
	}
	result := AggregateLinuxFDObservations([]LinuxFDObservation{{Process: LinuxProcessIdentity{PID: 10}, Info: info}})
	if result.InvalidObservations != 1 || len(result.Clients) != 0 {
		t.Fatalf("invalid observation was accepted: %#v", result)
	}
}

func TestRetainLinuxMonotonicCounter(t *testing.T) {
	if value, advanced := RetainLinuxMonotonicCounter(100, 90); value != 100 || advanced {
		t.Fatalf("decreasing counter = %d, advanced=%v", value, advanced)
	}
	if value, advanced := RetainLinuxMonotonicCounter(100, 120); value != 120 || !advanced {
		t.Fatalf("increasing counter = %d, advanced=%v", value, advanced)
	}
}

func FuzzParseLinuxFDInfo(f *testing.F) {
	f.Add([]byte(validLinuxFDInfo))
	f.Add([]byte("pos:\t0\nflags:\t02000002\n"))
	f.Add([]byte("drm-driver: panfrost\ndrm-client-id: 1\ndrm-engine-fragment: 9 ns\n"))
	f.Add([]byte("drm-driver: xe\ndrm-client-id: 1\ndrm-engine-render: 2 ns\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseLinuxFDInfo(data)
	})
}

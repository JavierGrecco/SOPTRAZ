package trustedtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"
)

func TestRoughtimeRetryDelayMatchesRFC10049(t *testing.T) {
	tests := []struct {
		failures uint32
		want     time.Duration
	}{
		{0, 0},
		{1, time.Second},
		{2, 1500 * time.Millisecond},
		{3, 2250 * time.Millisecond},
		{4, 3375 * time.Millisecond},
		{40, 24 * time.Hour},
		{^uint32(0), 24 * time.Hour},
	}
	for _, test := range tests {
		if got := roughtimeRetryDelay(test.failures); got != test.want {
			t.Errorf("roughtimeRetryDelay(%d) = %s, want %s", test.failures, got, test.want)
		}
	}
}

func TestRoughtimeProviderHonorsBackoffUntilSignedResponse(t *testing.T) {
	recorder := newRTPRecorder()
	witnesses := make([]RoughtimeWitness, 0, 3)
	for index := 0; index < 3; index++ {
		witness, _ := newRTPWitness(t, fmt.Sprintf("backoff-%d", index), fmt.Sprintf("operator-%d", index), recorder)
		witnesses = append(witnesses, witness)
	}
	provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
		Witnesses: witnesses, ExchangeTimeout: time.Second,
		MeasurementTimeout: 15 * time.Second, MaxRadius: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, witness := range witnesses {
		provider.recordRoughtimeFailure(witness.Source.ID)
	}
	recorder.mu.Lock()
	before := len(recorder.order)
	recorder.mu.Unlock()

	if evidence, err := provider.ObserveBatch(context.Background()); !errors.Is(err, ErrRoughtimeBackoffActive) || evidence != nil {
		t.Fatalf("ObserveBatch() = (%v, %v), want no evidence and active backoff", evidence, err)
	}
	recorder.mu.Lock()
	after := len(recorder.order)
	recorder.mu.Unlock()
	if after != before {
		t.Fatalf("provider sent %d requests while every witness was in backoff", after-before)
	}
}

func TestRoughtimeProviderSkipsBackoffWitnessWhenQuorumRemains(t *testing.T) {
	recorder := newRTPRecorder()
	witnesses := make([]RoughtimeWitness, 0, 4)
	for index := 0; index < 4; index++ {
		witness, _ := newRTPWitness(t, fmt.Sprintf("partial-%d", index), fmt.Sprintf("partial-operator-%d", index), recorder)
		witnesses = append(witnesses, witness)
	}
	provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
		Witnesses: witnesses, ExchangeTimeout: time.Second,
		MeasurementTimeout: 15 * time.Second, MaxRadius: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.recordRoughtimeFailure(witnesses[0].Source.ID)

	evidence, err := provider.ObserveBatch(context.Background())
	if err != nil {
		t.Fatalf("ObserveBatch() with one witness in backoff error = %v", err)
	}
	if len(evidence) != 3 {
		t.Fatalf("evidence count = %d, want the three available independent witnesses", len(evidence))
	}
	for _, item := range evidence {
		if item.Source.ID == witnesses[0].Source.ID {
			t.Fatal("provider included a witness whose retry interval had not expired")
		}
	}
}

func TestRoughtimeProviderEvidencePassesConfiguredAcceptancePolicy(t *testing.T) {
	recorder := newRTPRecorder()
	witnesses := make([]RoughtimeWitness, 0, 3)
	allowed := make([]SourcePolicy, 0, 3)
	for index := 0; index < 3; index++ {
		options := []func(*rtpFake){func(server *rtpFake) { server.radius = 100 * time.Millisecond }}
		witness, _ := newRTPWitness(t, fmt.Sprintf("policy-%d", index), fmt.Sprintf("policy-operator-%d", index), recorder, options...)
		witnesses = append(witnesses, witness)
		allowed = append(allowed, SourcePolicy{
			ID: witness.Source.ID, OperatorID: witness.Source.OperatorID,
			Kind: SourceRoughtime, Assurance: AssuranceAttested,
			TrustAnchorID: witness.Source.TrustAnchorID,
			AllowedKeyIDs: []string{witness.Source.KeyID},
		})
	}
	provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
		Witnesses: witnesses, ExchangeTimeout: time.Second,
		MeasurementTimeout: 15 * time.Second, MaxRadius: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := provider.ObserveBatch(context.Background())
	if err != nil {
		t.Fatalf("ObserveBatch() error = %v", err)
	}
	policy := Policy{
		AllowedSources: allowed, MinimumAssurance: AssuranceAttested,
		MinimumIndependentOperators: 3, MaximumUncertainty: 3 * time.Second,
	}
	accepted, err := policy.Evaluate(evidence, nil)
	if err != nil {
		t.Fatalf("Policy.Evaluate() rejected fresh signed Roughtime evidence: %v", err)
	}
	if len(accepted.Observations) != 3 || accepted.Interval.Earliest.IsZero() || accepted.Interval.Latest.IsZero() {
		t.Fatalf("accepted time = %#v, want three observations and a bounded interval", accepted)
	}
}

func TestRoughtimeProviderResetsBackoffOnlyAfterVerifiedResponse(t *testing.T) {
	t.Run("signed response resets", func(t *testing.T) {
		recorder := newRTPRecorder()
		witnesses := make([]RoughtimeWitness, 0, 3)
		for index := 0; index < 3; index++ {
			witness, _ := newRTPWitness(t, fmt.Sprintf("reset-%d", index), fmt.Sprintf("reset-operator-%d", index), recorder)
			witnesses = append(witnesses, witness)
		}
		provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
			Witnesses: witnesses, ExchangeTimeout: time.Second,
			MeasurementTimeout: 15 * time.Second, MaxRadius: 2 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, witness := range witnesses {
			provider.mu.Lock()
			provider.retryStates[witness.Source.ID] = roughtimeRetryState{
				failures: 4,
				retryAt:  time.Now().Add(-time.Second),
			}
			provider.mu.Unlock()
		}
		evidence, err := provider.ObserveBatch(context.Background())
		if err != nil {
			t.Fatalf("ObserveBatch() error = %v", err)
		}
		if len(evidence) != len(witnesses) {
			t.Fatalf("evidence count = %d, want %d", len(evidence), len(witnesses))
		}
		provider.mu.Lock()
		defer provider.mu.Unlock()
		if len(provider.retryStates) != 0 {
			t.Fatalf("retry states after authenticated replies = %#v, want empty", provider.retryStates)
		}
	})

	t.Run("invalid signature does not reset", func(t *testing.T) {
		recorder := newRTPRecorder()
		witnesses := make([]RoughtimeWitness, 0, 3)
		for index := 0; index < 3; index++ {
			options := []func(*rtpFake){}
			if index == 0 {
				options = append(options, func(server *rtpFake) { server.corrupt = true })
			}
			witness, _ := newRTPWitness(t, fmt.Sprintf("invalid-%d", index), fmt.Sprintf("invalid-operator-%d", index), recorder, options...)
			witnesses = append(witnesses, witness)
		}
		provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
			Witnesses: witnesses, ExchangeTimeout: time.Second,
			MeasurementTimeout: 15 * time.Second, MaxRadius: 2 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		if evidence, err := provider.ObserveBatch(context.Background()); !errors.Is(err, ErrRoughtimeVerification) || evidence != nil {
			t.Fatalf("ObserveBatch() = (%v, %v), want nil evidence and verification error", evidence, err)
		}
		wait, blocked := provider.retryRemaining(witnesses[0].Source.ID, time.Now())
		if !blocked || wait <= 0 {
			t.Fatalf("invalid signed response reset retry state: wait=%s blocked=%v", wait, blocked)
		}
	})
}

func reserveRTPUDPBlackhole(t *testing.T, excludedTCPPorts map[string]struct{}) net.PacketConn {
	t.Helper()
	for attempt := 0; attempt < 128; attempt++ {
		connection, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve silent UDP endpoint: %v", err)
		}
		_, port, splitErr := net.SplitHostPort(connection.LocalAddr().String())
		if splitErr != nil {
			_ = connection.Close()
			t.Fatalf("parse silent UDP endpoint %q: %v", connection.LocalAddr(), splitErr)
		}
		if _, collision := excludedTCPPorts[port]; collision {
			_ = connection.Close()
			continue
		}
		t.Cleanup(func() {
			if err := connection.Close(); err != nil {
				t.Errorf("close silent UDP endpoint: %v", err)
			}
		})
		return connection
	}
	t.Fatal("could not reserve a UDP port outside the TCP witness listener set")
	return nil
}

func TestReserveRTPUDPBlackholeAvoidsTCPListenerPorts(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve TCP listener: %v", err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	connection := reserveRTPUDPBlackhole(t, map[string]struct{}{port: {}})
	_, udpPort, err := net.SplitHostPort(connection.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	if udpPort == port {
		t.Fatalf("UDP blackhole reused TCP listener's numeric port %s", port)
	}
}

func TestRoughtimeProviderFallsBackToTCPWhenUDPDoesNotRespond(t *testing.T) {
	recorder := newRTPRecorder()
	witnesses := make([]RoughtimeWitness, 0, 3)
	for index := 0; index < 3; index++ {
		// Reserve every TCP listener before assigning UDP ports. TCP and UDP
		// have separate socket namespaces, so they can receive the same numeric
		// port on loopback; an automatic TCP fallback to a UDP blackhole could
		// otherwise reach another witness's listener and present the wrong SRV.
		witnesses = append(witnesses, newRTPTCPWitness(
			t,
			fmt.Sprintf("fallback-%d", index),
			fmt.Sprintf("fallback-operator-%d", index),
			recorder,
		))
	}

	tcpPorts := make(map[string]struct{}, len(witnesses))
	for _, witness := range witnesses {
		for _, endpoint := range witness.Endpoints {
			if endpoint.Transport != "tcp" {
				continue
			}
			_, port, err := net.SplitHostPort(endpoint.Address)
			if err != nil {
				t.Fatalf("parse TCP witness endpoint %q: %v", endpoint.Address, err)
			}
			tcpPorts[port] = struct{}{}
		}
	}
	for index := range witnesses {
		udpBlackhole := reserveRTPUDPBlackhole(t, tcpPorts)
		udpEndpoint := RoughtimeEndpoint{
			Transport: "udp",
			Address:   udpBlackhole.LocalAddr().String(),
		}
		witnesses[index].Endpoints = append([]RoughtimeEndpoint{udpEndpoint}, witnesses[index].Endpoints...)
	}
	provider, err := NewRoughtimeProvider(RoughtimeProviderConfig{
		Witnesses: witnesses, ExchangeTimeout: 150 * time.Millisecond,
		MeasurementTimeout: 12 * time.Second, MaxRadius: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := provider.ObserveBatch(context.Background())
	if err != nil {
		t.Fatalf("ObserveBatch() UDP-to-TCP fallback error = %v", err)
	}
	if len(evidence) != len(witnesses) {
		t.Fatalf("evidence count = %d, want %d", len(evidence), len(witnesses))
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if len(recorder.order) != 2*len(witnesses) {
		t.Fatalf("TCP fallback produced %d signed requests, want %d", len(recorder.order), 2*len(witnesses))
	}
}

func TestNormalizeRoughtimeEndpointRejectsNonHostAddresses(t *testing.T) {
	tests := []struct {
		name    string
		address string
	}{
		{"url path", "https://time.example.test:5319"},
		{"invalid dns label", "time_server.example.test:5319"},
		{"whitespace", "time server.example.test:5319"},
		{"noncanonical port", "time.example.test:05319"},
		{"empty ipv6 zone", "[fe80::1%]:5319"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := normalizeRoughtimeEndpoint(RoughtimeEndpoint{Transport: "udp", Address: test.address}); err == nil {
				t.Fatalf("normalizeRoughtimeEndpoint(%q) unexpectedly succeeded", test.address)
			}
		})
	}
}

func TestNormalizeRoughtimeEndpointCanonicalizesDNSAndIPv6(t *testing.T) {
	tests := []struct {
		name     string
		input    RoughtimeEndpoint
		expected RoughtimeEndpoint
	}{
		{
			name:     "dns case and trailing dot",
			input:    RoughtimeEndpoint{Transport: " UDP ", Address: "Time.Example.Test.:5319"},
			expected: RoughtimeEndpoint{Transport: "udp", Address: "time.example.test:5319"},
		},
		{
			name:     "ipv6",
			input:    RoughtimeEndpoint{Transport: "tcp", Address: "[2001:db8::1]:5319"},
			expected: RoughtimeEndpoint{Transport: "tcp", Address: "[2001:db8::1]:5319"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeRoughtimeEndpoint(test.input)
			if err != nil {
				t.Fatalf("normalizeRoughtimeEndpoint() error = %v", err)
			}
			if got != test.expected {
				t.Fatalf("normalized endpoint = %#v, want %#v", got, test.expected)
			}
		})
	}
}

func TestRoughtimeEndpointAttemptsAddsOneTCPFallback(t *testing.T) {
	got := roughtimeEndpointAttempts([]RoughtimeEndpoint{
		{Transport: "udp", Address: "time.example.test:5319"},
		{Transport: "tcp", Address: "time.example.test:5319"},
	})
	want := []RoughtimeEndpoint{
		{Transport: "udp", Address: "time.example.test:5319"},
		{Transport: "tcp", Address: "time.example.test:5319"},
	}
	if len(got) != len(want) {
		t.Fatalf("endpoint attempts = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("endpoint attempts = %#v, want %#v", got, want)
		}
	}
}

package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

type fakeResolver struct {
	addresses []net.IPAddr
	err       error
	calls     int
	host      string
}

func (r *fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	r.calls++
	r.host = host
	return r.addresses, r.err
}

type fakeDialer struct {
	conn    net.Conn
	err     error
	calls   int
	network string
	address string
}

func (d *fakeDialer) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	d.calls++
	d.network = network
	d.address = address
	return d.conn, d.err
}

type fakeTimeoutError struct{}

func (fakeTimeoutError) Error() string   { return "operation timed out" }
func (fakeTimeoutError) Timeout() bool   { return true }
func (fakeTimeoutError) Temporary() bool { return true }

func TestProbeResolvesHostnameAndMakesExactlyOneTCPAttempt(t *testing.T) {
	resolver := &fakeResolver{addresses: []net.IPAddr{
		{IP: net.ParseIP("192.0.2.10")},
		{IP: net.ParseIP("192.0.2.11")},
	}}
	client, peer := net.Pipe()
	defer peer.Close()
	dialer := &fakeDialer{conn: client}

	result, err := Probe(context.Background(), "service.example:443", 2*time.Second, resolver, dialer)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if result.DNSStatus != DNSResolved || result.TCPStatus != TCPConnected {
		t.Fatalf("unexpected statuses: dns=%s tcp=%s", result.DNSStatus, result.TCPStatus)
	}
	if resolver.calls != 1 || resolver.host != "service.example" {
		t.Fatalf("resolver calls=%d host=%q", resolver.calls, resolver.host)
	}
	if dialer.calls != 1 || dialer.network != "tcp" || dialer.address != "192.0.2.10:443" {
		t.Fatalf("unexpected dial: calls=%d network=%q address=%q", dialer.calls, dialer.network, dialer.address)
	}
	if result.AttemptCount != 1 || result.ConnectedAddress != "192.0.2.10:443" {
		t.Fatalf("unexpected attempt result: %#v", result)
	}
	if len(result.ResolvedAddresses) != 2 {
		t.Fatalf("resolved addresses = %#v", result.ResolvedAddresses)
	}
}

func TestProbeWithIPSkipsDNS(t *testing.T) {
	resolver := &fakeResolver{err: errors.New("resolver must not be called")}
	client, peer := net.Pipe()
	defer peer.Close()
	dialer := &fakeDialer{conn: client}

	result, err := Probe(context.Background(), "192.0.2.1:53", time.Second, resolver, dialer)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if resolver.calls != 0 || result.DNSStatus != DNSNotRequired {
		t.Fatalf("DNS should not be used: calls=%d status=%s", resolver.calls, result.DNSStatus)
	}
	if dialer.calls != 1 || result.TCPStatus != TCPConnected {
		t.Fatalf("unexpected TCP result: calls=%d status=%s", dialer.calls, result.TCPStatus)
	}
}

func TestProbeDNSFailureDoesNotAttemptTCP(t *testing.T) {
	resolver := &fakeResolver{err: &net.DNSError{Err: "no such host", Name: "missing.example", IsNotFound: true}}
	dialer := &fakeDialer{}

	result, err := Probe(context.Background(), "missing.example:443", time.Second, resolver, dialer)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if result.DNSStatus != DNSFailed || result.TCPStatus != TCPNotAttempted || result.ErrorCode != "dns_name_not_found" {
		t.Fatalf("unexpected DNS failure: %#v", result)
	}
	if dialer.calls != 0 || result.AttemptCount != 0 {
		t.Fatalf("TCP should not be attempted after DNS failure: %#v", result)
	}
}

func TestProbeUsesOnlyFirstAddressAndCapsReportedAddresses(t *testing.T) {
	addresses := make([]net.IPAddr, MaxResolvedAddresses+5)
	for i := range addresses {
		addresses[i] = net.IPAddr{IP: net.ParseIP(fmt.Sprintf("192.0.2.%d", i+1))}
	}
	resolver := &fakeResolver{addresses: addresses}
	client, peer := net.Pipe()
	defer peer.Close()
	dialer := &fakeDialer{conn: client}

	result, err := Probe(context.Background(), "many.example:80", time.Second, resolver, dialer)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if !result.AddressesTruncated || len(result.ResolvedAddresses) != MaxResolvedAddresses {
		t.Fatalf("address cap not enforced: len=%d truncated=%v", len(result.ResolvedAddresses), result.AddressesTruncated)
	}
	if dialer.calls != 1 || result.AttemptCount != 1 {
		t.Fatalf("expected exactly one attempt, got %d", dialer.calls)
	}
}

func TestProbeClassifiesTCPTimeoutWithoutLeakingRawError(t *testing.T) {
	resolver := &fakeResolver{addresses: []net.IPAddr{{IP: net.ParseIP("192.0.2.9")}}}
	dialer := &fakeDialer{err: fakeTimeoutError{}}

	result, err := Probe(context.Background(), "slow.example:443", time.Second, resolver, dialer)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if result.TCPStatus != TCPFailed || result.ErrorCode != "timeout" {
		t.Fatalf("unexpected timeout result: %#v", result)
	}
	if strings.Contains(result.ErrorCode, "operation") {
		t.Fatal("raw dial error leaked into result")
	}
}

func TestProbeRejectsInvalidTargetsAndTimeouts(t *testing.T) {
	for _, target := range []string{"", "host", "host:0", "host:65536", "host:abc", "host:443 extra", "2001:db8::1:443"} {
		if _, err := Probe(context.Background(), target, time.Second, nil, nil); !errors.Is(err, ErrInvalidTarget) {
			t.Errorf("target %q error=%v, want ErrInvalidTarget", target, err)
		}
	}
	for _, timeout := range []time.Duration{0, 100 * time.Millisecond, MaxTimeout + time.Millisecond} {
		if _, err := Probe(context.Background(), "192.0.2.1:443", timeout, nil, nil); !errors.Is(err, ErrInvalidTimeout) {
			t.Errorf("timeout %s error=%v, want ErrInvalidTimeout", timeout, err)
		}
	}
}

func TestParseTargetSupportsBracketedIPv6AndZones(t *testing.T) {
	host, port, number, err := parseTarget("[fe80::1%en0]:443")
	if err != nil {
		t.Fatalf("parseTarget() error = %v", err)
	}
	if host != "fe80::1%en0" || port != "443" || number != 443 {
		t.Fatalf("unexpected parsed target: %q %q %d", host, port, number)
	}
}

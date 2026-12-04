package dnsprobe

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
	name      string
	wait      bool
}

func (resolver *fakeResolver) LookupIPAddr(ctx context.Context, name string) ([]net.IPAddr, error) {
	resolver.calls++
	resolver.name = name
	if resolver.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return resolver.addresses, resolver.err
}

func TestProbeReturnsIPv4AndIPv6AddressesFromExplicitName(t *testing.T) {
	resolver := &fakeResolver{addresses: []net.IPAddr{
		{IP: net.ParseIP("192.0.2.10")},
		{IP: net.ParseIP("2001:db8::10")},
	}}
	result, err := Probe(context.Background(), "service.example", time.Second, resolver)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if resolver.calls != 1 || resolver.name != "service.example" {
		t.Fatalf("resolver calls=%d name=%q", resolver.calls, resolver.name)
	}
	if result.DNSStatus != DNSResolved || len(result.ResolvedAddresses) != 2 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.ResolvedAddresses[0] != "192.0.2.10" || result.ResolvedAddresses[1] != "2001:db8::10" {
		t.Fatalf("unexpected addresses: %#v", result.ResolvedAddresses)
	}
	if !result.ActiveNetworkTest {
		t.Fatal("lookup must be marked as an active network test")
	}
	if result.MutationsApplied {
		t.Fatal("DNS diagnostic must not mutate host configuration")
	}
}

func TestProbeCapsReportedAddresses(t *testing.T) {
	addresses := make([]net.IPAddr, MaxResolvedAddresses+2)
	for i := range addresses {
		addresses[i] = net.IPAddr{IP: net.ParseIP(fmt.Sprintf("192.0.2.%d", i+1))}
	}
	result, err := Probe(context.Background(), "many.example", time.Second, &fakeResolver{addresses: addresses})
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if !result.AddressesTruncated || len(result.ResolvedAddresses) != MaxResolvedAddresses {
		t.Fatalf("address cap not enforced: len=%d truncated=%v", len(result.ResolvedAddresses), result.AddressesTruncated)
	}
}

func TestProbeNormalizesResolverFailuresWithoutLeakingRawErrors(t *testing.T) {
	resolver := &fakeResolver{err: &net.DNSError{
		Err:        "no such host /Users/secret",
		Name:       "missing.example",
		IsNotFound: true,
	}}
	result, err := Probe(context.Background(), "missing.example", time.Second, resolver)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if result.DNSStatus != DNSFailed || result.ErrorCode != "dns_name_not_found" {
		t.Fatalf("unexpected failure result: %#v", result)
	}
	if strings.Contains(fmt.Sprintf("%+v", result), "/Users/secret") {
		t.Fatal("raw resolver error leaked into result")
	}
}

func TestProbeClassifiesTimeoutAndNoAddresses(t *testing.T) {
	timeoutResolver := &fakeResolver{wait: true}
	timed, err := Probe(context.Background(), "slow.example", 500*time.Millisecond, timeoutResolver)
	if err != nil {
		t.Fatalf("Probe() timeout error = %v", err)
	}
	if timed.DNSStatus != DNSFailed || timed.ErrorCode != "dns_timeout" {
		t.Fatalf("unexpected timeout result: %#v", timed)
	}

	empty, err := Probe(context.Background(), "empty.example", time.Second, &fakeResolver{})
	if err != nil {
		t.Fatalf("Probe() empty error = %v", err)
	}
	if empty.DNSStatus != DNSFailed || empty.ErrorCode != "dns_no_addresses" {
		t.Fatalf("unexpected empty result: %#v", empty)
	}
}

func TestValidateNameRejectsMalformedNamesAndIPLiterals(t *testing.T) {
	for _, name := range []string{
		"", " example.com", "example.com ", "192.0.2.1", "[2001:db8::1]",
		"bad/name", "bad..name", "-bad.example", "bad-.example",
		strings.Repeat("a", 64) + ".example", strings.Repeat("a", 254),
		"máquina.example", "bad\nname",
	} {
		if err := ValidateName(name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidateName(%q) = %v, want ErrInvalidName", name, err)
		}
	}
	for _, name := range []string{"printer", "router.local", "example.com", "example.com."} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) error = %v", name, err)
		}
	}
}

func TestProbeRejectsInvalidTimeoutBeforeResolver(t *testing.T) {
	resolver := &fakeResolver{}
	if _, err := Probe(context.Background(), "example.com", 100*time.Millisecond, resolver); !errors.Is(err, ErrInvalidTimeout) {
		t.Fatalf("timeout error = %v, want ErrInvalidTimeout", err)
	}
	if resolver.calls != 0 {
		t.Fatal("invalid timeout reached resolver")
	}
}

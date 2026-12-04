package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/dnsprobe"
)

func TestDNSTestCommandEmitsJSONFromInjectedResolver(t *testing.T) {
	probe := func(_ context.Context, name string, timeout time.Duration) (dnsprobe.Result, error) {
		if name != "printer.local" || timeout != 2*time.Second {
			t.Fatalf("unexpected probe arguments: name=%q timeout=%s", name, timeout)
		}
		return dnsprobe.Result{
			SchemaVersion:     "1.0.0",
			Name:              name,
			DNSStatus:         dnsprobe.DNSResolved,
			ResolvedAddresses: []string{"192.0.2.42"},
			ActiveNetworkTest: true,
		}, nil
	}
	var stdout, stderr bytes.Buffer
	code := runDNSTestWithProbe([]string{"dns-test", "--name", "printer.local", "--timeout", "2s", "--json"}, &stdout, &stderr, probe)
	if code != 0 {
		t.Fatalf("command code=%d stderr=%q", code, stderr.String())
	}
	var result dnsprobe.Result
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if result.DNSStatus != dnsprobe.DNSResolved || len(result.ResolvedAddresses) != 1 ||
		result.ResolvedAddresses[0] != "192.0.2.42" {
		t.Fatalf("unexpected JSON result: %#v", result)
	}
	if strings.TrimSpace(stderr.String()) != "" {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestDNSTestCommandReportsLookupFailureWithoutRawError(t *testing.T) {
	probe := func(_ context.Context, name string, timeout time.Duration) (dnsprobe.Result, error) {
		return dnsprobe.Result{
			Name:      name,
			DNSStatus: dnsprobe.DNSFailed,
			ErrorCode: "dns_name_not_found",
			ScopeNote: "read-only",
		}, nil
	}
	var stdout, stderr bytes.Buffer
	code := runDNSTestWithProbe([]string{"dns-test", "--name", "missing.example"}, &stdout, &stderr, probe)
	if code != 1 || !strings.Contains(stdout.String(), "dns_name_not_found") {
		t.Fatalf("unexpected command result: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestDNSTestCommandRejectsInvalidArgumentsBeforeProbe(t *testing.T) {
	called := false
	probe := func(context.Context, string, time.Duration) (dnsprobe.Result, error) {
		called = true
		return dnsprobe.Result{}, nil
	}
	for _, args := range [][]string{
		{"dns-test"},
		{"dns-test", "--name"},
		{"dns-test", "--name", "192.0.2.1"},
		{"dns-test", "--name", "example.com", "--timeout", "30s"},
		{"dns-test", "--name", "example.com", "--json", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runDNSTestWithProbe(args, &stdout, &stderr, probe); code != 2 {
			t.Errorf("args %q code=%d, want usage error; stderr=%q", args, code, stderr.String())
		}
	}
	if called {
		t.Fatal("invalid arguments reached the resolver")
	}
}

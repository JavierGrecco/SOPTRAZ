//go:build windows

package securityevidence

import (
	"strings"
	"testing"
)

func TestSecurityEventQueryUsesFixedBoundedAllowlist(t *testing.T) {
	query := securityEventQuery(24, false)
	for _, fragment := range []string{"EventID=4624", "EventID=4625", "EventID=1100", "EventID=1102", "TimeCreated[timediff(@SystemTime) <= 86400000]"} {
		if !strings.Contains(query, fragment) {
			t.Errorf("query missing %q: %s", fragment, query)
		}
	}
	if strings.Contains(query, "EventID=4688") || strings.Contains(query, "CommandLine") {
		t.Fatalf("process events should not be queried by default: %s", query)
	}
}

func TestProcessCreationRequiresExplicitOptInAndNeverQueriesCommandLine(t *testing.T) {
	query := securityEventQuery(8, true)
	if !strings.Contains(query, "EventID=4688") {
		t.Fatalf("process creation event missing: %s", query)
	}
	if strings.Contains(query, "CommandLine") {
		t.Fatalf("command line must never be queried: %s", query)
	}
}

func TestSecurityEventScanLimitIsBounded(t *testing.T) {
	if got := securityEventScanLimit(1); got < minSecurityScanEntries {
		t.Fatalf("scan limit too small: %d", got)
	}
	if got := securityEventScanLimit(MaxLimit); got > maxSecurityScanEntries {
		t.Fatalf("scan limit too large: %d", got)
	}
	if got := securityEventScanLimit(20); got != 400 {
		t.Fatalf("scan limit = %d, want 400", got)
	}
}

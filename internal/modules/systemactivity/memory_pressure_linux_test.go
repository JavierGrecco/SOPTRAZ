//go:build linux

package systemactivity

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const validMemoryPressureFixture = "some avg10=1.25 avg60=0.50 avg300=0.25 total=123456\nfull avg10=0.10 avg60=0.05 avg300=0.01 total=1234\n"

func TestParseLinuxMemoryPressure(t *testing.T) {
	got, err := parseLinuxMemoryPressure([]byte(validMemoryPressureFixture))
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != linuxMemoryPressureSource || got.Some.Avg10Percent != 1.25 ||
		got.Some.Avg60Percent != 0.50 || got.Some.Avg300Percent != 0.25 ||
		got.Some.TotalStallMicroseconds != 123456 {
		t.Fatalf("some pressure = %#v", got.Some)
	}
	if got.Full == nil || got.Full.Avg10Percent != 0.10 || got.Full.TotalStallMicroseconds != 1234 {
		t.Fatalf("full pressure = %#v", got.Full)
	}
}

func TestParseLinuxMemoryPressureAllowsSomeWithoutFull(t *testing.T) {
	got, err := parseLinuxMemoryPressure([]byte("some avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Full != nil {
		t.Fatalf("full pressure should remain unavailable: %#v", got.Full)
	}
}

func TestParseLinuxMemoryPressureRejectsMalformedAndUnboundedValues(t *testing.T) {
	fixtures := []string{
		"",
		"full avg10=1 avg60=1 avg300=1 total=1\n",
		"some avg10=1 avg60=1 total=1\n",
		"some avg10=101 avg60=1 avg300=1 total=1\n",
		"some avg10=NaN avg60=1 avg300=1 total=1\n",
		"some avg10=1 avg10=1 avg60=1 avg300=1 total=1\n",
		"some avg10=1 avg60=1 avg300=1 total=-1\n",
		"some avg10=1 avg60=1 avg300=1 total=1 extra=2\n",
		"other avg10=1 avg60=1 avg300=1 total=1\n",
	}
	for index, fixture := range fixtures {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			if _, err := parseLinuxMemoryPressure([]byte(fixture)); err == nil {
				t.Fatal("malformed PSI input was accepted")
			}
		})
	}
	if _, err := parseLinuxMemoryPressure([]byte(strings.Repeat("x", maxLinuxMemoryPressureBytes+1))); err == nil {
		t.Fatal("oversized PSI input was accepted")
	}
}

func TestReadLinuxMemoryPressureFileUsesBoundedReadAndContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory")
	if err := os.WriteFile(path, []byte(validMemoryPressureFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readLinuxMemoryPressureFile(context.Background(), path)
	if err != nil || got.Full == nil {
		t.Fatalf("read pressure file: report=%#v error=%v", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readLinuxMemoryPressureFile(ctx, path); err == nil {
		t.Fatal("cancelled context unexpectedly read PSI")
	}
}

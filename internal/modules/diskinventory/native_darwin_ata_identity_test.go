//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
)

func validDarwinATAIdentifyResponse() [darwinsmart.ATAIdentifyDataSize]byte {
	var data [darwinsmart.ATAIdentifyDataSize]byte
	putATAWord(data[:], 0, 0x0040)
	putATAWord(data[:], 87, 0x4100)
	putATAWord(data[:], 108, 0x5001)
	putATAWord(data[:], 109, 0x2345)
	putATAWord(data[:], 110, 0x6789)
	putATAWord(data[:], 111, 0xabcd)
	return data
}

func TestCaptureDarwinATAIdentityObservationsKeepsOnlyDeviceWWNFingerprint(t *testing.T) {
	target := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	var receivedName string
	var receivedProvider uint64
	summary, err := captureDarwinATAIdentityObservations(
		context.Background(),
		[]darwinATAIdentifyTarget{target},
		func(_ context.Context, name string, providerID uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
			receivedName, receivedProvider = name, providerID
			return validDarwinATAIdentifyResponse(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if receivedName != "disk4" || receivedProvider != 30 {
		t.Fatalf("reader used an unexpected device/provider: %q/%d", receivedName, receivedProvider)
	}
	if !summary.CaptureComplete || summary.CandidateCount != 1 ||
		summary.ReadSucceededCount != 1 || summary.ReadFailedCount != 0 ||
		summary.MalformedCount != 0 || summary.WWNAvailableCount != 1 ||
		len(summary.Observations) != 1 {
		t.Fatalf("unexpected ATA identity capture summary: %#v", summary)
	}
	observation := summary.Observations[0]
	if observation.MediaRegistryID != 10 || observation.ProviderRegistryID != 30 ||
		observation.DeviceInstanceID != darwinRegistryInstanceID(10) ||
		observation.CapacityBytes != 1<<40 ||
		!validPhysicalFingerprint(observation.fingerprintValue()) {
		t.Fatalf("unexpected safe ATA identity observation: %s", observation)
	}
	if strings.Contains(fmt.Sprint(observation), observation.fingerprintValue()) ||
		strings.Contains(fmt.Sprintf("%#v", observation), observation.fingerprintValue()) {
		t.Fatalf("fingerprint appeared in diagnostic formatting: %s", observation)
	}
}

func TestCaptureDarwinATAIdentityObservationsDoesNotFallbackWhenReadFails(t *testing.T) {
	target := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	summary, err := captureDarwinATAIdentityObservations(
		context.Background(),
		[]darwinATAIdentifyTarget{target},
		func(context.Context, string, uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
			return [darwinsmart.ATAIdentifyDataSize]byte{}, darwinsmart.ErrProviderChanged
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if summary.CaptureComplete || summary.ReadFailedCount != 1 ||
		summary.WWNAvailableCount != 0 || len(summary.Observations) != 0 {
		t.Fatalf("provider change was not kept as a failed read: %#v", summary)
	}
}

func TestCaptureDarwinATAIdentityObservationsDoesNotPromoteMissingWWN(t *testing.T) {
	target := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	data := validDarwinATAIdentifyResponse()
	putATAWord(data[:], 87, 0x0100) // invalid word-87 validity bits
	summary, err := captureDarwinATAIdentityObservations(
		context.Background(),
		[]darwinATAIdentifyTarget{target},
		func(context.Context, string, uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
			return data, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.CaptureComplete || summary.ReadSucceededCount != 1 ||
		summary.WWNAvailableCount != 0 || len(summary.Observations) != 0 {
		t.Fatalf("missing/unsupported WWN was promoted: %#v", summary)
	}
}

func TestCaptureDarwinATAIdentityObservationsRejectsDuplicateOrInvalidTargets(t *testing.T) {
	valid := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	for name, targets := range map[string][]darwinATAIdentifyTarget{
		"duplicate media": {valid, valid},
		"zero provider":   {{MediaRegistryID: 10, DriverRegistryID: 20, BSDName: "disk4", CapacityBytes: 1}},
		"partition name":  {{MediaRegistryID: 10, ProviderRegistryID: 30, BSDName: "disk4s2", CapacityBytes: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			called := false
			_, err := captureDarwinATAIdentityObservations(
				context.Background(), targets,
				func(context.Context, string, uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
					called = true
					return validDarwinATAIdentifyResponse(), nil
				},
			)
			if !errors.Is(err, errDarwinTopologyIncomplete) || called {
				t.Fatalf("invalid topology was read: called=%t err=%v", called, err)
			}
		})
	}
}

func TestCaptureDarwinATAIdentityObservationsHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, err := captureDarwinATAIdentityObservations(
		ctx,
		[]darwinATAIdentifyTarget{{
			MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
			BSDName: "disk4", CapacityBytes: 1 << 40,
		}},
		func(context.Context, string, uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
			called = true
			return validDarwinATAIdentifyResponse(), nil
		},
	)
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("cancelled identity capture called reader or returned unexpected error: called=%t err=%v", called, err)
	}
}

func TestCaptureDarwinATAIdentityObservationsDoesNotClaimReadWhenNoCandidates(t *testing.T) {
	called := false
	summary, err := captureDarwinATAIdentityObservations(
		context.Background(),
		[]darwinATAIdentifyTarget{},
		func(context.Context, string, uint64) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
			called = true
			return validDarwinATAIdentifyResponse(), nil
		},
	)
	if err != nil || called || !summary.CaptureComplete || summary.CandidateCount != 0 ||
		summary.ReadSucceededCount != 0 || summary.WWNAvailableCount != 0 {
		t.Fatalf("empty candidate set was reported as a device read: called=%t summary=%#v err=%v", called, summary, err)
	}
}

func TestDeduplicateDarwinATAIdentifyTargetsRemovesOnlyExactIOKitObjectDuplicates(t *testing.T) {
	target := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	got, err := deduplicateDarwinATAIdentifyTargets([]darwinATAIdentifyTarget{target, target})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != target {
		t.Fatalf("exact in-process IOKit duplicate was not deduplicated: %#v", got)
	}
}

func TestDeduplicateDarwinATAIdentifyTargetsRejectsConflictingObjectMappings(t *testing.T) {
	base := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	conflicts := map[string][]darwinATAIdentifyTarget{
		"same media different provider": {
			base,
			{MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 31, BSDName: "disk4", CapacityBytes: 1 << 40},
		},
		"same provider different media": {
			base,
			{MediaRegistryID: 11, DriverRegistryID: 20, ProviderRegistryID: 30, BSDName: "disk5", CapacityBytes: 1 << 40},
		},
		"same media changed capacity": {
			base,
			{MediaRegistryID: 10, DriverRegistryID: 20, ProviderRegistryID: 30, BSDName: "disk4", CapacityBytes: 2 << 40},
		},
	}
	for name, targets := range conflicts {
		t.Run(name, func(t *testing.T) {
			got, err := deduplicateDarwinATAIdentifyTargets(targets)
			if !errors.Is(err, errDarwinTopologyIncomplete) || len(got) != 0 {
				t.Fatalf("conflicting graph mappings were accepted: got=%#v err=%v", got, err)
			}
		})
	}
}

func TestDeduplicateDarwinATAIdentifyTargetsSortsDeterministically(t *testing.T) {
	first := darwinATAIdentifyTarget{
		MediaRegistryID: 20, DriverRegistryID: 21, ProviderRegistryID: 22,
		BSDName: "disk5", CapacityBytes: 1 << 40,
	}
	second := darwinATAIdentifyTarget{
		MediaRegistryID: 10, DriverRegistryID: 11, ProviderRegistryID: 12,
		BSDName: "disk4", CapacityBytes: 1 << 40,
	}
	got, err := deduplicateDarwinATAIdentifyTargets([]darwinATAIdentifyTarget{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != second || got[1] != first {
		t.Fatalf("deduplicated candidates are not deterministically ordered: %#v", got)
	}
}

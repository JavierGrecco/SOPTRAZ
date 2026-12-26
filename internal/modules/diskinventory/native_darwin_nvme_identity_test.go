//go:build darwin

package diskinventory

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
)

func darwinNVMeProviderNode(id uint64, capability darwinIOKitBooleanField) darwinIOKitClassNode {
	return darwinIOKitClassNode{
		RegistryID: id, Class: "AppleNVMeController", IsBlockStorageDevice: true,
		StorageCharacteristics: darwinIOKitStorageCharacteristics{
			NVMeSMARTCapable: capability,
		},
	}
}

func darwinNVMeStoreGraph(media ...darwinIOKitClassNode) darwinIOKitClassGraph {
	nodes := []darwinIOKitClassNode{
		projectionMedia(10, "disk2s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30}},
	}
	for _, node := range media {
		nodes = append(nodes, node)
	}
	return darwinIOKitClassGraph{Nodes: nodes}
}

func darwinNVMeWholeMedia(id uint64, bsdName string, driverID uint64) darwinIOKitClassNode {
	return projectionMedia(id, bsdName, "GUID_partition_scheme", true, 2<<40, driverID)
}

func TestDiscoverDarwinNVMeIdentifyTargetsRequiresTypedCapability(t *testing.T) {
	tests := []struct {
		name       string
		capability darwinIOKitBooleanField
		want       int
	}{
		{name: "typed true", capability: darwinIOKitBooleanField{Present: true, Valid: true, Value: true}, want: 1},
		{name: "typed false", capability: darwinIOKitBooleanField{Present: true, Valid: true, Value: false}, want: 0},
		{name: "missing", capability: darwinIOKitBooleanField{}, want: 0},
		{name: "wrong CF type", capability: darwinIOKitBooleanField{Present: true, Valid: false, Value: true}, want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			graph := darwinNVMeStoreGraph(
				darwinNVMeWholeMedia(30, "disk2", 40),
				darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
				darwinNVMeProviderNode(50, test.capability),
			)
			targets, err := discoverDarwinNVMeIdentifyTargets(context.Background(), graph, "disk2s2")
			if err != nil {
				t.Fatal(err)
			}
			if len(targets) != test.want {
				t.Fatalf("target count = %d, want %d: %#v", len(targets), test.want, targets)
			}
		})
	}
}

func TestDiscoverDarwinNVMeIdentifyTargetsGroupsMediaByExactProvider(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(10, "disk2s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30, 60}},
		darwinNVMeWholeMedia(30, "disk2", 40),
		{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		darwinNVMeProviderNode(50, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
		darwinNVMeWholeMedia(60, "disk3", 70),
		{RegistryID: 70, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
	}}
	targets, err := discoverDarwinNVMeIdentifyTargets(context.Background(), graph, "disk2s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("controllers = %d, want 1: %#v", len(targets), targets)
	}
	want := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		DriverRegistryIDs:  []uint64{40, 70},
		Media: []darwinNVMeMediaReference{
			{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40},
			{RegistryID: 60, BSDName: "disk3", CapacityBytes: 2 << 40},
		},
	}
	if !reflect.DeepEqual(targets[0], want) {
		t.Fatalf("target = %#v, want %#v", targets[0], want)
	}
}

func TestDiscoverDarwinNVMeIdentifyTargetsObservesEmbeddedNamespaceIDOnlyWithOneMedia(t *testing.T) {
	provider := darwinIOKitClassNode{
		RegistryID: 50, Class: "IOEmbeddedNVMeBlockDevice", IsBlockStorageDevice: true,
		StorageCharacteristics: darwinIOKitStorageCharacteristics{
			NVMeSMARTCapable: darwinIOKitBooleanField{Present: true, Valid: true, Value: true},
			NamespaceID:      darwinIOKitNumberField{Present: true, Valid: true, Value: 7},
		},
	}
	graph := darwinNVMeStoreGraph(
		darwinNVMeWholeMedia(30, "disk2", 40),
		darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		provider,
	)
	targets, err := discoverDarwinNVMeIdentifyTargets(context.Background(), graph, "disk2s2")
	if err != nil || len(targets) != 1 || len(targets[0].Media) != 1 {
		t.Fatalf("single-media provider discovery = %#v, %v", targets, err)
	}
	observation := targets[0].Media[0].NamespaceID
	if !observation.Present || !observation.Valid || observation.value != 7 {
		t.Fatalf("embedded NamespaceID observation = %#v, want a valid private value", observation)
	}
	if strings.Contains(fmt.Sprint(observation), "7") || strings.Contains(fmt.Sprintf("%#v", observation), "7") {
		t.Fatalf("NamespaceID raw value leaked through formatting: %s", observation)
	}

	t.Run("generic provider does not qualify", func(t *testing.T) {
		generic := provider
		generic.Class = "AppleNVMeController"
		genericGraph := darwinNVMeStoreGraph(
			darwinNVMeWholeMedia(30, "disk2", 40),
			darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
			generic,
		)
		got, discoverErr := discoverDarwinNVMeIdentifyTargets(context.Background(), genericGraph, "disk2s2")
		if discoverErr != nil || len(got) != 1 {
			t.Fatalf("generic-provider discovery = %#v, %v", got, discoverErr)
		}
		if got[0].Media[0].NamespaceID.Present || got[0].Media[0].NamespaceID.Valid {
			t.Fatalf("generic provider NamespaceID was trusted: %#v", got[0].Media[0].NamespaceID)
		}
	})

	t.Run("zero and out-of-range IDs remain invalid", func(t *testing.T) {
		for _, value := range []uint64{0, uint64(^uint32(0)) + 1} {
			badProvider := provider
			badProvider.StorageCharacteristics.NamespaceID.Value = value
			badGraph := darwinNVMeStoreGraph(
				darwinNVMeWholeMedia(30, "disk2", 40),
				darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
				badProvider,
			)
			got, discoverErr := discoverDarwinNVMeIdentifyTargets(context.Background(), badGraph, "disk2s2")
			if discoverErr != nil || len(got) != 1 {
				t.Fatalf("invalid-ID discovery = %#v, %v", got, discoverErr)
			}
			field := got[0].Media[0].NamespaceID
			if !field.Present || field.Valid {
				t.Fatalf("invalid NamespaceID %d was accepted: %#v", value, field)
			}
		}
	})

	t.Run("multiple media children stay unmapped", func(t *testing.T) {
		target := darwinNVMeIdentifyTarget{
			ProviderRegistryID: 50,
			Media: []darwinNVMeMediaReference{
				{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
					NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7}},
				{RegistryID: 60, BSDName: "disk3", CapacityBytes: 2 << 40,
					NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7}},
			},
		}
		clearDarwinNVMeNamespaceIDForAmbiguousMedia(&target)
		for _, media := range target.Media {
			if media.NamespaceID.Present || media.NamespaceID.Valid {
				t.Fatalf("ambiguous provider-media mapping was retained: %#v", media.NamespaceID)
			}
		}
	})
}

func TestDiscoverDarwinNVMeIdentifyTargetsRejectsAmbiguousAndPartitionOnlyGraphs(t *testing.T) {
	graph := darwinNVMeStoreGraph(
		darwinNVMeWholeMedia(30, "disk2", 40),
		darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50, 60}},
		darwinNVMeProviderNode(50, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
		darwinNVMeProviderNode(60, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
	)
	if _, err := discoverDarwinNVMeIdentifyTargets(context.Background(), graph, "disk2s2"); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("ambiguous driver parents returned %v", err)
	}

	partitionGraph := darwinNVMeStoreGraph(
		projectionMedia(30, "disk2s1", "Apple_APFS", false, 1<<40, 40),
		darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		darwinNVMeProviderNode(50, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
	)
	targets, err := discoverDarwinNVMeIdentifyTargets(context.Background(), partitionGraph, "disk2s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 0 {
		t.Fatalf("partition was accepted as a whole-disk controller target: %#v", targets)
	}
}

func TestDiscoverDarwinNVMeIdentifyTargetsHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	graph := darwinNVMeStoreGraph(
		darwinNVMeWholeMedia(30, "disk2", 40),
		darwinIOKitClassNode{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		darwinNVMeProviderNode(50, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
	)
	if _, err := discoverDarwinNVMeIdentifyTargets(ctx, graph, "disk2s2"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled discovery returned %v", err)
	}
}

func TestDeduplicateDarwinNVMeIdentifyTargetsMergesRepeatedStoreObservations(t *testing.T) {
	first := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		DriverRegistryIDs:  []uint64{40},
		Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40}},
	}
	second := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		DriverRegistryIDs:  []uint64{70},
		Media: []darwinNVMeMediaReference{
			{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40},
			{RegistryID: 60, BSDName: "disk3", CapacityBytes: 2 << 40},
		},
	}
	got, err := deduplicateDarwinNVMeIdentifyTargets([]darwinNVMeIdentifyTarget{first, second})
	if err != nil {
		t.Fatal(err)
	}
	want := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		DriverRegistryIDs:  []uint64{40, 70},
		Media: []darwinNVMeMediaReference{
			{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40},
			{RegistryID: 60, BSDName: "disk3", CapacityBytes: 2 << 40},
		},
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("deduplicated targets = %#v, want %#v", got, want)
	}
}

func TestDeduplicateDarwinNVMeIdentifyTargetsRejectsCrossProviderMedia(t *testing.T) {
	targets := []darwinNVMeIdentifyTarget{
		{
			ProviderRegistryID: 50,
			Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
		},
		{
			ProviderRegistryID: 60,
			Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
		},
	}
	if _, err := deduplicateDarwinNVMeIdentifyTargets(targets); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("media claimed by two providers returned %v", err)
	}
}

func validDarwinNVMeControllerIdentify() [darwinsmart.NVMeIdentifyDataSize]byte {
	var data [darwinsmart.NVMeIdentifyDataSize]byte
	binary.LittleEndian.PutUint16(data[0:2], 0x8086)
	binary.LittleEndian.PutUint16(data[2:4], 0x1234)
	copy(data[4:24], []byte("SN-CONTROLLER-001   "))
	copy(data[24:64], []byte("Example NVMe Controller                         "))
	data[73], data[74], data[75] = 0x11, 0x22, 0x33
	binary.LittleEndian.PutUint32(data[516:520], 3)
	return data
}

func validDarwinNVMeNamespaceIdentify() [darwinsmart.NVMeIdentifyDataSize]byte {
	var data [darwinsmart.NVMeIdentifyDataSize]byte
	binary.LittleEndian.PutUint64(data[0:8], 1<<32)
	binary.LittleEndian.PutUint64(data[8:16], 1<<32)
	binary.LittleEndian.PutUint64(data[16:24], 0)
	data[25] = 0
	data[26] = 0
	data[130] = 9
	copy(data[104:120], []byte{
		0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef,
		0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe,
	})
	return data
}

func TestClearDarwinNVMeNamespaceIDForAmbiguousMediaKeepsUniqueAndClearsMany(t *testing.T) {
	single := darwinNVMeIdentifyTarget{Media: []darwinNVMeMediaReference{{
		NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7},
	}}}
	clearDarwinNVMeNamespaceIDForAmbiguousMedia(&single)
	if !single.Media[0].NamespaceID.Valid || single.Media[0].NamespaceID.value != 7 {
		t.Fatalf("unique-media NamespaceID observation was cleared: %#v", single.Media[0].NamespaceID)
	}
	empty := darwinNVMeIdentifyTarget{}
	clearDarwinNVMeNamespaceIDForAmbiguousMedia(&empty)
	multiple := darwinNVMeIdentifyTarget{Media: []darwinNVMeMediaReference{
		{NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7}},
		{NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 8}},
	}}
	clearDarwinNVMeNamespaceIDForAmbiguousMedia(&multiple)
	for _, media := range multiple.Media {
		if media.NamespaceID.Present || media.NamespaceID.Valid {
			t.Fatalf("multi-media NamespaceID observation was not cleared: %#v", media.NamespaceID)
		}
	}
}

func TestCaptureDarwinNVMeNamespaceIdentityUsesOnlyObservedNonzeroNSID(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media: []darwinNVMeMediaReference{{
			RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
			NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7},
		}},
	}
	var calls int
	var gotName string
	var gotProvider uint64
	var gotNamespaceID uint32
	summary, err := captureDarwinNVMeNamespaceIdentityObservations(
		context.Background(),
		[]darwinNVMeIdentifyTarget{target},
		[]darwinNVMeControllerIdentityObservation{{providerRegistryID: 50, MaximumValidNamespaceID: 7}},
		func(_ context.Context, name string, providerID uint64, namespaceID uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			calls++
			gotName, gotProvider, gotNamespaceID = name, providerID, namespaceID
			return validDarwinNVMeNamespaceIdentify(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotName != "disk2" || gotProvider != 50 || gotNamespaceID != 7 {
		t.Fatalf("namespace read calls/device/provider/NSID = %d/%q/%d/%d", calls, gotName, gotProvider, gotNamespaceID)
	}
	if !summary.CaptureComplete || summary.CandidateCount != 1 ||
		summary.ReadSucceededCount != 1 || summary.ReadFailedCount != 0 ||
		summary.MalformedCount != 0 || summary.IdentityAvailableCount != 1 {
		t.Fatalf("unexpected namespace identity summary: %#v", summary)
	}
}

func TestCaptureDarwinNVMeNamespaceIdentityAllowsMaximumNNBound(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media: []darwinNVMeMediaReference{{
			RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
			NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 0xfffffffd},
		}},
	}
	calls := 0
	var gotNamespaceID uint32
	summary, err := captureDarwinNVMeNamespaceIdentityObservations(
		context.Background(),
		[]darwinNVMeIdentifyTarget{target},
		[]darwinNVMeControllerIdentityObservation{{providerRegistryID: 50, MaximumValidNamespaceID: 0xfffffffe}},
		func(_ context.Context, _ string, _ uint64, namespaceID uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			calls++
			gotNamespaceID = namespaceID
			return validDarwinNVMeNamespaceIdentify(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotNamespaceID != 0xfffffffd {
		t.Fatalf("maximum NN bound rejected a valid non-special NSID: calls=%d NSID=%#x", calls, gotNamespaceID)
	}
	if !summary.CaptureComplete || summary.CandidateCount != 1 ||
		summary.ReadSucceededCount != 1 || summary.ReadFailedCount != 0 ||
		summary.NamespaceIDRejectedCount != 0 {
		t.Fatalf("unexpected namespace identity summary at NN maximum: %#v", summary)
	}
}

func TestCaptureDarwinNVMeNamespaceIdentityRejectsIDsOutsideControllerNN(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media: []darwinNVMeMediaReference{{
			RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
			NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 8},
		}},
	}
	cases := []struct {
		name        string
		namespaceID uint32
		controllers []darwinNVMeControllerIdentityObservation
	}{
		{
			name:        "observed NSID exceeds NN",
			namespaceID: 8,
			controllers: []darwinNVMeControllerIdentityObservation{{
				providerRegistryID: 50, MaximumValidNamespaceID: 7,
			}},
		},
		{
			name:        "controller Identify unavailable",
			namespaceID: 8,
			controllers: nil,
		},
		{
			name:        "controller reports no valid namespace range",
			namespaceID: 8,
			controllers: []darwinNVMeControllerIdentityObservation{{
				providerRegistryID: 50, MaximumValidNamespaceID: 0,
			}},
		},
		{
			name:        "controller NN is reserved broadcast value",
			namespaceID: 8,
			controllers: []darwinNVMeControllerIdentityObservation{{
				providerRegistryID: 50, MaximumValidNamespaceID: ^uint32(0),
			}},
		},
		{
			name:        "observed NSID is reserved FFFFFFFE value",
			namespaceID: 0xfffffffe,
			controllers: []darwinNVMeControllerIdentityObservation{{
				providerRegistryID: 50, MaximumValidNamespaceID: 0xfffffffd,
			}},
		},
		{
			name:        "observed NSID is reserved broadcast value",
			namespaceID: ^uint32(0),
			controllers: []darwinNVMeControllerIdentityObservation{{
				providerRegistryID: 50, MaximumValidNamespaceID: 0xfffffffd,
			}},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			testTarget := target
			testTarget.Media = append([]darwinNVMeMediaReference(nil), target.Media...)
			testTarget.Media[0].NamespaceID.value = test.namespaceID
			calls := 0
			summary, err := captureDarwinNVMeNamespaceIdentityObservations(
				context.Background(),
				[]darwinNVMeIdentifyTarget{testTarget},
				test.controllers,
				func(context.Context, string, uint64, uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
					calls++
					return validDarwinNVMeNamespaceIdentify(), nil
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 0 || summary.CandidateCount != 0 ||
				summary.NamespaceIDRejectedCount != 1 || summary.CaptureComplete {
				t.Fatalf("out-of-range/unbounded NSID was not rejected: calls=%d summary=%#v", calls, summary)
			}
		})
	}
}

func TestCaptureDarwinNVMeNamespaceIdentitySkipsUnobservedAndAmbiguousMedia(t *testing.T) {
	targets := []darwinNVMeIdentifyTarget{
		{
			ProviderRegistryID: 50,
			Media: []darwinNVMeMediaReference{{
				RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
			}},
		},
		{
			ProviderRegistryID: 60,
			Media: []darwinNVMeMediaReference{
				{RegistryID: 40, BSDName: "disk3", CapacityBytes: 2 << 40, NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 8}},
				{RegistryID: 41, BSDName: "disk4", CapacityBytes: 2 << 40, NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 8}},
			},
		},
	}
	calls := 0
	summary, err := captureDarwinNVMeNamespaceIdentityObservations(
		context.Background(), targets,
		[]darwinNVMeControllerIdentityObservation{{providerRegistryID: 60, MaximumValidNamespaceID: 8}},
		func(context.Context, string, uint64, uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			calls++
			return validDarwinNVMeNamespaceIdentify(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || summary.CandidateCount != 0 || !summary.CaptureComplete {
		t.Fatalf("unobserved/ambiguous media triggered namespace reads: calls=%d summary=%#v", calls, summary)
	}
}

func TestCaptureDarwinNVMeNamespaceIdentityTracksFailedAndMalformedReads(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media: []darwinNVMeMediaReference{{
			RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40,
			NamespaceID: darwinNVMeNamespaceIDObservation{Present: true, Valid: true, value: 7},
		}},
	}
	failed, err := captureDarwinNVMeNamespaceIdentityObservations(
		context.Background(), []darwinNVMeIdentifyTarget{target},
		[]darwinNVMeControllerIdentityObservation{{providerRegistryID: 50, MaximumValidNamespaceID: 7}},
		func(context.Context, string, uint64, uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			return [darwinsmart.NVMeIdentifyDataSize]byte{}, errors.New("provider unavailable")
		},
	)
	if err != nil || failed.CaptureComplete || failed.ReadFailedCount != 1 {
		t.Fatalf("failed namespace read summary = %#v, %v", failed, err)
	}
	malformed, err := captureDarwinNVMeNamespaceIdentityObservations(
		context.Background(), []darwinNVMeIdentifyTarget{target},
		[]darwinNVMeControllerIdentityObservation{{providerRegistryID: 50, MaximumValidNamespaceID: 7}},
		func(context.Context, string, uint64, uint32) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			return validDarwinNVMeControllerIdentify(), nil
		},
	)
	if err != nil || malformed.CaptureComplete || malformed.MalformedCount != 1 || malformed.IdentityAvailableCount != 0 {
		t.Fatalf("controller-shaped response was accepted as namespace Identify: %#v, %v", malformed, err)
	}
}

func TestCaptureDarwinNVMeNamespaceIdentityHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := captureDarwinNVMeNamespaceIdentityObservations(ctx, nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled namespace identity capture returned %v", err)
	}
}

func TestCaptureDarwinNVMeControllerIdentityReadsOncePerProviderAndKeepsControllerScope(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		DriverRegistryIDs:  []uint64{40, 70},
		Media: []darwinNVMeMediaReference{
			{RegistryID: 30, BSDName: "disk2", CapacityBytes: 2 << 40},
			{RegistryID: 60, BSDName: "disk3", CapacityBytes: 2 << 40},
		},
	}
	var calls int
	var selectedName string
	var selectedProvider uint64
	summary, err := captureDarwinNVMeControllerIdentityObservations(
		context.Background(),
		[]darwinNVMeIdentifyTarget{target},
		func(_ context.Context, name string, providerID uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			calls++
			selectedName, selectedProvider = name, providerID
			return validDarwinNVMeControllerIdentify(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || selectedName != "disk2" || selectedProvider != 50 {
		t.Fatalf("reader calls/name/provider = %d/%q/%d", calls, selectedName, selectedProvider)
	}
	if !summary.CaptureComplete || summary.ControllerCount != 1 ||
		summary.ReadSucceededCount != 1 || summary.ReadFailedCount != 0 ||
		summary.MalformedCount != 0 || summary.IdentityAvailableCount != 1 ||
		summary.NamespaceIDObservedMediaCount != 0 || summary.NamespaceIDUnobservedMediaCount != 2 ||
		len(summary.Observations) != 1 {
		t.Fatalf("unexpected capture summary: %#v", summary)
	}
	observation := summary.Observations[0]
	if observation.providerRegistryID != 50 || observation.MediaCount != 2 ||
		observation.MaximumValidNamespaceID != 3 ||
		observation.NamespaceIDObservedMediaCount != 0 || observation.NamespaceIDUnobservedMediaCount != 2 ||
		!observation.IdentityAvailable ||
		len(observation.deviceInstanceIDs) != 2 || !validPhysicalFingerprint(observation.fingerprintValue()) {
		t.Fatalf("unexpected controller observation: %s", observation)
	}
	if strings.Contains(fmt.Sprint(observation), observation.fingerprintValue()) ||
		strings.Contains(fmt.Sprintf("%#v", observation), observation.fingerprintValue()) {
		t.Fatalf("controller fingerprint was exposed in formatting: %s", observation)
	}
}

func TestCaptureDarwinNVMeControllerIdentityKeepsMissingFingerprintUnknown(t *testing.T) {
	data := validDarwinNVMeControllerIdentify()
	for index := 4; index < 64; index++ {
		data[index] = 0
	}
	summary, err := captureDarwinNVMeControllerIdentityObservations(
		context.Background(),
		[]darwinNVMeIdentifyTarget{{
			ProviderRegistryID: 50,
			Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
		}},
		func(context.Context, string, uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			return data, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.CaptureComplete || summary.ReadSucceededCount != 1 ||
		summary.IdentityAvailableCount != 0 || len(summary.Observations) != 1 ||
		summary.Observations[0].IdentityAvailable || summary.Observations[0].fingerprintValue() != "" {
		t.Fatalf("missing controller identity was promoted: %#v", summary)
	}
}

func TestCaptureDarwinNVMeControllerIdentityReadFailureStaysIncomplete(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
	}
	failed, err := captureDarwinNVMeControllerIdentityObservations(
		context.Background(), []darwinNVMeIdentifyTarget{target},
		func(context.Context, string, uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			return [darwinsmart.NVMeIdentifyDataSize]byte{}, errors.New("provider unavailable")
		},
	)
	if err != nil || failed.CaptureComplete || failed.ReadFailedCount != 1 || len(failed.Observations) != 0 {
		t.Fatalf("failed read summary = %#v, %v", failed, err)
	}
}

func TestCaptureDarwinNVMeControllerIdentityKeepsInvalidTextUnknown(t *testing.T) {
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
	}
	data := validDarwinNVMeControllerIdentify()
	data[9] = 0x01 // Control byte inside the controller serial field.
	unknown, err := captureDarwinNVMeControllerIdentityObservations(
		context.Background(), []darwinNVMeIdentifyTarget{target},
		func(context.Context, string, uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			return data, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !unknown.CaptureComplete || unknown.ReadSucceededCount != 1 ||
		unknown.ReadFailedCount != 0 || unknown.MalformedCount != 0 ||
		unknown.IdentityAvailableCount != 0 || len(unknown.Observations) != 1 ||
		unknown.Observations[0].IdentityAvailable ||
		unknown.Observations[0].fingerprintValue() != "" {
		t.Fatalf("unusable controller text was not kept unknown: %#v", unknown)
	}
}

func TestCaptureDarwinNVMeControllerIdentityHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := darwinNVMeIdentifyTarget{
		ProviderRegistryID: 50,
		Media:              []darwinNVMeMediaReference{{RegistryID: 30, BSDName: "disk2", CapacityBytes: 1 << 40}},
	}
	if _, err := captureDarwinNVMeControllerIdentityObservations(
		ctx, []darwinNVMeIdentifyTarget{target},
		func(context.Context, string, uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			t.Fatal("cancelled capture invoked native reader")
			return [darwinsmart.NVMeIdentifyDataSize]byte{}, nil
		},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled capture returned %v", err)
	}
}

func TestDarwinNVMeControllerOverlapDoesNotConfuseDifferentControllers(t *testing.T) {
	fingerprintA, _ := nvmeControllerIdentity{
		VendorID: 0x8086, SubsystemVendorID: 0x1234,
		SerialNumber: "SERIAL-A", ModelNumber: "MODEL",
	}.controllerCorrelationFingerprint()
	fingerprintB, _ := nvmeControllerIdentity{
		VendorID: 0x8086, SubsystemVendorID: 0x1234,
		SerialNumber: "SERIAL-B", ModelNumber: "MODEL",
	}.controllerCorrelationFingerprint()
	source := &darwinNVMeControllerIdentityObservation{fingerprint: fingerprintA}
	dest := []darwinNVMeControllerIdentityObservation{{fingerprint: fingerprintB}}
	if darwinNVMeControllerOverlap(source, dest) {
		t.Fatal("different NVMe controllers were reported as a shared controller")
	}
	dest[0].fingerprint = fingerprintA
	if !darwinNVMeControllerOverlap(source, dest) {
		t.Fatal("matching controller fingerprints were not detected")
	}
}

func TestDarwinNVMeControllerOverlapAnyFindsSharedControllerAcrossSourceBackingGraph(t *testing.T) {
	first, _ := nvmeControllerIdentity{
		VendorID: 0x8086, SubsystemVendorID: 0x1234,
		SerialNumber: "SERIAL-A", ModelNumber: "MODEL",
	}.controllerCorrelationFingerprint()
	second, _ := nvmeControllerIdentity{
		VendorID: 0x8086, SubsystemVendorID: 0x1234,
		SerialNumber: "SERIAL-B", ModelNumber: "MODEL",
	}.controllerCorrelationFingerprint()
	source := []darwinNVMeControllerIdentityObservation{
		{fingerprint: second},
		{fingerprint: first},
	}
	destination := []darwinNVMeControllerIdentityObservation{{fingerprint: first}}
	if !darwinNVMeControllerOverlapAny(source, destination) {
		t.Fatal("shared controller on a source backing member was not detected")
	}
	destination[0].fingerprint = "invalid"
	if darwinNVMeControllerOverlapAny(source, destination) {
		t.Fatal("malformed controller fingerprint was accepted")
	}
}

func TestNVMeMaximumValidNamespaceIDUsesHighestControllerLimit(t *testing.T) {
	observations := []darwinNVMeControllerIdentityObservation{
		{MaximumValidNamespaceID: 3},
		{MaximumValidNamespaceID: 1},
		{MaximumValidNamespaceID: 7},
	}

	if got := nvmeMaximumValidNamespaceID(observations); got != 7 {
		t.Fatalf("maximum valid NSID = %d, want 7 (must not sum controller limits)", got)
	}
	if got := nvmeMaximumValidNamespaceID(nil); got != 0 {
		t.Fatalf("maximum valid NSID for no observations = %d, want 0", got)
	}
}

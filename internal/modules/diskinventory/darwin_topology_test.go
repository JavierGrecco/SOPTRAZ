package diskinventory

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func darwinPhysicalNode(id uint64, name, identity string, capacity uint64) darwinRegistryNode {
	return darwinRegistryNode{
		ID: id, Class: "IOMedia", IsMedia: true, BSDName: name, Whole: true, PhysicalLeaf: true,
		IdentitySource: "wwid", IdentityValue: identity, CapacityBytes: capacity,
	}
}

func TestResolveDarwinRegistryGraphWholePhysicalDisk(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{7: darwinPhysicalNode(7, "disk2", "naa.1002", 1<<40)}
	result, err := resolveDarwinRegistryGraph(context.Background(), graph, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !result.SourceWholePhysicalDisk || len(result.PhysicalMedia) != 1 {
		t.Fatalf("unexpected whole-disk result: %#v", result)
	}
	if result.PhysicalMedia[0].DeviceInstanceID != "darwin:iomedia:0000000000000007" {
		t.Fatalf("unexpected instance ID: %#v", result.PhysicalMedia[0])
	}
}

func TestResolveDarwinRegistryGraphAPFSWithMultiplePhysicalStores(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5s1", ParentIDs: []uint64{2}},
		2: {ID: 2, Class: "AppleAPFSContainer", ParentIDs: []uint64{3}},
		3: {ID: 3, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", Whole: true, ParentIDs: []uint64{4}},
		4: {ID: 4, Class: "AppleAPFSContainerScheme", ParentIDs: []uint64{5, 6}},
		5: {ID: 5, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk2s2", ParentIDs: []uint64{7}},
		6: {ID: 6, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk3s2", ParentIDs: []uint64{8}},
		7: darwinPhysicalNode(7, "disk2", "naa.2002", 2<<40),
		8: darwinPhysicalNode(8, "disk3", "naa.3003", 2<<40),
	}
	result, err := resolveDarwinRegistryGraph(context.Background(), graph, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourceWholePhysicalDisk || len(result.PhysicalMedia) != 2 {
		t.Fatalf("APFS stores were not fully resolved: %#v", result)
	}
	if result.PhysicalMedia[0].Name != "disk2" || result.PhysicalMedia[1].Name != "disk3" {
		t.Fatalf("physical stores are not deterministic: %#v", result.PhysicalMedia)
	}
}

func TestResolveDarwinRegistryGraphDoesNotTrustWholeSyntheticMedia(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk9", Whole: true, ParentIDs: []uint64{2}},
		2: {ID: 2, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{3, 5}},
		3: {ID: 3, Class: "AppleRAIDMember", ParentIDs: []uint64{4}},
		4: darwinPhysicalNode(4, "disk2", "naa.4004", 1<<40),
		5: {ID: 5, Class: "AppleRAIDMember", ParentIDs: []uint64{6}},
		6: darwinPhysicalNode(6, "disk3", "naa.5005", 1<<40),
	}
	result, err := resolveDarwinRegistryGraph(context.Background(), graph, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourceWholePhysicalDisk || len(result.PhysicalMedia) != 2 {
		t.Fatalf("synthetic RAID media was mistaken for a single physical disk: %#v", result)
	}
}

func TestResolveDarwinRegistryGraphTraversesStackedAppleRAID(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "IOMedia", IsMedia: true, BSDName: "disk12", Whole: true, ParentIDs: []uint64{2}},
		2: {ID: 2, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{3}},
		3: {ID: 3, Class: "AppleRAIDMirrorSet", ParentIDs: []uint64{4, 6}},
		4: {ID: 4, Class: "AppleRAIDMember", ParentIDs: []uint64{5}},
		5: darwinPhysicalNode(5, "disk2", "naa.6006", 1<<40),
		6: {ID: 6, Class: "AppleRAIDMember", ParentIDs: []uint64{7}},
		7: darwinPhysicalNode(7, "disk3", "naa.7007", 1<<40),
	}
	result, err := resolveDarwinRegistryGraph(context.Background(), graph, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourceWholePhysicalDisk || len(result.PhysicalMedia) != 2 {
		t.Fatalf("stacked RAID did not resolve all underlying media: %#v", result)
	}
}

func TestResolveDarwinRegistryGraphTraversesAppleLVMLogicalVolume(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{
		1: {
			ID: 1, Class: "AppleLVMVolume", IsMedia: true, BSDName: "disk8",
			Whole: true, CapacityBytes: 4 << 40, ParentIDs: []uint64{2},
		},
		2: {ID: 2, Class: "AppleLVMGroup", ParentIDs: []uint64{3, 5}},
		3: {ID: 3, Class: "AppleRAIDMember", ParentIDs: []uint64{4}},
		4: darwinPhysicalNode(4, "disk2", "naa.9009", 2<<40),
		5: {ID: 5, Class: "AppleRAIDMember", ParentIDs: []uint64{6}},
		6: darwinPhysicalNode(6, "disk3", "naa.a00a", 2<<40),
	}

	result, err := resolveDarwinRegistryGraph(context.Background(), graph, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.SourceWholePhysicalDisk || len(result.PhysicalMedia) != 2 {
		t.Fatalf("AppleLVMVolume Whole=true was confused with a physical disk: %#v", result)
	}
	found := map[string]bool{}
	for _, media := range result.PhysicalMedia {
		found[media.Name] = true
	}
	if !found["disk2"] || !found["disk3"] {
		t.Fatalf("AppleLVMGroup did not resolve every member: %#v", result.PhysicalMedia)
	}
	repeated, err := resolveDarwinRegistryGraph(context.Background(), graph, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.PhysicalMedia, repeated.PhysicalMedia) {
		t.Fatalf("AppleLVM backing order is not reproducible: first=%#v second=%#v", result.PhysicalMedia, repeated.PhysicalMedia)
	}
}

func TestResolveDarwinRegistryGraphFailsClosedOnMissingParentOrIdentity(t *testing.T) {
	tests := map[string]map[uint64]darwinRegistryNode{
		"missing parent": {
			1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", ParentIDs: []uint64{99}},
		},
		"unresolved physical identity": {
			1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", Whole: true, PhysicalLeaf: true, CapacityBytes: 100},
		},
		"whole medium with unknown backing": {
			1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", Whole: true},
		},
	}
	for name, graph := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := resolveDarwinRegistryGraph(context.Background(), graph, 1); !errors.Is(err, errDarwinTopologyIncomplete) {
				t.Fatalf("incomplete graph returned %v", err)
			}
		})
	}
}

func TestResolveDarwinRegistryGraphRejectsCyclesAndDuplicateParents(t *testing.T) {
	cycle := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", ParentIDs: []uint64{2}},
		2: {ID: 2, Class: "AppleAPFSContainerScheme", ParentIDs: []uint64{1}},
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), cycle, 1); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("cyclic graph returned %v", err)
	}

	duplicate := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk5", ParentIDs: []uint64{2, 2}},
		2: darwinPhysicalNode(2, "disk2", "naa.6006", 1<<40),
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), duplicate, 1); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("duplicate parent graph returned %v", err)
	}
}

func TestResolveDarwinRegistryGraphHonorsCancelledContextAndBounds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	graph := map[uint64]darwinRegistryNode{1: darwinPhysicalNode(1, "disk2", "naa.7007", 1<<40)}
	if _, err := resolveDarwinRegistryGraph(ctx, graph, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled graph returned %v", err)
	}

	oversized := make(map[uint64]darwinRegistryNode, maxDarwinRegistryNodes+1)
	for id := uint64(1); id <= maxDarwinRegistryNodes+1; id++ {
		oversized[id] = darwinRegistryNode{ID: id, Class: "AppleAPFSVolume", IsMedia: true, BSDName: "disk"}
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), oversized, 1); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("oversized graph returned %v", err)
	}
}

func TestResolveDarwinRegistryGraphRejectsUnknownStorageClasses(t *testing.T) {
	graph := map[uint64]darwinRegistryNode{
		1: {ID: 1, Class: "IOMedia", IsMedia: true, BSDName: "disk5", ParentIDs: []uint64{2}},
		2: {ID: 2, Class: "UnreviewedVirtualStorageProvider", ParentIDs: []uint64{3}},
		3: darwinPhysicalNode(3, "disk2", "naa.8008", 1<<40),
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), graph, 1); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("unknown storage class returned %v", err)
	}
}

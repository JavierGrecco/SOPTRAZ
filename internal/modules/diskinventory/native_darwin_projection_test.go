//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func projectionMedia(id uint64, name, content string, whole bool, size uint64, parents ...uint64) darwinIOKitClassNode {
	return darwinIOKitClassNode{
		RegistryID: id,
		Class:      "IOMedia",
		IsMedia:    true,
		MediaProperties: darwinIOKitMediaProperties{
			BSDName: darwinIOKitStringField{Present: true, Valid: true, Value: name},
			Content: darwinIOKitStringField{Present: true, Valid: true, Value: content},
			Whole:   darwinIOKitBooleanField{Present: true, Valid: true, Value: whole},
			Size:    darwinIOKitNumberField{Present: true, Valid: true, Value: size},
		},
		ParentIDs: append([]uint64(nil), parents...),
	}
}

func validDarwinAPFSProjectionGraph() darwinIOKitClassGraph {
	return darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(10, "disk2s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30}},
		projectionMedia(30, "disk2", "GUID_partition_scheme", true, 2<<40, 40),
		{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		{RegistryID: 50, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
	}}
}

func TestProjectDarwinIOKitClassGraphPreservesStorageParentsAndBlocksPhysicalClaims(t *testing.T) {
	graph := validDarwinAPFSProjectionGraph()
	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk2s2")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 10 || len(projected) != 3 || edges != 2 {
		t.Fatalf("unexpected projection dimensions: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	if !reflect.DeepEqual(projected[10].ParentIDs, []uint64{20}) ||
		!reflect.DeepEqual(projected[20].ParentIDs, []uint64{30}) ||
		len(projected[30].ParentIDs) != 0 {
		t.Fatalf("storage ancestry was not preserved: %#v", projected)
	}
	for _, node := range projected {
		if node.PhysicalLeaf || node.IdentitySource != "" || node.IdentityValue != "" {
			t.Fatalf("structural projection promoted a provider or copied identity material: %#v", node)
		}
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), projected, rootID); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("projection without verified physical identity was accepted: %v", err)
	}
}

func TestProjectDarwinIOKitClassGraphKeepsEmbeddedNVMeOutOfPhysicalAncestry(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(10, "disk2s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30}},
		projectionMedia(30, "disk2", "GUID_partition_scheme", true, 2<<40, 40),
		{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		{RegistryID: 50, Class: "IOEmbeddedNVMeBlockDevice", IsBlockStorageDevice: true},
	}}
	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk2s2")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 10 || len(projected) != 3 || edges != 2 {
		t.Fatalf("embedded NVMe transport changed APFS projection dimensions: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	for _, transportID := range []uint64{40, 50} {
		if _, included := projected[transportID]; included {
			t.Fatalf("transport/provider node %d leaked into physical ancestry", transportID)
		}
	}
	for _, node := range projected {
		if node.PhysicalLeaf || node.IdentitySource != "" || node.IdentityValue != "" {
			t.Fatalf("structural projection made an unverified physical claim: %#v", node)
		}
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), projected, rootID); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("embedded NVMe provider without verified media identity was accepted: %v", err)
	}
}

func TestProjectDarwinIOKitClassGraphPreservesEveryRAIDMember(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(1, "disk8s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 2),
		{RegistryID: 2, Class: "AppleRAIDSet", ParentIDs: []uint64{3, 5}},
		projectionMedia(3, "disk8", "GUID_partition_scheme", true, 2<<40, 4),
		{RegistryID: 4, Class: "IOBlockStorageDriver", ParentIDs: []uint64{6}},
		{RegistryID: 6, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
		projectionMedia(5, "disk9", "GUID_partition_scheme", true, 2<<40, 7),
		{RegistryID: 7, Class: "IOBlockStorageDriver", ParentIDs: []uint64{8}},
		{RegistryID: 8, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
	}}
	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk8s2")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 1 || len(projected) != 4 || edges != 3 {
		t.Fatalf("RAID projection lost members: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	if !reflect.DeepEqual(projected[2].ParentIDs, []uint64{3, 5}) {
		t.Fatalf("RAID members were not both preserved: %#v", projected[2].ParentIDs)
	}
}

func TestProjectDarwinIOKitClassGraphRejectsUnknownOrMissingStorageEdges(t *testing.T) {
	tests := map[string]func(*darwinIOKitClassGraph){
		"unknown direct storage parent": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[1].ParentIDs = []uint64{60}
			graph.Nodes = append(graph.Nodes, darwinIOKitClassNode{RegistryID: 60, Class: "UnreviewedVirtualStorageProvider"})
		},
		"missing parent reference": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[1].ParentIDs = []uint64{999}
		},
		"duplicate parent edge": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[1].ParentIDs = []uint64{30, 30}
		},
		"duplicate registry id": func(graph *darwinIOKitClassGraph) {
			graph.Nodes = append(graph.Nodes, graph.Nodes[0])
		},
		"unknown provider for driver": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[3].ParentIDs = []uint64{60}
			graph.Nodes = append(graph.Nodes, darwinIOKitClassNode{RegistryID: 60, Class: "IOService"})
		},
		"root mismatch": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[0].MediaProperties.BSDName.Value = "disk99"
		},
		"invalid IOMedia property": func(graph *darwinIOKitClassGraph) {
			graph.Nodes[2].MediaProperties.Size.Valid = false
		},
		"cycle": func(graph *darwinIOKitClassGraph) {
			graph.CycleDetected = true
		},
	}
	for name, alter := range tests {
		t.Run(name, func(t *testing.T) {
			graph := validDarwinAPFSProjectionGraph()
			alter(&graph)
			if _, _, _, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk2s2"); !errors.Is(err, errDarwinTopologyIncomplete) {
				t.Fatalf("unsafe/incomplete graph was accepted: %v", err)
			}
		})
	}
}

func TestProjectDarwinIOKitClassGraphHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := projectDarwinIOKitClassGraph(ctx, validDarwinAPFSProjectionGraph(), "disk2s2"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled projection returned %v", err)
	}
}

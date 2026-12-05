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
	// AppleRAIDSet is itself an AppleRAIDMember. The aggregate IOMedia
	// attaches to the set; the set attaches to each member service; each
	// member service is attached to its backing IOMedia provider.
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(1, "disk8s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 2),
		{RegistryID: 2, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{3, 5}},
		{RegistryID: 3, Class: "AppleRAIDMember", ParentIDs: []uint64{4}},
		projectionMedia(4, "disk8", "GUID_partition_scheme", true, 2<<40, 6),
		{RegistryID: 6, Class: "IOBlockStorageDriver", ParentIDs: []uint64{7}},
		{RegistryID: 7, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
		{RegistryID: 5, Class: "AppleRAIDMember", ParentIDs: []uint64{8}},
		projectionMedia(8, "disk9", "GUID_partition_scheme", true, 2<<40, 9),
		{RegistryID: 9, Class: "IOBlockStorageDriver", ParentIDs: []uint64{10}},
		{RegistryID: 10, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
	}}
	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk8s2")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 1 || len(projected) != 6 || edges != 5 {
		t.Fatalf("RAID projection lost member layers: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	if !reflect.DeepEqual(projected[2].ParentIDs, []uint64{3, 5}) {
		t.Fatalf("RAID set members were not both preserved: %#v", projected[2].ParentIDs)
	}
	if !reflect.DeepEqual(projected[3].ParentIDs, []uint64{4}) ||
		!reflect.DeepEqual(projected[5].ParentIDs, []uint64{8}) {
		t.Fatalf("RAID member-to-media provider edges were not preserved: first=%#v second=%#v",
			projected[3].ParentIDs, projected[5].ParentIDs)
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), projected, rootID); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("unverified RAID backing was promoted to physical media: %v", err)
	}
}

func TestProjectDarwinIOKitClassGraphPreservesStackedRAIDSets(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(1, "disk12", darwinAPFSPhysicalStoreContent, true, 4<<40, 2),
		{RegistryID: 2, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{3}},
		{RegistryID: 3, Class: "AppleRAIDMirrorSet", ParentIDs: []uint64{4, 6}},
		{RegistryID: 4, Class: "AppleRAIDMember", ParentIDs: []uint64{5}},
		projectionMedia(5, "disk2", "GUID_partition_scheme", true, 2<<40, 8),
		{RegistryID: 8, Class: "IOBlockStorageDriver", ParentIDs: []uint64{9}},
		{RegistryID: 9, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
		{RegistryID: 6, Class: "AppleRAIDMember", ParentIDs: []uint64{7}},
		projectionMedia(7, "disk3", "GUID_partition_scheme", true, 2<<40, 10),
		{RegistryID: 10, Class: "IOBlockStorageDriver", ParentIDs: []uint64{11}},
		{RegistryID: 11, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
	}}
	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk12")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 1 || len(projected) != 7 || edges != 6 {
		t.Fatalf("stacked RAID graph was not preserved: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	if !reflect.DeepEqual(projected[2].ParentIDs, []uint64{3}) ||
		!reflect.DeepEqual(projected[3].ParentIDs, []uint64{4, 6}) {
		t.Fatalf("stacked RAID parent chain was lost: upper=%#v lower=%#v",
			projected[2].ParentIDs, projected[3].ParentIDs)
	}
}

func TestProjectDarwinIOKitClassGraphPreservesAppleLVMLogicalVolumeBacking(t *testing.T) {
	lvmVolume := projectionMedia(1, "disk8s2", darwinAPFSPhysicalStoreContent, true, 4<<40, 2)
	lvmVolume.Class = "AppleLVMVolume"
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		lvmVolume,
		{RegistryID: 2, Class: "AppleLVMGroup", ParentIDs: []uint64{3, 5}},
		{RegistryID: 3, Class: "AppleRAIDMember", ParentIDs: []uint64{4}},
		projectionMedia(4, "disk2", "GUID_partition_scheme", true, 2<<40, 6),
		{RegistryID: 6, Class: "IOBlockStorageDriver", ParentIDs: []uint64{7}},
		{RegistryID: 7, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
		{RegistryID: 5, Class: "AppleRAIDMember", ParentIDs: []uint64{8}},
		projectionMedia(8, "disk3", "GUID_partition_scheme", true, 2<<40, 9),
		{RegistryID: 9, Class: "IOBlockStorageDriver", ParentIDs: []uint64{10}},
		{RegistryID: 10, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true},
	}}

	projected, rootID, edges, err := projectDarwinIOKitClassGraph(context.Background(), graph, "disk8s2")
	if err != nil {
		t.Fatal(err)
	}
	if rootID != 1 || len(projected) != 6 || edges != 5 {
		t.Fatalf("AppleLVMVolume projection lost backing nodes: root=%d nodes=%d edges=%d", rootID, len(projected), edges)
	}
	root := projected[rootID]
	if root.Class != "AppleLVMVolume" || !root.IsMedia || !root.Whole ||
		!reflect.DeepEqual(root.ParentIDs, []uint64{2}) {
		t.Fatalf("AppleLVMVolume IOMedia identity/parent edge was not preserved: %#v", root)
	}
	if !reflect.DeepEqual(projected[2].ParentIDs, []uint64{3, 5}) {
		t.Fatalf("AppleLVMGroup did not preserve every member: %#v", projected[2].ParentIDs)
	}
	for _, id := range []uint64{1, 2, 3, 4, 5, 8} {
		node := projected[id]
		if node.PhysicalLeaf || node.IdentitySource != "" || node.IdentityValue != "" {
			t.Fatalf("LVM/RAID structural projection promoted node %d: %#v", id, node)
		}
	}
	if _, err := resolveDarwinRegistryGraph(context.Background(), projected, rootID); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("LVM logical volume without independently verified physical leaves was accepted: %v", err)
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

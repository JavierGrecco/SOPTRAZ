//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func darwinATAProviderNode(id uint64, interconnect, location string) darwinIOKitClassNode {
	return darwinIOKitClassNode{
		RegistryID:           id,
		Class:                "IOAHCIBlockStorageDevice",
		IsBlockStorageDevice: true,
		StorageCharacteristics: darwinIOKitStorageCharacteristics{
			Protocol: darwinIOKitProtocolCharacteristics{
				Present:      true,
				IsDictionary: true,
				PhysicalInterconnect: darwinIOKitStringField{
					Present: true, Valid: true, Value: interconnect,
				},
				PhysicalInterconnectLocation: darwinIOKitStringField{
					Present: true, Valid: true, Value: location,
				},
			},
		},
	}
}

func darwinSingleATAStoreGraph(interconnect, location string) darwinIOKitClassGraph {
	return darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(10, "disk2s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30}},
		projectionMedia(30, "disk2", "GUID_partition_scheme", true, 2<<40, 40),
		{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		darwinATAProviderNode(50, interconnect, location),
	}}
}

func TestDiscoverDarwinATAIdentifyTargetsResolvesWholeDiskBehindAPFSPartition(t *testing.T) {
	targets, err := discoverDarwinATAIdentifyTargets(
		context.Background(), darwinSingleATAStoreGraph("SATA", "Internal"), "disk2s2",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []darwinATAIdentifyTarget{{
		MediaRegistryID: 30, DriverRegistryID: 40, ProviderRegistryID: 50,
		BSDName: "disk2", CapacityBytes: 2 << 40,
	}}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("ATA IDENTIFY targets = %#v, want %#v", targets, want)
	}
}

func TestDiscoverDarwinATAIdentifyTargetsPreservesEveryRAIDMember(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		projectionMedia(1, "disk8s2", darwinAPFSPhysicalStoreContent, false, 1<<40, 2),
		{RegistryID: 2, Class: "AppleRAIDSet", ParentIDs: []uint64{3, 6}},
		projectionMedia(3, "disk8", "GUID_partition_scheme", true, 2<<40, 4),
		{RegistryID: 4, Class: "IOBlockStorageDriver", ParentIDs: []uint64{5}},
		darwinATAProviderNode(5, "SATA", "Internal"),
		projectionMedia(6, "disk9", "GUID_partition_scheme", true, 2<<40, 7),
		{RegistryID: 7, Class: "IOBlockStorageDriver", ParentIDs: []uint64{8}},
		darwinATAProviderNode(8, "ATA", "External"),
	}}
	targets, err := discoverDarwinATAIdentifyTargets(context.Background(), graph, "disk8s2")
	if err != nil {
		t.Fatal(err)
	}
	want := []darwinATAIdentifyTarget{
		{MediaRegistryID: 3, DriverRegistryID: 4, ProviderRegistryID: 5, BSDName: "disk8", CapacityBytes: 2 << 40},
		{MediaRegistryID: 6, DriverRegistryID: 7, ProviderRegistryID: 8, BSDName: "disk9", CapacityBytes: 2 << 40},
	}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("RAID ATA targets = %#v, want %#v", targets, want)
	}
}

func TestDiscoverDarwinATAIdentifyTargetsRejectsVirtualAndUnsupportedTransports(t *testing.T) {
	for _, test := range []struct {
		name         string
		interconnect string
		location     string
	}{
		{name: "virtual interface", interconnect: "Virtual Interface", location: "File"},
		{name: "USB bridge", interconnect: "USB", location: "External"},
		{name: "PCI Express NVMe", interconnect: "PCI-Express", location: "Internal"},
		{name: "unknown location", interconnect: "SATA", location: "Virtual"},
		{name: "empty location", interconnect: "SATA", location: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			graph := darwinSingleATAStoreGraph(test.interconnect, test.location)
			if test.location == "" {
				graph.Nodes[4].StorageCharacteristics.Protocol.PhysicalInterconnectLocation.Valid = false
			}
			targets, err := discoverDarwinATAIdentifyTargets(context.Background(), graph, "disk2s2")
			if err != nil {
				t.Fatal(err)
			}
			if len(targets) != 0 {
				t.Fatalf("unsupported/virtual provider yielded targets: %#v", targets)
			}
		})
	}
}

func TestDiscoverDarwinATAIdentifyTargetsRejectsAmbiguousDriverParents(t *testing.T) {
	graph := darwinSingleATAStoreGraph("SATA", "Internal")
	graph.Nodes[2].ParentIDs = []uint64{40, 60}
	graph.Nodes = append(graph.Nodes,
		darwinIOKitClassNode{RegistryID: 60, Class: "IOBlockStorageDriver", ParentIDs: []uint64{70}},
		darwinATAProviderNode(70, "SATA", "Internal"),
	)
	if _, err := discoverDarwinATAIdentifyTargets(context.Background(), graph, "disk2s2"); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("ambiguous whole-media ancestry was accepted: %v", err)
	}
}

func TestDiscoverDarwinATAIdentifyTargetsDoesNotTreatPartitionsAsWholeDisks(t *testing.T) {
	graph := darwinSingleATAStoreGraph("SATA", "Internal")
	graph.Nodes[2].MediaProperties.Whole.Value = false
	graph.Nodes[2].MediaProperties.BSDName.Value = "disk2s1"
	targets, err := discoverDarwinATAIdentifyTargets(context.Background(), graph, "disk2s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 0 {
		t.Fatalf("partition slice was accepted as a whole-disk IDENTIFY target: %#v", targets)
	}
}

func TestDiscoverDarwinATAIdentifyTargetsRejectsDuplicateWholeDiskBSDName(t *testing.T) {
	graph := darwinSingleATAStoreGraph("SATA", "Internal")
	graph.Nodes = append(graph.Nodes,
		projectionMedia(60, "disk2", "GUID_partition_scheme", true, 1<<40, 70),
		darwinIOKitClassNode{RegistryID: 70, Class: "IOBlockStorageDriver", ParentIDs: []uint64{80}},
		darwinATAProviderNode(80, "SATA", "External"),
	)
	if _, err := discoverDarwinATAIdentifyTargets(context.Background(), graph, "disk2s2"); !errors.Is(err, errDarwinTopologyIncomplete) {
		t.Fatalf("duplicate whole-disk BSD name was accepted: %v", err)
	}
}

func TestDiscoverDarwinATAIdentifyTargetsHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := discoverDarwinATAIdentifyTargets(ctx, darwinSingleATAStoreGraph("SATA", "Internal"), "disk2s2"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ATA target discovery returned %v", err)
	}
}

func TestIsDarwinWholeDiskBSDName(t *testing.T) {
	for name, want := range map[string]bool{
		"disk0": true, "disk12": true, "disk0s1": false,
		"disk12s2": false, "rdisk0": false, "disk": false, "/dev/disk0": false,
	} {
		if got := isDarwinWholeDiskBSDName(name); got != want {
			t.Errorf("isDarwinWholeDiskBSDName(%q) = %t, want %t", name, got, want)
		}
	}
}

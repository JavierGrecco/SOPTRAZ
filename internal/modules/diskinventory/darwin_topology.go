package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

const (
	maxDarwinRegistryNodes = 256
	maxDarwinRegistryDepth = 32
	maxDarwinPhysicalMedia = 32
)

var errDarwinTopologyIncomplete = errors.New("macOS storage registry topology incomplete")

// darwinRegistryNode is a bounded, read-only projection of the relevant
// IORegistry storage graph. The native collector must set PhysicalLeaf only
// for a whole IOMedia backed by a verified physical transport device; RAID,
// APFS synthetic media and virtual providers must never set it.
type darwinRegistryNode struct {
	ID             uint64
	Class          string
	IsMedia        bool
	BSDName        string
	Whole          bool
	PhysicalLeaf   bool
	IdentitySource string
	IdentityValue  string
	Vendor         string
	Model          string
	CapacityBytes  uint64
	ParentIDs      []uint64
}

type darwinTopologyResult struct {
	PhysicalMedia           []PhysicalDevice
	SourceWholePhysicalDisk bool
}

// resolveDarwinRegistryGraph resolves every storage parent path from a BSD
// media object to all physical leaves. It never assumes that Whole=true alone
// means physical: an APFS container reference and RAID set may also expose
// whole/synthetic media. The collector passes every storage parent, including
// all parents of an APFS container scheme.
func resolveDarwinRegistryGraph(ctx context.Context, graph map[uint64]darwinRegistryNode, startID uint64) (darwinTopologyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return darwinTopologyResult{}, err
	}
	if len(graph) == 0 || len(graph) > maxDarwinRegistryNodes {
		return darwinTopologyResult{}, errDarwinTopologyIncomplete
	}
	start, exists := graph[startID]
	if !exists || start.ID != startID || !start.IsMedia || start.BSDName == "" || !supportedDarwinStorageNode(start) {
		return darwinTopologyResult{}, errDarwinTopologyIncomplete
	}

	leaves, err := resolveDarwinRegistryNode(ctx, graph, startID, make(map[uint64]bool), 0)
	if err != nil {
		return darwinTopologyResult{}, err
	}
	leaves = deduplicateDarwinPhysicalMedia(leaves)
	if len(leaves) == 0 || len(leaves) > maxDarwinPhysicalMedia {
		return darwinTopologyResult{}, errDarwinTopologyIncomplete
	}
	_, identitiesComplete := stableIdentities(leaves)
	if !identitiesComplete {
		return darwinTopologyResult{}, errDarwinTopologyIncomplete
	}
	wholePhysical := start.Whole && start.PhysicalLeaf && len(leaves) == 1 &&
		leaves[0].DeviceInstanceID == darwinRegistryInstanceID(start.ID)
	return darwinTopologyResult{
		PhysicalMedia:           leaves,
		SourceWholePhysicalDisk: wholePhysical,
	}, nil
}

func supportedDarwinStorageNode(node darwinRegistryNode) bool {
	if node.Class == "" {
		return false
	}
	if node.IsMedia {
		return true
	}
	switch node.Class {
	case "AppleAPFSContainerScheme", "AppleAPFSContainer", "AppleRAIDMember",
		"AppleRAIDSet", "AppleRAIDConcatSet", "AppleRAIDMirrorSet", "AppleRAIDStripeSet",
		"AppleLVMGroup", "IOPartitionScheme", "ApplePartitionScheme":
		return true
	default:
		return false
	}
}

func resolveDarwinRegistryNode(ctx context.Context, graph map[uint64]darwinRegistryNode, nodeID uint64, visiting map[uint64]bool, depth int) ([]PhysicalDevice, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if depth > maxDarwinRegistryDepth || len(visiting) > maxDarwinRegistryDepth {
		return nil, errDarwinTopologyIncomplete
	}
	if visiting[nodeID] {
		return nil, errDarwinTopologyIncomplete
	}
	node, exists := graph[nodeID]
	if !exists || node.ID != nodeID || !supportedDarwinStorageNode(node) {
		return nil, errDarwinTopologyIncomplete
	}
	visiting[nodeID] = true
	defer delete(visiting, nodeID)

	if node.PhysicalLeaf {
		if !node.IsMedia || !node.Whole || node.BSDName == "" || node.CapacityBytes == 0 {
			return nil, errDarwinTopologyIncomplete
		}
		fingerprint, ok := fingerprintPhysicalIdentity(node.IdentitySource, node.IdentityValue, node.Vendor, node.Model)
		if !ok {
			return nil, errDarwinTopologyIncomplete
		}
		return []PhysicalDevice{{
			Name: node.BSDName, DeviceInstanceID: darwinRegistryInstanceID(node.ID),
			StableID: fingerprint, IdentitySource: node.IdentitySource, CapacityBytes: node.CapacityBytes,
		}}, nil
	}
	if len(node.ParentIDs) == 0 {
		return nil, errDarwinTopologyIncomplete
	}

	parents := append([]uint64(nil), node.ParentIDs...)
	sort.Slice(parents, func(i, j int) bool { return parents[i] < parents[j] })
	for index, parentID := range parents {
		if parentID == 0 || index > 0 && parents[index-1] == parentID {
			return nil, errDarwinTopologyIncomplete
		}
	}

	result := make([]PhysicalDevice, 0, len(parents))
	for _, parentID := range parents {
		leaves, err := resolveDarwinRegistryNode(ctx, graph, parentID, visiting, depth+1)
		if err != nil {
			return nil, err
		}
		result = append(result, leaves...)
		if len(result) > maxDarwinPhysicalMedia {
			return nil, errDarwinTopologyIncomplete
		}
	}
	return result, nil
}

func darwinRegistryInstanceID(registryID uint64) string {
	return fmt.Sprintf("darwin:iomedia:%016x", registryID)
}

func deduplicateDarwinPhysicalMedia(devices []PhysicalDevice) []PhysicalDevice {
	seen := make(map[string]struct{}, len(devices))
	result := make([]PhysicalDevice, 0, len(devices))
	for _, device := range devices {
		key := physicalDeviceInstanceID(device) + "\x00" + device.StableID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, device)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].StableID == result[j].StableID {
			return result[i].DeviceInstanceID < result[j].DeviceInstanceID
		}
		return result[i].StableID < result[j].StableID
	})
	return result
}

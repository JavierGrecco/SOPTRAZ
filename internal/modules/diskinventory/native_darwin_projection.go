//go:build darwin

package diskinventory

import (
	"context"
	"sort"
	"strings"
)

func isDarwinProjectionStorageClass(class string) bool {
	switch class {
	case "AppleAPFSContainerScheme", "AppleAPFSContainer", "AppleAPFSVolume",
		"AppleRAIDMember", "AppleRAIDSet", "AppleRAIDConcatSet", "AppleRAIDMirrorSet",
		"AppleRAIDStripeSet", "AppleLVMGroup",
		"IOPartitionScheme", "IOGUIDPartitionScheme", "ApplePartitionScheme":
		return true
	default:
		return false
	}
}

// projectDarwinIOKitClassGraph converts the captured IOService graph into the
// smaller storage-only graph consumed by the portable topology resolver.
//
// It preserves every IOMedia/APFS/RAID/partition edge. The IOBlockStorageDriver
// and IOBlockStorageDevice branches are checked separately and deliberately
// excluded from storage ancestry: a provider is not proof of a physical disk.
// This function never sets PhysicalLeaf or copies raw identity material.
func projectDarwinIOKitClassGraph(
	ctx context.Context,
	graph darwinIOKitClassGraph,
	rootBSDName string,
) (map[uint64]darwinRegistryNode, uint64, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	if !validDarwinBSDName(rootBSDName) || len(graph.Nodes) == 0 ||
		len(graph.Nodes) > maxDarwinRegistryNodes || graph.CycleDetected {
		return nil, 0, 0, errDarwinTopologyIncomplete
	}

	observed := make(map[uint64]darwinIOKitClassNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		if node.RegistryID == 0 || node.Class == "" || node.IsMedia && node.IsBlockStorageDevice {
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
		if _, duplicate := observed[node.RegistryID]; duplicate {
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
		observed[node.RegistryID] = node
	}

	projected := make(map[uint64]darwinRegistryNode, len(graph.Nodes))
	var rootID uint64
	rootMatches := 0
	for _, node := range graph.Nodes {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		if !node.IsMedia && !isDarwinProjectionStorageClass(node.Class) {
			continue
		}

		projectedNode := darwinRegistryNode{
			ID:      node.RegistryID,
			Class:   node.Class,
			IsMedia: node.IsMedia,
		}
		if node.IsMedia {
			props := node.MediaProperties
			if props.BSDName.Present {
				if !props.BSDName.Valid || !validDarwinBSDName(strings.TrimSpace(props.BSDName.Value)) {
					return nil, 0, 0, errDarwinTopologyIncomplete
				}
				projectedNode.BSDName = strings.TrimSpace(props.BSDName.Value)
			}
			if props.Content.Present && (!props.Content.Valid || strings.TrimSpace(props.Content.Value) == "") {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			if props.Whole.Present && !props.Whole.Valid {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			if props.Size.Present && !props.Size.Valid {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			projectedNode.Whole = props.Whole.Present && props.Whole.Valid && props.Whole.Value
			if props.Size.Present && props.Size.Valid {
				projectedNode.CapacityBytes = props.Size.Value
			}
			if strings.EqualFold(projectedNode.BSDName, rootBSDName) {
				rootID = node.RegistryID
				rootMatches++
			}
		}
		projected[node.RegistryID] = projectedNode
	}
	if rootMatches != 1 || rootID == 0 {
		return nil, 0, 0, errDarwinTopologyIncomplete
	}

	edgeCount := 0
	for _, source := range graph.Nodes {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		projectedNode, isProjected := projected[source.RegistryID]
		if !isProjected {
			continue
		}

		seenParents := make(map[uint64]struct{}, len(source.ParentIDs))
		for _, parentID := range source.ParentIDs {
			if parentID == 0 {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			if _, duplicate := seenParents[parentID]; duplicate {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			seenParents[parentID] = struct{}{}

			parent, exists := observed[parentID]
			if !exists {
				return nil, 0, 0, errDarwinTopologyIncomplete
			}
			if _, storageParent := projected[parentID]; storageParent {
				projectedNode.ParentIDs = append(projectedNode.ParentIDs, parentID)
				edgeCount++
				continue
			}

			// These are transport/provider edges, not storage ancestry. They
			// may be ignored only when they are direct parents of IOMedia.
			if source.IsMedia && (parent.Class == "IOBlockStorageDriver" || parent.IsBlockStorageDevice) {
				continue
			}
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
		if !source.IsMedia && len(projectedNode.ParentIDs) == 0 {
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
		sort.Slice(projectedNode.ParentIDs, func(i, j int) bool {
			return projectedNode.ParentIDs[i] < projectedNode.ParentIDs[j]
		})
		projected[source.RegistryID] = projectedNode
	}

	// A storage graph is incomplete if any generic block driver in the
	// captured tree cannot be tied to exactly one nearest block provider.
	for _, node := range graph.Nodes {
		if node.Class != "IOBlockStorageDriver" {
			continue
		}
		if _, err := nearestDarwinIOKitBlockStorageProvider(graph, node.RegistryID); err != nil {
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
	}

	// Every projected node must be reachable from the selected Store. This
	// prevents detached or unaccounted media branches from entering the result.
	visited := make(map[uint64]bool, len(projected))
	stack := []uint64{rootID}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		last := len(stack) - 1
		nodeID := stack[last]
		stack = stack[:last]
		if visited[nodeID] {
			continue
		}
		node, exists := projected[nodeID]
		if !exists {
			return nil, 0, 0, errDarwinTopologyIncomplete
		}
		visited[nodeID] = true
		stack = append(stack, node.ParentIDs...)
	}
	if len(visited) != len(projected) {
		return nil, 0, 0, errDarwinTopologyIncomplete
	}

	return projected, rootID, edgeCount, nil
}

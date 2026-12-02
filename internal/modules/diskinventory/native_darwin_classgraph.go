//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// darwinIOKitClassNode is an observational snapshot of one IOService-plane
// registry object. Registry IDs are boot-local instance handles, not hardware
// identities. The graph is not fed to the physical-media resolver until each
// provider class and its identity semantics have been reviewed.
type darwinIOKitClassNode struct {
	RegistryID              uint64
	Class                   string
	ParentIDs               []uint64
	IsBlockStorageDevice    bool
	StorageCharacteristics  darwinIOKitStorageCharacteristics
}

type darwinIOKitClassGraph struct {
	Nodes         []darwinIOKitClassNode
	CycleDetected bool
}

type darwinIOKitClassGraphReader interface {
	registryID(uint32) (uint64, error)
	ClassName(uint32) (string, error)
	ConformsTo(uint32, string) (bool, error)
	StorageCharacteristics(uint32) (darwinIOKitStorageCharacteristics, error)
	Parents(context.Context, uint32) ([]uint32, error)
	Release(uint32) error
}

// collectDarwinIOKitClassGraph walks every parent branch from a Store's
// IOMedia object. All returned parent references are released exactly once;
// the root handle remains owned by its caller. Shared parents are represented
// once with multiple incoming edges, while cycles are explicitly reported.
// Limits are shared with the pure topology resolver.
func collectDarwinIOKitClassGraph(
	ctx context.Context,
	reader darwinIOKitClassGraphReader,
	root uint32,
) (graph darwinIOKitClassGraph, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if reader == nil || root == 0 {
		return darwinIOKitClassGraph{}, errors.New("IOKit class graph reader or root is invalid")
	}
	if err := ctx.Err(); err != nil {
		return darwinIOKitClassGraph{}, err
	}

	nodes := make(map[uint64]*darwinIOKitClassNode, 16)
	visited := make(map[uint64]bool, 16)
	active := make(map[uint64]bool, 16)
	edgeCount := 0

	var visit func(uint32, int, bool) (uint64, error)
	visit = func(entry uint32, depth int, owned bool) (nodeID uint64, visitErr error) {
		if owned {
			defer func() {
				if releaseErr := reader.Release(entry); releaseErr != nil {
					releaseErr = fmt.Errorf("could not release IOKit parent reference %d: %w", entry, releaseErr)
					visitErr = errors.Join(visitErr, releaseErr)
				}
			}()
		}
		if contextErr := ctx.Err(); contextErr != nil {
			return 0, contextErr
		}
		if entry == 0 || depth > maxDarwinRegistryDepth {
			return 0, errDarwinTopologyIncomplete
		}

		nodeID, visitErr = reader.registryID(entry)
		if visitErr != nil || nodeID == 0 {
			if visitErr != nil {
				return 0, visitErr
			}
			return 0, errDarwinTopologyIncomplete
		}
		if active[nodeID] {
			graph.CycleDetected = true
			return nodeID, nil
		}
		if visited[nodeID] {
			return nodeID, nil
		}
		if len(nodes) >= maxDarwinRegistryNodes {
			return 0, errDarwinTopologyIncomplete
		}

		className, classErr := reader.ClassName(entry)
		if classErr != nil || className == "" {
			if classErr != nil {
				return 0, classErr
			}
			return 0, errDarwinTopologyIncomplete
		}
		isBlockStorageDevice, conformsErr := reader.ConformsTo(entry, "IOBlockStorageDevice")
		if conformsErr != nil {
			return 0, conformsErr
		}
		var characteristics darwinIOKitStorageCharacteristics
		if isBlockStorageDevice {
			characteristics, conformsErr = reader.StorageCharacteristics(entry)
			if conformsErr != nil {
				return 0, conformsErr
			}
		}

		node := &darwinIOKitClassNode{
			RegistryID: nodeID, Class: className,
			IsBlockStorageDevice: isBlockStorageDevice,
			StorageCharacteristics: characteristics,
		}
		nodes[nodeID] = node
		visited[nodeID] = true
		active[nodeID] = true
		defer delete(active, nodeID)

		parents, parentsErr := reader.Parents(ctx, entry)
		if parentsErr != nil {
			return 0, parentsErr
		}
		if len(parents) > maxDarwinRegistryEdges-edgeCount {
			cleanupErr := releaseDarwinIOKitClassGraphHandles(reader, parents)
			if cleanupErr != nil {
				return 0, errors.Join(errDarwinTopologyIncomplete, fmt.Errorf("parent reference cleanup failed: %w", cleanupErr))
			}
			return 0, errDarwinTopologyIncomplete
		}

		for index, parent := range parents {
			if contextErr := ctx.Err(); contextErr != nil {
				cleanupErr := releaseDarwinIOKitClassGraphHandles(reader, parents[index:])
				if cleanupErr != nil {
					return 0, errors.Join(contextErr, fmt.Errorf("parent reference cleanup failed: %w", cleanupErr))
				}
				return 0, contextErr
			}
			if edgeCount >= maxDarwinRegistryEdges {
				cleanupErr := releaseDarwinIOKitClassGraphHandles(reader, parents[index:])
				if cleanupErr != nil {
					return 0, errors.Join(errDarwinTopologyIncomplete, fmt.Errorf("parent reference cleanup failed: %w", cleanupErr))
				}
				return 0, errDarwinTopologyIncomplete
			}
			edgeCount++
			parentID, parentErr := visit(parent, depth+1, true)
			if parentErr != nil {
				cleanupErr := releaseDarwinIOKitClassGraphHandles(reader, parents[index+1:])
				if cleanupErr != nil {
					return 0, errors.Join(parentErr, fmt.Errorf("parent reference cleanup failed: %w", cleanupErr))
				}
				return 0, parentErr
			}
			node.ParentIDs = append(node.ParentIDs, parentID)
		}
		sort.Slice(node.ParentIDs, func(i, j int) bool {
			return node.ParentIDs[i] < node.ParentIDs[j]
		})
		return nodeID, nil
	}

	if _, err := visit(root, 0, false); err != nil {
		return darwinIOKitClassGraph{}, err
	}
	graph.Nodes = make([]darwinIOKitClassNode, 0, len(nodes))
	for _, node := range nodes {
		graph.Nodes = append(graph.Nodes, *node)
	}
	sort.Slice(graph.Nodes, func(i, j int) bool {
		return graph.Nodes[i].RegistryID < graph.Nodes[j].RegistryID
	})
	return graph, nil
}

func releaseDarwinIOKitClassGraphHandles(reader darwinIOKitClassGraphReader, handles []uint32) error {
	var releaseErrors []error
	for index := len(handles) - 1; index >= 0; index-- {
		if releaseErr := reader.Release(handles[index]); releaseErr != nil {
			releaseErrors = append(releaseErrors, fmt.Errorf("could not release IOKit parent reference %d: %w", handles[index], releaseErr))
		}
	}
	return errors.Join(releaseErrors...)
}

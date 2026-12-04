//go:build darwin

package diskinventory

import (
	"context"
	"sort"
	"strings"
)

type darwinATAIdentifyTarget struct {
	MediaRegistryID    uint64
	DriverRegistryID   uint64
	ProviderRegistryID uint64
	BSDName            string
	CapacityBytes      uint64
}

// isDarwinWholeDiskBSDName rejects partition slices and raw-device aliases.
// The name is only a temporary selector for a later read-only IOKit request.
func isDarwinWholeDiskBSDName(name string) bool {
	if len(name) < 5 || !strings.HasPrefix(name, "disk") {
		return false
	}
	for _, digit := range name[4:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

// discoverDarwinATAIdentifyTargets selects whole-media entries whose
// IOBlockStorageDriver has one unique provider reporting an ATA/SATA
// interconnect and an Internal/External location. It does not issue IDENTIFY,
// assign a stable identity, or mark a media node as PhysicalLeaf.
func discoverDarwinATAIdentifyTargets(
	ctx context.Context,
	graph darwinIOKitClassGraph,
	rootBSDName string,
) ([]darwinATAIdentifyTarget, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	projected, _, _, err := projectDarwinIOKitClassGraph(ctx, graph, rootBSDName)
	if err != nil {
		return nil, err
	}

	observed := make(map[uint64]darwinIOKitClassNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node.RegistryID == 0 {
			return nil, errDarwinTopologyIncomplete
		}
		if _, duplicate := observed[node.RegistryID]; duplicate {
			return nil, errDarwinTopologyIncomplete
		}
		observed[node.RegistryID] = node
	}

	mediaIDs := make([]uint64, 0, len(projected))
	for id, node := range projected {
		if node.IsMedia && node.Whole && node.CapacityBytes > 0 &&
			isDarwinWholeDiskBSDName(node.BSDName) {
			mediaIDs = append(mediaIDs, id)
		}
	}
	sort.Slice(mediaIDs, func(i, j int) bool { return mediaIDs[i] < mediaIDs[j] })

	targets := make([]darwinATAIdentifyTarget, 0, len(mediaIDs))
	seenBSDNames := make(map[string]uint64, len(mediaIDs))
	for _, mediaID := range mediaIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		media := observed[mediaID]
		mediaProjection := projected[mediaID]
		if !media.IsMedia || media.Class != "IOMedia" {
			return nil, errDarwinTopologyIncomplete
		}

		var driverID uint64
		for _, parentID := range media.ParentIDs {
			parent, exists := observed[parentID]
			if !exists {
				return nil, errDarwinTopologyIncomplete
			}
			if parent.Class != "IOBlockStorageDriver" {
				continue
			}
			if driverID != 0 {
				return nil, errDarwinTopologyIncomplete
			}
			driverID = parentID
		}
		if driverID == 0 {
			continue
		}

		provider, providerErr := nearestDarwinIOKitBlockStorageProvider(graph, driverID)
		if providerErr != nil {
			return nil, errDarwinTopologyIncomplete
		}
		if !provider.IsBlockStorageDevice || provider.IsMedia {
			return nil, errDarwinTopologyIncomplete
		}

		protocol := provider.StorageCharacteristics.Protocol
		if !protocol.Present || !protocol.IsDictionary ||
			!protocol.PhysicalInterconnect.Present || !protocol.PhysicalInterconnect.Valid ||
			!protocol.PhysicalInterconnectLocation.Present || !protocol.PhysicalInterconnectLocation.Valid {
			continue
		}
		interconnect := strings.ToUpper(strings.TrimSpace(protocol.PhysicalInterconnect.Value))
		if interconnect != "ATA" && interconnect != "SATA" {
			continue
		}
		location := strings.ToUpper(strings.TrimSpace(protocol.PhysicalInterconnectLocation.Value))
		if location != "INTERNAL" && location != "EXTERNAL" {
			continue
		}

		if previousID, duplicate := seenBSDNames[mediaProjection.BSDName]; duplicate && previousID != mediaID {
			return nil, errDarwinTopologyIncomplete
		}
		seenBSDNames[mediaProjection.BSDName] = mediaID
		targets = append(targets, darwinATAIdentifyTarget{
			MediaRegistryID:    mediaID,
			DriverRegistryID:   driverID,
			ProviderRegistryID: provider.RegistryID,
			BSDName:            mediaProjection.BSDName,
			CapacityBytes:      mediaProjection.CapacityBytes,
		})
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].BSDName == targets[j].BSDName {
			return targets[i].MediaRegistryID < targets[j].MediaRegistryID
		}
		return targets[i].BSDName < targets[j].BSDName
	})
	return targets, nil
}

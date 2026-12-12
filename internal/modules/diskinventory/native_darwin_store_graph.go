//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"strings"
)

// InspectAPFSStoreGraph captures a bounded, read-only IOKit graph and returns
// ATA candidates for the inventory caller to deduplicate across all APFS
// Physical Stores before any provider-pinned IDENTIFY read. It never promotes
// IOMedia or providers to verified physical disks.
func (darwinNativeRegistryInspector) InspectAPFSStoreGraph(
	ctx context.Context,
	storeBSDName string,
) (summary darwinAPFSStoreGraphSummary, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if !validDarwinBSDName(storeBSDName) {
		return summary, errors.New("invalid APFS Physical Store BSD name")
	}
	api, err := loadDarwinStorageAPI()
	if err != nil {
		return summary, err
	}
	session := api.sessionCreate(0)
	if session == 0 {
		return summary, errors.New("Disk Arbitration could not create a Physical Store inspection session")
	}
	defer api.cfRelease(session)

	media, err := api.mediaForBSDName(session, storeBSDName)
	if err != nil {
		return summary, err
	}
	isMedia, conformsErr := api.ConformsTo(media, "IOMedia")
	if conformsErr != nil || !isMedia {
		releaseErr := api.releaseObject(media)
		if conformsErr != nil {
			return summary, errors.Join(conformsErr, releaseErr)
		}
		return summary, errors.Join(errDarwinTopologyIncomplete, releaseErr)
	}
	rootID, idErr := api.registryID(media)
	if idErr != nil {
		return summary, errors.Join(idErr, api.releaseObject(media))
	}
	graph, graphErr := collectDarwinIOKitClassGraph(ctx, api, media)
	releaseErr := api.releaseObject(media)
	if graphErr != nil || releaseErr != nil {
		return summary, errors.Join(graphErr, releaseErr)
	}

	summary.NodeCount = len(graph.Nodes)
	aggregateEvidence := summarizeDarwinAggregateBackingEvidence(graph)
	summary.AppleRAIDSetCount = aggregateEvidence.AppleRAIDSetCount
	summary.AppleLVMGroupCount = aggregateEvidence.AppleLVMGroupCount
	summary.AppleLVMVolumeCount = aggregateEvidence.AppleLVMVolumeCount
	summary.RAIDRoster = aggregateEvidence.RAIDRoster
	summary.GraphComplete = len(graph.Nodes) > 0 && !graph.CycleDetected
	var rootFound bool
	for _, node := range graph.Nodes {
		if node.IsMedia {
			summary.MediaNodeCount++
		}
		if node.IsBlockStorageDevice {
			summary.ProviderCount++
		}
		if node.Class == "IOBlockStorageDriver" {
			summary.DriverCount++
			if _, providerErr := nearestDarwinIOKitBlockStorageProvider(graph, node.RegistryID); providerErr == nil {
				summary.ResolvedDriverCount++
			}
		}
		if node.RegistryID != rootID {
			continue
		}
		rootFound = node.IsMedia
		if !rootFound {
			continue
		}
		props := node.MediaProperties
		summary.RootMediaPropertiesValid =
			props.BSDName.Present && props.BSDName.Valid &&
				strings.EqualFold(strings.TrimSpace(props.BSDName.Value), storeBSDName) &&
				props.Content.Present && props.Content.Valid &&
				strings.EqualFold(strings.TrimSpace(props.Content.Value), darwinAPFSPhysicalStoreContent) &&
				props.Whole.Present && props.Whole.Valid &&
				props.Size.Present && props.Size.Valid && props.Size.Value > 0
	}
	summary.GraphComplete = summary.GraphComplete && rootFound
	summary.ProvidersResolved = summary.DriverCount > 0 && summary.ResolvedDriverCount == summary.DriverCount

	projected, _, projectedEdges, projectionErr := projectDarwinIOKitClassGraph(ctx, graph, storeBSDName)
	if projectionErr == nil {
		summary.StorageProjectionComplete = true
		summary.ProjectedNodeCount = len(projected)
		summary.ProjectedEdgeCount = projectedEdges
	}
	if targets, targetErr := discoverDarwinATAIdentifyTargets(ctx, graph, storeBSDName); targetErr == nil {
		summary.ATAIdentifyTargetDiscoveryComplete = true
		summary.ATAIdentifyTargetCount = len(targets)
		summary.ATAIdentifyTargets = targets
	} else if errors.Is(targetErr, context.Canceled) || errors.Is(targetErr, context.DeadlineExceeded) {
		return summary, targetErr
	}
	if targets, targetErr := discoverDarwinNVMeIdentifyTargets(ctx, graph, storeBSDName); targetErr == nil {
		summary.NVMeIdentifyTargetDiscoveryComplete = true
		summary.NVMeIdentifyTargetCount = len(targets)
		summary.NVMeIdentifyTargets = targets
	} else if errors.Is(targetErr, context.Canceled) || errors.Is(targetErr, context.DeadlineExceeded) {
		return summary, targetErr
	}
	summary.Complete = summary.GraphComplete && summary.RootMediaPropertiesValid &&
		summary.ProvidersResolved && summary.StorageProjectionComplete
	return summary, nil
}

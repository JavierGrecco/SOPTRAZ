//go:build darwin

package diskinventory

import (
	"context"
	"errors"
)

type darwinSourceMediaGraphInspector interface {
	InspectSourceMediaGraph(context.Context, string) (darwinSourceMediaGraphSummary, error)
}

type darwinMountedMediaGraphInspector interface {
	InspectMountedMediaGraph(context.Context, string) (darwinSourceMediaGraphSummary, error)
}

// InspectMountedMediaGraph reuses the bounded, read-only IOKit traversal and
// provider-pinned ATA observation for a mounted local block filesystem. It
// does not certify the graph as a complete physical inventory.
func (darwinNativeRegistryInspector) InspectMountedMediaGraph(
	ctx context.Context,
	mountedBSDName string,
) (darwinSourceMediaGraphSummary, error) {
	return (darwinNativeRegistryInspector{}).InspectSourceMediaGraph(ctx, mountedBSDName)
}

// darwinSourceMediaGraphSummary describes only the source IOMedia registry
// graph. Whole=true and an ATA endpoint are observations, not proof that the
// root is a physical disk or that its identity is stable.
type darwinSourceMediaGraphSummary struct {
	NodeCount                              int
	MediaNodeCount                         int
	DriverCount                            int
	ProviderCount                          int
	ResolvedDriverCount                    int
	AppleRAIDSetCount                      int
	AppleLVMGroupCount                     int
	AppleLVMVolumeCount                    int
	RAIDRoster                             darwinRAIDRosterSummary
	ProvidersResolved                      bool
	GraphComplete                          bool
	RootMediaPropertiesValid               bool
	RootWholeMedia                         bool
	RootCapacityBytes                      uint64
	StorageProjectionComplete              bool
	ProjectedNodeCount                     int
	ProjectedEdgeCount                     int
	ATAIdentifyTargetCount                 int
	ATAIdentifyTargetDiscoveryComplete     bool
	RootATAIdentifyCandidate               bool
	ATAIdentityCaptureAttempted            bool
	ATAIdentityCaptureComplete             bool
	ATAIdentityReadSucceededCount          int
	ATAIdentityReadFailedCount             int
	ATAIdentityMalformedCount              int
	ATAIdentityWWNAvailableCount           int
	ATAIdentityObservations                []darwinATAIdentityObservation `json:"-"`
	RootATAIdentityObservation             *darwinATAIdentityObservation  `json:"-"`
	NVMeIdentifyTargetCount                int
	NVMeIdentifyTargetDiscoveryComplete    bool
	NVMeControllerIdentityCaptureAttempted bool
	NVMeControllerIdentityCaptureComplete  bool
	NVMeControllerReadSucceededCount       int
	NVMeControllerReadFailedCount          int
	NVMeControllerMalformedCount           int
	NVMeControllerIdentityAvailableCount   int
	NVMeControllerIdentityObservations     []darwinNVMeControllerIdentityObservation `json:"-"`
	RootNVMeControllerIdentityObservation  *darwinNVMeControllerIdentityObservation  `json:"-"`
	Complete                               bool
}

// InspectSourceMediaGraph captures the bounded parent graph of a source BSD
// media name. It may issue provider-pinned, read-only ATA IDENTIFY and NVMe
// Identify Controller (NSID=0) requests. Only pseudonymized fingerprints and
// controller-scoped counts are retained internally; no namespace is inferred.
func (darwinNativeRegistryInspector) InspectSourceMediaGraph(
	ctx context.Context,
	sourceBSDName string,
) (summary darwinSourceMediaGraphSummary, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if !validDarwinBSDName(sourceBSDName) {
		return summary, errors.New("invalid source BSD media name")
	}
	api, err := loadDarwinStorageAPI()
	if err != nil {
		return summary, err
	}
	session := api.sessionCreate(0)
	if session == 0 {
		return summary, errors.New("Disk Arbitration could not create a source inspection session")
	}
	defer api.cfRelease(session)

	media, err := api.mediaForBSDName(session, sourceBSDName)
	if err != nil {
		return summary, err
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
	return summarizeDarwinSourceMediaGraph(
		ctx, graph, rootID, sourceBSDName,
		readDarwinATAIdentifyForProvider,
		readDarwinNVMeControllerIdentifyForProvider,
	)
}

func summarizeDarwinSourceMediaGraph(
	ctx context.Context,
	graph darwinIOKitClassGraph,
	rootRegistryID uint64,
	sourceBSDName string,
	read darwinATAIdentifyReadFunc,
	nvmeReaders ...darwinNVMeControllerIdentifyReadFunc,
) (darwinSourceMediaGraphSummary, error) {
	var summary darwinSourceMediaGraphSummary
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if rootRegistryID == 0 || !validDarwinBSDName(sourceBSDName) ||
		len(graph.Nodes) == 0 || len(graph.Nodes) > maxDarwinRegistryNodes {
		return summary, errDarwinTopologyIncomplete
	}

	summary.NodeCount = len(graph.Nodes)
	aggregateEvidence := summarizeDarwinAggregateBackingEvidence(graph)
	summary.AppleRAIDSetCount = aggregateEvidence.AppleRAIDSetCount
	summary.AppleLVMGroupCount = aggregateEvidence.AppleLVMGroupCount
	summary.AppleLVMVolumeCount = aggregateEvidence.AppleLVMVolumeCount
	summary.RAIDRoster = aggregateEvidence.RAIDRoster
	summary.GraphComplete = !graph.CycleDetected
	var rootFound bool
	for _, node := range graph.Nodes {
		if err := ctx.Err(); err != nil {
			return darwinSourceMediaGraphSummary{}, err
		}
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
		if node.RegistryID != rootRegistryID {
			continue
		}
		if rootFound || !node.IsMedia {
			return darwinSourceMediaGraphSummary{}, errDarwinTopologyIncomplete
		}
		rootFound = true
		properties := node.MediaProperties
		summary.RootMediaPropertiesValid =
			properties.BSDName.Present && properties.BSDName.Valid &&
				properties.BSDName.Value == sourceBSDName &&
				properties.Whole.Present && properties.Whole.Valid &&
				properties.Size.Present && properties.Size.Valid && properties.Size.Value > 0
		if summary.RootMediaPropertiesValid {
			summary.RootWholeMedia = properties.Whole.Value
			summary.RootCapacityBytes = properties.Size.Value
		}
	}
	summary.GraphComplete = summary.GraphComplete && rootFound
	summary.ProvidersResolved = summary.DriverCount > 0 && summary.ResolvedDriverCount == summary.DriverCount

	projected, _, edgeCount, projectionErr := projectDarwinIOKitClassGraph(ctx, graph, sourceBSDName)
	if projectionErr == nil {
		summary.StorageProjectionComplete = true
		summary.ProjectedNodeCount = len(projected)
		summary.ProjectedEdgeCount = edgeCount
	}
	targets, targetErr := discoverDarwinATAIdentifyTargets(ctx, graph, sourceBSDName)
	if targetErr == nil {
		summary.ATAIdentifyTargetDiscoveryComplete = true
		summary.ATAIdentifyTargetCount = len(targets)
		for _, target := range targets {
			if target.MediaRegistryID == rootRegistryID && target.BSDName == sourceBSDName {
				summary.RootATAIdentifyCandidate = true
				break
			}
		}
		if read != nil {
			identityCapture, captureErr := captureDarwinATAIdentityObservations(ctx, targets, read)
			if errors.Is(captureErr, context.Canceled) || errors.Is(captureErr, context.DeadlineExceeded) {
				return darwinSourceMediaGraphSummary{}, captureErr
			}
			if captureErr == nil {
				summary.ATAIdentityCaptureAttempted = len(targets) > 0
				summary.ATAIdentityCaptureComplete = identityCapture.CaptureComplete
				summary.ATAIdentityReadSucceededCount = identityCapture.ReadSucceededCount
				summary.ATAIdentityReadFailedCount = identityCapture.ReadFailedCount
				summary.ATAIdentityMalformedCount = identityCapture.MalformedCount
				summary.ATAIdentityWWNAvailableCount = identityCapture.WWNAvailableCount
				summary.ATAIdentityObservations = identityCapture.Observations
				for index := range summary.ATAIdentityObservations {
					observation := summary.ATAIdentityObservations[index]
					if observation.MediaRegistryID == rootRegistryID {
						rootObservation := observation
						summary.RootATAIdentityObservation = &rootObservation
						break
					}
				}
			}
		}
	} else if errors.Is(targetErr, context.Canceled) || errors.Is(targetErr, context.DeadlineExceeded) {
		return darwinSourceMediaGraphSummary{}, targetErr
	}

	nvmeTargets, nvmeTargetErr := discoverDarwinNVMeIdentifyTargets(ctx, graph, sourceBSDName)
	if nvmeTargetErr == nil {
		summary.NVMeIdentifyTargetDiscoveryComplete = true
		summary.NVMeIdentifyTargetCount = len(nvmeTargets)
		if len(nvmeReaders) > 0 && nvmeReaders[0] != nil && len(nvmeTargets) > 0 {
			summary.NVMeControllerIdentityCaptureAttempted = true
			capture, captureErr := captureDarwinNVMeControllerIdentityObservations(
				ctx, nvmeTargets, nvmeReaders[0],
			)
			if errors.Is(captureErr, context.Canceled) || errors.Is(captureErr, context.DeadlineExceeded) {
				return darwinSourceMediaGraphSummary{}, captureErr
			}
			if captureErr == nil {
				summary.NVMeControllerIdentityCaptureComplete = capture.CaptureComplete
				summary.NVMeControllerReadSucceededCount = capture.ReadSucceededCount
				summary.NVMeControllerReadFailedCount = capture.ReadFailedCount
				summary.NVMeControllerMalformedCount = capture.MalformedCount
				summary.NVMeControllerIdentityAvailableCount = capture.IdentityAvailableCount
				summary.NVMeControllerIdentityObservations = capture.Observations
				rootInstanceID := darwinRegistryInstanceID(rootRegistryID)
				for index := range summary.NVMeControllerIdentityObservations {
					observation := summary.NVMeControllerIdentityObservations[index]
					for _, mediaID := range observation.deviceInstanceIDs {
						if mediaID == rootInstanceID {
							rootObservation := observation
							summary.RootNVMeControllerIdentityObservation = &rootObservation
							break
						}
					}
				}
			}
		}
	} else if errors.Is(nvmeTargetErr, context.Canceled) || errors.Is(nvmeTargetErr, context.DeadlineExceeded) {
		return darwinSourceMediaGraphSummary{}, nvmeTargetErr
	}
	summary.Complete = summary.GraphComplete && summary.RootMediaPropertiesValid &&
		summary.StorageProjectionComplete && summary.ProvidersResolved
	return summary, nil
}

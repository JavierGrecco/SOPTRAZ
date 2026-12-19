//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
)

// darwinNVMeControllerIdentifyReadFunc returns controller Identify only.
// The native adapter fixes NSID=0 and pins the requested IOKit provider.
type darwinNVMeControllerIdentifyReadFunc func(
	context.Context,
	string,
	uint64,
) ([darwinsmart.NVMeIdentifyDataSize]byte, error)

// NVMe reserves 0, 0xFFFFFFFE and 0xFFFFFFFF as special-purpose NSIDs.
// Only values below this boundary can identify an individual namespace.
const darwinNVMeFirstSpecialNamespaceID uint32 = 0xfffffffe

type darwinNVMeNamespaceIDObservation struct {
	Present bool
	Valid   bool
	value   uint32
}

func (observation darwinNVMeNamespaceIDObservation) String() string {
	return fmt.Sprintf("darwinNVMeNamespaceIDObservation{Present:%t, Valid:%t, Value:<redacted>}",
		observation.Present, observation.Valid)
}

func (observation darwinNVMeNamespaceIDObservation) GoString() string {
	return observation.String()
}

func observeDarwinNVMeNamespaceID(provider darwinIOKitClassNode) darwinNVMeNamespaceIDObservation {
	// Empirical private property seen on IOEmbeddedNVMeBlockDevice only.
	// Do not generalize this key to other IOBlockStorageDevice implementations.
	if provider.Class != "IOEmbeddedNVMeBlockDevice" {
		return darwinNVMeNamespaceIDObservation{}
	}
	field := provider.StorageCharacteristics.NamespaceID
	observation := darwinNVMeNamespaceIDObservation{Present: field.Present}
	if !field.Present || !field.Valid || field.Value == 0 || field.Value > uint64(^uint32(0)) {
		return observation
	}
	observation.Valid = true
	observation.value = uint32(field.Value)
	return observation
}

type darwinNVMeMediaReference struct {
	RegistryID    uint64
	BSDName       string
	CapacityBytes uint64
	NamespaceID   darwinNVMeNamespaceIDObservation
}

// A provider's NamespaceID is retained only when exactly one whole IOMedia
// is associated with that provider in the captured graph.
type darwinNVMeIdentifyTarget struct {
	DriverRegistryIDs  []uint64
	ProviderRegistryID uint64
	Media              []darwinNVMeMediaReference
}

type darwinNVMeControllerIdentityObservation struct {
	providerRegistryID              uint64
	deviceInstanceIDs               []string
	MediaCount                      int
	MaximumValidNamespaceID         uint32
	NamespaceIDObservedMediaCount   int
	NamespaceIDUnobservedMediaCount int
	IdentityAvailable               bool
	fingerprint                     string
}

func (observation darwinNVMeControllerIdentityObservation) String() string {
	return fmt.Sprintf(
		"darwinNVMeControllerIdentityObservation{ProviderRegistryID:<redacted>, DeviceInstanceIDs:<redacted>, MediaCount:%d, MaximumValidNamespaceID:%d, NamespaceIDObservedMediaCount:%d, NamespaceIDUnobservedMediaCount:%d, IdentityAvailable:%t, Fingerprint:<redacted>}",
		observation.MediaCount, observation.MaximumValidNamespaceID,
		observation.NamespaceIDObservedMediaCount, observation.NamespaceIDUnobservedMediaCount,
		observation.IdentityAvailable,
	)
}

func (observation darwinNVMeControllerIdentityObservation) GoString() string {
	return observation.String()
}

func (observation darwinNVMeControllerIdentityObservation) fingerprintValue() string {
	return observation.fingerprint
}

type darwinNVMeControllerIdentityCaptureSummary struct {
	ControllerCount                 int
	ReadSucceededCount              int
	ReadFailedCount                 int
	MalformedCount                  int
	IdentityAvailableCount          int
	NamespaceIDObservedMediaCount   int
	NamespaceIDUnobservedMediaCount int
	CaptureComplete                 bool
	Observations                    []darwinNVMeControllerIdentityObservation
}

type darwinNVMeControllerIdentityCaptureInspector interface {
	CaptureNVMeControllerIdentityTargets(
		context.Context,
		[]darwinNVMeIdentifyTarget,
	) (darwinNVMeControllerIdentityCaptureSummary, error)
}

type darwinNVMeNamespaceIdentityCaptureSummary struct {
	CandidateCount           int
	NamespaceIDRejectedCount int
	ReadSucceededCount       int
	ReadFailedCount          int
	MalformedCount           int
	IdentityAvailableCount   int
	CaptureComplete          bool
}

type darwinNVMeNamespaceIdentityReadFunc func(
	context.Context,
	string,
	uint64,
	uint32,
) ([darwinsmart.NVMeIdentifyDataSize]byte, error)

type darwinNVMeNamespaceIdentityCaptureInspector interface {
	CaptureNVMeNamespaceIdentityTargets(
		context.Context,
		[]darwinNVMeIdentifyTarget,
		[]darwinNVMeControllerIdentityObservation,
	) (darwinNVMeNamespaceIdentityCaptureSummary, error)
}

func (darwinNativeRegistryInspector) CaptureNVMeNamespaceIdentityTargets(
	ctx context.Context,
	targets []darwinNVMeIdentifyTarget,
	controllers []darwinNVMeControllerIdentityObservation,
) (darwinNVMeNamespaceIdentityCaptureSummary, error) {
	return captureDarwinNVMeNamespaceIdentityObservations(
		ctx, targets, controllers, readDarwinNVMeNamespaceIdentifyForProvider,
	)
}

func (darwinNativeRegistryInspector) CaptureNVMeControllerIdentityTargets(
	ctx context.Context,
	targets []darwinNVMeIdentifyTarget,
) (darwinNVMeControllerIdentityCaptureSummary, error) {
	return captureDarwinNVMeControllerIdentityObservations(
		ctx, targets, readDarwinNVMeControllerIdentifyForProvider,
	)
}

func readDarwinNVMeNamespaceIdentifyForProvider(
	ctx context.Context,
	device string,
	providerRegistryID uint64,
	namespaceID uint32,
) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
	var empty [darwinsmart.NVMeIdentifyDataSize]byte
	capture, err := darwinsmart.ReadNVMeIdentifyNamespaceForProvider(
		ctx, device, providerRegistryID, namespaceID,
	)
	if err != nil {
		clear(capture.Data[:])
		return empty, err
	}
	data := capture.Data
	clear(capture.Data[:])
	return data, nil
}

func readDarwinNVMeControllerIdentifyForProvider(
	ctx context.Context,
	device string,
	providerRegistryID uint64,
) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
	var empty [darwinsmart.NVMeIdentifyDataSize]byte
	capture, err := darwinsmart.ReadNVMeIdentifyControllerForProvider(
		ctx, device, providerRegistryID,
	)
	if err != nil {
		clear(capture.Data[:])
		return empty, err
	}
	data := capture.Data
	clear(capture.Data[:])
	return data, nil
}

// discoverDarwinNVMeIdentifyTargets accepts only whole-disk IOMedia entries
// whose unique IOBlockStorageDevice provider exposes a typed NVMe SMART
// capability flag. A provider is not a physical-media leaf.
func discoverDarwinNVMeIdentifyTargets(
	ctx context.Context,
	graph darwinIOKitClassGraph,
	rootBSDName string,
) ([]darwinNVMeIdentifyTarget, error) {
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
		if node.RegistryID == 0 || node.Class == "" {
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

	byProvider := make(map[uint64]*darwinNVMeIdentifyTarget)
	mediaOwners := make(map[uint64]uint64)
	seenBSDNames := make(map[string]uint64)
	for _, mediaID := range mediaIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		media := observed[mediaID]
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
		capability := provider.StorageCharacteristics.NVMeSMARTCapable
		if !capability.Present || !capability.Valid || !capability.Value {
			continue
		}
		if owner, exists := mediaOwners[mediaID]; exists && owner != provider.RegistryID {
			return nil, errDarwinTopologyIncomplete
		}
		bsdName := projected[mediaID].BSDName
		if previous, exists := seenBSDNames[bsdName]; exists && previous != mediaID {
			return nil, errDarwinTopologyIncomplete
		}
		mediaOwners[mediaID] = provider.RegistryID
		seenBSDNames[bsdName] = mediaID

		target := byProvider[provider.RegistryID]
		if target == nil {
			target = &darwinNVMeIdentifyTarget{
				ProviderRegistryID: provider.RegistryID,
				DriverRegistryIDs:  []uint64{},
				Media:              []darwinNVMeMediaReference{},
			}
			byProvider[provider.RegistryID] = target
		}
		target.Media = append(target.Media, darwinNVMeMediaReference{
			RegistryID:    mediaID,
			BSDName:       bsdName,
			CapacityBytes: projected[mediaID].CapacityBytes,
			NamespaceID:   observeDarwinNVMeNamespaceID(provider),
		})
		target.DriverRegistryIDs = append(target.DriverRegistryIDs, driverID)
	}

	targets := make([]darwinNVMeIdentifyTarget, 0, len(byProvider))
	for _, target := range byProvider {
		sort.Slice(target.Media, func(i, j int) bool {
			if target.Media[i].BSDName == target.Media[j].BSDName {
				return target.Media[i].RegistryID < target.Media[j].RegistryID
			}
			return target.Media[i].BSDName < target.Media[j].BSDName
		})
		sort.Slice(target.DriverRegistryIDs, func(i, j int) bool {
			return target.DriverRegistryIDs[i] < target.DriverRegistryIDs[j]
		})
		target.DriverRegistryIDs = compactDarwinNVMeUint64(target.DriverRegistryIDs)
		clearDarwinNVMeNamespaceIDForAmbiguousMedia(target)
		targets = append(targets, *target)
	}
	sort.Slice(targets, func(i, j int) bool {
		return targets[i].ProviderRegistryID < targets[j].ProviderRegistryID
	})
	return targets, nil
}

func clearDarwinNVMeNamespaceIDForAmbiguousMedia(target *darwinNVMeIdentifyTarget) {
	if target == nil || len(target.Media) == 1 {
		return
	}
	for index := range target.Media {
		target.Media[index].NamespaceID = darwinNVMeNamespaceIDObservation{}
	}
}

func compactDarwinNVMeUint64(values []uint64) []uint64 {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}

// deduplicateDarwinNVMeIdentifyTargets merges repeated observations of the
// same provider/media across APFS Physical Store graphs. A media RegistryID
// cannot belong to two providers in one inventory pass.
func deduplicateDarwinNVMeIdentifyTargets(
	targets []darwinNVMeIdentifyTarget,
) ([]darwinNVMeIdentifyTarget, error) {
	byProvider := make(map[uint64]*darwinNVMeIdentifyTarget, len(targets))
	mediaOwners := make(map[uint64]uint64)
	mediaByProvider := make(map[uint64]map[uint64]darwinNVMeMediaReference)
	driverByProvider := make(map[uint64]map[uint64]struct{})
	for _, target := range targets {
		if target.ProviderRegistryID == 0 || len(target.Media) == 0 {
			return nil, errDarwinTopologyIncomplete
		}
		merged := byProvider[target.ProviderRegistryID]
		if merged == nil {
			merged = &darwinNVMeIdentifyTarget{
				ProviderRegistryID: target.ProviderRegistryID,
				DriverRegistryIDs:  []uint64{},
				Media:              []darwinNVMeMediaReference{},
			}
			byProvider[target.ProviderRegistryID] = merged
			mediaByProvider[target.ProviderRegistryID] = make(map[uint64]darwinNVMeMediaReference)
			driverByProvider[target.ProviderRegistryID] = make(map[uint64]struct{})
		}
		for _, media := range target.Media {
			if media.RegistryID == 0 || !isDarwinWholeDiskBSDName(media.BSDName) ||
				media.CapacityBytes == 0 {
				return nil, errDarwinTopologyIncomplete
			}
			if owner, exists := mediaOwners[media.RegistryID]; exists &&
				owner != target.ProviderRegistryID {
				return nil, errDarwinTopologyIncomplete
			}
			mediaOwners[media.RegistryID] = target.ProviderRegistryID
			if previous, exists := mediaByProvider[target.ProviderRegistryID][media.RegistryID]; exists {
				if previous != media {
					return nil, errDarwinTopologyIncomplete
				}
				continue
			}
			mediaByProvider[target.ProviderRegistryID][media.RegistryID] = media
			merged.Media = append(merged.Media, media)
		}
		for _, driverID := range target.DriverRegistryIDs {
			if driverID == 0 {
				return nil, errDarwinTopologyIncomplete
			}
			driverByProvider[target.ProviderRegistryID][driverID] = struct{}{}
		}
	}
	unique := make([]darwinNVMeIdentifyTarget, 0, len(byProvider))
	for providerID, target := range byProvider {
		for driverID := range driverByProvider[providerID] {
			target.DriverRegistryIDs = append(target.DriverRegistryIDs, driverID)
		}
		sort.Slice(target.DriverRegistryIDs, func(i, j int) bool {
			return target.DriverRegistryIDs[i] < target.DriverRegistryIDs[j]
		})
		sort.Slice(target.Media, func(i, j int) bool {
			if target.Media[i].BSDName == target.Media[j].BSDName {
				return target.Media[i].RegistryID < target.Media[j].RegistryID
			}
			return target.Media[i].BSDName < target.Media[j].BSDName
		})
		clearDarwinNVMeNamespaceIDForAmbiguousMedia(target)
		unique = append(unique, *target)
	}
	sort.Slice(unique, func(i, j int) bool {
		return unique[i].ProviderRegistryID < unique[j].ProviderRegistryID
	})
	return unique, nil
}

func captureDarwinNVMeNamespaceIdentityObservations(
	ctx context.Context,
	targets []darwinNVMeIdentifyTarget,
	controllers []darwinNVMeControllerIdentityObservation,
	read darwinNVMeNamespaceIdentityReadFunc,
) (darwinNVMeNamespaceIdentityCaptureSummary, error) {
	summary := darwinNVMeNamespaceIdentityCaptureSummary{}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	unique, err := deduplicateDarwinNVMeIdentifyTargets(targets)
	if err != nil {
		return summary, err
	}
	controllerLimits := make(map[uint64]uint32, len(controllers))
	for _, controller := range controllers {
		providerID := controller.providerRegistryID
		if providerID == 0 {
			return summary, errDarwinTopologyIncomplete
		}
		if previous, exists := controllerLimits[providerID]; exists &&
			previous != controller.MaximumValidNamespaceID {
			return summary, errDarwinTopologyIncomplete
		}
		controllerLimits[providerID] = controller.MaximumValidNamespaceID
	}

	eligible := make([]struct {
		target darwinNVMeIdentifyTarget
		media  darwinNVMeMediaReference
	}, 0, len(unique))
	for _, target := range unique {
		if len(target.Media) != 1 || !target.Media[0].NamespaceID.Valid {
			continue
		}
		maximumValidNamespaceID, controllerObserved := controllerLimits[target.ProviderRegistryID]
		// NN is only an upper bound. Never treat the reserved NSID range
		// (including broadcast and the FFFFFFFE special-purpose value) as
		// an individual namespace or derive IDs from the bound.
		// NN is a numeric upper bound, not an NSID. 0xFFFFFFFE is the
		// maximum permitted NN value, but is reserved when supplied as an NSID.
		if !controllerObserved || maximumValidNamespaceID == 0 ||
			maximumValidNamespaceID > darwinNVMeFirstSpecialNamespaceID ||
			target.Media[0].NamespaceID.value >= darwinNVMeFirstSpecialNamespaceID ||
			target.Media[0].NamespaceID.value > maximumValidNamespaceID {
			summary.NamespaceIDRejectedCount++
			continue
		}
		eligible = append(eligible, struct {
			target darwinNVMeIdentifyTarget
			media  darwinNVMeMediaReference
		}{target: target, media: target.Media[0]})
	}
	summary.CandidateCount = len(eligible)
	if len(eligible) == 0 {
		summary.CaptureComplete = summary.NamespaceIDRejectedCount == 0
		return summary, nil
	}
	if read == nil {
		return summary, errors.New("NVMe namespace Identify reader is unavailable")
	}
	for _, candidate := range eligible {
		if err := ctx.Err(); err != nil {
			return darwinNVMeNamespaceIdentityCaptureSummary{}, err
		}
		raw, readErr := read(
			ctx,
			candidate.media.BSDName,
			candidate.target.ProviderRegistryID,
			candidate.media.NamespaceID.value,
		)
		if contextErr := ctx.Err(); contextErr != nil {
			clear(raw[:])
			return darwinNVMeNamespaceIdentityCaptureSummary{}, contextErr
		}
		if readErr != nil {
			clear(raw[:])
			if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
				return darwinNVMeNamespaceIdentityCaptureSummary{}, readErr
			}
			summary.ReadFailedCount++
			continue
		}
		identifier, available, parseErr := parseNVMeIdentifyNamespaceResponse(raw[:])
		clear(raw[:])
		if parseErr != nil {
			summary.MalformedCount++
			continue
		}
		summary.ReadSucceededCount++
		if !available {
			continue
		}
		fingerprint, ok := identifier.correlationFingerprint()
		if !ok || !validPhysicalFingerprint(fingerprint) {
			summary.MalformedCount++
			continue
		}
		summary.IdentityAvailableCount++
	}
	summary.CaptureComplete =
		summary.ReadSucceededCount+summary.ReadFailedCount+summary.MalformedCount == summary.CandidateCount &&
			summary.ReadFailedCount == 0 && summary.MalformedCount == 0 &&
			summary.NamespaceIDRejectedCount == 0
	return summary, nil
}

func captureDarwinNVMeControllerIdentityObservations(
	ctx context.Context,
	targets []darwinNVMeIdentifyTarget,
	read darwinNVMeControllerIdentifyReadFunc,
) (darwinNVMeControllerIdentityCaptureSummary, error) {
	summary := darwinNVMeControllerIdentityCaptureSummary{
		ControllerCount: len(targets),
		Observations:    []darwinNVMeControllerIdentityObservation{},
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if len(targets) == 0 {
		summary.CaptureComplete = true
		return summary, nil
	}
	if read == nil {
		return summary, errors.New("NVMe controller Identify reader is unavailable")
	}
	unique, err := deduplicateDarwinNVMeIdentifyTargets(targets)
	if err != nil {
		return summary, err
	}
	summary.ControllerCount = len(unique)
	for _, target := range unique {
		if err := ctx.Err(); err != nil {
			return darwinNVMeControllerIdentityCaptureSummary{}, err
		}
		if len(target.Media) == 0 {
			return darwinNVMeControllerIdentityCaptureSummary{}, errDarwinTopologyIncomplete
		}
		for _, media := range target.Media {
			if media.NamespaceID.Valid {
				summary.NamespaceIDObservedMediaCount++
			} else {
				summary.NamespaceIDUnobservedMediaCount++
			}
		}
		// The BSD name selects the IOMedia; provider RegistryEntryID pins the
		// exact controller. NSID is fixed to 0 in the lower IOKit adapter.
		selector := target.Media[0].BSDName
		raw, readErr := read(ctx, selector, target.ProviderRegistryID)
		if contextErr := ctx.Err(); contextErr != nil {
			clear(raw[:])
			return darwinNVMeControllerIdentityCaptureSummary{}, contextErr
		}
		if readErr != nil {
			clear(raw[:])
			if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
				return darwinNVMeControllerIdentityCaptureSummary{}, readErr
			}
			summary.ReadFailedCount++
			continue
		}
		summary.ReadSucceededCount++
		identity, parseErr := parseNVMeIdentifyController(raw[:])
		clear(raw[:])
		if parseErr != nil {
			summary.MalformedCount++
			continue
		}
		fingerprint, available := identity.controllerCorrelationFingerprint()
		if available && !validPhysicalFingerprint(fingerprint) {
			summary.MalformedCount++
			continue
		}
		if available {
			summary.IdentityAvailableCount++
		}
		deviceInstanceIDs := make([]string, 0, len(target.Media))
		namespaceIDObservedMediaCount := 0
		for _, media := range target.Media {
			deviceInstanceIDs = append(deviceInstanceIDs, darwinRegistryInstanceID(media.RegistryID))
			if media.NamespaceID.Valid {
				namespaceIDObservedMediaCount++
			}
		}
		summary.Observations = append(summary.Observations, darwinNVMeControllerIdentityObservation{
			providerRegistryID:              target.ProviderRegistryID,
			deviceInstanceIDs:               deviceInstanceIDs,
			MediaCount:                      len(target.Media),
			MaximumValidNamespaceID:         identity.MaximumValidNamespaceID,
			NamespaceIDObservedMediaCount:   namespaceIDObservedMediaCount,
			NamespaceIDUnobservedMediaCount: len(target.Media) - namespaceIDObservedMediaCount,
			IdentityAvailable:               available,
			fingerprint:                     fingerprint,
		})
	}
	summary.CaptureComplete =
		summary.ReadSucceededCount+summary.ReadFailedCount == summary.ControllerCount &&
			summary.ReadFailedCount == 0 && summary.MalformedCount == 0
	return summary, nil
}

// darwinNVMeControllerOverlap is only a positive same-controller observation.
// It does not prove that two IOMedia objects are the same namespace or SSD.
func darwinNVMeControllerOverlap(
	source *darwinNVMeControllerIdentityObservation,
	destination []darwinNVMeControllerIdentityObservation,
) bool {
	if source == nil {
		return false
	}
	return darwinNVMeControllerOverlapAny(
		[]darwinNVMeControllerIdentityObservation{*source},
		destination,
	)
}

// darwinNVMeControllerOverlapAny compares only controller-scoped fingerprints.
// It is useful for a source partition whose backing whole-disk IOMedia is an
// ancestor; a positive match blocks independence but never asserts same media.
func darwinNVMeControllerOverlapAny(
	source []darwinNVMeControllerIdentityObservation,
	destination []darwinNVMeControllerIdentityObservation,
) bool {
	sourceFingerprints := make(map[string]struct{}, len(source))
	for _, observation := range source {
		fingerprint := observation.fingerprintValue()
		if validPhysicalFingerprint(fingerprint) {
			sourceFingerprints[fingerprint] = struct{}{}
		}
	}
	if len(sourceFingerprints) == 0 {
		return false
	}
	for _, observation := range destination {
		if _, exists := sourceFingerprints[observation.fingerprintValue()]; exists {
			return true
		}
	}
	return false
}

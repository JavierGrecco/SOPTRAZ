//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
)

// darwinATAIdentifyReadFunc is injectable so identity parsing/capture policy
// can be tested without invoking native IOKit or needing physical hardware.
type darwinATAIdentifyReadFunc func(
	context.Context,
	string,
	uint64,
) ([darwinsmart.ATAIdentifyDataSize]byte, error)

// darwinATAIdentityObservation keeps only a device-scoped pseudonymous WWN
// fingerprint plus boot-local IOKit instance handles. Raw IDENTIFY bytes,
// raw WWNs and BSD names are never retained in this observation.
type darwinATAIdentityObservation struct {
	MediaRegistryID    uint64 `json:"-"`
	ProviderRegistryID uint64 `json:"-"`
	DeviceInstanceID   string `json:"-"`
	CapacityBytes      uint64 `json:"-"`
	fingerprint        string `json:"-"`
}

func (observation darwinATAIdentityObservation) String() string {
	return fmt.Sprintf(
		"darwinATAIdentityObservation{RegistryEntryIDs:<redacted>, DeviceInstanceID:<redacted>, CapacityBytes:%d, Fingerprint:<redacted>}",
		observation.CapacityBytes,
	)
}

func (observation darwinATAIdentityObservation) GoString() string {
	return observation.String()
}

func (observation darwinATAIdentityObservation) fingerprintValue() string {
	return observation.fingerprint
}

type darwinATAIdentityCaptureSummary struct {
	CandidateCount     int
	ReadSucceededCount int
	ReadFailedCount    int
	MalformedCount     int
	WWNAvailableCount  int
	CaptureComplete    bool
	Observations       []darwinATAIdentityObservation `json:"-"`
}

type darwinATAIdentityCaptureInspector interface {
	CaptureATAIdentityTargets(context.Context, []darwinATAIdentifyTarget) (darwinATAIdentityCaptureSummary, error)
}

// CaptureATAIdentityTargets performs provider-pinned ATA IDENTIFY reads only
// after the caller has collected and deduplicated targets across all APFS
// Physical Store graphs in one inventory operation.
func (darwinNativeRegistryInspector) CaptureATAIdentityTargets(
	ctx context.Context,
	targets []darwinATAIdentifyTarget,
) (darwinATAIdentityCaptureSummary, error) {
	return captureDarwinATAIdentityObservations(ctx, targets, readDarwinATAIdentifyForProvider)
}

// deduplicateDarwinATAIdentifyTargets removes only repeated observations of
// the same boot-local IOMedia and provider objects. These RegistryEntryIDs are
// traversal handles for this operation, never persistent hardware identities.
func deduplicateDarwinATAIdentifyTargets(
	targets []darwinATAIdentifyTarget,
) ([]darwinATAIdentifyTarget, error) {
	byMedia := make(map[uint64]darwinATAIdentifyTarget, len(targets))
	byProvider := make(map[uint64]uint64, len(targets))
	for _, target := range targets {
		if target.MediaRegistryID == 0 || target.DriverRegistryID == 0 ||
			target.ProviderRegistryID == 0 || !isDarwinWholeDiskBSDName(target.BSDName) ||
			target.CapacityBytes == 0 {
			return nil, errDarwinTopologyIncomplete
		}
		if existing, found := byMedia[target.MediaRegistryID]; found {
			if existing != target {
				return nil, errDarwinTopologyIncomplete
			}
			continue
		}
		if mediaID, found := byProvider[target.ProviderRegistryID]; found && mediaID != target.MediaRegistryID {
			return nil, errDarwinTopologyIncomplete
		}
		byMedia[target.MediaRegistryID] = target
		byProvider[target.ProviderRegistryID] = target.MediaRegistryID
	}

	unique := make([]darwinATAIdentifyTarget, 0, len(byMedia))
	for _, target := range byMedia {
		unique = append(unique, target)
	}
	sort.Slice(unique, func(i, j int) bool {
		if unique[i].BSDName == unique[j].BSDName {
			return unique[i].MediaRegistryID < unique[j].MediaRegistryID
		}
		return unique[i].BSDName < unique[j].BSDName
	})
	return unique, nil
}

// readDarwinATAIdentifyForProvider invokes only the exact provider pinned by
// the topology discovery. The lower layer rechecks RegistryEntryID while
// walking from the BSD media and holds the matched service through IDENTIFY.
func readDarwinATAIdentifyForProvider(
	ctx context.Context,
	device string,
	providerRegistryID uint64,
) ([darwinsmart.ATAIdentifyDataSize]byte, error) {
	var empty [darwinsmart.ATAIdentifyDataSize]byte
	capture, err := darwinsmart.ReadATAIdentifyForProvider(ctx, device, providerRegistryID)
	if err != nil {
		clear(capture.Data[:])
		return empty, err
	}
	data := capture.Data
	clear(capture.Data[:])
	return data, nil
}

func captureDarwinATAIdentityObservations(
	ctx context.Context,
	targets []darwinATAIdentifyTarget,
	read darwinATAIdentifyReadFunc,
) (darwinATAIdentityCaptureSummary, error) {
	summary := darwinATAIdentityCaptureSummary{
		CandidateCount: len(targets),
		Observations:   []darwinATAIdentityObservation{},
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
		return summary, errors.New("ATA IDENTIFY reader is unavailable")
	}

	seenMedia := make(map[uint64]struct{}, len(targets))
	seenProviders := make(map[uint64]struct{}, len(targets))
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		if target.MediaRegistryID == 0 || target.ProviderRegistryID == 0 ||
			!isDarwinWholeDiskBSDName(target.BSDName) || target.CapacityBytes == 0 {
			return summary, errDarwinTopologyIncomplete
		}
		if _, exists := seenMedia[target.MediaRegistryID]; exists {
			return summary, errDarwinTopologyIncomplete
		}
		if _, exists := seenProviders[target.ProviderRegistryID]; exists {
			return summary, errDarwinTopologyIncomplete
		}
		seenMedia[target.MediaRegistryID] = struct{}{}
		seenProviders[target.ProviderRegistryID] = struct{}{}
	}

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		raw, readErr := read(ctx, target.BSDName, target.ProviderRegistryID)
		if contextErr := ctx.Err(); contextErr != nil {
			clear(raw[:])
			return summary, contextErr
		}
		if readErr != nil {
			clear(raw[:])
			if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
				return summary, readErr
			}
			summary.ReadFailedCount++
			continue
		}
		summary.ReadSucceededCount++

		evidence, available, parseErr := parseATAIdentifyDevice(raw[:])
		clear(raw[:])
		if parseErr != nil {
			summary.MalformedCount++
			continue
		}
		if !available {
			continue
		}
		fingerprint, ok := evidence.physicalFingerprint()
		if !ok || !validPhysicalFingerprint(fingerprint) {
			summary.MalformedCount++
			continue
		}
		summary.WWNAvailableCount++
		summary.Observations = append(summary.Observations, darwinATAIdentityObservation{
			MediaRegistryID:    target.MediaRegistryID,
			ProviderRegistryID: target.ProviderRegistryID,
			DeviceInstanceID:   darwinRegistryInstanceID(target.MediaRegistryID),
			CapacityBytes:      target.CapacityBytes,
			fingerprint:        fingerprint,
		})
	}
	summary.CaptureComplete =
		summary.ReadSucceededCount+summary.ReadFailedCount == summary.CandidateCount &&
			summary.ReadFailedCount == 0 && summary.MalformedCount == 0
	return summary, nil
}

// darwinATAIdentityOverlap detects only a positive match between a verified
// device-scoped ATA WWN fingerprint on the whole-disk source root and any
// observed destination APFS backing medium. A non-match is not evidence of
// independence; absent, malformed or unverified fingerprints are ignored.
func darwinATAIdentityOverlap(
	source *darwinATAIdentityObservation,
	destination []darwinATAIdentityObservation,
) bool {
	if source == nil || !validPhysicalFingerprint(source.fingerprintValue()) {
		return false
	}
	for index := range destination {
		fingerprint := destination[index].fingerprintValue()
		if validPhysicalFingerprint(fingerprint) && fingerprint == source.fingerprintValue() {
			return true
		}
	}
	return false
}

//go:build linux

package gpuactivity

import (
	"sort"
	"time"
)

// LinuxGPUProcessReport compares two procfs collections and attributes only
// stable DRM-client deltas to stable process instances.
type LinuxGPUProcessReport struct {
	CollectionStatus            string                          `json:"collection_status"`
	PreviousCollectionStatus    string                          `json:"previous_collection_status"`
	CurrentCollectionStatus     string                          `json:"current_collection_status"`
	PreviousInspectedProcesses  int                             `json:"previous_inspected_processes"`
	CurrentInspectedProcesses   int                             `json:"current_inspected_processes"`
	MatchedClients              int                             `json:"matched_clients"`
	ProcessActivity             LinuxProcessActivityAggregation `json:"process_activity"`
	Warnings                    []string                        `json:"warnings"`
}

// CompareLinuxProcCollections compares two independently collected procfs
// snapshots. New or disappeared clients are reported but never assigned a rate.
func CompareLinuxProcCollections(previous, current LinuxProcCollection, elapsed time.Duration) LinuxGPUProcessReport {
	result := LinuxGPUProcessReport{
		CollectionStatus:           LinuxProcessActivityUnavailable,
		PreviousCollectionStatus:   previous.CollectionStatus,
		CurrentCollectionStatus:    current.CollectionStatus,
		PreviousInspectedProcesses: previous.InspectedProcesses,
		CurrentInspectedProcesses:  current.InspectedProcesses,
		Warnings:                   []string{},
		ProcessActivity: LinuxProcessActivityAggregation{
			CollectionStatus: LinuxProcessActivityUnavailable,
			Activities:       []LinuxProcessEngineActivity{},
			Warnings:         []string{},
		},
	}
	warningSet := map[string]struct{}{}
	addWarning := func(code string) {
		if code != "" {
			warningSet[code] = struct{}{}
		}
	}
	finish := func(status string) LinuxGPUProcessReport {
		result.CollectionStatus = status
		for code := range warningSet {
			result.Warnings = append(result.Warnings, code)
		}
		sort.Strings(result.Warnings)
		return result
	}

	if elapsed <= 0 {
		addWarning("invalid_interval")
		return finish(LinuxProcessActivityUnavailable)
	}
	if previous.CollectionStatus == LinuxProcCollectionUnavailable || current.CollectionStatus == LinuxProcCollectionUnavailable {
		addWarning("procfs_collection_unavailable")
		return finish(LinuxProcessActivityUnavailable)
	}
	if previous.CollectionStatus != LinuxProcCollectionOK && previous.CollectionStatus != LinuxProcCollectionPartial {
		addWarning("previous_procfs_status_invalid")
	}
	if current.CollectionStatus != LinuxProcCollectionOK && current.CollectionStatus != LinuxProcCollectionPartial {
		addWarning("current_procfs_status_invalid")
	}
	if previous.CollectionStatus == LinuxProcCollectionPartial || current.CollectionStatus == LinuxProcCollectionPartial {
		addWarning("procfs_collection_partial")
	}
	addLinuxProcCollectionWarnings(addWarning, previous)
	addLinuxProcCollectionWarnings(addWarning, current)

	previousAggregation := AggregateLinuxFDObservations(previous.Observations)
	currentAggregation := AggregateLinuxFDObservations(current.Observations)
	for _, aggregation := range []LinuxAggregation{previousAggregation, currentAggregation} {
		if aggregation.InvalidObservations > 0 {
			addWarning("invalid_drm_observations")
		}
		if aggregation.UnidentifiableObservations > 0 {
			addWarning("drm_client_identity_missing")
		}
		if aggregation.NoEngineObservations > 0 {
			addWarning("drm_engine_metrics_missing")
		}
	}

	previousClients := make(map[string]LinuxClientAggregate, len(previousAggregation.Clients))
	currentClients := make(map[string]LinuxClientAggregate, len(currentAggregation.Clients))
	for _, client := range previousAggregation.Clients {
		previousClients[client.Identity.Key()] = client
	}
	for _, client := range currentAggregation.Clients {
		currentClients[client.Identity.Key()] = client
	}

	clientActivities := make([]LinuxClientActivity, 0, len(currentClients))
	for key, before := range previousClients {
		after, exists := currentClients[key]
		if !exists {
			addWarning("drm_client_disappeared")
			continue
		}
		result.MatchedClients++
		activity := CompareLinuxClientActivity(before, after, elapsed)
		for _, warning := range activity.Warnings {
			addWarning(warning)
		}
		if activity.CollectionStatus == LinuxClientActivityUnavailable {
			addWarning("drm_client_activity_unavailable")
			continue
		}
		clientActivities = append(clientActivities, activity)
	}
	for key := range currentClients {
		if _, exists := previousClients[key]; !exists {
			addWarning("drm_client_new")
		}
	}

	result.ProcessActivity = AggregateLinuxProcessActivity(clientActivities, elapsed)
	for _, warning := range result.ProcessActivity.Warnings {
		addWarning(warning)
	}
	if len(result.ProcessActivity.Activities) == 0 {
		if result.MatchedClients == 0 {
			addWarning("no_comparable_drm_clients")
		}
		result.ProcessActivity.CollectionStatus = LinuxProcessActivityUnavailable
		return finish(LinuxProcessActivityUnavailable)
	}
	if len(warningSet) > 0 || result.ProcessActivity.CollectionStatus != LinuxProcessActivityOK {
		result.ProcessActivity.CollectionStatus = LinuxProcessActivityPartial
		return finish(LinuxProcessActivityPartial)
	}
	result.ProcessActivity.CollectionStatus = LinuxProcessActivityOK
	return finish(LinuxProcessActivityOK)
}

func addLinuxProcCollectionWarnings(add func(string), collection LinuxProcCollection) {
	if collection.Truncated {
		add("procfs_collection_truncated")
	}
	if collection.Interrupted {
		add("procfs_collection_interrupted")
	}
	if collection.PermissionDenied > 0 {
		add("procfs_permission_denied")
	}
	if collection.DescriptorRaces > 0 {
		add("procfs_descriptor_race")
	}
	if collection.ProcessesChanged > 0 {
		add("procfs_process_changed")
	}
	if collection.ReadFailures > 0 {
		add("procfs_read_failure")
	}
	if collection.MalformedDRMDescriptors > 0 {
		add("malformed_drm_descriptor")
	}
	if collection.OversizedDescriptors > 0 {
		add("oversized_drm_descriptor")
	}
	if collection.UnidentifiableDRMDescriptors > 0 {
		add("drm_client_identity_missing")
	}
	if collection.NoEngineMetricDescriptors > 0 {
		add("drm_engine_metrics_missing")
	}
	if collection.InvalidTargets > 0 {
		add("procfs_invalid_target")
	}
}

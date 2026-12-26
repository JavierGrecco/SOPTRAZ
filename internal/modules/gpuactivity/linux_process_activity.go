package gpuactivity

import (
	"math"
	"sort"
	"time"
)

const (
	LinuxProcessActivityOK          = "ok"
	LinuxProcessActivityPartial     = "partial"
	LinuxProcessActivityUnavailable = "unavailable"
)

// LinuxProcessEngineActivity is activity attributable to one stable process
// identity. PCIAddress scopes aggregation to one physical GPU when available.
type LinuxProcessEngineActivity struct {
	Process              LinuxProcessIdentity `json:"process"`
	PCIAddress           string               `json:"pci_address,omitempty"`
	ClientID             uint64               `json:"client_id,omitempty"`
	ClientScoped         bool                 `json:"client_scoped"`
	Driver               string               `json:"driver"`
	Engine               string               `json:"engine"`
	BusyNanosecondsDelta uint64               `json:"busy_nanoseconds_delta"`
	Capacity             uint64               `json:"capacity"`
	UtilizationPercent   float64              `json:"utilization_percent"`
	ClientCount          int                  `json:"client_count"`
}

// LinuxProcessActivityAggregation contains per-process engine activity while
// preserving separate GPU devices and falling back to per-client rows if the
// kernel does not expose a PCI device address.
type LinuxProcessActivityAggregation struct {
	CollectionStatus string                       `json:"collection_status"`
	Activities       []LinuxProcessEngineActivity `json:"activities"`
	Warnings         []string                     `json:"warnings"`
}

type linuxProcessEngineKey struct {
	Process    LinuxProcessIdentity
	PCIAddress string
	ClientKey  string
	Engine     string
}

type linuxProcessEngineState struct {
	activity LinuxProcessEngineActivity
	clients  map[string]struct{}
	invalid  bool
}

// AggregateLinuxProcessActivity combines independent DRM clients only when
// process and PCI device identity are stable. Duplicate client results are
// discarded instead of being summed twice. Without drm-pdev, rows remain
// client-scoped because different GPUs may expose the same engine names.
func AggregateLinuxProcessActivity(clientActivities []LinuxClientActivity, elapsed time.Duration) LinuxProcessActivityAggregation {
	result := LinuxProcessActivityAggregation{
		CollectionStatus: LinuxProcessActivityUnavailable,
		Activities:       []LinuxProcessEngineActivity{},
		Warnings:         []string{},
	}
	warningSet := map[string]struct{}{}
	addWarning := func(code string) {
		if code != "" {
			warningSet[code] = struct{}{}
		}
	}
	finish := func(status string) LinuxProcessActivityAggregation {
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
	if len(clientActivities) == 0 {
		addWarning("no_client_activity")
		return finish(LinuxProcessActivityUnavailable)
	}

	clientCounts := make(map[string]int, len(clientActivities))
	for _, activity := range clientActivities {
		if activity.Process.PID > 0 && activity.Process.StartTimeUnixNano > 0 {
			clientCounts[linuxClientActivityKey(activity.Identity)]++
		}
	}

	states := make(map[linuxProcessEngineKey]*linuxProcessEngineState)
	eligibleClients := 0
	for _, client := range clientActivities {
		for _, warning := range client.Warnings {
			addWarning(warning)
		}
		if client.Process.PID <= 0 || client.Process.StartTimeUnixNano <= 0 {
			addWarning("process_identity_unavailable")
			continue
		}
		if clientCounts[linuxClientActivityKey(client.Identity)] > 1 {
			addWarning("duplicate_client_result_discarded")
			continue
		}
		if client.CollectionStatus != LinuxClientActivityOK && client.CollectionStatus != LinuxClientActivityPartial {
			addWarning("client_activity_unavailable")
			continue
		}
		eligibleClients++
		if client.CollectionStatus == LinuxClientActivityPartial {
			addWarning("client_activity_partial")
		}
		if len(client.Engines) == 0 {
			addWarning("client_engine_metrics_unavailable")
			continue
		}
		clientIdentity := client.Identity
		clientScoped := clientIdentity.PCIAddress == ""
		clientID := uint64(0)
		if clientScoped {
			clientID = clientIdentity.ClientID
			addWarning("device_identity_missing_client_scope")
		} else {
			normalized, valid := normalizeLinuxPCIAddress(clientIdentity.PCIAddress)
			if !valid {
				addWarning("device_identity_invalid")
				continue
			}
			clientIdentity.PCIAddress = normalized
		}
		clientKey := clientIdentity.Key()
		if client.Driver == "" {
			addWarning("driver_unavailable")
			continue
		}
		for _, engine := range client.Engines {
			if engine.Engine == "" || engine.Capacity == 0 {
				addWarning("engine_metric_invalid")
				continue
			}
			key := linuxProcessEngineKey{
				Process:    client.Process,
				PCIAddress: clientIdentity.PCIAddress,
				Engine:     engine.Engine,
			}
			if clientScoped {
				key.ClientKey = clientKey
			}
			state := states[key]
			if state == nil {
				state = &linuxProcessEngineState{
					activity: LinuxProcessEngineActivity{
						Process:      client.Process,
						PCIAddress:   clientIdentity.PCIAddress,
						ClientID:     clientID,
						ClientScoped: clientScoped,
						Driver:       client.Driver,
						Engine:       engine.Engine,
						Capacity:     engine.Capacity,
						ClientCount:  0,
					},
					clients: map[string]struct{}{},
				}
				states[key] = state
			} else if state.activity.Driver != client.Driver {
				state.invalid = true
				addWarning("process_engine_driver_conflict")
				continue
			} else if state.activity.Capacity != engine.Capacity {
				state.invalid = true
				addWarning("process_engine_capacity_conflict")
				continue
			}
			if _, exists := state.clients[clientKey]; exists {
				// This should already be prevented by clientCounts, but retain a
				// local guard so future callers cannot accidentally double count.
				addWarning("duplicate_client_result_discarded")
				continue
			}
			if math.MaxUint64-state.activity.BusyNanosecondsDelta < engine.BusyNanosecondsDelta {
				state.invalid = true
				addWarning("process_engine_counter_overflow")
				continue
			}
			state.activity.BusyNanosecondsDelta += engine.BusyNanosecondsDelta
			state.clients[clientKey] = struct{}{}
			state.activity.ClientCount = len(state.clients)
		}
	}

	for _, state := range states {
		if state.invalid || state.activity.ClientCount == 0 {
			continue
		}
		activity := state.activity
		utilization := float64(activity.BusyNanosecondsDelta) / float64(elapsed.Nanoseconds()) / float64(activity.Capacity) * 100
		if math.IsNaN(utilization) || math.IsInf(utilization, 0) || utilization < 0 || utilization > 100 {
			addWarning("process_engine_counter_exceeds_capacity")
			continue
		}
		activity.UtilizationPercent = utilization
		result.Activities = append(result.Activities, activity)
	}
	sort.Slice(result.Activities, func(i, j int) bool {
		left, right := result.Activities[i], result.Activities[j]
		if left.Process.PID != right.Process.PID {
			return left.Process.PID < right.Process.PID
		}
		if left.Process.StartTimeUnixNano != right.Process.StartTimeUnixNano {
			return left.Process.StartTimeUnixNano < right.Process.StartTimeUnixNano
		}
		if left.PCIAddress != right.PCIAddress {
			return left.PCIAddress < right.PCIAddress
		}
		if left.ClientID != right.ClientID {
			return left.ClientID < right.ClientID
		}
		if left.Driver != right.Driver {
			return left.Driver < right.Driver
		}
		return left.Engine < right.Engine
	})

	if len(result.Activities) == 0 {
		if eligibleClients > 0 || len(warningSet) > 0 {
			return finish(LinuxProcessActivityPartial)
		}
		return finish(LinuxProcessActivityUnavailable)
	}
	if len(warningSet) > 0 {
		return finish(LinuxProcessActivityPartial)
	}
	return finish(LinuxProcessActivityOK)
}

func linuxClientActivityKey(identity LinuxClientIdentity) string {
	if identity.PCIAddress != "" {
		if normalized, valid := normalizeLinuxPCIAddress(identity.PCIAddress); valid {
			identity.PCIAddress = normalized
		}
	}
	return identity.Key()
}

// Package gpuactivity parses conservative, read-only GPU activity sources.
package gpuactivity

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// LinuxFDInfoMaxBytes bounds each /proc/<pid>/fdinfo/<fd> read.
	LinuxFDInfoMaxBytes = 16 * 1024
	linuxFDInfoMaxLine  = 512
	linuxFDInfoMaxLines = 256
	LinuxMaxEngines     = 64
	linuxMaxEngineKey   = 64
)

var (
	ErrLinuxFDInfoTooLarge      = errors.New("DRM fdinfo exceeds the size limit")
	ErrLinuxFDInfoNotDRM        = errors.New("fdinfo does not describe a DRM client")
	ErrLinuxFDInfoInvalidUTF8   = errors.New("DRM fdinfo is not valid UTF-8")
	ErrLinuxFDInfoTooManyLines  = errors.New("DRM fdinfo exceeds the line limit")
	ErrLinuxFDInfoMalformed     = errors.New("malformed DRM fdinfo")
	ErrLinuxFDInfoMissingDriver = errors.New("DRM fdinfo is missing drm-driver")
)

// LinuxClientIdentity follows the DRM fdinfo uniqueness rules. A client ID
// without a PCI address is treated as globally unique; when pdev is present,
// the pair (pdev, client ID) is the deduplication key.
type LinuxClientIdentity struct {
	PCIAddress string `json:"pci_address,omitempty"`
	ClientID   uint64 `json:"client_id"`
}

func (identity LinuxClientIdentity) Key() string {
	if identity.PCIAddress != "" {
		return "pci:" + identity.PCIAddress + "/client:" + strconv.FormatUint(identity.ClientID, 10)
	}
	return "global-client:" + strconv.FormatUint(identity.ClientID, 10)
}

// LinuxEngineUsage is a cumulative busy-time counter, not a percentage.
// Capacity defaults to one when the kernel omits drm-engine-capacity-*.
type LinuxEngineUsage struct {
	BusyNanoseconds uint64 `json:"busy_nanoseconds"`
	Capacity        uint64 `json:"capacity"`
}

// LinuxFDInfo is the standardised subset SOPTRAZ consumes from one DRM fdinfo.
// drm-client-id and engine counters are optional in the kernel contract;
// their absence is represented explicitly rather than treated as parse failure.
// Driver-specific keys and other DRM statistics are intentionally ignored.
type LinuxFDInfo struct {
	Driver          string
	Identity        LinuxClientIdentity
	Engines         map[string]LinuxEngineUsage
	clientIDPresent bool
}

// ParseLinuxFDInfo parses one bounded /proc/<pid>/fdinfo/<fd> payload.
// It accepts only standard DRM engine counters expressed in nanoseconds.
// Unknown and driver-specific fields are ignored, never guessed.
func ParseLinuxFDInfo(data []byte) (LinuxFDInfo, error) {
	result := LinuxFDInfo{Engines: map[string]LinuxEngineUsage{}}
	if len(data) > LinuxFDInfoMaxBytes {
		return result, ErrLinuxFDInfoTooLarge
	}
	if !utf8.Valid(data) {
		return result, ErrLinuxFDInfoInvalidUTF8
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 256), LinuxFDInfoMaxBytes)
	seen := map[string]struct{}{}
	capacities := map[string]uint64{}
	hasDRMFields := false
	lineNumber := 0

	for scanner.Scan() {
		lineNumber++
		if lineNumber > linuxFDInfoMaxLines {
			return result, ErrLinuxFDInfoTooManyLines
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.HasPrefix(line, "drm-") {
			hasDRMFields = true
		}
		if strings.HasPrefix(line, "drm-") && len(line) > linuxFDInfoMaxLine {
			return result, fmt.Errorf("%w at line %d: DRM field exceeds the line limit", ErrLinuxFDInfoMalformed, lineNumber)
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			if strings.HasPrefix(line, "drm-") {
				return result, fmt.Errorf("%w at line %d: missing colon", ErrLinuxFDInfoMalformed, lineNumber)
			}
			continue
		}
		key := line[:colon]
		if !strings.HasPrefix(key, "drm-") {
			continue
		}
		if strings.ContainsAny(key, " \t\r\n") {
			return result, fmt.Errorf("%w at line %d: whitespace in key", ErrLinuxFDInfoMalformed, lineNumber)
		}
		value := strings.TrimSpace(line[colon+1:])

		switch {
		case key == "drm-driver":
			if err := markLinuxFDInfoKey(seen, key, lineNumber); err != nil {
				return result, err
			}
			if value == "" || len(value) > 64 || hasControlCharacters(value) {
				return result, fmt.Errorf("%w at line %d: invalid drm-driver", ErrLinuxFDInfoMalformed, lineNumber)
			}
			result.Driver = value

		case key == "drm-pdev":
			if err := markLinuxFDInfoKey(seen, key, lineNumber); err != nil {
				return result, err
			}
			pdev, ok := normalizeLinuxPCIAddress(value)
			if !ok {
				return result, fmt.Errorf("%w at line %d: invalid drm-pdev", ErrLinuxFDInfoMalformed, lineNumber)
			}
			result.Identity.PCIAddress = pdev

		case key == "drm-client-id":
			if err := markLinuxFDInfoKey(seen, key, lineNumber); err != nil {
				return result, err
			}
			clientID, err := parseLinuxUint(value)
			if err != nil {
				return result, fmt.Errorf("%w at line %d: invalid drm-client-id", ErrLinuxFDInfoMalformed, lineNumber)
			}
			result.Identity.ClientID = clientID
			result.clientIDPresent = true

		case strings.HasPrefix(key, "drm-engine-capacity-"):
			if err := markLinuxFDInfoKey(seen, key, lineNumber); err != nil {
				return result, err
			}
			engine := strings.TrimPrefix(key, "drm-engine-capacity-")
			if !validLinuxEngineKey(engine) {
				return result, fmt.Errorf("%w at line %d: invalid engine capacity key", ErrLinuxFDInfoMalformed, lineNumber)
			}
			capacity, err := parseLinuxUint(value)
			if err != nil || capacity == 0 {
				return result, fmt.Errorf("%w at line %d: invalid engine capacity", ErrLinuxFDInfoMalformed, lineNumber)
			}
			capacities[engine] = capacity

		case strings.HasPrefix(key, "drm-engine-"):
			if err := markLinuxFDInfoKey(seen, key, lineNumber); err != nil {
				return result, err
			}
			engine := strings.TrimPrefix(key, "drm-engine-")
			if !validLinuxEngineKey(engine) {
				return result, fmt.Errorf("%w at line %d: invalid engine key", ErrLinuxFDInfoMalformed, lineNumber)
			}
			fields := strings.Fields(value)
			if len(fields) != 2 || fields[1] != "ns" {
				return result, fmt.Errorf("%w at line %d: engine counter must use ns", ErrLinuxFDInfoMalformed, lineNumber)
			}
			busy, err := parseLinuxUint(fields[0])
			if err != nil {
				return result, fmt.Errorf("%w at line %d: invalid engine counter", ErrLinuxFDInfoMalformed, lineNumber)
			}
			if len(result.Engines) >= LinuxMaxEngines {
				return result, fmt.Errorf("%w: too many engine counters", ErrLinuxFDInfoMalformed)
			}
			result.Engines[engine] = LinuxEngineUsage{BusyNanoseconds: busy, Capacity: 1}
		}
	}
	if err := scanner.Err(); err != nil {
		return result, fmt.Errorf("%w: line too long", ErrLinuxFDInfoMalformed)
	}
	if !hasDRMFields {
		return result, ErrLinuxFDInfoNotDRM
	}
	if result.Driver == "" {
		return result, ErrLinuxFDInfoMissingDriver
	}
	for engine, capacity := range capacities {
		usage, ok := result.Engines[engine]
		if !ok {
			return result, fmt.Errorf("%w: capacity without matching engine %q", ErrLinuxFDInfoMalformed, engine)
		}
		usage.Capacity = capacity
		result.Engines[engine] = usage
	}
	return result, nil
}

func markLinuxFDInfoKey(seen map[string]struct{}, key string, line int) error {
	if _, exists := seen[key]; exists {
		return fmt.Errorf("%w at line %d: duplicate %s", ErrLinuxFDInfoMalformed, line, key)
	}
	seen[key] = struct{}{}
	return nil
}

func parseLinuxUint(value string) (uint64, error) {
	if value == "" {
		return 0, ErrLinuxFDInfoMalformed
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return 0, ErrLinuxFDInfoMalformed
		}
	}
	return strconv.ParseUint(value, 10, 64)
}

func validLinuxEngineKey(value string) bool {
	if value == "" || len(value) > linuxMaxEngineKey {
		return false
	}
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '_' || character == '-' || character == '.') {
			return false
		}
	}
	return true
}

func normalizeLinuxPCIAddress(value string) (string, bool) {
	if len(value) != 12 || value[4] != ':' || value[7] != ':' || value[10] != '.' {
		return "", false
	}
	for index, character := range value {
		if index == 4 || index == 7 || index == 10 {
			continue
		}
		if !((character >= '0' && character <= '9') ||
			(character >= 'a' && character <= 'f') ||
			(character >= 'A' && character <= 'F')) {
			return "", false
		}
	}
	return strings.ToLower(value), true
}

func hasControlCharacters(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}

// LinuxProcessIdentity is internal correlation identity. StartTimeUnixNano is
// required so a reused PID is never treated as the same process.
type LinuxProcessIdentity struct {
	PID               int32 `json:"pid"`
	StartTimeUnixNano int64 `json:"-"`
}

// LinuxFDObservation represents one fdinfo read. Multiple descriptors may
// report the same DRM client identity and must not be summed.
type LinuxFDObservation struct {
	Process LinuxProcessIdentity
	Info    LinuxFDInfo
}

// LinuxClientAggregate combines duplicate descriptors without summing them.
// A client observed from multiple process identities is marked Shared and must
// not be attributed to any one process by callers.
type LinuxClientAggregate struct {
	Identity  LinuxClientIdentity
	Driver    string
	Engines   map[string]LinuxEngineUsage
	Processes []LinuxProcessIdentity
	Shared    bool
	Warnings  []string
}

type LinuxAggregation struct {
	Clients                    []LinuxClientAggregate
	InvalidObservations        int
	UnidentifiableObservations int
	NoEngineObservations       int
}

type linuxAggregateState struct {
	client         LinuxClientAggregate
	processes      map[LinuxProcessIdentity]struct{}
	invalidEngine  map[string]struct{}
	warnings       map[string]struct{}
	driverConflict bool
}

// AggregateLinuxFDObservations deduplicates repeated/shared descriptors by
// (drm-pdev, drm-client-id), or by globally unique client ID when pdev is absent.
// Per-engine counters are merged by maximum, never added. Conflicting capacity
// or driver metadata is marked unavailable rather than guessed.
func AggregateLinuxFDObservations(observations []LinuxFDObservation) LinuxAggregation {
	states := map[string]*linuxAggregateState{}
	result := LinuxAggregation{}

	for _, observation := range observations {
		if observation.Process.PID <= 0 || observation.Process.StartTimeUnixNano <= 0 ||
			observation.Info.Driver == "" {
			result.InvalidObservations++
			continue
		}
		if !observation.Info.clientIDPresent {
			result.UnidentifiableObservations++
			continue
		}
		if len(observation.Info.Engines) == 0 {
			result.NoEngineObservations++
		}
		key := observation.Info.Identity.Key()
		state := states[key]
		if state == nil {
			state = &linuxAggregateState{
				client: LinuxClientAggregate{
					Identity: observation.Info.Identity,
					Driver:   observation.Info.Driver,
					Engines:  map[string]LinuxEngineUsage{},
				},
				processes:     map[LinuxProcessIdentity]struct{}{},
				invalidEngine: map[string]struct{}{},
				warnings:      map[string]struct{}{},
			}
			states[key] = state
		} else if state.client.Driver != observation.Info.Driver {
			state.client.Driver = ""
			state.driverConflict = true
			for engine := range state.client.Engines {
				delete(state.client.Engines, engine)
				state.invalidEngine[engine] = struct{}{}
			}
			state.warnings["driver_conflict"] = struct{}{}
		}

		state.processes[observation.Process] = struct{}{}
		if state.driverConflict {
			continue
		}
		for engine, usage := range observation.Info.Engines {
			if _, invalid := state.invalidEngine[engine]; invalid {
				continue
			}
			previous, exists := state.client.Engines[engine]
			if !exists {
				state.client.Engines[engine] = usage
				continue
			}
			if previous.Capacity != usage.Capacity {
				delete(state.client.Engines, engine)
				state.invalidEngine[engine] = struct{}{}
				state.warnings["engine_capacity_conflict"] = struct{}{}
				continue
			}
			if usage.BusyNanoseconds > previous.BusyNanoseconds {
				previous.BusyNanoseconds = usage.BusyNanoseconds
				state.client.Engines[engine] = previous
			}
		}
	}

	for _, state := range states {
		for process := range state.processes {
			state.client.Processes = append(state.client.Processes, process)
		}
		sort.Slice(state.client.Processes, func(i, j int) bool {
			if state.client.Processes[i].PID != state.client.Processes[j].PID {
				return state.client.Processes[i].PID < state.client.Processes[j].PID
			}
			return state.client.Processes[i].StartTimeUnixNano < state.client.Processes[j].StartTimeUnixNano
		})
		state.client.Shared = len(state.client.Processes) > 1
		for warning := range state.warnings {
			state.client.Warnings = append(state.client.Warnings, warning)
		}
		sort.Strings(state.client.Warnings)
		result.Clients = append(result.Clients, state.client)
	}
	sort.Slice(result.Clients, func(i, j int) bool {
		return result.Clients[i].Identity.Key() < result.Clients[j].Identity.Key()
	})
	return result
}

// RetainLinuxMonotonicCounter handles DRM drivers whose reported busy-time
// counter may temporarily move backwards. The previous maximum is retained
// until a later sample reaches or exceeds it.
func RetainLinuxMonotonicCounter(previous, current uint64) (value uint64, advanced bool) {
	if current < previous {
		return previous, false
	}
	return current, true
}

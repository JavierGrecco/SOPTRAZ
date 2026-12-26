//go:build windows

package gpuactivity

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsGPUCounterEnglishWildcard = `\GPU Engine(*)\Utilization Percentage`
	windowsPDHMoreData               = 0x800007D2
	windowsPDHInvalidPath            = 0xC0000BC4
	windowsPDHNoData                 = 0x800007D5
	windowsPDHFormatDouble           = 0x00000200
	windowsPDHRefreshCounters        = 0x00000004
	windowsPDHMaxBufferBytes         = 8 * 1024 * 1024
	windowsPDHMaxCounterInfoBytes    = 64 * 1024
	windowsPDHMaxPathChars           = 4096
)

var (
	ErrWindowsGPUCounterSamplerClosed  = errors.New("Windows GPU counter sampler is closed")
	ErrWindowsGPUCounterSampleTooSoon  = errors.New("Windows GPU counter sample interval must be at least one second")
	ErrWindowsGPUCounterPDHUnavailable = errors.New("Windows PDH GPU Engine counter is unavailable")
	ErrWindowsGPUCounterPDHFailure     = errors.New("Windows PDH GPU Engine query failed")
	ErrWindowsGPUCounterPDHBufferLimit = errors.New("Windows PDH expansion buffer exceeded its safety limit")

	windowsPDHDLL                      = windows.NewLazySystemDLL("pdh.dll")
	windowsPDHOpenQueryW               = windowsPDHDLL.NewProc("PdhOpenQueryW")
	windowsPDHAddEnglishCounterW       = windowsPDHDLL.NewProc("PdhAddEnglishCounterW")
	windowsPDHAddCounterW              = windowsPDHDLL.NewProc("PdhAddCounterW")
	windowsPDHGetCounterInfoW          = windowsPDHDLL.NewProc("PdhGetCounterInfoW")
	windowsPDHExpandWildCardPathW      = windowsPDHDLL.NewProc("PdhExpandWildCardPathW")
	windowsPDHRemoveCounter            = windowsPDHDLL.NewProc("PdhRemoveCounter")
	windowsPDHCollectQueryData         = windowsPDHDLL.NewProc("PdhCollectQueryData")
	windowsPDHGetFormattedCounterValue = windowsPDHDLL.NewProc("PdhGetFormattedCounterValue")
	windowsPDHCloseQuery               = windowsPDHDLL.NewProc("PdhCloseQuery")
)

type pdhCounterInfoHeader struct {
	length        uint32
	counterType   uint32
	version       uint32
	status        uint32
	scale         int32
	defaultScale  int32
	userData      uintptr
	queryUserData uintptr
	fullPath      uintptr
}

type pdhFormattedCounterValue struct {
	status      uint32
	doubleValue float64
}

type windowsGPUInstanceCounter struct {
	path         string
	instanceName string
	identity     WindowsGPUCounterInstance
	handle       uintptr
	samples      uint8
}

type WindowsGPUCounterSampler struct {
	mu               sync.Mutex
	query            uintptr
	localizedPattern string
	targetPIDs       []int32
	targetWarnings   []string
	counters         map[string]*windowsGPUInstanceCounter
	lastCollect      time.Time
	closed           bool
}

func OpenWindowsGPUCounterSampler(ctx context.Context, targetPIDs []int32) (*WindowsGPUCounterSampler, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targets, warnings, err := normalizeWindowsGPUTargetPIDs(targetPIDs)
	if err != nil {
		return nil, err
	}
	if err := findWindowsPDHProcedures(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrWindowsGPUCounterPDHUnavailable, err)
	}
	sampler := &WindowsGPUCounterSampler{
		targetPIDs:     targets,
		targetWarnings: warnings,
		counters:       make(map[string]*windowsGPUInstanceCounter),
	}
	var query uintptr
	status, _, _ := windowsPDHOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&query)))
	runtime.KeepAlive(&query)
	if uint32(status) != 0 || query == 0 {
		if query != 0 {
			_, _, _ = windowsPDHCloseQuery.Call(query)
		}
		return nil, windowsPDHStatusError("PdhOpenQueryW", status)
	}
	sampler.query = query

	fail := func(cause error) (*WindowsGPUCounterSampler, error) {
		_ = sampler.Close()
		return nil, cause
	}
	sampler.localizedPattern, err = localizeWindowsPDHWildcard(sampler.query)
	if err != nil {
		return fail(err)
	}
	_, _, enumerationWarnings, err := sampler.refreshCounters()
	if err != nil {
		return fail(err)
	}
	sampler.targetWarnings = append(sampler.targetWarnings, enumerationWarnings...)
	if len(sampler.counters) > 0 {
		status, _, _ = windowsPDHCollectQueryData.Call(sampler.query)
		if uint32(status) == windowsPDHNoData {
			sampler.targetWarnings = appendUniqueWindowsGPUWarning(sampler.targetWarnings, "pdh_initial_sample_no_data")
		} else if uint32(status) != 0 {
			return fail(windowsPDHStatusError("PdhCollectQueryData(first sample)", status))
		} else {
			for _, counter := range sampler.counters {
				counter.samples = 1
			}
		}
	}
	sampler.lastCollect = time.Now()
	return sampler, nil
}

func normalizeWindowsGPUTargetPIDs(input []int32) ([]int32, []string, error) {
	if len(input) == 0 {
		return nil, nil, ErrWindowsGPUCounterInvalidTargets
	}
	limit := len(input)
	warnings := []string{}
	if limit > WindowsGPUCounterMaxTargetInput {
		limit = WindowsGPUCounterMaxTargetInput
		warnings = append(warnings, "gpu_target_input_limit_reached")
	}
	targets := make([]int32, 0, min(limit, WindowsGPUCounterMaxTargets))
	seen := make(map[int32]struct{}, min(limit, WindowsGPUCounterMaxTargets))
	for _, pid := range input[:limit] {
		if pid <= 0 {
			warnings = appendUniqueWindowsGPUWarning(warnings, "invalid_target_pid")
			continue
		}
		if _, exists := seen[pid]; exists {
			continue
		}
		if len(targets) >= WindowsGPUCounterMaxTargets {
			warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_target_process_limit_reached")
			break
		}
		seen[pid] = struct{}{}
		targets = append(targets, pid)
	}
	if len(targets) == 0 {
		return nil, warnings, ErrWindowsGPUCounterInvalidTargets
	}
	sort.Strings(warnings)
	return targets, warnings, nil
}

// SetTargetPIDs narrows a live query to processes that retained the same PID
// and start-time identity across the host snapshots.
func (sampler *WindowsGPUCounterSampler) SetTargetPIDs(targetPIDs []int32) error {
	if sampler == nil {
		return ErrWindowsGPUCounterSamplerClosed
	}
	targets, warnings, err := normalizeWindowsGPUTargetPIDs(targetPIDs)
	if err != nil {
		return err
	}
	sampler.mu.Lock()
	defer sampler.mu.Unlock()
	if sampler.closed || sampler.query == 0 {
		return ErrWindowsGPUCounterSamplerClosed
	}
	sampler.targetPIDs = targets
	sampler.targetWarnings = warnings
	return nil
}

func (sampler *WindowsGPUCounterSampler) Sample(ctx context.Context) (WindowsGPUCounterSample, error) {
	unavailable := WindowsGPUCounterSample{
		CollectionStatus: WindowsGPUCounterCollectionUnavailable,
		Activities:       []WindowsGPUCounterValue{},
		Warnings:         []string{},
	}
	if sampler == nil {
		return unavailable, ErrWindowsGPUCounterSamplerClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sampler.mu.Lock()
	defer sampler.mu.Unlock()
	if sampler.closed || sampler.query == 0 {
		return unavailable, ErrWindowsGPUCounterSamplerClosed
	}
	if err := ctx.Err(); err != nil {
		return unavailable, err
	}
	if time.Since(sampler.lastCollect) < time.Second {
		return unavailable, ErrWindowsGPUCounterSampleTooSoon
	}
	enumerated, truncated, warnings, err := sampler.refreshCounters()
	if err != nil {
		return unavailable, err
	}
	now := time.Now()
	elapsed := now.Sub(sampler.lastCollect)
	noData := false
	if len(sampler.counters) > 0 {
		status, _, _ := windowsPDHCollectQueryData.Call(sampler.query)
		if uint32(status) == windowsPDHNoData {
			noData = true
			warnings = appendUniqueWindowsGPUWarning(warnings, "pdh_collect_no_data")
		} else if uint32(status) != 0 {
			return unavailable, windowsPDHStatusError("PdhCollectQueryData", status)
		}
	}
	sampler.lastCollect = now
	if err := ctx.Err(); err != nil {
		return unavailable, err
	}
	raw := make([]windowsGPUCounterRawValue, 0, len(sampler.counters))
	if !noData {
		for _, counter := range sampler.counters {
			counter.samples++
			if counter.samples < 2 {
				warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_counter_instance_waiting_for_second_sample")
				continue
			}
			value, counterStatus, valueOK := readWindowsPDHFormattedValue(counter.handle)
			if !valueOK {
				warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_counter_value_unavailable")
				continue
			}
			raw = append(raw, windowsGPUCounterRawValue{
				InstanceName:       counter.instanceName,
				CounterStatus:      counterStatus,
				UtilizationPercent: value,
			})
		}
	}
	warnings = append(warnings, sampler.targetWarnings...)
	return normalizeWindowsGPUCounterSample(raw, enumerated, sampler.targetPIDs, now, elapsed, truncated, warnings), nil
}

func (sampler *WindowsGPUCounterSampler) refreshCounters() (int, bool, []string, error) {
	paths, truncated, warnings, err := expandWindowsPDHWildcard(sampler.localizedPattern)
	if err != nil {
		return 0, false, warnings, err
	}
	current := make(map[string]struct{}, min(len(paths), WindowsGPUCounterMaxInstances))
	enumerated := 0
	for _, path := range paths {
		instanceName, ok := windowsGPUInstanceNameFromCounterPath(path)
		if !ok {
			warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_counter_path_malformed")
			continue
		}
		identity, err := ParseWindowsGPUCounterInstance(instanceName)
		if err != nil {
			warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_instance_name_malformed")
			continue
		}
		if !containsWindowsGPUPID(sampler.targetPIDs, identity.ProcessID) {
			continue
		}
		enumerated++
		if enumerated > WindowsGPUCounterMaxInstances {
			truncated = true
			warnings = appendUniqueWindowsGPUWarning(warnings, "gpu_instance_limit_reached")
			break
		}
		key := strings.ToLower(path)
		current[key] = struct{}{}
		if _, exists := sampler.counters[key]; exists {
			continue
		}
		handle, addErr := addWindowsPDHCounter(sampler.query, path)
		if addErr != nil {
			warnings = appendUniqueWindowsGPUWarning(warnings, "pdh_counter_add_failed")
			continue
		}
		sampler.counters[key] = &windowsGPUInstanceCounter{
			path: path, instanceName: instanceName, identity: identity, handle: handle,
		}
	}
	for key, counter := range sampler.counters {
		if _, exists := current[key]; exists {
			continue
		}
		status, _, _ := windowsPDHRemoveCounter.Call(counter.handle)
		if uint32(status) != 0 {
			return enumerated, truncated, warnings, windowsPDHStatusError("PdhRemoveCounter", status)
		}
		delete(sampler.counters, key)
	}
	return enumerated, truncated, warnings, nil
}

func localizeWindowsPDHWildcard(query uintptr) (string, error) {
	path, err := windows.UTF16PtrFromString(windowsGPUCounterEnglishWildcard)
	if err != nil {
		return "", err
	}
	var wildcardCounter uintptr
	status, _, _ := windowsPDHAddEnglishCounterW.Call(query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&wildcardCounter)))
	runtime.KeepAlive(path)
	runtime.KeepAlive(&wildcardCounter)
	if uint32(status) != 0 || wildcardCounter == 0 {
		return "", windowsPDHStatusError("PdhAddEnglishCounterW", status)
	}
	defer func() { _, _, _ = windowsPDHRemoveCounter.Call(wildcardCounter) }()
	return windowsPDHCounterFullPath(wildcardCounter)
}

func windowsPDHCounterFullPath(counter uintptr) (string, error) {
	size := uint32(0)
	status, _, _ := windowsPDHGetCounterInfoW.Call(counter, 0, uintptr(unsafe.Pointer(&size)), 0)
	if uint32(status) != windowsPDHMoreData || size < uint32(unsafe.Sizeof(pdhCounterInfoHeader{})) || size > windowsPDHMaxCounterInfoBytes {
		return "", windowsPDHStatusError("PdhGetCounterInfoW(size)", status)
	}
	buffer := make([]byte, int(size))
	actualSize := size
	status, _, _ = windowsPDHGetCounterInfoW.Call(counter, 0, uintptr(unsafe.Pointer(&actualSize)), uintptr(unsafe.Pointer(&buffer[0])))
	runtime.KeepAlive(buffer)
	if uint32(status) != 0 {
		return "", windowsPDHStatusError("PdhGetCounterInfoW(data)", status)
	}
	header := (*pdhCounterInfoHeader)(unsafe.Pointer(&buffer[0]))
	fullPath, ok := readWindowsPDHUTF16Pointer(buffer, header.fullPath, windowsPDHMaxPathChars)
	runtime.KeepAlive(buffer)
	if !ok || fullPath == "" {
		return "", errors.New("PDH returned an invalid localized counter path")
	}
	return fullPath, nil
}

func expandWindowsPDHWildcard(localizedPath string) ([]string, bool, []string, error) {
	path, err := windows.UTF16PtrFromString(localizedPath)
	if err != nil {
		return nil, false, nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		charCount := uint32(0)
		status, _, _ := windowsPDHExpandWildCardPathW.Call(0, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&charCount)), windowsPDHRefreshCounters)
		runtime.KeepAlive(path)
		if uint32(status) == windowsPDHInvalidPath {
			return []string{}, false, []string{"pdh_no_matching_gpu_engine_instances"}, nil
		}
		if uint32(status) != windowsPDHMoreData && uint32(status) != 0 {
			return nil, false, nil, windowsPDHStatusError("PdhExpandWildCardPathW(size)", status)
		}
		if charCount == 0 {
			return []string{}, false, []string{"pdh_no_matching_gpu_engine_instances"}, nil
		}
		if uint64(charCount)*2 > windowsPDHMaxBufferBytes {
			return nil, true, []string{"pdh_expanded_path_buffer_limit_reached"}, ErrWindowsGPUCounterPDHBufferLimit
		}
		buffer := make([]uint16, int(charCount))
		actualCount := charCount
		status, _, _ = windowsPDHExpandWildCardPathW.Call(0, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&actualCount)), windowsPDHRefreshCounters)
		runtime.KeepAlive(path)
		runtime.KeepAlive(buffer)
		if uint32(status) == windowsPDHMoreData {
			continue
		}
		if uint32(status) == windowsPDHInvalidPath {
			return []string{}, false, []string{"pdh_no_matching_gpu_engine_instances"}, nil
		}
		if uint32(status) != 0 {
			return nil, false, nil, windowsPDHStatusError("PdhExpandWildCardPathW(data)", status)
		}
		paths, pathsTruncated, parseErr := parseWindowsPDHMultiString(buffer)
		if parseErr != nil {
			return nil, false, nil, parseErr
		}
		if pathsTruncated {
			return paths, true, []string{"gpu_instance_limit_reached"}, nil
		}
		return paths, false, nil, nil
	}
	return nil, true, []string{"pdh_expanded_paths_changed_during_read"}, ErrWindowsGPUCounterPDHBufferLimit
}

func parseWindowsPDHMultiString(values []uint16) ([]string, bool, error) {
	if len(values) < 2 {
		return nil, false, errors.New("PDH returned a malformed multi-string path list")
	}
	result := make([]string, 0, min(len(values)/64, WindowsGPUCounterMaxInstances))
	for position := 0; position < len(values); {
		start := position
		for position < len(values) && values[position] != 0 {
			position++
		}
		if position >= len(values) {
			return nil, false, errors.New("PDH path list is not double-null terminated")
		}
		if position == start {
			return result, false, nil
		}
		if position-start > windowsPDHMaxPathChars {
			return nil, false, errors.New("PDH counter path exceeds the length limit")
		}
		if len(result) >= WindowsGPUCounterMaxInstances {
			return result, true, nil
		}
		result = append(result, windows.UTF16ToString(values[start:position]))
		position++
	}
	return nil, false, errors.New("PDH path list is not double-null terminated")
}

func windowsGPUInstanceNameFromCounterPath(path string) (string, bool) {
	close := strings.LastIndex(path, ")")
	if close < 0 || close+1 >= len(path) || path[close+1] != '\\' {
		return "", false
	}
	lastSeparator := strings.LastIndex(path[:close], "\\")
	if lastSeparator < 0 {
		return "", false
	}
	openRelative := strings.LastIndex(path[lastSeparator+1:close], "(")
	if openRelative < 0 {
		return "", false
	}
	open := lastSeparator + 1 + openRelative
	if open+1 >= close {
		return "", false
	}
	return path[open+1 : close], true
}

func addWindowsPDHCounter(query uintptr, path string) (uintptr, error) {
	counterPath, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var handle uintptr
	status, _, _ := windowsPDHAddCounterW.Call(query, uintptr(unsafe.Pointer(counterPath)), 0, uintptr(unsafe.Pointer(&handle)))
	runtime.KeepAlive(counterPath)
	runtime.KeepAlive(&handle)
	if uint32(status) != 0 || handle == 0 {
		return 0, windowsPDHStatusError("PdhAddCounterW", status)
	}
	return handle, nil
}

func readWindowsPDHFormattedValue(counter uintptr) (float64, uint32, bool) {
	var value pdhFormattedCounterValue
	status, _, _ := windowsPDHGetFormattedCounterValue.Call(counter, windowsPDHFormatDouble, 0, uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(&value)
	if uint32(status) != 0 {
		return 0, 0, false
	}
	if value.status != windowsPDHCStatusValidData && value.status != windowsPDHCStatusNewData {
		return 0, value.status, false
	}
	return value.doubleValue, value.status, true
}

func readWindowsPDHUTF16Pointer(buffer []byte, address uintptr, maxUnits int) (string, bool) {
	if len(buffer) == 0 || address == 0 || maxUnits <= 0 {
		return "", false
	}
	base := uintptr(unsafe.Pointer(&buffer[0]))
	end := base + uintptr(len(buffer))
	if end < base || address < base || address >= end || (address-base)%2 != 0 {
		return "", false
	}
	offset := int(address - base)
	units := (len(buffer) - offset) / 2
	if units > maxUnits {
		units = maxUnits
	}
	if units <= 0 {
		return "", false
	}
	values := make([]uint16, 0, units)
	for index := 0; index < units; index++ {
		value := binary.LittleEndian.Uint16(buffer[offset+index*2 : offset+index*2+2])
		if value == 0 {
			return windows.UTF16ToString(values), true
		}
		values = append(values, value)
	}
	return "", false
}

func containsWindowsGPUPID(targets []int32, pid int32) bool {
	for _, target := range targets {
		if target == pid {
			return true
		}
	}
	return false
}

func (sampler *WindowsGPUCounterSampler) Close() error {
	if sampler == nil {
		return nil
	}
	sampler.mu.Lock()
	if sampler.closed {
		sampler.mu.Unlock()
		return nil
	}
	sampler.closed = true
	query := sampler.query
	sampler.query = 0
	sampler.counters = nil
	sampler.mu.Unlock()
	if query == 0 {
		return nil
	}
	status, _, _ := windowsPDHCloseQuery.Call(query)
	if uint32(status) != 0 {
		return windowsPDHStatusError("PdhCloseQuery", status)
	}
	return nil
}

func findWindowsPDHProcedures() error {
	for _, procedure := range []*windows.LazyProc{
		windowsPDHOpenQueryW,
		windowsPDHAddEnglishCounterW,
		windowsPDHAddCounterW,
		windowsPDHGetCounterInfoW,
		windowsPDHExpandWildCardPathW,
		windowsPDHRemoveCounter,
		windowsPDHCollectQueryData,
		windowsPDHGetFormattedCounterValue,
		windowsPDHCloseQuery,
	} {
		if err := procedure.Find(); err != nil {
			return err
		}
	}
	return nil
}

func windowsPDHStatusError(operation string, status uintptr) error {
	return fmt.Errorf("%w: %s returned 0x%08X", ErrWindowsGPUCounterPDHFailure, operation, uint32(status))
}

func appendUniqueWindowsGPUWarning(values []string, code string) []string {
	for _, value := range values {
		if value == code {
			return values
		}
	}
	values = append(values, code)
	sort.Strings(values)
	return values
}

package systemactivity

import (
	"context"
	"runtime"
	"sort"
	"strings"
	"time"

	gopsutilcpu "github.com/shirou/gopsutil/v4/cpu"
	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
	gopsutilmem "github.com/shirou/gopsutil/v4/mem"
	gopsutilnet "github.com/shirou/gopsutil/v4/net"
)

const maxNativeCounterEntries = 64

type nativeSource struct{}

// NewNativeSource returns the local read-only system metrics provider.
func NewNativeSource() Source {
	return nativeSource{}
}

func (nativeSource) Capture(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	snapshot := Snapshot{
		CapturedAt:           time.Now(),
		MemoryPressureStatus: MemoryPressureUnsupported,
		Disks:                []DiskCounters{},
		NetworkInterfaces:    []NetworkCounters{},
		Warnings:             []Warning{},
	}
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}

	cpuTimes, err := gopsutilcpu.TimesWithContext(ctx, false)
	if err != nil {
		addNativeWarning(&snapshot, "cpu", "cpu_counters_unavailable", "El sistema no permitió consultar los contadores acumulados de CPU.")
	} else if len(cpuTimes) == 0 {
		addNativeWarning(&snapshot, "cpu", "cpu_counters_empty", "La API de CPU no devolvió contadores.")
	} else {
		snapshot.CPU = aggregateCPUTimes(cpuTimes)
	}
	if err := ctx.Err(); err != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, err
	}

	memory, err := gopsutilmem.VirtualMemoryWithContext(ctx)
	if err != nil || memory == nil {
		addNativeWarning(&snapshot, "memory", "memory_counters_unavailable", "El sistema no permitió consultar los contadores de memoria RAM.")
	} else {
		snapshot.Memory = &MemoryCounters{
			TotalBytes:     memory.Total,
			AvailableBytes: memory.Available,
			UsedBytes:      memory.Used,
			UsedPercent:    memory.UsedPercent,
		}
	}
	if err := ctx.Err(); err != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, err
	}

	swap, err := gopsutilmem.SwapMemoryWithContext(ctx)
	if err != nil || swap == nil {
		addNativeWarning(&snapshot, "memory", "swap_counters_unavailable", "El sistema no permitió consultar los contadores de memoria virtual.")
	} else {
		snapshot.Swap = &SwapCounters{
			TotalBytes:  swap.Total,
			FreeBytes:   swap.Free,
			UsedBytes:   swap.Used,
			UsedPercent: swap.UsedPercent,
		}
	}
	if err := ctx.Err(); err != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, err
	}

	pressure, pressureStatus, pressureErr := captureMemoryPressure(ctx)
	if pressureErr != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, pressureErr
	}
	snapshot.MemoryPressure = pressure
	snapshot.MemoryPressureStatus = pressureStatus
	if err := ctx.Err(); err != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, err
	}

	disks, err := gopsutildisk.IOCountersWithContext(diskCountersContext(ctx, runtime.GOOS))
	if err != nil {
		addNativeWarning(&snapshot, "disk", "disk_counters_unavailable", "La API de almacenamiento no permitió consultar los contadores acumulados de E/S.")
	} else if len(disks) == 0 {
		addNativeWarning(&snapshot, "disk", "disk_counters_empty", "La API de almacenamiento no devolvió dispositivos con contadores de E/S.")
	} else {
		names := make([]string, 0, len(disks))
		for name := range disks {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) > maxNativeCounterEntries {
			names = names[:maxNativeCounterEntries]
			addNativeWarning(&snapshot, "disk", "disk_native_limit", "La enumeración nativa de almacenamiento superó el límite de dispositivos inspeccionados.")
		}
		for _, key := range names {
			item := disks[key]
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = strings.TrimSpace(key)
			}
			snapshot.Disks = append(snapshot.Disks, DiskCounters{
				Name:                  name,
				ReadBytes:             item.ReadBytes,
				WriteBytes:            item.WriteBytes,
				ReadOperations:        item.ReadCount,
				WriteOperations:       item.WriteCount,
				ReadTimeMilliseconds:  item.ReadTime,
				WriteTimeMilliseconds: item.WriteTime,
			})
		}
	}
	if err := ctx.Err(); err != nil {
		snapshot.CapturedAt = time.Now()
		return snapshot, err
	}

	network, err := gopsutilnet.IOCountersWithContext(ctx, true)
	if err != nil {
		addNativeWarning(&snapshot, "network", "network_counters_unavailable", "El sistema no permitió consultar los contadores acumulados por interfaz de red.")
	} else if len(network) == 0 {
		addNativeWarning(&snapshot, "network", "network_counters_empty", "La API de red no devolvió interfaces con contadores.")
	} else {
		sort.Slice(network, func(i, j int) bool { return network[i].Name < network[j].Name })
		if len(network) > maxNativeCounterEntries {
			network = network[:maxNativeCounterEntries]
			addNativeWarning(&snapshot, "network", "network_native_limit", "La enumeración nativa de red superó el límite de interfaces inspeccionadas.")
		}
		for _, item := range network {
			snapshot.NetworkInterfaces = append(snapshot.NetworkInterfaces, NetworkCounters{
				Name:            item.Name,
				BytesReceived:   item.BytesRecv,
				BytesSent:       item.BytesSent,
				PacketsReceived: item.PacketsRecv,
				PacketsSent:     item.PacketsSent,
				ReceiveErrors:   item.Errin,
				SendErrors:      item.Errout,
				ReceiveDrops:    item.Dropin,
				SendDrops:       item.Dropout,
			})
		}
	}
	snapshot.CapturedAt = time.Now()
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	return snapshot, nil
}

func diskCountersContext(ctx context.Context, goos string) context.Context {
	if goos != "windows" {
		return ctx
	}
	// gopsutil v4.26.10 historically returns Windows disk times in
	// whole seconds. Opt into millisecond units until upstream makes
	// milliseconds the default (planned removal of the key: Feb 2027).
	return context.WithValue(ctx, gopsutildisk.WillBeDeletedOptInWindowsIOTimeMs, true)
}

func aggregateCPUTimes(values []gopsutilcpu.TimesStat) *CPUCounters {
	result := &CPUCounters{}
	for _, value := range values {
		result.User += value.User
		result.System += value.System
		result.Idle += value.Idle
		result.Nice += value.Nice
		result.IOWait += value.Iowait
		result.IRQ += value.Irq
		result.SoftIRQ += value.Softirq
		result.Steal += value.Steal
		result.Guest += value.Guest
		result.GuestNice += value.GuestNice
	}
	return result
}

func addNativeWarning(snapshot *Snapshot, source, code, message string) {
	snapshot.Warnings = append(snapshot.Warnings, Warning{
		Source:  source,
		Code:    code,
		Count:   1,
		Message: message,
	})
}

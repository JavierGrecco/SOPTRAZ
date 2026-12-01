// Package fieldinventory gathers a bounded, read-only snapshot of host resources.
package fieldinventory

import (
	"context"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	gopsutilcpu "github.com/shirou/gopsutil/v4/cpu"
	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
	gopsutilmem "github.com/shirou/gopsutil/v4/mem"
	gopsutilnet "github.com/shirou/gopsutil/v4/net"
)

const (
	SchemaVersion = "1.0.0"
	maxVolumes    = 48
)

const (
	CollectionOK          = "ok"
	CollectionPartial     = "partial"
	CollectionUnavailable = "unavailable"
)

type Report struct {
	SchemaVersion    string        `json:"schema_version"`
	GeneratedAt      time.Time     `json:"generated_at"`
	CollectionStatus string        `json:"collection_status"`
	Host             HostInfo      `json:"host"`
	CPU              CPUInfo       `json:"cpu"`
	Memory           MemoryInfo    `json:"memory"`
	Volumes          []VolumeInfo  `json:"volumes"`
	Network          []NetworkInfo `json:"network"`
	Warnings         []Warning     `json:"warnings"`
	MutationsApplied bool          `json:"mutations_applied"`
	PrivacyNotice    string        `json:"privacy_notice"`
	ScopeNote        string        `json:"scope_note"`
}

type HostInfo struct {
	OS              string `json:"os,omitempty"`
	Platform        string `json:"platform,omitempty"`
	PlatformFamily  string `json:"platform_family,omitempty"`
	PlatformVersion string `json:"platform_version,omitempty"`
	KernelVersion   string `json:"kernel_version,omitempty"`
	Architecture    string `json:"architecture"`
	UptimeSeconds   uint64 `json:"uptime_seconds,omitempty"`
	ProcessCount    uint64 `json:"process_count,omitempty"`
}

type CPUInfo struct {
	ModelNames    []string `json:"model_names,omitempty"`
	VendorIDs     []string `json:"vendor_ids,omitempty"`
	PhysicalCores *int     `json:"physical_cores"`
	LogicalCores  *int     `json:"logical_cores"`
}

type MemoryInfo struct {
	Available       bool    `json:"available"`
	TotalBytes      uint64  `json:"total_bytes,omitempty"`
	AvailableBytes  uint64  `json:"available_bytes,omitempty"`
	UsedBytes       uint64  `json:"used_bytes,omitempty"`
	UsedPercent     float64 `json:"used_percent,omitempty"`
	SwapAvailable   bool    `json:"swap_available"`
	SwapTotalBytes  uint64  `json:"swap_total_bytes,omitempty"`
	SwapUsedBytes   uint64  `json:"swap_used_bytes,omitempty"`
	SwapUsedPercent float64 `json:"swap_used_percent,omitempty"`
}

type VolumeInfo struct {
	MountPoint  string  `json:"mount_point"`
	FileSystem  string  `json:"file_system,omitempty"`
	TotalBytes  uint64  `json:"total_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

type NetworkInfo struct {
	Name         string   `json:"name"`
	MTU          int      `json:"mtu,omitempty"`
	IsUp         bool     `json:"is_up"`
	Flags        []string `json:"flags,omitempty"`
	AddressCount int      `json:"address_count"`
	Addresses    []string `json:"addresses,omitempty"`
}

type Warning struct {
	Source  string `json:"source"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Collect uses operating-system APIs through gopsutil. It does not start child
// processes, open network connections, or mutate host settings.
func Collect(ctx context.Context, includeNetworkAddresses bool) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		GeneratedAt:      time.Now().UTC(),
		Host:              HostInfo{OS: runtime.GOOS, Architecture: runtime.GOARCH},
		CPU:               CPUInfo{ModelNames: []string{}, VendorIDs: []string{}},
		Volumes:           []VolumeInfo{},
		Network:           []NetworkInfo{},
		Warnings:          []Warning{},
		MutationsApplied:  false,
		ScopeNote:         "Snapshot local de solo lectura. No ejecuta comandos externos, no abre conexiones de red, no cambia configuraciones y no escribe en discos. No incluye todavía SMART, eventos detallados del sistema ni métricas individuales de cada proceso.",
	}
	if includeNetworkAddresses {
		report.PrivacyNotice = "No se recolectan hostname, ID de host ni direcciones MAC. Las IP locales se incluyen porque se solicitaron expresamente. Revisar los puntos de montaje y las direcciones antes de compartir el informe."
	} else {
		report.PrivacyNotice = "No se recolectan hostname, ID de host, direcciones MAC ni direcciones IP. Revisar los puntos de montaje antes de compartir el informe."
	}

	successfulSections := 0

	collectLocalHostMetadata(&report)
	successfulSections++

	cpuSectionAvailable := false
	cpuInfo, cpuErr := gopsutilcpu.InfoWithContext(ctx)
	if cpuErr != nil {
		addWarning(&report, "cpu", "cpu_model_unavailable", "No se pudo obtener el modelo del procesador.")
	} else {
		for _, item := range cpuInfo {
			report.CPU.ModelNames = append(report.CPU.ModelNames, strings.TrimSpace(item.ModelName))
			report.CPU.VendorIDs = append(report.CPU.VendorIDs, strings.TrimSpace(item.VendorID))
		}
		report.CPU.ModelNames = compactSorted(report.CPU.ModelNames)
		report.CPU.VendorIDs = compactSorted(report.CPU.VendorIDs)
		cpuSectionAvailable = true
	}
	physicalCores, physicalErr := gopsutilcpu.CountsWithContext(ctx, false)
	if physicalErr != nil {
		addWarning(&report, "cpu", "physical_cores_unavailable", "No se pudo determinar la cantidad de núcleos físicos.")
	} else {
		report.CPU.PhysicalCores = intPointer(physicalCores)
		cpuSectionAvailable = true
	}
	logicalCores, logicalErr := gopsutilcpu.CountsWithContext(ctx, true)
	if logicalErr != nil {
		addWarning(&report, "cpu", "logical_cores_unavailable", "No se pudo determinar la cantidad de procesadores lógicos.")
	} else {
		report.CPU.LogicalCores = intPointer(logicalCores)
		cpuSectionAvailable = true
	}
	if cpuSectionAvailable {
		successfulSections++
	}

	memorySectionAvailable := false
	virtualMemory, memoryErr := gopsutilmem.VirtualMemoryWithContext(ctx)
	if memoryErr != nil {
		addWarning(&report, "memory", "memory_unavailable", "No se pudo obtener el estado de la memoria RAM.")
	} else if virtualMemory != nil {
		report.Memory.Available = true
		report.Memory.TotalBytes = virtualMemory.Total
		report.Memory.AvailableBytes = virtualMemory.Available
		report.Memory.UsedBytes = virtualMemory.Used
		if finite(virtualMemory.UsedPercent) {
			report.Memory.UsedPercent = virtualMemory.UsedPercent
		}
		memorySectionAvailable = true
	}
	swapMemory, swapErr := gopsutilmem.SwapMemoryWithContext(ctx)
	if swapErr != nil {
		addWarning(&report, "memory", "swap_unavailable", "No se pudo obtener el estado de la memoria virtual.")
	} else if swapMemory != nil {
		report.Memory.SwapAvailable = true
		report.Memory.SwapTotalBytes = swapMemory.Total
		report.Memory.SwapUsedBytes = swapMemory.Used
		if finite(swapMemory.UsedPercent) {
			report.Memory.SwapUsedPercent = swapMemory.UsedPercent
		}
		memorySectionAvailable = true
	}
	if memorySectionAvailable {
		successfulSections++
	}

	partitions, diskErr := gopsutildisk.PartitionsWithContext(ctx, true)
	if diskErr != nil {
		addWarning(&report, "storage", "volumes_unavailable", "No se pudo enumerar el almacenamiento montado.")
	} else {
		successfulSections++
		seenMountPoints := make(map[string]struct{}, len(partitions))
		for _, partition := range partitions {
			mountPoint := strings.TrimSpace(partition.Mountpoint)
			if mountPoint == "" || !shouldIncludePartition(partition) {
				continue
			}
			if _, exists := seenMountPoints[mountPoint]; exists {
				continue
			}
			seenMountPoints[mountPoint] = struct{}{}
			if len(report.Volumes) >= maxVolumes {
				addWarning(&report, "storage", "volume_limit_reached", "Se alcanzó el límite de volúmenes incluidos en el informe.")
				break
			}
			usage, usageErr := gopsutildisk.UsageWithContext(ctx, mountPoint)
			if usageErr != nil || usage == nil {
				addWarning(&report, "storage", "volume_usage_unavailable", "No se pudo medir el espacio de uno o más volúmenes.")
				continue
			}
			usedPercent := usage.UsedPercent
			if !finite(usedPercent) {
				usedPercent = 0
				addWarning(&report, "storage", "volume_usage_incomplete", "Uno o más volúmenes devolvieron métricas incompletas.")
			}
			report.Volumes = append(report.Volumes, VolumeInfo{
				MountPoint:  mountPoint,
				FileSystem:  partition.Fstype,
				TotalBytes:  usage.Total,
				FreeBytes:   usage.Free,
				UsedBytes:   usage.Used,
				UsedPercent: usedPercent,
			})
		}
	}
	sort.Slice(report.Volumes, func(i, j int) bool {
		return report.Volumes[i].MountPoint < report.Volumes[j].MountPoint
	})

	interfaces, networkErr := gopsutilnet.InterfacesWithContext(ctx)
	if networkErr != nil {
		addWarning(&report, "network", "interfaces_unavailable", "No se pudo enumerar las interfaces de red.")
	} else {
		successfulSections++
		for _, item := range interfaces {
			networkItem := NetworkInfo{
				Name:         item.Name,
				MTU:          item.MTU,
				Flags:        append([]string{}, item.Flags...),
				AddressCount: len(item.Addrs),
			}
			for _, flag := range item.Flags {
				if flag == "up" {
					networkItem.IsUp = true
				}
			}
			if includeNetworkAddresses {
				for _, address := range item.Addrs {
					value := strings.TrimSpace(address.Addr)
					if value != "" {
						networkItem.Addresses = append(networkItem.Addresses, value)
					}
				}
				sort.Strings(networkItem.Addresses)
			}
			sort.Strings(networkItem.Flags)
			report.Network = append(report.Network, networkItem)
		}
	}
	sort.Slice(report.Network, func(i, j int) bool {
		return report.Network[i].Name < report.Network[j].Name
	})

	switch {
	case successfulSections == 0:
		report.CollectionStatus = CollectionUnavailable
	case successfulSections < 5 || len(report.Warnings) > 0:
		report.CollectionStatus = CollectionPartial
	default:
		report.CollectionStatus = CollectionOK
	}
	sort.Slice(report.Warnings, func(i, j int) bool {
		if report.Warnings[i].Source == report.Warnings[j].Source {
			return report.Warnings[i].Code < report.Warnings[j].Code
		}
		return report.Warnings[i].Source < report.Warnings[j].Source
	})
	return report
}

func addWarning(report *Report, source, code, message string) {
	for _, item := range report.Warnings {
		if item.Source == source && item.Code == code {
			return
		}
	}
	report.Warnings = append(report.Warnings, Warning{Source: source, Code: code, Message: message})
}

func compactSorted(values []string) []string {
	set := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := set[value]; exists {
			continue
		}
		set[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func intPointer(value int) *int {
	return &value
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}


// Linux exposes these read-only facts as local kernel and distribution files.
// Other systems still report their Go-native OS and architecture until their
// dedicated, command-free version adapters are added.
func collectLocalHostMetadata(report *Report) {
	if runtime.GOOS != "linux" {
		return
	}
	if contents, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(contents), "\n") {
			key, value, found := strings.Cut(strings.TrimSpace(line), "=")
			if !found {
				continue
			}
			value = strings.Trim(strings.TrimSpace(value), "\"'")
			switch key {
			case "PRETTY_NAME":
				report.Host.Platform = value
			case "VERSION_ID":
				report.Host.PlatformVersion = value
			}
		}
	}
	if contents, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		report.Host.KernelVersion = strings.TrimSpace(string(contents))
	}
	if contents, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(contents))
		if len(fields) > 0 {
			if seconds, parseErr := strconv.ParseFloat(fields[0], 64); parseErr == nil && seconds >= 0 && finite(seconds) {
				report.Host.UptimeSeconds = uint64(seconds)
			}
		}
	}
	if entries, err := os.ReadDir("/proc"); err == nil {
		var count uint64
		for _, entry := range entries {
			if _, parseErr := strconv.ParseUint(entry.Name(), 10, 32); parseErr == nil {
				count++
			}
		}
		report.Host.ProcessCount = count
	}
}


func shouldIncludePartition(partition gopsutildisk.PartitionStat) bool {
	filesystem := strings.ToLower(strings.TrimSpace(partition.Fstype))
	switch filesystem {
	case "proc", "sysfs", "devtmpfs", "devpts", "tmpfs", "cgroup", "cgroup2",
		"securityfs", "pstore", "debugfs", "tracefs", "mqueue", "hugetlbfs",
		"fusectl", "configfs", "nsfs", "bpf":
		return false
	}
	if runtime.GOOS == "linux" {
		mountPoint := strings.TrimRight(strings.ToLower(strings.TrimSpace(partition.Mountpoint)), "/")
		for _, prefix := range []string{"/proc", "/sys", "/dev", "/run"} {
			if mountPoint == prefix || strings.HasPrefix(mountPoint, prefix+"/") {
				return false
			}
		}
	}
	return true
}

// Package systemactivity measures bounded host activity between two local snapshots.
package systemactivity

import (
	"context"
	"math"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion        = "1.2.0"
	DefaultInterval      = 3 * time.Second
	MinInterval          = time.Second
	MaxInterval          = 30 * time.Second
	MaxDiskDevices       = 16
	MaxNetworkInterfaces = 32
)

const (
	CollectionOK          = "ok"
	CollectionPartial     = "partial"
	CollectionUnavailable = "unavailable"
)

const (
	MemoryPressureAvailable   = "available"
	MemoryPressurePartial     = "partial"
	MemoryPressureUnavailable = "unavailable"
	MemoryPressureUnsupported = "unsupported"
)

// CPUCounters contains cumulative seconds returned by the operating system.
// The values are counters, not percentages.
type CPUCounters struct {
	User      float64
	System    float64
	Idle      float64
	Nice      float64
	IOWait    float64
	IRQ       float64
	SoftIRQ   float64
	Steal     float64
	Guest     float64
	GuestNice float64
}

type MemoryCounters struct {
	TotalBytes     uint64
	AvailableBytes uint64
	UsedBytes      uint64
	UsedPercent    float64
}

type SwapCounters struct {
	TotalBytes  uint64
	FreeBytes   uint64
	UsedBytes   uint64
	UsedPercent float64
}

// PressureStallCounters are the averages and cumulative stall time exported
// by Linux PSI. TotalStallMicroseconds is cumulative since boot.
type PressureStallCounters struct {
	Avg10Percent           float64
	Avg60Percent           float64
	Avg300Percent          float64
	TotalStallMicroseconds uint64
}

type MemoryPressureCounters struct {
	Source string
	Some   PressureStallCounters
	Full   *PressureStallCounters
}

// DiskCounters are cumulative counters for one operating-system disk object.
// ReadTimeMilliseconds and WriteTimeMilliseconds are normalized by the native
// adapter. Name is a local device label, not a stable physical-media identity.
type DiskCounters struct {
	Name                  string
	ReadBytes             uint64
	WriteBytes            uint64
	ReadOperations        uint64
	WriteOperations       uint64
	ReadTimeMilliseconds  uint64
	WriteTimeMilliseconds uint64
}

// NetworkCounters are cumulative counters for one operating-system interface.
// Interface names are included; addresses and hardware addresses are not.
type NetworkCounters struct {
	Name            string
	BytesReceived   uint64
	BytesSent       uint64
	PacketsReceived uint64
	PacketsSent     uint64
	ReceiveErrors   uint64
	SendErrors      uint64
	ReceiveDrops    uint64
	SendDrops       uint64
}

type Warning struct {
	Source  string `json:"source"`
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

type Snapshot struct {
	CapturedAt           time.Time
	CPU                  *CPUCounters
	Memory               *MemoryCounters
	Swap                 *SwapCounters
	MemoryPressure       *MemoryPressureCounters
	MemoryPressureStatus string
	Disks                []DiskCounters
	NetworkInterfaces    []NetworkCounters
	Warnings             []Warning
}

type Source interface {
	Capture(context.Context) (Snapshot, error)
}

type CPUReport struct {
	Available          bool     `json:"available"`
	UtilizationPercent *float64 `json:"utilization_percent,omitempty"`
	UserPercent        *float64 `json:"user_percent,omitempty"`
	SystemPercent      *float64 `json:"system_percent,omitempty"`
	IOWaitPercent      *float64 `json:"io_wait_percent,omitempty"`
}

type MemoryReport struct {
	Available           bool     `json:"available"`
	TotalBytes          uint64   `json:"total_bytes,omitempty"`
	UsedBytes           uint64   `json:"used_bytes,omitempty"`
	AvailableBytes      uint64   `json:"available_bytes,omitempty"`
	UsedPercent         *float64 `json:"used_percent,omitempty"`
	AvailableDeltaBytes *int64   `json:"available_delta_bytes,omitempty"`
	UsedDeltaBytes      *int64   `json:"used_delta_bytes,omitempty"`
	UsedPercentDelta    *float64 `json:"used_percent_delta,omitempty"`
}

type SwapReport struct {
	Available        bool     `json:"available"`
	TotalBytes       uint64   `json:"total_bytes,omitempty"`
	UsedBytes        uint64   `json:"used_bytes,omitempty"`
	FreeBytes        uint64   `json:"free_bytes,omitempty"`
	UsedPercent      *float64 `json:"used_percent,omitempty"`
	UsedDeltaBytes   *int64   `json:"used_delta_bytes,omitempty"`
	UsedPercentDelta *float64 `json:"used_percent_delta,omitempty"`
}

type MemoryPressureLevelReport struct {
	Avg10Percent           *float64 `json:"avg10_percent,omitempty"`
	Avg60Percent           *float64 `json:"avg60_percent,omitempty"`
	Avg300Percent          *float64 `json:"avg300_percent,omitempty"`
	TotalStallMicroseconds uint64   `json:"total_stall_microseconds"`
	StallDeltaMicroseconds *uint64  `json:"stall_delta_microseconds,omitempty"`
	StallPercentOfInterval *float64 `json:"stall_percent_of_interval,omitempty"`
}

type MemoryPressureReport struct {
	Status string                     `json:"status"`
	Source string                     `json:"source,omitempty"`
	Some   *MemoryPressureLevelReport `json:"some,omitempty"`
	Full   *MemoryPressureLevelReport `json:"full,omitempty"`
	Note   string                     `json:"note"`
}

type DiskActivity struct {
	Name                     string   `json:"name"`
	CounterScope             string   `json:"counter_scope"`
	BaselineAvailable        bool     `json:"baseline_available"`
	ReadBytesPerSecond       *float64 `json:"read_bytes_per_second,omitempty"`
	WriteBytesPerSecond      *float64 `json:"write_bytes_per_second,omitempty"`
	ReadOperationsPerSecond  *float64 `json:"read_operations_per_second,omitempty"`
	WriteOperationsPerSecond *float64 `json:"write_operations_per_second,omitempty"`
	ReadTimeMSPerOperation   *float64 `json:"read_time_ms_per_operation,omitempty"`
	WriteTimeMSPerOperation  *float64 `json:"write_time_ms_per_operation,omitempty"`
}

type NetworkActivity struct {
	Name                    string   `json:"name"`
	BaselineAvailable       bool     `json:"baseline_available"`
	ReceiveBytesPerSecond   *float64 `json:"receive_bytes_per_second,omitempty"`
	SendBytesPerSecond      *float64 `json:"send_bytes_per_second,omitempty"`
	ReceivePacketsPerSecond *float64 `json:"receive_packets_per_second,omitempty"`
	SendPacketsPerSecond    *float64 `json:"send_packets_per_second,omitempty"`
	ReceiveErrorsDelta      *uint64  `json:"receive_errors_delta,omitempty"`
	SendErrorsDelta         *uint64  `json:"send_errors_delta,omitempty"`
	ReceiveDropsDelta       *uint64  `json:"receive_drops_delta,omitempty"`
	SendDropsDelta          *uint64  `json:"send_drops_delta,omitempty"`
}

type Report struct {
	SchemaVersion            string               `json:"schema_version"`
	GeneratedAt              time.Time            `json:"generated_at"`
	CollectionStatus         string               `json:"collection_status"`
	RequestedIntervalSeconds float64              `json:"requested_interval_seconds"`
	ElapsedSeconds           float64              `json:"elapsed_seconds"`
	CPU                      CPUReport            `json:"cpu"`
	Memory                   MemoryReport         `json:"memory"`
	Swap                     SwapReport           `json:"swap"`
	MemoryPressure           MemoryPressureReport `json:"memory_pressure"`
	DiskCounterScope         string               `json:"disk_counter_scope"`
	DiskScopeNote            string               `json:"disk_scope_note"`
	DiskTimingNote           string               `json:"disk_timing_note"`
	Disks                    []DiskActivity       `json:"disks"`
	NetworkScopeNote         string               `json:"network_scope_note"`
	NetworkInterfaces        []NetworkActivity    `json:"network_interfaces"`
	Warnings                 []Warning            `json:"warnings"`
	MutationsApplied         bool                 `json:"mutations_applied"`
	PrivacyNotice            string               `json:"privacy_notice"`
	InterpretationNote       string               `json:"interpretation_note"`
}

type waitFunc func(context.Context, time.Duration) error

// Collect captures two samples and computes rates from actual elapsed time.
func Collect(ctx context.Context, source Source, interval time.Duration) Report {
	return collectWithWait(ctx, source, interval, waitInterval)
}

func collectWithWait(ctx context.Context, source Source, interval time.Duration, wait waitFunc) Report {
	report := newReport(interval)
	if ctx == nil {
		ctx = context.Background()
	}
	if source == nil {
		addWarning(&report, Warning{Source: "collection", Code: "source_unavailable", Message: "No hay una fuente de métricas configurada."})
		report.CollectionStatus = CollectionUnavailable
		return report
	}
	if interval < MinInterval || interval > MaxInterval || interval%time.Second != 0 {
		addWarning(&report, Warning{Source: "collection", Code: "interval_invalid", Message: "El intervalo debe ser un número entero de segundos entre 1 y 30."})
		report.CollectionStatus = CollectionUnavailable
		return report
	}
	if wait == nil {
		wait = waitInterval
	}
	if err := ctx.Err(); err != nil {
		addWarning(&report, Warning{Source: "collection", Code: "collection_interrupted", Message: "La recolección se canceló antes de la primera muestra."})
		report.CollectionStatus = CollectionUnavailable
		return report
	}

	first, err := source.Capture(ctx)
	appendWarnings(&report, first.Warnings)
	if err != nil {
		setCurrentSnapshot(&report, first)
		addWarning(&report, Warning{Source: "collection", Code: "first_snapshot_incomplete", Message: "No se pudo completar la primera muestra del equipo."})
		report.CollectionStatus = statusFor(report, false)
		return report
	}
	setCurrentSnapshot(&report, first)

	if err := wait(ctx, interval); err != nil {
		addWarning(&report, Warning{Source: "collection", Code: "collection_interrupted", Message: "La captura se interrumpió antes de la segunda muestra; no se calculan tasas."})
		report.CollectionStatus = statusFor(report, false)
		return report
	}

	second, err := source.Capture(ctx)
	appendWarnings(&report, second.Warnings)
	setCurrentSnapshot(&report, second)
	if err != nil {
		addWarning(&report, Warning{Source: "collection", Code: "second_snapshot_incomplete", Message: "No se pudo completar la segunda muestra del equipo; no se calculan tasas."})
		report.CollectionStatus = statusFor(report, false)
		return report
	}
	if !first.CapturedAt.IsZero() && !second.CapturedAt.IsZero() {
		report.GeneratedAt = second.CapturedAt.UTC()
		report.ElapsedSeconds = second.CapturedAt.Sub(first.CapturedAt).Seconds()
	}
	if !finitePositive(report.ElapsedSeconds) {
		addWarning(&report, Warning{Source: "timing", Code: "elapsed_time_invalid", Message: "El tiempo real entre muestras no es válido; no se publican tasas."})
		report.CollectionStatus = statusFor(report, false)
		return report
	}

	compareCPU(&report, first.CPU, second.CPU)
	compareMemory(&report, first.Memory, second.Memory)
	compareSwap(&report, first.Swap, second.Swap)
	compareMemoryPressure(&report, first.MemoryPressure, second.MemoryPressure, report.ElapsedSeconds)
	compareDisks(&report, first.Disks, second.Disks, report.ElapsedSeconds)
	compareNetwork(&report, first.NetworkInterfaces, second.NetworkInterfaces, report.ElapsedSeconds)
	report.CollectionStatus = statusFor(report, true)
	return report
}

func newReport(interval time.Duration) Report {
	return Report{
		SchemaVersion:            SchemaVersion,
		GeneratedAt:              time.Now().UTC(),
		CollectionStatus:         CollectionUnavailable,
		RequestedIntervalSeconds: interval.Seconds(),
		CPU:                      CPUReport{},
		Memory:                   MemoryReport{},
		Swap:                     SwapReport{},
		MemoryPressure: MemoryPressureReport{
			Status: MemoryPressureUnsupported,
			Note:   "La presión de memoria PSI solo está implementada para Linux. No se infiere a partir de RAM usada, swap ni page faults.",
		},
		DiskCounterScope:   diskCounterScope(),
		DiskScopeNote:      diskScopeNote(),
		DiskTimingNote:     diskTimingNote(),
		Disks:              []DiskActivity{},
		NetworkScopeNote:   "Las métricas se presentan por interfaz. Pueden incluir loopback, VPN, bridge, túneles y adaptadores virtuales; no sumar filas como si fueran tráfico físico independiente.",
		NetworkInterfaces:  []NetworkActivity{},
		Warnings:           []Warning{},
		MutationsApplied:   false,
		PrivacyNotice:      "No se leen direcciones IP, MAC, nombres de archivos, conexiones ni destinos. Se muestran nombres locales de dispositivos e interfaces; revisar el informe antes de compartirlo.",
		InterpretationNote: "Las tasas son diferencias de contadores divididas por el tiempo real entre capturas. Una tasa ausente no es cero. No diagnostica causa raíz ni demuestra que un componente sea defectuoso.",
	}
}

func setCurrentSnapshot(report *Report, snapshot Snapshot) {
	if !snapshot.CapturedAt.IsZero() {
		report.GeneratedAt = snapshot.CapturedAt.UTC()
	}

	// Clear the prior sample first. Missing data in the latest snapshot must
	// never be presented as if it were the current state.
	report.Memory = MemoryReport{}
	if snapshot.Memory != nil {
		value := snapshot.Memory
		report.Memory = MemoryReport{
			Available:      true,
			TotalBytes:     value.TotalBytes,
			UsedBytes:      value.UsedBytes,
			AvailableBytes: value.AvailableBytes,
			UsedPercent:    validPercentPointer(value.UsedPercent),
		}
		if report.Memory.UsedPercent == nil {
			addWarning(report, Warning{Source: "memory", Code: "memory_percentage_invalid", Message: "La fuente de memoria devolvió un porcentaje no válido."})
		}
	}

	report.Swap = SwapReport{}
	if snapshot.Swap != nil {
		value := snapshot.Swap
		report.Swap = SwapReport{
			Available:   true,
			TotalBytes:  value.TotalBytes,
			UsedBytes:   value.UsedBytes,
			FreeBytes:   value.FreeBytes,
			UsedPercent: validPercentPointer(value.UsedPercent),
		}
		if report.Swap.UsedPercent == nil {
			addWarning(report, Warning{Source: "memory", Code: "swap_percentage_invalid", Message: "La fuente de memoria virtual devolvió un porcentaje no válido."})
		}
	}
	report.MemoryPressure = memoryPressureReport(snapshot)
}

func memoryPressureReport(snapshot Snapshot) MemoryPressureReport {
	status := snapshot.MemoryPressureStatus
	if status == "" {
		status = MemoryPressureUnsupported
	}
	report := MemoryPressureReport{Status: status, Note: memoryPressureStatusNote(status)}
	if snapshot.MemoryPressure == nil {
		return report
	}
	report.Source = snapshot.MemoryPressure.Source
	some := pressureLevelReport(snapshot.MemoryPressure.Some)
	report.Some = &some
	if snapshot.MemoryPressure.Full != nil {
		full := pressureLevelReport(*snapshot.MemoryPressure.Full)
		report.Full = &full
	}
	return report
}

func pressureLevelReport(counters PressureStallCounters) MemoryPressureLevelReport {
	return MemoryPressureLevelReport{
		Avg10Percent:           validPercentPointer(counters.Avg10Percent),
		Avg60Percent:           validPercentPointer(counters.Avg60Percent),
		Avg300Percent:          validPercentPointer(counters.Avg300Percent),
		TotalStallMicroseconds: counters.TotalStallMicroseconds,
	}
}

func memoryPressureStatusNote(status string) string {
	switch status {
	case MemoryPressureAvailable:
		return "PSI informa el tiempo en que tareas del sistema quedaron detenidas por presión de memoria. Los promedios avg10/avg60/avg300 son ventanas del kernel; la variación de captura se calcula entre las dos muestras de SOPTRAZ."
	case MemoryPressurePartial:
		return "El kernel expuso la línea some pero no full. Se conserva la señal disponible y no se infiere la métrica ausente."
	case MemoryPressureUnavailable:
		return "Linux no expuso /proc/pressure/memory o no fue posible leer un formato válido en esta captura."
	default:
		return "Esta plataforma no tiene un adaptador de presión de memoria validado en SOPTRAZ. RAM usada, swap y page faults no sustituyen esta señal."
	}
}

func compareMemoryPressure(report *Report, first, second *MemoryPressureCounters, elapsedSeconds float64) {
	if first == nil || second == nil {
		return
	}
	elapsedMicroseconds := elapsedSeconds * 1_000_000
	if !finite(elapsedMicroseconds) || elapsedMicroseconds <= 0 {
		return
	}
	comparePressureLevel(report, "some", first.Some, second.Some, &report.MemoryPressure.Some, elapsedMicroseconds)
	if first.Full != nil && second.Full != nil && report.MemoryPressure.Full != nil {
		comparePressureLevel(report, "full", *first.Full, *second.Full, &report.MemoryPressure.Full, elapsedMicroseconds)
	}
}

func comparePressureLevel(report *Report, level string, first, second PressureStallCounters, target **MemoryPressureLevelReport, elapsedMicroseconds float64) {
	if second.TotalStallMicroseconds < first.TotalStallMicroseconds {
		addWarning(report, Warning{Source: "memory_pressure", Code: "memory_pressure_counter_reset", Message: "El contador acumulado de PSI se reinició; no se calcula su variación para " + level + "."})
		return
	}
	delta := second.TotalStallMicroseconds - first.TotalStallMicroseconds
	percentValue := float64(delta) / elapsedMicroseconds * 100
	if !finite(percentValue) || percentValue < 0 || percentValue > 100 {
		addWarning(report, Warning{Source: "memory_pressure", Code: "memory_pressure_delta_out_of_range", Message: "La variación PSI de " + level + " no es compatible con el tiempo real entre capturas."})
		return
	}
	if *target == nil {
		return
	}
	(*target).StallDeltaMicroseconds = uint64Pointer(delta)
	(*target).StallPercentOfInterval = floatPointer(percentValue)
}

func compareCPU(report *Report, first, second *CPUCounters) {
	if first == nil || second == nil {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_baseline_unavailable", Message: "No hay dos muestras completas de contadores de CPU."})
		return
	}
	if !validCPU(*first) || !validCPU(*second) {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_counters_invalid", Message: "La fuente de CPU devolvió contadores no finitos o negativos."})
		return
	}
	if cpuCountersDecreased(*first, *second) {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_counter_reset", Message: "Uno o más contadores de CPU disminuyeron; se descarta el porcentaje para evitar un resultado engañoso."})
		return
	}
	totalDelta := cpuTotal(*second) - cpuTotal(*first)
	idleDelta := second.Idle - first.Idle
	waitDelta := second.IOWait - first.IOWait
	if !finitePositive(totalDelta) || idleDelta < 0 || waitDelta < 0 {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_delta_invalid", Message: "La diferencia de contadores de CPU no permite calcular un porcentaje fiable."})
		return
	}
	busyDelta := totalDelta - idleDelta - waitDelta
	if !finiteNonNegative(busyDelta) || busyDelta > totalDelta {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_delta_invalid", Message: "La diferencia de contadores de CPU quedó fuera del rango esperado."})
		return
	}
	userDelta := (second.User + second.Nice) - (first.User + first.Nice)
	systemDelta := (second.System + second.IRQ + second.SoftIRQ) - (first.System + first.IRQ + first.SoftIRQ)
	if !finiteNonNegative(userDelta) || !finiteNonNegative(systemDelta) {
		addWarning(report, Warning{Source: "cpu", Code: "cpu_category_delta_invalid", Message: "Los contadores de usuario o kernel no permiten un desglose fiable."})
		return
	}
	report.CPU = CPUReport{
		Available:          true,
		UtilizationPercent: floatPointer(busyDelta / totalDelta * 100),
		UserPercent:        floatPointer(userDelta / totalDelta * 100),
		SystemPercent:      floatPointer(systemDelta / totalDelta * 100),
		IOWaitPercent:      floatPointer(waitDelta / totalDelta * 100),
	}
}

func cpuTotal(value CPUCounters) float64 {
	total := value.User + value.System + value.Idle + value.Nice + value.IOWait +
		value.IRQ + value.SoftIRQ + value.Steal + value.Guest + value.GuestNice
	if runtime.GOOS == "linux" {
		// Linux includes guest time in user/nice; avoid counting it twice.
		total -= value.Guest + value.GuestNice
	}
	return total
}

func validCPU(value CPUCounters) bool {
	values := []float64{value.User, value.System, value.Idle, value.Nice, value.IOWait, value.IRQ, value.SoftIRQ, value.Steal, value.Guest, value.GuestNice}
	for _, item := range values {
		if !finiteNonNegative(item) {
			return false
		}
	}
	return true
}

func cpuCountersDecreased(first, second CPUCounters) bool {
	return second.User < first.User || second.System < first.System || second.Idle < first.Idle ||
		second.Nice < first.Nice || second.IOWait < first.IOWait || second.IRQ < first.IRQ ||
		second.SoftIRQ < first.SoftIRQ || second.Steal < first.Steal ||
		second.Guest < first.Guest || second.GuestNice < first.GuestNice
}

func compareMemory(report *Report, first, second *MemoryCounters) {
	if first == nil || second == nil {
		addWarning(report, Warning{Source: "memory", Code: "memory_delta_unavailable", Message: "No hay dos muestras de memoria RAM para calcular variaciones."})
		return
	}
	if first.TotalBytes != second.TotalBytes || first.TotalBytes == 0 {
		addWarning(report, Warning{Source: "memory", Code: "memory_total_changed", Message: "La memoria total cambió o es inválida entre muestras; no se comparan sus variaciones."})
		return
	}
	availableDelta, availableOK := signedDelta(second.AvailableBytes, first.AvailableBytes)
	usedDelta, usedOK := signedDelta(second.UsedBytes, first.UsedBytes)
	percentDelta := second.UsedPercent - first.UsedPercent
	if availableOK {
		report.Memory.AvailableDeltaBytes = int64Pointer(availableDelta)
	} else {
		addWarning(report, Warning{Source: "memory", Code: "memory_delta_out_of_range", Message: "La variación de memoria disponible excede el rango representable."})
	}
	if usedOK {
		report.Memory.UsedDeltaBytes = int64Pointer(usedDelta)
	} else {
		addWarning(report, Warning{Source: "memory", Code: "memory_delta_out_of_range", Message: "La variación de memoria usada excede el rango representable."})
	}
	if finite(percentDelta) && percentDelta >= -100 && percentDelta <= 100 {
		report.Memory.UsedPercentDelta = floatPointer(percentDelta)
	}
}

func compareSwap(report *Report, first, second *SwapCounters) {
	if first == nil || second == nil {
		addWarning(report, Warning{Source: "memory", Code: "swap_delta_unavailable", Message: "No hay dos muestras de memoria virtual para calcular variaciones."})
		return
	}
	if first.TotalBytes != second.TotalBytes {
		addWarning(report, Warning{Source: "memory", Code: "swap_total_changed", Message: "La memoria virtual total cambió entre muestras; no se comparan sus variaciones."})
		return
	}
	usedDelta, ok := signedDelta(second.UsedBytes, first.UsedBytes)
	if ok {
		report.Swap.UsedDeltaBytes = int64Pointer(usedDelta)
	} else {
		addWarning(report, Warning{Source: "memory", Code: "swap_delta_out_of_range", Message: "La variación de memoria virtual usada excede el rango representable."})
	}
	percentDelta := second.UsedPercent - first.UsedPercent
	if finite(percentDelta) && percentDelta >= -100 && percentDelta <= 100 {
		report.Swap.UsedPercentDelta = floatPointer(percentDelta)
	}
}

func compareDisks(report *Report, first, second []DiskCounters, elapsed float64) {
	if len(second) == 0 {
		addWarning(report, Warning{Source: "disk", Code: "disk_counters_unavailable", Message: "No hay contadores de E/S de dispositivos disponibles en la segunda muestra."})
		return
	}
	firstByName := make(map[string]DiskCounters, len(first))
	for _, value := range first {
		name := cleanName(value.Name)
		if name != "" {
			firstByName[name] = value
		}
	}
	current := append([]DiskCounters(nil), second...)
	sort.Slice(current, func(i, j int) bool { return cleanName(current[i].Name) < cleanName(current[j].Name) })
	if len(current) > MaxDiskDevices {
		current = current[:MaxDiskDevices]
		addWarning(report, Warning{Source: "disk", Code: "disk_device_limit", Message: "Se alcanzó el límite de dispositivos de almacenamiento incluidos; la lista es parcial."})
	}
	for _, value := range current {
		name := cleanName(value.Name)
		if name == "" {
			addWarning(report, Warning{Source: "disk", Code: "disk_name_unavailable", Message: "Se omitió un contador de almacenamiento sin nombre válido."})
			continue
		}
		item := DiskActivity{Name: name, CounterScope: report.DiskCounterScope}
		previous, exists := firstByName[name]
		if !exists {
			report.Disks = append(report.Disks, item)
			addWarning(report, Warning{Source: "disk", Code: "disk_baseline_unavailable", Message: "Un dispositivo apareció después de la primera muestra; no se infieren sus tasas."})
			continue
		}
		item.BaselineAvailable = true
		item.ReadBytesPerSecond = ratePointer(value.ReadBytes, previous.ReadBytes, elapsed, report, "disk", "disk_read_counter_reset")
		item.WriteBytesPerSecond = ratePointer(value.WriteBytes, previous.WriteBytes, elapsed, report, "disk", "disk_write_counter_reset")
		item.ReadOperationsPerSecond = ratePointer(value.ReadOperations, previous.ReadOperations, elapsed, report, "disk", "disk_read_operations_reset")
		item.WriteOperationsPerSecond = ratePointer(value.WriteOperations, previous.WriteOperations, elapsed, report, "disk", "disk_write_operations_reset")
		item.ReadTimeMSPerOperation = averageMillisecondsPerOperation(
			value.ReadTimeMilliseconds, previous.ReadTimeMilliseconds,
			value.ReadOperations, previous.ReadOperations, report, "read",
		)
		item.WriteTimeMSPerOperation = averageMillisecondsPerOperation(
			value.WriteTimeMilliseconds, previous.WriteTimeMilliseconds,
			value.WriteOperations, previous.WriteOperations, report, "write",
		)
		report.Disks = append(report.Disks, item)
	}
	sort.Slice(report.Disks, func(i, j int) bool { return report.Disks[i].Name < report.Disks[j].Name })
}

func compareNetwork(report *Report, first, second []NetworkCounters, elapsed float64) {
	if len(second) == 0 {
		addWarning(report, Warning{Source: "network", Code: "network_counters_unavailable", Message: "No hay contadores por interfaz disponibles en la segunda muestra."})
		return
	}
	firstByName := make(map[string]NetworkCounters, len(first))
	for _, value := range first {
		name := cleanName(value.Name)
		if name != "" {
			firstByName[name] = value
		}
	}
	current := append([]NetworkCounters(nil), second...)
	sort.Slice(current, func(i, j int) bool { return cleanName(current[i].Name) < cleanName(current[j].Name) })
	if len(current) > MaxNetworkInterfaces {
		current = current[:MaxNetworkInterfaces]
		addWarning(report, Warning{Source: "network", Code: "network_interface_limit", Message: "Se alcanzó el límite de interfaces de red incluidas; la lista es parcial."})
	}
	for _, value := range current {
		name := cleanName(value.Name)
		if name == "" {
			addWarning(report, Warning{Source: "network", Code: "network_name_unavailable", Message: "Se omitió un contador de red sin nombre válido."})
			continue
		}
		item := NetworkActivity{Name: name}
		previous, exists := firstByName[name]
		if !exists {
			report.NetworkInterfaces = append(report.NetworkInterfaces, item)
			addWarning(report, Warning{Source: "network", Code: "network_baseline_unavailable", Message: "Una interfaz apareció después de la primera muestra; no se infieren sus tasas."})
			continue
		}
		item.BaselineAvailable = true
		item.ReceiveBytesPerSecond = ratePointer(value.BytesReceived, previous.BytesReceived, elapsed, report, "network", "network_receive_counter_reset")
		item.SendBytesPerSecond = ratePointer(value.BytesSent, previous.BytesSent, elapsed, report, "network", "network_send_counter_reset")
		item.ReceivePacketsPerSecond = ratePointer(value.PacketsReceived, previous.PacketsReceived, elapsed, report, "network", "network_receive_packets_reset")
		item.SendPacketsPerSecond = ratePointer(value.PacketsSent, previous.PacketsSent, elapsed, report, "network", "network_send_packets_reset")
		item.ReceiveErrorsDelta = deltaPointer(value.ReceiveErrors, previous.ReceiveErrors, report, "network", "network_receive_errors_reset")
		item.SendErrorsDelta = deltaPointer(value.SendErrors, previous.SendErrors, report, "network", "network_send_errors_reset")
		item.ReceiveDropsDelta = deltaPointer(value.ReceiveDrops, previous.ReceiveDrops, report, "network", "network_receive_drops_reset")
		item.SendDropsDelta = deltaPointer(value.SendDrops, previous.SendDrops, report, "network", "network_send_drops_reset")
		report.NetworkInterfaces = append(report.NetworkInterfaces, item)
	}
	sort.Slice(report.NetworkInterfaces, func(i, j int) bool { return report.NetworkInterfaces[i].Name < report.NetworkInterfaces[j].Name })
}

// averageMillisecondsPerOperation compares cumulative OS time counters
// (normalized to milliseconds by the native adapter) with operation deltas.
// It is an average counter duration per completed operation, not end-to-end
// application latency or queue wait time.
func averageMillisecondsPerOperation(
	currentTime, previousTime, currentOperations, previousOperations uint64,
	report *Report,
	direction string,
) *float64 {
	if currentTime < previousTime {
		addWarning(report, Warning{
			Source:  "disk",
			Code:    "disk_" + direction + "_time_counter_reset",
			Message: "El contador de tiempo acumulado disminuyó; se omite el promedio para esa dirección.",
		})
		return nil
	}
	if currentOperations < previousOperations {
		// The operations-per-second calculation already reports this reset.
		return nil
	}
	operations := currentOperations - previousOperations
	if operations == 0 {
		return nil
	}
	elapsedMilliseconds := currentTime - previousTime
	if elapsedMilliseconds == 0 {
		// The operation completed but the cumulative millisecond counter did
		// not advance. Keep the average unknown without degrading collection
		// status: this is a documented resolution limit, not a counter reset.
		return nil
	}
	return floatPointer(float64(elapsedMilliseconds) / float64(operations))
}

func ratePointer(current, previous uint64, elapsed float64, report *Report, source, code string) *float64 {
	if current < previous {
		addWarning(report, Warning{Source: source, Code: code, Message: "Un contador acumulado disminuyó; se omite únicamente esa tasa."})
		return nil
	}
	value := float64(current-previous) / elapsed
	return floatPointer(value)
}

func deltaPointer(current, previous uint64, report *Report, source, code string) *uint64 {
	if current < previous {
		addWarning(report, Warning{Source: source, Code: code, Message: "Un contador acumulado disminuyó; se omite únicamente esa diferencia."})
		return nil
	}
	return uint64Pointer(current - previous)
}

func signedDelta(current, previous uint64) (int64, bool) {
	if current >= previous {
		delta := current - previous
		if delta > (1<<63 - 1) {
			return 0, false
		}
		return int64(delta), true
	}
	delta := previous - current
	if delta > (1<<63 - 1) {
		return 0, false
	}
	return -int64(delta), true
}

func statusFor(report Report, ratesCalculated bool) string {
	available := report.CPU.Available || report.Memory.Available || report.Swap.Available ||
		len(report.Disks) > 0 || len(report.NetworkInterfaces) > 0
	if !available {
		return CollectionUnavailable
	}
	if !ratesCalculated || len(report.Warnings) > 0 || !report.CPU.Available || !report.Memory.Available {
		return CollectionPartial
	}
	return CollectionOK
}

func appendWarnings(report *Report, warnings []Warning) {
	for _, warning := range warnings {
		addWarning(report, warning)
	}
}

func addWarning(report *Report, warning Warning) {
	if warning.Count < 1 {
		warning.Count = 1
	}
	for index := range report.Warnings {
		existing := &report.Warnings[index]
		if existing.Source == warning.Source && existing.Code == warning.Code {
			existing.Count += warning.Count
			return
		}
	}
	report.Warnings = append(report.Warnings, warning)
	sort.Slice(report.Warnings, func(i, j int) bool {
		if report.Warnings[i].Source == report.Warnings[j].Source {
			return report.Warnings[i].Code < report.Warnings[j].Code
		}
		return report.Warnings[i].Source < report.Warnings[j].Source
	})
}

func cleanName(value string) string {
	var builder strings.Builder
	count := 0
	for _, character := range strings.TrimSpace(value) {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			continue
		}
		if count >= 96 {
			break
		}
		builder.WriteRune(character)
		count++
	}
	return strings.TrimSpace(builder.String())
}

func diskCounterScope() string {
	switch runtime.GOOS {
	case "windows":
		return "logical_volume"
	case "darwin":
		return "whole_media"
	case "linux":
		return "kernel_block_device"
	default:
		return "platform_device"
	}
}

func diskScopeNote() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows expone contadores a través de rutas de unidades lógicas; no prueban una relación uno-a-uno con discos físicos."
	case "darwin":
		return "macOS expone objetos IOMedia marcados como medios completos; pueden existir puentes o dispositivos virtuales."
	case "linux":
		return "Linux puede exponer discos, particiones y capas apiladas en /proc/diskstats. No sumar filas: podrían contar la misma E/S en más de una capa."
	default:
		return "El alcance de los contadores depende del adaptador de esta plataforma; no se infiere identidad física."
	}
}

func diskTimingNote() string {
	return "Tiempo medio acumulado del contador del sistema por operación completada, en ms/op; no es latencia de aplicación ni espera de cola. Windows obtiene milisegundos mediante la opción temporal de gopsutil fijada en go.mod; revisar y retirar esa opción cuando upstream cambie el valor predeterminado (previsto para febrero de 2027). Si no hay operaciones o la resolución no alcanza, el promedio queda ausente."
}

func waitInterval(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func finitePositive(value float64) bool {
	return finite(value) && value > 0
}

func finiteNonNegative(value float64) bool {
	return finite(value) && value >= 0
}

func validPercentPointer(value float64) *float64 {
	if !finite(value) || value < 0 || value > 100 {
		return nil
	}
	return &value
}

func floatPointer(value float64) *float64 {
	if !finite(value) {
		return nil
	}
	return &value
}

func int64Pointer(value int64) *int64    { return &value }
func uint64Pointer(value uint64) *uint64 { return &value }

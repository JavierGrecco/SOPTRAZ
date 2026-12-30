// Package partitionplan builds non-executing, review-only previews for disk
// partition changes. It never opens devices or invokes partitioning tools.
package partitionplan

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const (
	SchemaVersion = "1.0.0"
	StatusBlocked = "blocked"
	StatusReview  = "review_required"

	OperationCreate = "create"
	OperationDelete = "delete"
	OperationFormat = "format"

	TypeWindowsData     = "windows-data"
	TypeLinuxFilesystem = "linux-filesystem"

	WindowsBasicDataGUID = "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"
	LinuxFilesystemGUID  = "0fc63daf-8483-4772-8e79-3d69d8477de4"

	MinimumAlignmentBytes = uint64(1 << 20)
	MaxFindings           = 24
	MaxPartitions         = 4096
)

var guidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Request captures the exact geometry approved for preview. It intentionally
// contains no filesystem-formatting, deletion, shell, or executor options.
type Request struct {
	Operation                  string `json:"operation"`
	TargetStableID             string `json:"target_stable_id"`
	ExpectedDiskGUID           string `json:"expected_disk_guid"`
	ExpectedDiskSizeBytes      uint64 `json:"expected_disk_size_bytes"`
	ExpectedLogicalSectorBytes uint32 `json:"expected_logical_sector_size_bytes"`
	StartLBA                   uint64 `json:"start_lba"`
	SizeBytes                  uint64 `json:"size_bytes"`
	PartitionType              string `json:"partition_type"`
}

type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type PartitionRange struct {
	Number    uint32 `json:"number,omitempty"`
	FirstLBA  uint64 `json:"first_lba"`
	LastLBA   uint64 `json:"last_lba"`
	SizeBytes uint64 `json:"size_bytes"`
	TypeGUID  string `json:"type_guid,omitempty"`
	RoleHint  string `json:"role_hint,omitempty"`
	IsNew     bool   `json:"is_new"`
}

type FreeGap struct {
	FirstLBA  uint64 `json:"first_lba"`
	LastLBA   uint64 `json:"last_lba"`
	SizeBytes uint64 `json:"size_bytes"`
}

type PlannedPartition struct {
	FirstLBA          uint64 `json:"first_lba"`
	LastLBA           uint64 `json:"last_lba"`
	SizeBytes         uint64 `json:"size_bytes"`
	TypeGUID          string `json:"type_guid"`
	PartitionType     string `json:"partition_type"`
	RoleHint          string `json:"role_hint"`
	EntrySlotAssigned bool   `json:"entry_slot_assigned"`
	FilesystemState   string `json:"filesystem_state"`
}

type Plan struct {
	SchemaVersion          string            `json:"schema_version"`
	GeneratedAt            time.Time         `json:"generated_at"`
	Status                 string            `json:"status"`
	Operation              string            `json:"operation"`
	TargetStableID         string            `json:"target_stable_id,omitempty"`
	DiskGUID               string            `json:"disk_guid,omitempty"`
	DiskSizeBytes          uint64            `json:"disk_size_bytes,omitempty"`
	LogicalSectorSizeBytes uint32            `json:"logical_sector_size_bytes,omitempty"`
	AlignmentBytes         uint64            `json:"alignment_bytes"`
	FreeGap                *FreeGap          `json:"free_gap,omitempty"`
	PlannedPartition       *PlannedPartition `json:"planned_partition,omitempty"`
	Before                 []PartitionRange  `json:"before"`
	After                  []PartitionRange  `json:"after"`
	IdentityVerified       bool              `json:"identity_verified"`
	InventoryFresh         bool              `json:"inventory_fresh"`
	ExclusiveAccessProven  bool              `json:"exclusive_access_proven"`
	ExecutionEnabled       bool              `json:"execution_enabled"`
	DiskWritesEnabled      bool              `json:"disk_writes_enabled"`
	MutationsApplied       bool              `json:"mutations_applied"`
	Findings               []Finding         `json:"findings"`
	ScopeNote              string            `json:"scope_note"`
}

func Build(request Request, inventory diskinventory.PhysicalDiskPartitionInventory, inventoryFresh bool) Plan {
	plan := Plan{
		SchemaVersion:          SchemaVersion,
		GeneratedAt:            time.Now().UTC().Round(0),
		Status:                 StatusReview,
		Operation:              request.Operation,
		TargetStableID:         inventory.Device.StableID,
		DiskGUID:               inventory.PartitionTable.DiskGUID,
		DiskSizeBytes:          inventory.DiskSizeBytes,
		LogicalSectorSizeBytes: inventory.LogicalSectorSizeBytes,
		AlignmentBytes:         MinimumAlignmentBytes,
		Before:                 make([]PartitionRange, 0, len(inventory.PartitionTable.Partitions)),
		After:                  make([]PartitionRange, 0, len(inventory.PartitionTable.Partitions)+1),
		IdentityVerified:       inventory.IdentityVerified,
		InventoryFresh:         inventoryFresh,
		ExclusiveAccessProven:  inventory.ExclusiveAccessProven,
		ExecutionEnabled:       false,
		DiskWritesEnabled:      false,
		MutationsApplied:       false,
		Findings:               make([]Finding, 0, 8),
		ScopeNote: "Previsualización de particionado GPT sin ejecución. El inventario físico se vuelve a obtener al crear el plan, " +
			"pero la identidad, geometría y espacio deben revalidarse inmediatamente antes de cualquier futuro executor. " +
			"El handle compartido de lectura no demuestra exclusividad. No se crea, elimina ni formatea ninguna partición; " +
			"la partición propuesta queda sin número de entrada asignado y sin filesystem.",
	}

	if request.Operation != OperationCreate {
		plan.block("operation_not_available", "Esta etapa solo calcula la creación de una partición de datos nueva. El borrado y el formateo permanecen bloqueados hasta disponer del grafo verificado de volúmenes y dependencias de arranque.")
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(request.TargetStableID) ||
		request.TargetStableID != inventory.Device.StableID {
		plan.block("target_identity_mismatch", "La huella solicitada no coincide exactamente con la identidad estable del disco inspeccionado.")
	}
	if !inventoryFresh {
		plan.block("inventory_not_fresh", "El plan requiere una nueva enumeración y relectura de la tabla del disco inmediatamente antes de calcular la vista previa.")
	}
	if !inventory.IdentityVerified || !inventory.PhysicalBusSupported {
		plan.block("physical_identity_unverified", "La identidad física o el transporte del disco no están verificados.")
	}
	if inventory.CollectionStatus != diskinventory.CollectionOK ||
		inventory.PartitionTable.Status != diskinventory.PartitionTableValid {
		plan.block("inventory_incomplete", "El inventario o la tabla de particiones están incompletos; no se calcula un cambio.")
	}
	if inventory.MutationsApplied {
		plan.block("inventory_reports_mutation", "El proveedor informó modificaciones durante la captura; el inventario no puede usarse para planificar.")
	}
	if !inventory.ReadOnlyHandle {
		plan.block("read_only_handle_missing", "La inspección no acredita que el handle utilizado para leer el disco sea de solo lectura.")
	}
	if inventory.LogicalSectorSizeBytes != 512 && inventory.LogicalSectorSizeBytes != 4096 {
		plan.block("sector_geometry_unsupported", "Solo se admiten sectores lógicos de 512 o 4096 bytes.")
	}
	if inventory.DiskSizeBytes == 0 || inventory.LogicalSectorSizeBytes == 0 ||
		inventory.PartitionTable.DiskSizeBytes != inventory.DiskSizeBytes ||
		inventory.PartitionTable.LogicalSectorSizeBytes != inventory.LogicalSectorSizeBytes ||
		inventory.DiskSizeBytes%uint64(inventory.LogicalSectorSizeBytes) != 0 ||
		inventory.PartitionTable.TotalSectors != inventory.DiskSizeBytes/uint64(inventory.LogicalSectorSizeBytes) {
		plan.block("disk_geometry_mismatch", "La capacidad, el tamaño de sector y la geometría de la tabla no coinciden.")
	}
	if inventory.PartitionTable.Scheme != diskinventory.PartitionSchemeGPT ||
		inventory.PartitionTable.Integrity != diskinventory.PartitionIntegrityGPTBothCopies ||
		!inventory.PartitionTable.BackupEntriesChecked || !inventory.PartitionTable.BackupEntriesMatch {
		plan.block("gpt_dual_copy_verification_required", "La vista previa requiere GPT con encabezados y arrays primario/respaldo verificados y coincidentes. MBR y GPT parcial quedan fuera de esta etapa.")
	}
	if !validGUID(request.ExpectedDiskGUID) ||
		!strings.EqualFold(request.ExpectedDiskGUID, inventory.PartitionTable.DiskGUID) {
		plan.block("disk_guid_changed", "El GUID esperado del disco no coincide con el GUID GPT observado.")
	}
	if request.ExpectedDiskSizeBytes == 0 || request.ExpectedDiskSizeBytes != inventory.DiskSizeBytes {
		plan.block("disk_capacity_changed", "La capacidad esperada no coincide con la capacidad física observada.")
	}
	if request.ExpectedLogicalSectorBytes != inventory.LogicalSectorSizeBytes {
		plan.block("logical_sector_size_changed", "El tamaño de sector esperado no coincide con la geometría observada.")
	}

	ordered, validLayout := validateAndSortPartitions(inventory.PartitionTable.Partitions, inventory.PartitionTable.TotalSectors, inventory.LogicalSectorSizeBytes)
	for _, entry := range ordered {
		plan.Before = append(plan.Before, toRange(entry))
	}
	plan.After = append(plan.After, plan.Before...)
	if !validLayout {
		plan.block("partition_layout_invalid", "Las entradas existentes contienen geometría inconsistente, rangos fuera del disco o solapamientos.")
	}
	if request.Operation == OperationCreate && !hasBlocker(plan.Findings) {
		planned, gap, ok := buildCreatePartition(request, inventory, ordered)
		if !ok {
			plan.block("requested_region_not_in_verified_gap", "El rango solicitado no cabe íntegramente en un hueco interior libre, acotado por dos particiones GPT existentes.")
		} else if validLayout {
			plan.FreeGap = &gap
			plan.PlannedPartition = &planned
			plan.After = append(plan.After, PartitionRange{
				FirstLBA: planned.FirstLBA, LastLBA: planned.LastLBA,
				SizeBytes: planned.SizeBytes, TypeGUID: planned.TypeGUID,
				RoleHint: planned.RoleHint, IsNew: true,
			})
			sort.Slice(plan.After, func(i, j int) bool {
				return plan.After[i].FirstLBA < plan.After[j].FirstLBA
			})
			plan.review("partition_entry_slot_unassigned", "El número de entrada GPT y el GUID único de la nueva partición se asignarán solo en una futura fase de ejecución, tras revalidar el disco.")
			plan.review("filesystem_not_created", "La vista previa crea únicamente una entrada de partición hipotética; no crea un filesystem ni toca los datos.")
		}
	}
	plan.review("execution_disabled", "El executor de particiones no está implementado ni habilitado; este plan no es una autorización de escritura.")
	plan.review("boot_dependencies_not_resolved", "Esta etapa no certifica relaciones EFI/BCD/GRUB ni permite borrar, formatear o redimensionar particiones existentes.")
	if !inventory.ExclusiveAccessProven {
		plan.review("exclusive_access_not_proven", "La lectura compartida no impide que Windows u otro proceso cambie el disco después de la captura.")
	}
	for _, finding := range plan.Findings {
		if finding.Severity == "blocker" {
			plan.Status = StatusBlocked
			break
		}
	}
	return plan
}

func buildCreatePartition(
	request Request,
	inventory diskinventory.PhysicalDiskPartitionInventory,
	ordered []diskinventory.PartitionTableEntry,
) (PlannedPartition, FreeGap, bool) {
	var planned PlannedPartition
	var gap FreeGap
	if request.PartitionType != TypeWindowsData && request.PartitionType != TypeLinuxFilesystem {
		return planned, gap, false
	}
	sector := uint64(inventory.LogicalSectorSizeBytes)
	if sector == 0 || request.SizeBytes == 0 || request.SizeBytes%sector != 0 {
		return planned, gap, false
	}
	alignmentSectors := MinimumAlignmentBytes / sector
	if alignmentSectors == 0 || request.StartLBA%alignmentSectors != 0 {
		return planned, gap, false
	}
	partitionSectors := request.SizeBytes / sector
	if partitionSectors == 0 || request.StartLBA > math.MaxUint64-(partitionSectors-1) {
		return planned, gap, false
	}
	lastLBA := request.StartLBA + partitionSectors - 1
	for index := 0; index+1 < len(ordered); index++ {
		previous, next := ordered[index], ordered[index+1]
		if previous.LastLBA == math.MaxUint64 || next.FirstLBA == 0 ||
			next.FirstLBA <= previous.LastLBA+1 {
			continue
		}
		gapFirst, gapLast := previous.LastLBA+1, next.FirstLBA-1
		if request.StartLBA < gapFirst || lastLBA > gapLast {
			continue
		}
		gapSectors := gapLast - gapFirst + 1
		if gapSectors > math.MaxUint64/sector {
			return planned, gap, false
		}
		typeGUID, roleHint := WindowsBasicDataGUID, "microsoft_basic_data_candidate"
		if request.PartitionType == TypeLinuxFilesystem {
			typeGUID, roleHint = LinuxFilesystemGUID, "linux_filesystem_candidate"
		}
		planned = PlannedPartition{
			FirstLBA: request.StartLBA, LastLBA: lastLBA, SizeBytes: request.SizeBytes,
			TypeGUID: typeGUID, PartitionType: request.PartitionType, RoleHint: roleHint,
			EntrySlotAssigned: false, FilesystemState: "not_created",
		}
		gap = FreeGap{FirstLBA: gapFirst, LastLBA: gapLast, SizeBytes: gapSectors * sector}
		return planned, gap, true
	}
	return planned, gap, false
}

func validateAndSortPartitions(
	partitions []diskinventory.PartitionTableEntry,
	totalSectors uint64,
	sectorSize uint32,
) ([]diskinventory.PartitionTableEntry, bool) {
	ordered := append([]diskinventory.PartitionTableEntry(nil), partitions...)
	if len(ordered) == 0 || len(ordered) > MaxPartitions || totalSectors == 0 ||
		(sectorSize != 512 && sectorSize != 4096) {
		return ordered, false
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].FirstLBA == ordered[j].FirstLBA {
			return ordered[i].LastLBA < ordered[j].LastLBA
		}
		return ordered[i].FirstLBA < ordered[j].FirstLBA
	})
	sector := uint64(sectorSize)
	seenNumbers := make(map[uint32]struct{}, len(ordered))
	seenUniqueGUIDs := make(map[string]struct{}, len(ordered))
	for index, entry := range ordered {
		// Native GPT parsing already checks these fields. Recheck them here as
		// defense in depth because inventory objects may be synthesized by
		// alternate providers, tests, or future platform adapters.
		if entry.Number == 0 || entry.Number > MaxPartitions ||
			!validGUID(entry.TypeGUID) || !validGUID(entry.UniqueGUID) {
			return ordered, false
		}
		if _, exists := seenNumbers[entry.Number]; exists {
			return ordered, false
		}
		seenNumbers[entry.Number] = struct{}{}
		uniqueGUID := strings.ToLower(entry.UniqueGUID)
		if _, exists := seenUniqueGUIDs[uniqueGUID]; exists {
			return ordered, false
		}
		seenUniqueGUIDs[uniqueGUID] = struct{}{}

		if entry.LastLBA < entry.FirstLBA || entry.LastLBA >= totalSectors {
			return ordered, false
		}
		count := entry.LastLBA - entry.FirstLBA + 1
		if count == 0 || count > math.MaxUint64/sector || entry.SizeBytes != count*sector {
			return ordered, false
		}
		if index > 0 && entry.FirstLBA <= ordered[index-1].LastLBA {
			return ordered, false
		}
	}
	return ordered, true
}

func toRange(entry diskinventory.PartitionTableEntry) PartitionRange {
	return PartitionRange{
		Number: entry.Number, FirstLBA: entry.FirstLBA, LastLBA: entry.LastLBA,
		SizeBytes: entry.SizeBytes, TypeGUID: entry.TypeGUID,
		RoleHint: entry.RoleHint, IsNew: false,
	}
}

func validGUID(value string) bool {
	return guidPattern.MatchString(value) && !strings.EqualFold(value, "00000000-0000-0000-0000-000000000000")
}

func hasBlocker(findings []Finding) bool {
	for _, finding := range findings {
		if finding.Severity == "blocker" {
			return true
		}
	}
	return false
}

func (plan *Plan) block(code, message string) {
	if plan == nil || len(plan.Findings) >= MaxFindings {
		return
	}
	plan.Findings = append(plan.Findings, Finding{Code: code, Severity: "blocker", Message: message})
}

func (plan *Plan) review(code, message string) {
	if plan == nil || len(plan.Findings) >= MaxFindings {
		return
	}
	plan.Findings = append(plan.Findings, Finding{Code: code, Severity: "review", Message: message})
}

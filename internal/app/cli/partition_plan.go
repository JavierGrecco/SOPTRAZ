package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/partitionplan"
)

const partitionPlanTimeout = 30 * time.Second

func runPartitionPlan(args []string, stdout, stderr io.Writer) int {
	return runPartitionPlanWithProviders(
		args, stdout, stderr,
		diskinventory.EnumeratePhysicalDisks,
		diskinventory.InspectPhysicalDiskPartitions,
	)
}

func runPartitionPlanWithProviders(
	args []string,
	stdout, stderr io.Writer,
	enumerate physicalDiskEnumerator,
	inspect physicalDiskPartitionInspector,
) int {
	var stableID string
	var startLBA, sizeBytes uint64
	var hasStart, hasSize bool
	var partitionType string
	var jsonOutput bool
	seen := make(map[string]bool, 5)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select":
			if seen["--select"] || index+1 >= len(args) ||
				!diskinventory.ValidPhysicalDiskFingerprint(args[index+1]) {
				writePartitionPlanUsage(stderr)
				return 2
			}
			stableID = args[index+1]
			seen["--select"] = true
			index++
		case "--start-lba":
			if seen["--start-lba"] || index+1 >= len(args) || !isDecimalNumber(args[index+1]) {
				writePartitionPlanUsage(stderr)
				return 2
			}
			value, err := strconv.ParseUint(args[index+1], 10, 64)
			if err != nil {
				writePartitionPlanUsage(stderr)
				return 2
			}
			startLBA, hasStart = value, true
			seen["--start-lba"] = true
			index++
		case "--size-bytes":
			if seen["--size-bytes"] || index+1 >= len(args) || !isDecimalNumber(args[index+1]) {
				writePartitionPlanUsage(stderr)
				return 2
			}
			value, err := strconv.ParseUint(args[index+1], 10, 64)
			if err != nil || value == 0 {
				writePartitionPlanUsage(stderr)
				return 2
			}
			sizeBytes, hasSize = value, true
			seen["--size-bytes"] = true
			index++
		case "--type":
			if seen["--type"] || index+1 >= len(args) {
				writePartitionPlanUsage(stderr)
				return 2
			}
			partitionType = args[index+1]
			seen["--type"] = true
			index++
		case "--json":
			if seen["--json"] {
				writePartitionPlanUsage(stderr)
				return 2
			}
			jsonOutput = true
			seen["--json"] = true
		default:
			writePartitionPlanUsage(stderr)
			return 2
		}
	}
	if stableID == "" || !hasStart || !hasSize ||
		(partitionType != partitionplan.TypeWindowsData && partitionType != partitionplan.TypeLinuxFilesystem) {
		writePartitionPlanUsage(stderr)
		return 2
	}
	if enumerate == nil || inspect == nil {
		fmt.Fprintln(stderr, "los proveedores de inventario físico no están disponibles")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), partitionPlanTimeout)
	defer cancel()

	enumeration, err := enumerate(ctx)
	if err != nil {
		if errors.Is(err, diskinventory.ErrSourceUnsupported) {
			fmt.Fprintln(stderr, "partition-plan está disponible actualmente en Windows/WinPE")
		} else {
			fmt.Fprintln(stderr, "no se pudo enumerar el almacenamiento físico")
		}
		return 1
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		switch {
		case errors.Is(err, diskinventory.ErrPhysicalDiskEnumerationIncomplete):
			fmt.Fprintf(stderr, "enumeración %s: no se planifica con inventario incompleto\n", enumeration.CollectionStatus)
		case errors.Is(err, diskinventory.ErrPhysicalDiskSelectionNotFound):
			fmt.Fprintln(stderr, "la huella seleccionada no aparece en el inventario físico actual")
		case errors.Is(err, diskinventory.ErrPhysicalDiskSelectionAmbiguous):
			fmt.Fprintln(stderr, "la huella seleccionada corresponde a más de un disco")
		case errors.Is(err, diskinventory.ErrPhysicalDiskSelectionUnverified):
			fmt.Fprintln(stderr, "la identidad o el transporte del disco no están verificados")
		default:
			fmt.Fprintf(stderr, "no se pudo validar el disco seleccionado: %v\n", err)
		}
		return 1
	}
	inventory, err := inspect(ctx, candidate.DiskNumber)
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo releer la tabla de particiones del disco seleccionado")
		return 1
	}
	if err := ctx.Err(); err != nil {
		fmt.Fprintln(stderr, "la consulta del inventario excedió el límite de tiempo")
		return 1
	}

	plan := partitionplan.Build(partitionplan.Request{
		Operation:                  partitionplan.OperationCreate,
		TargetStableID:             stableID,
		ExpectedDiskGUID:           inventory.PartitionTable.DiskGUID,
		ExpectedDiskSizeBytes:      candidate.Device.CapacityBytes,
		ExpectedLogicalSectorBytes: inventory.LogicalSectorSizeBytes,
		StartLBA:                   startLBA,
		SizeBytes:                  sizeBytes,
		PartitionType:              partitionType,
	}, inventory, true)

	if !diskinventory.DiskSelectionMatchesInventory(candidate, inventory) {
		plan.Status = partitionplan.StatusBlocked
		plan.IdentityVerified = false
		plan.FreeGap = nil
		plan.PlannedPartition = nil
		plan.After = append(plan.After[:0], plan.Before...)
		plan.Findings = append(plan.Findings, partitionplan.Finding{
			Code: "disk_selection_revalidation_failed", Severity: "blocker",
			Message: "La identidad, la capacidad o el bus cambió entre la enumeración y la relectura; el plan queda bloqueado.",
		})
	}

	if jsonOutput {
		raw, marshalErr := json.MarshalIndent(plan, "", "  ")
		if marshalErr != nil {
			fmt.Fprintln(stderr, "no se pudo serializar el plan de particionado")
			return 1
		}
		if validateErr := contracts.ValidateDocument("partition-plan", raw); validateErr != nil {
			fmt.Fprintf(stderr, "el plan no cumple su contrato: %v\n", validateErr)
			return 1
		}
		if _, writeErr := stdout.Write(append(raw, '\n')); writeErr != nil {
			fmt.Fprintln(stderr, "no se pudo escribir el plan de particionado")
			return 1
		}
	} else {
		writePartitionPlanText(stdout, plan)
	}
	if plan.Status == partitionplan.StatusBlocked {
		return 1
	}
	return 0
}

func writePartitionPlanUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz partition-plan --select sha256:<huella> --start-lba N --size-bytes N --type windows-data|linux-filesystem [--json]")
}

func writePartitionPlanText(w io.Writer, plan partitionplan.Plan) {
	fmt.Fprintln(w, "SOPTRAZ — PLAN DE PARTICIONADO (DRY RUN)")
	fmt.Fprintf(w, "Disco: %s\nGUID GPT: %s\nCapacidad: %d bytes\nSector lógico: %d bytes\n",
		plan.TargetStableID, valueOrUnknown(plan.DiskGUID), plan.DiskSizeBytes, plan.LogicalSectorSizeBytes)
	fmt.Fprintf(w, "Operación: %s | Estado: %s\n", plan.Operation, plan.Status)
	if plan.FreeGap != nil {
		fmt.Fprintf(w, "Hueco verificado: LBA %d–%d (%d bytes)\n",
			plan.FreeGap.FirstLBA, plan.FreeGap.LastLBA, plan.FreeGap.SizeBytes)
	}
	if plan.PlannedPartition != nil {
		proposal := plan.PlannedPartition
		fmt.Fprintf(w, "Nueva partición propuesta: LBA %d–%d (%d bytes)\n",
			proposal.FirstLBA, proposal.LastLBA, proposal.SizeBytes)
		fmt.Fprintf(w, "Tipo: %s | GUID: %s | filesystem: no creado\n",
			proposal.PartitionType, proposal.TypeGUID)
	}
	if len(plan.After) > 0 {
		fmt.Fprintln(w, "Layout antes/después:")
		for _, entry := range plan.After {
			marker := "existente"
			if entry.IsNew {
				marker = "propuesta"
			}
			fmt.Fprintf(w, "  %s | partición %d | LBA %d–%d | %d bytes\n",
				marker, entry.Number, entry.FirstLBA, entry.LastLBA, entry.SizeBytes)
		}
	}
	for _, finding := range plan.Findings {
		fmt.Fprintf(w, "  [%s] %s: %s\n", strings.ToUpper(finding.Severity), finding.Code, finding.Message)
	}
	fmt.Fprintf(w, "Ejecución: no | escrituras: no | modificaciones: no | acceso exclusivo probado: %s\n",
		diskInventoryYesNoUnknown(plan.ExclusiveAccessProven, true))
	fmt.Fprintln(w, plan.ScopeNote)
}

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
)

const diskPartitionsTimeout = 20 * time.Second

type physicalDiskPartitionInspector func(context.Context, uint32) (diskinventory.PhysicalDiskPartitionInventory, error)

func runDiskPartitions(args []string, stdout, stderr io.Writer) int {
	return runDiskPartitionsWithInspector(args, stdout, stderr, diskinventory.InspectPhysicalDiskPartitions)
}

func runDiskPartitionsWithInspector(args []string, stdout, stderr io.Writer, inspect physicalDiskPartitionInspector) int {
	if inspect == nil {
		fmt.Fprintln(stderr, "el proveedor de inventario de particiones no está disponible")
		return 1
	}

	var number uint32
	hasNumber := false
	jsonOutput := false
	seen := make(map[string]bool, 2)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--number":
			if seen["--number"] || index+1 >= len(args) || !isDecimalNumber(args[index+1]) {
				fmt.Fprintln(stderr, "debes indicar un número de disco válido con --number")
				fmt.Fprintln(stderr, "uso: soptraz disk-partitions --number 0 [--json]  (Windows, solo lectura)")
				return 2
			}
			value, err := strconv.ParseUint(args[index+1], 10, 32)
			if err != nil || value > 4095 {
				fmt.Fprintln(stderr, "el número de disco debe estar entre 0 y 4095")
				return 2
			}
			number = uint32(value)
			hasNumber = true
			seen["--number"] = true
			index++
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz disk-partitions --number 0 [--json]  (Windows, solo lectura)")
			return 2
		}
	}
	if !hasNumber {
		fmt.Fprintln(stderr, "debes indicar --number explícitamente; el índice no es una identidad persistente")
		fmt.Fprintln(stderr, "uso: soptraz disk-partitions --number 0 [--json]  (Windows, solo lectura)")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), diskPartitionsTimeout)
	defer cancel()
	report, err := inspect(ctx, number)
	if err != nil {
		if errors.Is(err, diskinventory.ErrSourceUnsupported) {
			fmt.Fprintln(stderr, "el inventario físico de particiones por este comando está disponible actualmente solo en Windows")
		} else {
			fmt.Fprintf(stderr, "no se pudo inspeccionar PhysicalDrive%d: %v\n", number, err)
		}
		return 1
	}

	if jsonOutput {
		raw, marshalErr := json.MarshalIndent(report, "", "  ")
		if marshalErr != nil {
			fmt.Fprintf(stderr, "no se pudo serializar el inventario: %v\n", marshalErr)
			return 1
		}
		if validateErr := contracts.ValidateDocument("disk-partitions-inventory", raw); validateErr != nil {
			fmt.Fprintf(stderr, "el inventario no cumple su contrato: %v\n", validateErr)
			return 1
		}
		if _, writeErr := stdout.Write(append(raw, '\n')); writeErr != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el inventario: %v\n", writeErr)
			return 1
		}
	} else {
		writeDiskPartitionsText(stdout, number, report)
	}
	if report.CollectionStatus != diskinventory.CollectionOK ||
		report.PartitionTable.Status != diskinventory.PartitionTableValid {
		return 1
	}
	return 0
}

func isDecimalNumber(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func writeDiskPartitionsText(w io.Writer, diskNumber uint32, report diskinventory.PhysicalDiskPartitionInventory) {
	fmt.Fprintln(w, "INVENTARIO DE PARTICIONES — SOLO LECTURA")
	fmt.Fprintf(w, "Dispositivo seleccionado: PhysicalDrive%d\n", diskNumber)
	fmt.Fprintf(w, "Identidad estable verificada: %s\n", diskInventoryYesNoUnknown(report.IdentityVerified, true))
	fmt.Fprintf(w, "Bus físico admitido: %s\n", diskInventoryYesNoUnknown(report.PhysicalBusSupported, true))
	fmt.Fprintf(w, "Capacidad: %d bytes\n", report.DiskSizeBytes)
	fmt.Fprintf(w, "Sector lógico: %d bytes | sector físico: %d bytes\n",
		report.LogicalSectorSizeBytes, report.PhysicalSectorSizeBytes)
	fmt.Fprintf(w, "Tabla: %s | estado: %s | integridad: %s\n",
		valueOrUnknown(report.PartitionTable.Scheme),
		valueOrUnknown(report.PartitionTable.Status),
		valueOrUnknown(report.PartitionTable.Integrity))
	fmt.Fprintf(w, "Particiones detectadas: %d\n", len(report.PartitionTable.Partitions))
	for _, partition := range report.PartitionTable.Partitions {
		label := partition.TypeLabel
		if label == "" {
			label = "Tipo desconocido"
		}
		name := strings.TrimSpace(partition.Name)
		if name == "" {
			name = "sin etiqueta"
		}
		fmt.Fprintf(w, "  %d. %s | %s | LBA %d–%d | %d bytes\n",
			partition.Number, label, name,
			partition.FirstLBA, partition.LastLBA, partition.SizeBytes)
		if partition.RoleHint != "" {
			fmt.Fprintf(w, "     Rol sugerido: %s (evidencia: %s)\n", partition.RoleHint, partition.RoleEvidence)
		}
	}
	if report.CollectionStatus != diskinventory.CollectionOK ||
		report.PartitionTable.Status != diskinventory.PartitionTableValid {
		fmt.Fprintln(w, "Resultado: PARCIAL — no utilizar para planificar cambios")
	} else {
		fmt.Fprintln(w, "Resultado: estructura legible; no acredita instalación de SO ni dependencias de arranque")
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(w, "  [%s] %s: %s\n", strings.ToUpper(finding.Severity), finding.Code, finding.Message)
	}
	fmt.Fprintf(w, "Handle de solo lectura: %s | acceso exclusivo probado: %s | modificaciones: no\n",
		diskInventoryYesNoUnknown(report.ReadOnlyHandle, true),
		diskInventoryYesNoUnknown(report.ExclusiveAccessProven, true))
}

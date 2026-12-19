package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const diskListTimeout = 20 * time.Second

type physicalDiskEnumerator func(context.Context) (diskinventory.PhysicalDiskEnumeration, error)

func runDiskList(args []string, stdout, stderr io.Writer) int {
	return runDiskListWithEnumerator(args, stdout, stderr, diskinventory.EnumeratePhysicalDisks)
}

func runDiskListWithEnumerator(args []string, stdout, stderr io.Writer, enumerate physicalDiskEnumerator) int {
	if enumerate == nil {
		fmt.Fprintln(stderr, "el proveedor de enumeración física de discos no está disponible")
		return 1
	}
	jsonOutput := false
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if jsonOutput {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			jsonOutput = true
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz disk-list [--json]  (Windows, solo lectura)")
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), diskListTimeout)
	defer cancel()
	report, err := enumerate(ctx)
	if err != nil {
		if errors.Is(err, diskinventory.ErrSourceUnsupported) {
			fmt.Fprintln(stderr, "la enumeración física de discos está disponible actualmente solo en Windows")
		} else {
			fmt.Fprintln(stderr, "no se pudo enumerar el almacenamiento físico")
		}
		return 1
	}

	if jsonOutput {
		raw, marshalErr := json.MarshalIndent(report, "", "  ")
		if marshalErr != nil {
			fmt.Fprintf(stderr, "no se pudo serializar la enumeración: %v\n", marshalErr)
			return 1
		}
		if validateErr := contracts.ValidateDocument("disk-enumeration", raw); validateErr != nil {
			fmt.Fprintf(stderr, "la enumeración no cumple su contrato: %v\n", validateErr)
			return 1
		}
		if _, writeErr := stdout.Write(append(raw, '\n')); writeErr != nil {
			fmt.Fprintf(stderr, "no se pudo escribir la enumeración: %v\n", writeErr)
			return 1
		}
	} else {
		writeDiskListText(stdout, report)
	}
	if report.CollectionStatus != diskinventory.CollectionOK {
		return 1
	}
	return 0
}

func writeDiskListText(w io.Writer, report diskinventory.PhysicalDiskEnumeration) {
	fmt.Fprintln(w, "DISCOS FÍSICOS DETECTADOS — SOLO LECTURA")
	fmt.Fprintf(w, "Estado de captura: %s\n", report.CollectionStatus)
	fmt.Fprintf(w, "Discos completos detectados: %d\n", len(report.Disks))
	for _, disk := range report.Disks {
		description := strings.TrimSpace(strings.TrimSpace(disk.Vendor) + " " + strings.TrimSpace(disk.Model))
		if description == "" {
			description = "Fabricante/modelo desconocido"
		}
		fmt.Fprintf(w, "  PhysicalDrive%d | %s | %s | %s\n",
			disk.DiskNumber, description, diskBusName(disk.BusType), formatDiskCapacity(disk.Device.CapacityBytes))
		if disk.Device.StableID != "" {
			fmt.Fprintf(w, "    Identidad pseudonimizada: %s (%s)\n",
				disk.Device.StableID, disk.Device.IdentitySource)
		} else {
			fmt.Fprintln(w, "    Identidad estable: no verificada")
		}
		fmt.Fprintf(w, "    Bus físico admitido: %s\n", diskInventoryYesNoUnknown(disk.PhysicalBusSupported, true))
		fmt.Fprintln(w, "    Número mostrado: temporal; puede cambiar al desconectar o reiniciar.")
	}
	for _, finding := range report.Findings {
		fmt.Fprintf(w, "  [%s] %s: %s\n", strings.ToUpper(finding.Severity), finding.Code, finding.Message)
	}
	fmt.Fprintln(w, "No se montan volúmenes ni se leen sectores. No se modifica ningún disco.")
}

func diskBusName(busType uint32) string {
	switch busType {
	case 3:
		return "ATA"
	case 7:
		return "USB"
	case 8:
		return "RAID"
	case 11:
		return "SATA"
	case 14:
		return "Virtual"
	case 16:
		return "Storage Spaces"
	case 17:
		return "NVMe"
	default:
		return fmt.Sprintf("Bus %d", busType)
	}
}

func formatDiskCapacity(bytes uint64) string {
	const (
		gib = uint64(1024 * 1024 * 1024)
		tib = gib * 1024
	)
	if bytes >= tib {
		return fmt.Sprintf("%.2f TiB", float64(bytes)/float64(tib))
	}
	if bytes >= gib {
		return fmt.Sprintf("%.1f GiB", float64(bytes)/float64(gib))
	}
	return fmt.Sprintf("%d bytes", bytes)
}

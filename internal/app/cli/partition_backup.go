package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const partitionBackupTimeout = 45 * time.Second

type physicalMBRMetadataCapture func(context.Context, diskinventory.PhysicalDiskCandidate) (diskinventory.MBRMetadataBackup, error)
type physicalExportDestinationVerifier func(context.Context, string, string) error

type partitionMBRBackupExportReport struct {
	Status                           string                                  `json:"status"`
	Manifest                         diskinventory.MBRMetadataBackupManifest `json:"manifest"`
	ArchiveBytes                     uint64                                  `json:"archive_bytes"`
	ArchiveSHA256                    string                                  `json:"archive_sha256"`
	DestinationPath                  string                                  `json:"destination_path"`
	DestinationVerifiedDifferentDisk bool                                    `json:"destination_verified_different_disk"`
	RestoreEnabled                   bool                                    `json:"restore_enabled"`
	DiskWritesEnabled                bool                                    `json:"disk_writes_enabled"`
}

func runPartitionBackup(args []string, stdout, stderr io.Writer) int {
	return runPartitionBackupWithProviders(
		args, stdout, stderr,
		diskinventory.EnumeratePhysicalDisks,
		diskinventory.CapturePhysicalDiskMBRMetadataBackup,
		diskinventory.VerifyPhysicalDiskExportDestinationNative,
	)
}

func runPartitionBackupWithProviders(
	args []string,
	stdout, stderr io.Writer,
	enumerate physicalDiskEnumerator,
	capture physicalMBRMetadataCapture,
	verifyDestination physicalExportDestinationVerifier,
) int {
	var stableID, scheme, destinationPath string
	jsonOutput := false
	seen := make(map[string]bool, 4)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select", "--scheme", "--destination":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writePartitionBackupUsage(stderr)
				return 2
			}
			value := args[index+1]
			seen[option] = true
			switch option {
			case "--select":
				if !diskinventory.ValidPhysicalDiskFingerprint(value) {
					writePartitionBackupUsage(stderr)
					return 2
				}
				stableID = value
			case "--scheme":
				scheme = value
			case "--destination":
				destinationPath = value
			}
			index++
		case "--json":
			if seen["--json"] {
				writePartitionBackupUsage(stderr)
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		default:
			writePartitionBackupUsage(stderr)
			return 2
		}
	}
	if stableID == "" || scheme != "mbr" || destinationPath == "" ||
		!filepath.IsAbs(destinationPath) || filepath.Base(destinationPath) == "." ||
		filepath.Base(destinationPath) == string(filepath.Separator) {
		writePartitionBackupUsage(stderr)
		return 2
	}
	if enumerate == nil || capture == nil || verifyDestination == nil {
		fmt.Fprintln(stderr, "los proveedores necesarios para preservar MBR/EBR no están disponibles")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), partitionBackupTimeout)
	defer cancel()
	enumeration, err := enumerate(ctx)
	if err != nil {
		if errors.Is(err, diskinventory.ErrSourceUnsupported) {
			fmt.Fprintln(stderr, "partition-backup --scheme mbr está disponible actualmente en Windows/WinPE")
		} else {
			fmt.Fprintf(stderr, "no se pudo enumerar el almacenamiento físico: %v\n", err)
		}
		return 1
	}
	candidate, err := diskinventory.SelectPhysicalDiskCandidate(enumeration, stableID)
	if err != nil {
		switch {
		case errors.Is(err, diskinventory.ErrPhysicalDiskEnumerationIncomplete):
			fmt.Fprintln(stderr, "no se permite preservar desde una enumeración física incompleta")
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
	if err := ctx.Err(); err != nil {
		fmt.Fprintf(stderr, "la operación fue cancelada antes de la captura: %v\n", err)
		return 1
	}

	backup, err := capture(ctx, candidate)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo capturar el sector MBR y la cadena EBR: %v\n", err)
		return 1
	}
	if backup.Manifest.SourceStableID != stableID {
		fmt.Fprintln(stderr, "el respaldo capturado no pertenece a la identidad seleccionada")
		return 1
	}
	if err := diskinventory.ValidateMBRMetadataBackup(backup); err != nil {
		fmt.Fprintf(stderr, "el archivo MBR/EBR no superó la validación: %v\n", err)
		return 1
	}
	if err := ctx.Err(); err != nil {
		fmt.Fprintf(stderr, "la operación fue cancelada antes de guardar el respaldo: %v\n", err)
		return 1
	}
	absPath, err := diskinventory.ExportVerifiedMetadataArchiveToDifferentDisk(
		ctx, stableID, backup.Archive, backup.ArchiveBytes, backup.ArchiveSHA256,
		destinationPath, verifyDestination, "respaldo MBR/EBR",
	)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo guardar y verificar el respaldo MBR/EBR: %v\n", err)
		return 1
	}
	report := partitionMBRBackupExportReport{
		Status: "completed",
		Manifest: backup.Manifest,
		ArchiveBytes: backup.ArchiveBytes,
		ArchiveSHA256: backup.ArchiveSHA256,
		DestinationPath: absPath,
		DestinationVerifiedDifferentDisk: true,
		RestoreEnabled: false,
		DiskWritesEnabled: false,
	}
	if jsonOutput {
		return writeJSON(stdout, report)
	}
	writePartitionBackupText(stdout, report)
	return 0
}

func writePartitionBackupUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz partition-backup --scheme mbr --select sha256:<huella> --destination <archivo-nuevo.zip> [--json]  (Windows/WinPE)")
}

func writePartitionBackupText(w io.Writer, report partitionMBRBackupExportReport) {
	fmt.Fprintln(w, "SOPTRAZ — RESPALDO DE METADATOS MBR/EBR")
	fmt.Fprintf(w, "Estado: %s\n", strings.ToUpper(report.Status))
	fmt.Fprintf(w, "Archivo: %s\n", report.DestinationPath)
	fmt.Fprintf(w, "Tamaño: %d bytes\nSHA-256: %s\n", report.ArchiveBytes, report.ArchiveSHA256)
	fmt.Fprintf(w, "Particiones: %d | lógicas: %d | sectores EBR: %d\n",
		report.Manifest.PartitionCount, report.Manifest.LogicalPartitionCount, report.Manifest.EBRCount)
	fmt.Fprintf(w, "Destino independiente: %s | restauración: no | escrituras físicas: no\n",
		diskInventoryYesNoUnknown(report.DestinationVerifiedDifferentDisk, true))
	for _, region := range report.Manifest.Regions {
		fmt.Fprintf(w, "  %s | LBA %d | %d bytes | SHA-256 %s\n",
			region.Name, region.StartLBA, region.CapturedBytes, region.SHA256)
	}
	fmt.Fprintln(w, report.Manifest.ScopeNote)
}

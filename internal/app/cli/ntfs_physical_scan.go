package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func runNTFSPhysicalScan(args []string, stdout, stderr io.Writer) int {
	var selection diskinventory.NTFSPartitionSelection
	var maxEntries uint64
	var maxEntriesSet bool
	var maxIndexEntries uint64
	var maxResidualBytes uint64
	options := ntfsread.ScanOptions{IncludeStreams: true}
	ndjson := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select", "--partition-scheme", "--partition-number", "--first-lba", "--last-lba", "--partition-signature-sha256", "--max-entries", "--max-index-entries", "--max-residual-index-bytes":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSPhysicalScanUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			index++
			switch option {
			case "--select":
				selection.DiskFingerprint = value
			case "--partition-scheme":
				selection.PartitionScheme = strings.ToLower(value)
			case "--partition-number":
				parsed, err := strconv.ParseUint(value, 10, 32)
				if err != nil || parsed == 0 {
					fmt.Fprintln(stderr, "--partition-number debe ser un entero mayor que cero")
					return 2
				}
				selection.PartitionNumber = uint32(parsed)
			case "--first-lba":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					fmt.Fprintln(stderr, "--first-lba debe ser un entero decimal válido")
					return 2
				}
				selection.PartitionFirstLBA = parsed
			case "--last-lba":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					fmt.Fprintln(stderr, "--last-lba debe ser un entero decimal válido")
					return 2
				}
				selection.PartitionLastLBA = parsed
			case "--partition-signature-sha256":
				selection.PartitionSignatureSHA256 = strings.ToLower(value)
			case "--max-entries":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardMaxEntries {
					fmt.Fprintf(stderr, "--max-entries debe estar entre 1 y %d\n", ntfsread.HardMaxEntries)
					return 2
				}
				maxEntries, maxEntriesSet = parsed, true
			case "--max-index-entries":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardMaxIndexEntries {
					fmt.Fprintf(stderr, "--max-index-entries debe estar entre 1 y %d\n", ntfsread.HardMaxIndexEntries)
					return 2
				}
				maxIndexEntries = parsed
			case "--max-residual-index-bytes":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardMaxResidualIndexAllocationBytes {
					fmt.Fprintf(stderr, "--max-residual-index-bytes debe estar entre 1 y %d\n", ntfsread.HardMaxResidualIndexAllocationBytes)
					return 2
				}
				maxResidualBytes = parsed
			}
		case "--include-deleted":
			if seen["--include-deleted"] {
				fmt.Fprintln(stderr, "opción repetida: --include-deleted")
				return 2
			}
			seen["--include-deleted"] = true
			options.IncludeDeleted = true
		case "--include-indexes":
			if seen["--include-indexes"] {
				fmt.Fprintln(stderr, "opción repetida: --include-indexes")
				return 2
			}
			seen["--include-indexes"] = true
			options.IncludeIndexes = true
		case "--active-indexes-only":
			if seen["--active-indexes-only"] {
				fmt.Fprintln(stderr, "opción repetida: --active-indexes-only")
				return 2
			}
			seen["--active-indexes-only"] = true
			options.ActiveIndexesOnly = true
		case "--include-linux-metadata":
			if seen["--include-linux-metadata"] {
				fmt.Fprintln(stderr, "opción repetida: --include-linux-metadata")
				return 2
			}
			seen["--include-linux-metadata"] = true
			options.IncludeLinuxMetadata = true
		case "--strict":
			if seen["--strict"] {
				fmt.Fprintln(stderr, "opción repetida: --strict")
				return 2
			}
			seen["--strict"] = true
			options.StrictValidation = true
		case "--no-streams":
			if seen["--no-streams"] {
				fmt.Fprintln(stderr, "opción repetida: --no-streams")
				return 2
			}
			seen["--no-streams"] = true
			options.IncludeStreams = false
		case "--ndjson":
			if seen["--ndjson"] {
				fmt.Fprintln(stderr, "opción repetida: --ndjson")
				return 2
			}
			seen["--ndjson"] = true
			ndjson = true
		case "--help", "-h":
			writeNTFSPhysicalScanUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSPhysicalScanUsage(stderr)
			return 2
		}
	}

	if !seen["--select"] || !seen["--partition-scheme"] ||
		!seen["--partition-number"] || !seen["--first-lba"] ||
		!seen["--last-lba"] || !seen["--partition-signature-sha256"] {
		fmt.Fprintln(stderr, "debes identificar el disco y la partición con huella, esquema, número, firma y rango LBA exactos")
		writeNTFSPhysicalScanUsage(stderr)
		return 2
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(selection.DiskFingerprint) {
		fmt.Fprintln(stderr, "--select debe contener una huella sha256 estable del inventario físico")
		return 2
	}
	if !diskinventory.ValidNTFSPartitionSelection(selection) {
		fmt.Fprintln(stderr, "la firma, el esquema o el rango LBA de la partición NTFS no es válido")
		return 2
	}
	if maxEntriesSet {
		options.MaxEntries = maxEntries
	}
	if maxIndexEntries > 0 || maxResidualBytes > 0 {
		if !options.IncludeIndexes {
			fmt.Fprintln(stderr, "--max-index-entries y --max-residual-index-bytes requieren --include-indexes")
			return 2
		}
		options.MaxIndexEntries = maxIndexEntries
		options.MaxResidualIndexAllocationBytes = maxResidualBytes
	}
	if options.ActiveIndexesOnly && !options.IncludeIndexes {
		fmt.Fprintln(stderr, "--active-indexes-only requiere --include-indexes")
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var encoder *json.Encoder
	if ndjson {
		encoder = json.NewEncoder(stdout)
	}

	report, scanErr := diskinventory.InspectPhysicalPartitionNTFS(
		ctx,
		selection,
		options,
		func(entry ntfsread.Entry) error {
			if ndjson {
				return encoder.Encode(map[string]any{"kind": "entry", "entry": entry})
			}
			return writeNTFSScanEntryText(stdout, entry)
		},
		func(evidence ntfsread.DirectoryIndexEvidence) error {
			if ndjson {
				return encoder.Encode(map[string]any{"kind": "directory_index_evidence", "evidence": evidence})
			}
			return writeNTFSIndexEvidenceText(stdout, evidence)
		},
	)
	if validationErr := diskinventory.ValidateNTFSPartitionInspectionReport(report); validationErr != nil {
		fmt.Fprintf(stderr, "el informe NTFS incumple el contrato read-only: %v\n", validationErr)
		return 1
	}
	if ndjson {
		if report.IndexScanReport != nil {
			if err := encoder.Encode(map[string]any{"kind": "index_summary", "report": report.IndexScanReport}); err != nil {
				fmt.Fprintf(stderr, "no se pudo escribir el resumen de índices NDJSON: %v\n", err)
				return 1
			}
		}
		if err := encoder.Encode(map[string]any{"kind": "summary", "inspection": report}); err != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el resumen NDJSON: %v\n", err)
			return 1
		}
	} else {
		writeNTFSPhysicalScanSummary(stdout, report)
	}
	if scanErr != nil {
		if errors.Is(scanErr, context.Canceled) {
			fmt.Fprintln(stderr, "inventario NTFS cancelado; el resumen indica la cobertura obtenida")
		} else {
			fmt.Fprintf(stderr, "inventario NTFS incompleto: %v\n", scanErr)
		}
		return 1
	}
	if report.Status != diskinventory.NTFSInspectionAvailable {
		return 1
	}
	return 0
}

func writeNTFSPhysicalScanUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-scan-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> [--max-entries N] [--include-deleted] [--no-streams] [--include-linux-metadata] [--strict] [--include-indexes [--active-indexes-only]] [--max-index-entries N] [--max-residual-index-bytes BYTES] [--ndjson]")
	fmt.Fprintln(w, "Revalida el disco físico y la partición exacta antes y después del recorrido MFT y de índices $I30. El proveedor nativo inicial es Windows/WinPE.")
	fmt.Fprintln(w, "--include-indexes recorre árboles $I30 activos y, por defecto, solicita evidencia residual con presupuesto de 16 MiB por directorio (máximo 32 MiB).")
	fmt.Fprintln(w, "--active-indexes-only omite nombres históricos residuales. Los nombres residuales son indicios, no prueba de archivo ni contenido recuperable.")
	fmt.Fprintln(w, "No monta, repara ni escribe. Las entradas borradas se informan como metadatos; EFS y WOF/CompactOS pueden bloquear la lectura.")
}

func writeNTFSPhysicalScanSummary(w io.Writer, inspection diskinventory.NTFSPartitionInspection) {
	report := inspection.ScanReport
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INVENTARIO NTFS FÍSICO · SOLO LECTURA")
	fmt.Fprintf(w, "Estado: %s · disco: %s\n", inspection.Status, inspection.DiskFingerprint)
	fmt.Fprintf(w, "Partición: %s · n.º %d · LBA %d–%d\n",
		inspection.PartitionScheme, inspection.PartitionNumber,
		inspection.PartitionFirstLBA, inspection.PartitionLastLBA)
	fmt.Fprintf(w, "Volumen: %d bytes · sector: %d · cluster: %d\n",
		report.VolumeBytes, report.BytesPerSector, report.BytesPerCluster)
	fmt.Fprintf(w, "Índices MFT revisados: %d/%d lógicos · capacidad direccionable: %d · interpretados: %d · no interpretables: %d · sin revisar: %d\n",
		report.EntriesVisited, report.MFTRecordsAdvertised, report.MFTRecordsAddressable,
		report.EntriesParsed, report.MFTRecordsUnparsed, report.MFTRecordsUnreported)
	fmt.Fprintf(w, "Lista de clusters $MFT válida: %t · archivos activos: %d · directorios activos: %d · candidatos eliminados: %d · huérfanos: %d\n",
		report.MFTDataRunsValid, report.FilesObserved, report.DirectoriesObserved,
		report.DeletedEntriesObserved, report.OrphanedEntriesObserved)
	fmt.Fprintf(w, "Registros MFT inactivos: %d (no todos representan archivos eliminados)\n",
		report.InactiveMFTRecordsObserved)
	fmt.Fprintf(w, "ADS: %d · streams no legibles: %d · errores: %d\n",
		report.AlternateStreamsObserved, report.UnreadableStreamsObserved, report.ErrorsObserved)
	fmt.Fprintf(w, "$UsnJrnl: %s · strict: %t · entradas WSL: %d\n",
		report.ChangeJournalStatus, report.StrictValidation, report.WSLLinuxMetadataEntriesObserved)
	fmt.Fprintf(w, "Handle de solo lectura: %t · acceso exclusivo probado: %t · escritura del parser: %t\n",
		inspection.ReadOnlyHandle, inspection.ExclusiveAccessProven, report.DiskWritesEnabled)
	if inspection.IndexScanReport != nil {
		writeNTFSIndexScanSummaryText(w, *inspection.IndexScanReport)
	}
	for _, finding := range inspection.Findings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "  advertencia %s: %s\n", warning.Code, warning.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
}

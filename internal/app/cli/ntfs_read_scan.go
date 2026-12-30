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
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func runNTFSScan(args []string, stdout, stderr io.Writer) int {
	var sourcePath string
	var offset, size, maxEntries uint64
	var maxIndexEntries, maxResidualIndexBytes uint64
	var offsetSet, sizeSet bool
	includeDeleted := false
	includeStreams := true
	includeIndexes := false
	activeIndexesOnly := false
	includeLinuxMetadata := false
	strictValidation := false
	ndjson := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--offset", "--size", "--max-entries", "--max-index-entries", "--max-residual-index-bytes":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSScanUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			index++
			switch option {
			case "--source":
				sourcePath = value
			case "--offset":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--offset debe ser un entero decimal dentro del rango admitido")
					return 2
				}
				offset, offsetSet = parsed, true
			case "--size":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--size debe ser un tamaño decimal mayor que cero")
					return 2
				}
				size, sizeSet = parsed, true
			case "--max-entries":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardMaxEntries {
					fmt.Fprintf(stderr, "--max-entries debe estar entre 1 y %d\n", ntfsread.HardMaxEntries)
					return 2
				}
				maxEntries = parsed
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
				maxResidualIndexBytes = parsed
			}
		case "--include-deleted":
			if seen["--include-deleted"] {
				fmt.Fprintln(stderr, "opción repetida: --include-deleted")
				return 2
			}
			seen["--include-deleted"] = true
			includeDeleted = true
		case "--no-streams":
			if seen["--no-streams"] {
				fmt.Fprintln(stderr, "opción repetida: --no-streams")
				return 2
			}
			seen["--no-streams"] = true
			includeStreams = false
		case "--include-linux-metadata":
			if seen["--include-linux-metadata"] {
				fmt.Fprintln(stderr, "opción repetida: --include-linux-metadata")
				return 2
			}
			seen["--include-linux-metadata"] = true
			includeLinuxMetadata = true
		case "--strict":
			if seen["--strict"] {
				fmt.Fprintln(stderr, "opción repetida: --strict")
				return 2
			}
			seen["--strict"] = true
			strictValidation = true
		case "--include-indexes":
			if seen["--include-indexes"] {
				fmt.Fprintln(stderr, "opción repetida: --include-indexes")
				return 2
			}
			seen["--include-indexes"] = true
			includeIndexes = true
		case "--active-indexes-only":
			if seen["--active-indexes-only"] {
				fmt.Fprintln(stderr, "opción repetida: --active-indexes-only")
				return 2
			}
			seen["--active-indexes-only"] = true
			activeIndexesOnly = true
		case "--ndjson":
			if seen["--ndjson"] {
				fmt.Fprintln(stderr, "opción repetida: --ndjson")
				return 2
			}
			seen["--ndjson"] = true
			ndjson = true
		case "--help", "-h":
			writeNTFSScanUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSScanUsage(stderr)
			return 2
		}
	}

	if activeIndexesOnly && !includeIndexes {
		fmt.Fprintln(stderr, "--active-indexes-only requiere --include-indexes")
		return 2
	}
	if (maxIndexEntries > 0 || maxResidualIndexBytes > 0) && !includeIndexes {
		fmt.Fprintln(stderr, "--max-index-entries y --max-residual-index-bytes requieren --include-indexes")
		return 2
	}
	if sourcePath == "" || !sizeSet {
		fmt.Fprintln(stderr, "debes indicar --source y --size; --offset es opcional y por defecto vale cero")
		writeNTFSScanUsage(stderr)
		return 2
	}
	if !offsetSet {
		offset = 0
	}
	if offset > uint64(^uint64(0)>>1)-size {
		fmt.Fprintln(stderr, "el rango offset + size desborda el rango de archivos admitido")
		return 2
	}

	source, err := os.Open(sourcePath) // os.Open creates a read-only file handle.
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo abrir el origen en modo lectura: %v\n", err)
		return 1
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo consultar el origen: %v\n", err)
		return 1
	}
	if info.IsDir() {
		fmt.Fprintln(stderr, "el origen seleccionado es un directorio; se requiere una imagen o dispositivo de bloques")
		return 2
	}
	if info.Mode().IsRegular() && offset+size > uint64(info.Size()) {
		fmt.Fprintf(stderr, "el rango solicitado termina en %d, pero el archivo mide %d bytes\n", offset+size, info.Size())
		return 2
	}

	partitionReader := io.NewSectionReader(source, int64(offset), int64(size))
	reader, err := ntfsread.OpenReadOnlyWithOptions(partitionReader, size, ntfsread.OpenOptions{Strict: strictValidation})
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo abrir el rango seleccionado como NTFS de solo lectura: %v\n", err)
		return 1
	}
	defer reader.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var encoder *json.Encoder
	if ndjson {
		encoder = json.NewEncoder(stdout)
	}

	report, scanErr := reader.Scan(ctx, ntfsread.ScanOptions{
		MaxEntries:           maxEntries,
		IncludeDeleted:       includeDeleted,
		IncludeStreams:       includeStreams,
		IncludeLinuxMetadata: includeLinuxMetadata,
		StrictValidation:     strictValidation,
	}, func(entry ntfsread.Entry) error {
		if ndjson {
			return encoder.Encode(map[string]any{"kind": "entry", "entry": entry})
		}
		return writeNTFSScanEntryText(stdout, entry)
	})

	if ndjson {
		if err := encoder.Encode(map[string]any{"kind": "summary", "report": report}); err != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el resumen NDJSON: %v\n", err)
			return 1
		}
	} else {
		writeNTFSScanSummaryText(stdout, sourcePath, offset, size, report)
	}

	var indexReport ntfsread.IndexScanReport
	var indexErr error
	if includeIndexes {
		indexReport, indexErr = reader.ScanDirectoryIndexes(ctx, ntfsread.IndexScanOptions{
			MaxMFTEntries:                   maxEntries,
			MaxIndexEntries:                 maxIndexEntries,
			SkipResidual:                    activeIndexesOnly,
			MaxResidualIndexAllocationBytes: maxResidualIndexBytes,
		}, func(evidence ntfsread.DirectoryIndexEvidence) error {
			if ndjson {
				return encoder.Encode(map[string]any{"kind": "directory_index_evidence", "evidence": evidence})
			}
			return writeNTFSIndexEvidenceText(stdout, evidence)
		})
		if ndjson {
			if err := encoder.Encode(map[string]any{"kind": "index_summary", "report": indexReport}); err != nil {
				fmt.Fprintf(stderr, "no se pudo escribir el resumen de índices NDJSON: %v\n", err)
				return 1
			}
		} else {
			writeNTFSIndexScanSummaryText(stdout, indexReport)
		}
	}
	if scanErr != nil {
		if errors.Is(scanErr, context.Canceled) {
			fmt.Fprintln(stderr, "inventario NTFS cancelado; el resumen indica la cobertura obtenida")
		} else {
			fmt.Fprintf(stderr, "inventario NTFS incompleto: %v\n", scanErr)
		}
		return 1
	}
	if report.Status != ntfsread.StatusAvailable {
		return 1
	}
	if includeIndexes {
		if indexErr != nil {
			if errors.Is(indexErr, context.Canceled) {
				fmt.Fprintln(stderr, "análisis de índices NTFS cancelado; el resumen indica la cobertura obtenida")
			} else {
				fmt.Fprintf(stderr, "análisis de índices NTFS incompleto: %v\n", indexErr)
			}
			return 1
		}
		if indexReport.Status != ntfsread.StatusAvailable {
			return 1
		}
	}
	return 0
}

func writeNTFSScanUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-entries N] [--include-deleted] [--no-streams] [--include-linux-metadata] [--strict] [--include-indexes [--active-indexes-only]] [--max-index-entries N] [--max-residual-index-bytes BYTES] [--ndjson]")
	fmt.Fprintln(w, "Lee un rango NTFS delimitado explícitamente. La fuente se abre en modo lectura y el parser no conserva capacidad de escritura.")
	fmt.Fprintln(w, "--include-indexes agrega una segunda fuente de evidencia: árboles $I30 activos y nombres residuales. Por defecto examina slack residual con un límite de memoria por directorio de 16 MiB.")
	fmt.Fprintln(w, "--active-indexes-only omite slack residual; los nombres residuales son pistas históricas y no prueban que el contenido pueda recuperarse.")
	fmt.Fprintln(w, "--include-linux-metadata lee modo, permisos, UID/GID, tipo y tiempos WSL1/WSL2 normalizados; no exporta valores EA arbitrarios.")
	fmt.Fprintln(w, "--strict aplica las validaciones estructurales estrictas del parser sin habilitar escrituras.")
	fmt.Fprintln(w, "Las entradas MFT borradas se muestran como metadatos; no se promete recuperar su contenido. EFS y WOF/CompactOS tienen limitaciones declaradas.")
}

func writeNTFSScanEntryText(w io.Writer, entry ntfsread.Entry) error {
	kind := "ARCHIVO"
	if entry.Type == "directory" {
		kind = "DIRECTORIO"
	}
	if entry.Deleted {
		kind = "ELIMINADO · SOLO METADATOS"
	}
	if _, err := fmt.Fprintf(w, "%-32s %12d bytes  %s\n", kind, entry.SizeBytes, entry.Path); err != nil {
		return err
	}
	for _, stream := range entry.Streams {
		if stream.Name == "" {
			continue
		}
		if _, err := fmt.Fprintf(w, "  ADS :%s · %d bytes · %s\n", stream.Name, stream.SizeBytes, stream.Readability); err != nil {
			return err
		}
	}
	if metadata := entry.LinuxMetadata; metadata != nil {
		if _, err := fmt.Fprintf(w, "  WSL POSIX: %s · %s · uid=%d gid=%d · modo=%#o · permisos=%#o\n",
			metadata.Source, metadata.ModeString, metadata.UID, metadata.GID, metadata.Mode, metadata.Permissions); err != nil {
			return err
		}
	}
	for _, warning := range entry.Warnings {
		if _, err := fmt.Fprintf(w, "  advertencia %s: %s\n", warning.Code, warning.Message); err != nil {
			return err
		}
	}
	return nil
}

func writeNTFSIndexEvidenceText(w io.Writer, evidence ntfsread.DirectoryIndexEvidence) error {
	kind := "INDICE ACTIVO"
	if evidence.Residual {
		kind = "INDICE RESIDUAL · PISTA HISTORICA"
	}
	entryPath := evidence.DirectoryPath
	if entryPath != "/" {
		entryPath += "/"
	}
	entryPath += evidence.Name
	parentState := "padre verificado"
	if !evidence.ParentMatchesDirectory {
		parentState = "padre no coincidente"
	}
	_, err := fmt.Fprintf(w, "%-38s %s · MFT %d/%d (%s) · %s\n",
		kind, entryPath, evidence.Target.RecordNumber, evidence.Target.SequenceNumber,
		evidence.MFTState, parentState)
	return err
}

func writeNTFSIndexScanSummaryText(w io.Writer, report ntfsread.IndexScanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — EVIDENCIA DE INDICES NTFS")
	fmt.Fprintf(w, "Estado: %s · directorios encontrados: %d · visitados: %d · parciales: %d · no disponibles: %d\n",
		report.Status, report.DirectoriesDiscovered, report.DirectoriesVisited,
		report.DirectoriesPartial, report.DirectoriesUnavailable)
	fmt.Fprintf(w, "MFT descubierta: %d/%d · entradas $I30: %d · activas raíz: %d · activas INDX: %d · residuales: %d · emitidas: %d\n",
		report.MFTRecordsVisited, report.MFTRecordsAdvertised, report.IndexEntriesVisited,
		report.IndexEntriesFromRoot, report.IndexEntriesFromBlocks,
		report.IndexEntriesFromResidual, report.IndexEntriesEmitted)
	fmt.Fprintf(w, "Referencias MFT: activas coincidentes: %d · inactivas: %d · secuencia distinta: %d · no disponibles: %d · fuera de MFT lógica: %d\n",
		report.MFTReferencesActive, report.MFTReferencesInactive,
		report.MFTReferencesSequenceMismatch, report.MFTReferencesUnavailable,
		report.MFTReferencesOutsideLogicalMFT)
	fmt.Fprintf(w, "Residual: habilitado: %t · directorios leídos: %d · omitidos por tamaño: %d · bytes asignación leídos: %d · presupuesto por directorio: %d\n",
		report.ResidualEnabled, report.ResidualDirectoriesVisited,
		report.ResidualDirectoriesSkipped, report.ResidualAllocationBytesVisited,
		report.MaxResidualIndexAllocationBytes)
	for _, finding := range report.Warnings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
}

func writeNTFSScanSummaryText(w io.Writer, source string, offset, size uint64, report ntfsread.ScanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INVENTARIO NTFS · SOLO LECTURA")
	fmt.Fprintf(w, "Origen: %s\n", source)
	fmt.Fprintf(w, "Rango: offset %d · tamaño %d bytes\n", offset, size)
	fmt.Fprintf(w, "Estado: %s · volumen NTFS: %d bytes\n", report.Status, report.VolumeBytes)
	fmt.Fprintf(w, "Geometría: sector %d bytes · cluster %d bytes\n", report.BytesPerSector, report.BytesPerCluster)
	fmt.Fprintf(w, "Capacidades NTFS: ADS=%t · hard links=%t · reparse=%t · sparse=%t · compresión=%t · cifrado=%t · $LogFile=%t\n",
		report.Capabilities.AlternateDataStreams, report.Capabilities.HardLinks, report.Capabilities.SymbolicLinks,
		report.Capabilities.SparseFiles, report.Capabilities.Compression, report.Capabilities.Encryption, report.Capabilities.Journaled)
	fmt.Fprintf(w, "$UsnJrnl: %s · strict: %t · entradas WSL: %d\n",
		report.ChangeJournalStatus, report.StrictValidation, report.WSLLinuxMetadataEntriesObserved)
	fmt.Fprintf(w, "Índices MFT revisados: %d/%d lógicos · capacidad direccionable: %d · interpretados: %d · no interpretables: %d · sin revisar: %d · límite: %d\n",
		report.EntriesVisited, report.MFTRecordsAdvertised, report.MFTRecordsAddressable,
		report.EntriesParsed, report.MFTRecordsUnparsed, report.MFTRecordsUnreported, report.MaxEntries)
	fmt.Fprintf(w, "Lista de clusters $MFT válida: %t · archivos activos: %d · directorios activos: %d · candidatos eliminados: %d · huérfanos: %d\n",
		report.MFTDataRunsValid, report.FilesObserved, report.DirectoriesObserved,
		report.DeletedEntriesObserved, report.OrphanedEntriesObserved)
	fmt.Fprintf(w, "Registros MFT inactivos: %d (no todos representan archivos eliminados)\n",
		report.InactiveMFTRecordsObserved)
	fmt.Fprintf(w, "Streams alternativos: %d · streams no legibles: %d · errores de entrada: %d\n",
		report.AlternateStreamsObserved, report.UnreadableStreamsObserved, report.ErrorsObserved)
	fmt.Fprintf(w, "Parser solo lectura: %t · escrituras de disco desde el parser: %t · exclusividad física probada: %t\n",
		report.LibraryReadOnly, report.DiskWritesEnabled, report.PhysicalReadOnlyProven)
	for _, finding := range report.Warnings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
	fmt.Fprintf(w, "Finalizado: %s\n", time.Now().UTC().Format(time.RFC3339))
}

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
	var offsetSet, sizeSet bool
	includeDeleted := false
	includeStreams := true
	ndjson := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--offset", "--size", "--max-entries":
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
	reader, err := ntfsread.OpenReadOnly(partitionReader, size)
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
		MaxEntries:     maxEntries,
		IncludeDeleted: includeDeleted,
		IncludeStreams: includeStreams,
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
	return 0
}

func writeNTFSScanUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-entries N] [--include-deleted] [--no-streams] [--ndjson]")
	fmt.Fprintln(w, "Lee una partición NTFS delimitada explícitamente. La fuente se abre en modo lectura y el parser no conserva capacidad de escritura.")
	fmt.Fprintln(w, "Las entradas borradas se muestran como metadatos; no se promete recuperar su contenido. EFS y WOF/CompactOS tienen limitaciones declaradas.")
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
	for _, warning := range entry.Warnings {
		if _, err := fmt.Fprintf(w, "  advertencia %s: %s\n", warning.Code, warning.Message); err != nil {
			return err
		}
	}
	return nil
}

func writeNTFSScanSummaryText(w io.Writer, source string, offset, size uint64, report ntfsread.ScanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INVENTARIO NTFS · SOLO LECTURA")
	fmt.Fprintf(w, "Origen: %s\n", source)
	fmt.Fprintf(w, "Rango: offset %d · tamaño %d bytes\n", offset, size)
	fmt.Fprintf(w, "Estado: %s · volumen NTFS: %d bytes\n", report.Status, report.VolumeBytes)
	fmt.Fprintf(w, "Geometría: sector %d bytes · cluster %d bytes\n", report.BytesPerSector, report.BytesPerCluster)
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

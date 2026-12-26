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

func runNTFSUSNScan(args []string, stdout, stderr io.Writer) int {
	var sourcePath string
	var offset, size, maxBytes, maxRecords uint64
	var offsetSet, sizeSet bool
	var since time.Time
	ndjson := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--offset", "--size", "--max-bytes", "--max-records", "--since":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSUSNUsage(stderr)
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
			case "--max-bytes":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardUSNMaxBytes {
					fmt.Fprintf(stderr, "--max-bytes debe estar entre 1 y %d\n", ntfsread.HardUSNMaxBytes)
					return 2
				}
				maxBytes = parsed
			case "--max-records":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > ntfsread.HardUSNMaxRecords {
					fmt.Fprintf(stderr, "--max-records debe estar entre 1 y %d\n", ntfsread.HardUSNMaxRecords)
					return 2
				}
				maxRecords = parsed
			case "--since":
				parsed, err := time.Parse(time.RFC3339Nano, value)
				if err != nil {
					fmt.Fprintln(stderr, "--since requiere fecha RFC3339 con zona horaria, por ejemplo 2026-12-19T10:00:00-03:00")
					return 2
				}
				since = parsed.UTC()
			}
		case "--ndjson":
			if seen["--ndjson"] {
				fmt.Fprintln(stderr, "opción repetida: --ndjson")
				return 2
			}
			seen["--ndjson"] = true
			ndjson = true
		case "--help", "-h":
			writeNTFSUSNUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSUSNUsage(stderr)
			return 2
		}
	}
	if sourcePath == "" || !sizeSet {
		fmt.Fprintln(stderr, "debes indicar --source y --size; --offset es opcional y por defecto vale cero")
		writeNTFSUSNUsage(stderr)
		return 2
	}
	if !offsetSet {
		offset = 0
	}
	if offset > uint64(^uint64(0)>>1)-size {
		fmt.Fprintln(stderr, "el rango offset + size desborda el rango admitido")
		return 2
	}

	source, err := os.Open(sourcePath)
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

	partition := io.NewSectionReader(source, int64(offset), int64(size))
	reader, err := ntfsread.OpenReadOnly(partition, size)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo abrir el rango como NTFS de solo lectura: %v\n", err)
		return 1
	}
	defer reader.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var encoder *json.Encoder
	if ndjson {
		encoder = json.NewEncoder(stdout)
	}
	report, scanErr := reader.ScanUSNJournal(ctx, ntfsread.USNScanOptions{
		Since: since, MaxBytes: maxBytes, MaxRecords: maxRecords,
	}, func(event ntfsread.USNEvent) error {
		if ndjson {
			return encoder.Encode(map[string]any{"kind": "usn_event", "event": event})
		}
		stamp := "sin timestamp"
		if event.Timestamp != nil {
			stamp = event.Timestamp.Format(time.RFC3339Nano)
		}
		path := event.CurrentPath
		if path == "" {
			path = event.Name
		}
		_, writeErr := fmt.Fprintf(stdout, "USN %-12d %s · v%d · %-24v · MFT %d/%d (%s) · %s\n",
			event.USN, stamp, event.MajorVersion, event.Reasons,
			event.File.RecordNumber, event.File.SequenceNumber, event.CurrentMFTState, path)
		return writeErr
	})
	if ndjson {
		if err := encoder.Encode(map[string]any{"kind": "usn_summary", "report": report}); err != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el resumen NDJSON: %v\n", err)
			return 1
		}
	} else {
		writeNTFSUSNSummary(stdout, sourcePath, offset, size, report)
	}
	if scanErr != nil {
		if errors.Is(scanErr, context.Canceled) {
			fmt.Fprintln(stderr, "cronología USN cancelada; el resumen indica la cobertura obtenida")
		} else {
			fmt.Fprintf(stderr, "cronología USN incompleta: %v\n", scanErr)
		}
		return 1
	}
	if report.Status != ntfsread.StatusAvailable {
		return 1
	}
	return 0
}

func writeNTFSUSNUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-usn-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--since RFC3339] [--max-bytes N] [--max-records N] [--ndjson]")
	fmt.Fprintln(w, "Lee $UsnJrnl:$J de una partición NTFS delimitada; solo lectura, cancelable y con presupuesto de bytes/registros.")
	fmt.Fprintf(w, "Por defecto: %d MiB y %d registros; topes absolutos: %d MiB y %d registros.\n",
		ntfsread.DefaultUSNMaxBytes>>20, ntfsread.DefaultUSNMaxRecords,
		ntfsread.HardUSNMaxBytes>>20, ntfsread.HardUSNMaxRecords)
	fmt.Fprintln(w, "El filtro temporal afecta a V2/V3. V4 no tiene timestamp ni nombre y se informa sin atribuirle una hora.")
	fmt.Fprintln(w, "La cronología refleja solo el diario conservado: los rangos sparse/rotados y el estado MFT actual no reconstruyen rutas históricas ni hechos previos.")
}

func writeNTFSUSNSummary(w io.Writer, source string, offset, size uint64, report ntfsread.USNScanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — CRONOLOGÍA USN NTFS · SOLO LECTURA")
	fmt.Fprintf(w, "Origen: %s · offset: %d · tamaño: %d bytes\n", source, offset, size)
	fmt.Fprintf(w, "Estado: %s · $J: %d bytes · leídos: %d/%d bytes · registros: %d emitidos / %d parseados / máximo %d\n",
		report.Status, report.JournalBytes, report.BytesRead, report.MaxBytes,
		report.RecordsEmitted, report.RecordsParsed, report.MaxRecords)
	fmt.Fprintf(w, "USN: primero %v · último %v · anteriores a ventana: %d · V4 sin hora: %d · dañados: %d\n",
		report.FirstUSN, report.LastUSN, report.RecordsBeforeWindow,
		report.RecordsWithUnknownTimestamp, report.RecordsMalformed)
	fmt.Fprintf(w, "Orden USN: regresiones %d · valores duplicados %d\n", report.USNOrderRegressions, report.USNDuplicateValues)
	fmt.Fprintf(w, "Asignación: primer rango desde %d · sparse/omitidos: %d bytes en %d huecos · límite bytes: %t · límite registros: %t\n",
		report.FirstAllocatedOffset, report.SparseBytesSkipped, report.SparseGapsObserved,
		report.ByteLimitReached, report.RecordLimitReached)
	fmt.Fprintf(w, "MFT actual: coincidentes %d · secuencia distinta %d · inactivos %d · no disponibles %d\n",
		report.MFTCurrentMatches, report.MFTSequenceMismatches, report.MFTInactiveMatches, report.MFTUnavailable)
	fmt.Fprintf(w, "Parser solo lectura: %t · escrituras desde parser: %t · exclusividad/protección física probada: %t\n",
		report.LibraryReadOnly, report.DiskWritesEnabled, report.PhysicalReadOnlyProven)
	for _, finding := range report.Warnings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
}

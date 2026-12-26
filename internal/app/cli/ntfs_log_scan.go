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

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func runNTFSLogScan(args []string, stdout, stderr io.Writer) int {
	var sourcePath string
	var offset, size, maxBytes, maxRecords uint64
	var sizeSet bool
	ndjson := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--offset", "--size", "--max-bytes", "--max-records":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSLogUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			index++
			if option == "--source" {
				sourcePath = value
				continue
			}
			parsed, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				fmt.Fprintf(stderr, "%s debe ser un entero decimal válido\n", option)
				return 2
			}
			switch option {
			case "--source":
				sourcePath = value
			case "--offset":
				if parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--offset supera el rango admitido")
					return 2
				}
				offset = parsed
			case "--size":
				if parsed == 0 || parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--size debe ser mayor que cero y caber en int64")
					return 2
				}
				size, sizeSet = parsed, true
			case "--max-bytes":
				if parsed == 0 || parsed > ntfsread.HardLogFileMaxBytes {
					fmt.Fprintf(stderr, "--max-bytes debe estar entre 1 y %d\n", ntfsread.HardLogFileMaxBytes)
					return 2
				}
				maxBytes = parsed
			case "--max-records":
				if parsed == 0 || parsed > ntfsread.HardLogFileMaxRecords {
					fmt.Fprintf(stderr, "--max-records debe estar entre 1 y %d\n", ntfsread.HardLogFileMaxRecords)
					return 2
				}
				maxRecords = parsed
			}
		case "--ndjson":
			if seen["--ndjson"] {
				fmt.Fprintln(stderr, "opción repetida: --ndjson")
				return 2
			}
			seen["--ndjson"] = true
			ndjson = true
		case "--help", "-h":
			writeNTFSLogUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSLogUsage(stderr)
			return 2
		}
	}
	if sourcePath == "" || !sizeSet {
		fmt.Fprintln(stderr, "debes indicar --source y --size; --offset es opcional y por defecto vale cero")
		writeNTFSLogUsage(stderr)
		return 2
	}
	maxInt64 := uint64(^uint64(0) >> 1)
	if offset > maxInt64-size {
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
	report, scanErr := reader.ScanLogFile(ctx, ntfsread.LogFileScanOptions{
		MaxBytes: maxBytes, MaxRecords: maxRecords,
	}, func(event ntfsread.LogFileEvent) error {
		if ndjson {
			return encoder.Encode(map[string]any{"kind": "log_record", "record": event})
		}
		target := fmt.Sprintf("atributo %d sin resolver", event.TargetAttribute)
		if event.Target != nil {
			target = fmt.Sprintf("MFT %d/%d %s", event.Target.Identity.RecordNumber,
				event.Target.Identity.SequenceNumber, event.Target.AttributeType)
			if event.Target.AttributeName != "" {
				target += ":" + event.Target.AttributeName
			}
		}
		if event.CurrentPath != "" {
			target += " · ruta actual: " + event.CurrentPath
		}
		_, writeErr := fmt.Fprintf(stdout, "LSN %-20s TX %-8d %-28s / %-28s · %s · MFT %s\n",
			event.LSN, event.TransactionID, event.RedoOperation, event.UndoOperation, target, event.TargetMFTState)
		return writeErr
	}, func(transaction ntfsread.LogFileTransaction) error {
		if ndjson {
			return encoder.Encode(map[string]any{"kind": "log_transaction", "transaction": transaction})
		}
		_, writeErr := fmt.Fprintf(stdout, "TX %-8d LSN %s–%s · %d registros · %s · %v\n",
			transaction.ID, transaction.FirstLSN, transaction.LastLSN, transaction.RecordCount,
			transaction.WindowState, transaction.Operations)
		return writeErr
	})
	if ndjson {
		if err := encoder.Encode(map[string]any{"kind": "log_summary", "report": report}); err != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el resumen NDJSON: %v\n", err)
			return 1
		}
	} else {
		writeNTFSLogSummary(stdout, sourcePath, offset, size, report)
	}
	if scanErr != nil {
		if errors.Is(scanErr, context.Canceled) {
			fmt.Fprintln(stderr, "análisis de $LogFile cancelado; el resumen indica la cobertura obtenida")
		} else {
			fmt.Fprintf(stderr, "análisis de $LogFile incompleto: %v\n", scanErr)
		}
		return 1
	}
	if report.Status != ntfsread.StatusAvailable {
		return 1
	}
	return 0
}

func writeNTFSLogUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-log-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-bytes N] [--max-records N] [--ndjson]")
	fmt.Fprintln(w, "Lee $LogFile de una partición NTFS delimitada, con páginas RSTR/RCRD validadas y agrupación de transacciones. Solo lectura; nunca reproduce redo/undo.")
	fmt.Fprintf(w, "Por defecto: %d MiB y %d registros; topes absolutos: %d MiB y %d registros.\n",
		ntfsread.DefaultLogFileMaxBytes>>20, ntfsread.DefaultLogFileMaxRecords,
		ntfsread.HardLogFileMaxBytes>>20, ntfsread.HardLogFileMaxRecords)
	fmt.Fprintln(w, "Los LSN ordenan el log, pero no son fechas. $LogFile es circular: la ventana puede haber sobrescrito operaciones previas.")
	fmt.Fprintln(w, "No se emiten payloads redo/undo; las rutas MFT son actuales y solo se muestran si coincide número+secuencia.")
}

func writeNTFSLogSummary(w io.Writer, source string, offset, size uint64, report ntfsread.LogFileScanReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — $LOGFILE NTFS · SOLO LECTURA")
	fmt.Fprintf(w, "Origen: %s · offset: %d · tamaño de partición: %d bytes\n", source, offset, size)
	fmt.Fprintf(w, "Estado: %s · $LogFile: %d bytes · página: %d · escaneados: %d/%d bytes · medición exacta: %t\n",
		report.Status, report.LogFileBytes, report.LogPageSize, report.BytesScanned, report.MaxBytes, report.BytesScannedMeasured)
	fmt.Fprintf(w, "RSTR: disponible %t · CurrentLSN %s · ChkdskLSN %s · apertura %d\n",
		report.RestartAreaAvailable, report.CurrentLSN, report.ChkdskLSN, report.RestartOpenCount)
	fmt.Fprintf(w, "Registros: %d leídos / %d emitidos · clientes %d · restart %d · máximo %d · límite alcanzado %t\n",
		report.RecordsParsed, report.RecordsEmitted, report.ClientRecords, report.RestartRecords,
		report.MaxRecords, report.RecordLimitReached)
	fmt.Fprintf(w, "Transacciones: %d · abiertas en borde de ventana %d · committed %d · forgotten %d\n",
		report.TransactionsGrouped, report.TransactionsOpenAtWindow,
		report.TransactionsCommitted, report.TransactionsForgotten)
	fmt.Fprintf(w, "Atributos: resueltos %d · sin resolver %d · MFT actual coincidente %d · secuencia distinta %d · inactivos %d · no disponibles %d\n",
		report.AttributesResolved, report.AttributesUnresolved, report.MFTCurrentMatches,
		report.MFTSequenceMismatches, report.MFTInactiveMatches, report.MFTUnavailable)
	fmt.Fprintf(w, "Parser solo lectura: %t · escrituras: %t · protección/exclusividad física probada: %t\n",
		report.LibraryReadOnly, report.DiskWritesEnabled, report.PhysicalReadOnlyProven)
	for _, finding := range report.Warnings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
}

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

const (
	defaultEvidenceMFTEntries    = uint64(5000)
	defaultEvidenceIndexEntries = uint64(5000)
	defaultEvidenceUSNRecords    = uint64(5000)
	defaultEvidenceLogRecords    = uint64(2500)
	hardEvidenceMFTEntries       = uint64(100_000)
	hardEvidenceIndexEntries    = uint64(100_000)
	hardEvidenceUSNRecords       = uint64(25_000)
	hardEvidenceLogRecords       = uint64(25_000)
)

func runNTFSEvidenceReport(args []string, stdout, stderr io.Writer) int {
	var sourcePath string
	var offset, size uint64
	var maxMFTEntries, maxIndexEntries, maxUSNBytes, maxUSNRecords, maxLogBytes, maxLogRecords uint64
	var sizeSet bool
	includeDeleted := false
	activeIndexesOnly := false
	strictValidation := false
	jsonOutput := false
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--offset", "--size", "--max-entries", "--max-index-entries",
			"--max-usn-bytes", "--max-usn-records", "--max-log-bytes", "--max-log-records":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSEvidenceUsage(stderr)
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
			case "--max-entries":
				if parsed == 0 || parsed > hardEvidenceMFTEntries {
					fmt.Fprintf(stderr, "--max-entries debe estar entre 1 y %d\n", hardEvidenceMFTEntries)
					return 2
				}
				maxMFTEntries = parsed
			case "--max-index-entries":
				if parsed == 0 || parsed > hardEvidenceIndexEntries {
					fmt.Fprintf(stderr, "--max-index-entries debe estar entre 1 y %d\n", hardEvidenceIndexEntries)
					return 2
				}
				maxIndexEntries = parsed
			case "--max-usn-bytes":
				if parsed == 0 || parsed > ntfsread.HardUSNMaxBytes {
					fmt.Fprintf(stderr, "--max-usn-bytes debe estar entre 1 y %d\n", ntfsread.HardUSNMaxBytes)
					return 2
				}
				maxUSNBytes = parsed
			case "--max-usn-records":
				if parsed == 0 || parsed > hardEvidenceUSNRecords {
					fmt.Fprintf(stderr, "--max-usn-records debe estar entre 1 y %d\n", hardEvidenceUSNRecords)
					return 2
				}
				maxUSNRecords = parsed
			case "--max-log-bytes":
				if parsed == 0 || parsed > ntfsread.HardLogFileMaxBytes {
					fmt.Fprintf(stderr, "--max-log-bytes debe estar entre 1 y %d\n", ntfsread.HardLogFileMaxBytes)
					return 2
				}
				maxLogBytes = parsed
			case "--max-log-records":
				if parsed == 0 || parsed > hardEvidenceLogRecords {
					fmt.Fprintf(stderr, "--max-log-records debe estar entre 1 y %d\n", hardEvidenceLogRecords)
					return 2
				}
				maxLogRecords = parsed
			}
		case "--include-deleted", "--active-indexes-only", "--strict", "--json":
			option := args[index]
			if seen[option] {
				fmt.Fprintf(stderr, "opción repetida: %s\n", option)
				return 2
			}
			seen[option] = true
			switch option {
			case "--include-deleted":
				includeDeleted = true
			case "--active-indexes-only":
				activeIndexesOnly = true
			case "--strict":
				strictValidation = true
			case "--json":
				jsonOutput = true
			}
		case "--help", "-h":
			writeNTFSEvidenceUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSEvidenceUsage(stderr)
			return 2
		}
	}

	if sourcePath == "" || !sizeSet {
		fmt.Fprintln(stderr, "debes indicar --source y --size; --offset es opcional y por defecto vale cero")
		writeNTFSEvidenceUsage(stderr)
		return 2
	}
	maxInt64 := uint64(^uint64(0) >> 1)
	if offset > maxInt64-size {
		fmt.Fprintln(stderr, "el rango offset + size desborda el rango de archivos admitido")
		return 2
	}
	if maxMFTEntries == 0 {
		maxMFTEntries = defaultEvidenceMFTEntries
	}
	if maxIndexEntries == 0 {
		maxIndexEntries = defaultEvidenceIndexEntries
	}
	if maxUSNRecords == 0 {
		maxUSNRecords = defaultEvidenceUSNRecords
	}
	if maxLogRecords == 0 {
		maxLogRecords = defaultEvidenceLogRecords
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
	reader, err := ntfsread.OpenReadOnlyWithOptions(partition, size, ntfsread.OpenOptions{Strict: strictValidation})
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo abrir el rango como NTFS de solo lectura: %v\n", err)
		return 1
	}
	defer reader.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	entries := make([]ntfsread.Entry, 0)
	mftReport, mftErr := reader.Scan(ctx, ntfsread.ScanOptions{
		MaxEntries:       maxMFTEntries,
		IncludeDeleted:   includeDeleted,
		IncludeStreams:   false,
		StrictValidation: strictValidation,
	}, func(entry ntfsread.Entry) error {
		entries = append(entries, entry)
		return nil
	})

	indexEntries := make([]ntfsread.DirectoryIndexEvidence, 0)
	indexReport, indexErr := reader.ScanDirectoryIndexes(ctx, ntfsread.IndexScanOptions{
		MaxMFTEntries:                   maxMFTEntries,
		MaxIndexEntries:                 maxIndexEntries,
		SkipResidual:                    activeIndexesOnly,
		MaxResidualIndexAllocationBytes: ntfsread.DefaultMaxResidualIndexAllocationBytes,
	}, func(evidence ntfsread.DirectoryIndexEvidence) error {
		indexEntries = append(indexEntries, evidence)
		return nil
	})

	usnEvents := make([]ntfsread.USNEvent, 0)
	usnReport, usnErr := reader.ScanUSNJournal(ctx, ntfsread.USNScanOptions{
		MaxBytes: maxUSNBytes, MaxRecords: maxUSNRecords,
	}, func(event ntfsread.USNEvent) error {
		usnEvents = append(usnEvents, event)
		return nil
	})

	logRecords := make([]ntfsread.LogFileEvent, 0)
	logTransactions := make([]ntfsread.LogFileTransaction, 0)
	logReport, logErr := reader.ScanLogFile(ctx, ntfsread.LogFileScanOptions{
		MaxBytes: maxLogBytes, MaxRecords: maxLogRecords,
	}, func(record ntfsread.LogFileEvent) error {
		logRecords = append(logRecords, record)
		return nil
	}, func(transaction ntfsread.LogFileTransaction) error {
		logTransactions = append(logTransactions, transaction)
		return nil
	})

	report := ntfsread.BuildEvidenceReport(ntfsread.EvidenceReportInput{
		MFTEntries: entries, MFTReport: &mftReport,
		IndexEntries: indexEntries, IndexReport: &indexReport,
		USNEvents: usnEvents, USNReport: &usnReport,
		LogRecords: logRecords, LogTransactions: logTransactions, LogReport: &logReport,
	})

	if jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintf(stderr, "no se pudo escribir el informe correlacionado: %v\n", err)
			return 1
		}
	} else {
		writeNTFSEvidenceSummary(stdout, sourcePath, offset, size, report)
	}

	for _, result := range []struct {
		label string
		err   error
	}{
		{label: "inventario MFT", err: mftErr},
		{label: "índices $I30", err: indexErr},
		{label: "diario USN", err: usnErr},
		{label: "registro $LogFile", err: logErr},
	} {
		if result.err != nil && !errors.Is(result.err, context.Canceled) {
			fmt.Fprintf(stderr, "%s: %v\n", result.label, result.err)
		}
	}
	if report.Status != ntfsread.StatusAvailable {
		return 1
	}
	return 0
}

func writeNTFSEvidenceUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-evidence-report --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-entries N] [--max-index-entries N] [--max-usn-bytes N] [--max-usn-records N] [--max-log-bytes N] [--max-log-records N] [--include-deleted] [--active-indexes-only] [--strict] [--json]")
	fmt.Fprintln(w, "Genera un único informe correlacionado MFT + $I30 + USN + $LogFile sobre un rango NTFS delimitado. La fuente se abre en modo lectura.")
	fmt.Fprintf(w, "Límites predeterminados: MFT %d entradas, $I30 %d evidencias, USN %d registros, $LogFile %d registros.\n",
		defaultEvidenceMFTEntries, defaultEvidenceIndexEntries, defaultEvidenceUSNRecords, defaultEvidenceLogRecords)
	fmt.Fprintln(w, "El informe marca fuentes no recolectadas, muestras incompletas y límites. LSN nunca se convierte en fecha; las rutas MFT son actuales, no históricas.")
	fmt.Fprintln(w, "No monta, repara, reproduce transacciones ni modifica particiones. No demuestra exclusividad ni protección física frente a otros escritores.")
}

func writeNTFSEvidenceSummary(w io.Writer, source string, offset, size uint64, report ntfsread.EvidenceReport) {
	fmt.Fprintln(w, "SOPTRAZ FIELD RESCUE — INFORME CORRELACIONADO DE EVIDENCIA NTFS")
	fmt.Fprintf(w, "Origen seleccionado: %s · offset: %d · tamaño: %d bytes\n", source, offset, size)
	fmt.Fprintf(w, "Estado global: %s · filas: %d · omitidas por límite: %d\n", report.Status, len(report.Rows), report.RowsOmitted)
	for _, name := range []string{"MFT", "$I30", "USN", "$LogFile"} {
		coverage := report.Sources[name]
		fmt.Fprintf(w, "%-8s estado: %-12s observadas: %-8d representadas: %-8d truncada: %t\n",
			name, coverage.Status, coverage.ObservedRecords, coverage.RepresentedRecords, coverage.Truncated)
	}
	fmt.Fprintf(w, "Parser solo lectura: %t · escrituras desde parser: %t · solo lectura física probada: %t · mutaciones: %t\n",
		report.LibraryReadOnly, report.DiskWritesEnabled, report.PhysicalReadOnlyProven, report.MutationsApplied)
	for _, finding := range report.Warnings {
		fmt.Fprintf(w, "  [%s] %s\n", finding.Code, finding.Message)
	}
	fmt.Fprintln(w, report.ScopeNote)
}

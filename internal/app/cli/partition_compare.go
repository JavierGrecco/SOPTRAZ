package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func runPartitionCompare(args []string, stdout, stderr io.Writer) int {
	var mbrPath, gptPath string
	jsonOutput := false
	seen := make(map[string]bool, 3)
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--mbr-backup", "--gpt-backup":
			option := args[index]
			if seen[option] || index+1 >= len(args) || strings.TrimSpace(args[index+1]) == "" {
				writePartitionCompareUsage(stderr)
				return 2
			}
			seen[option] = true
			if option == "--mbr-backup" {
				mbrPath = args[index+1]
			} else {
				gptPath = args[index+1]
			}
			index++
		case "--json":
			if seen[args[index]] {
				writePartitionCompareUsage(stderr)
				return 2
			}
			seen[args[index]] = true
			jsonOutput = true
		default:
			writePartitionCompareUsage(stderr)
			return 2
		}
	}
	if mbrPath == "" || gptPath == "" {
		writePartitionCompareUsage(stderr)
		return 2
	}
	mbrAbsolute, mbrErr := filepath.Abs(mbrPath)
	gptAbsolute, gptErr := filepath.Abs(gptPath)
	if mbrErr != nil || gptErr != nil || filepath.Clean(mbrAbsolute) == filepath.Clean(gptAbsolute) {
		fmt.Fprintln(stderr, "los respaldos MBR y GPT deben ser dos archivos distintos y accesibles")
		return 2
	}

	mbrBackup, err := loadPartitionMBRMetadataBackup(mbrAbsolute)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo leer el respaldo MBR/EBR: %v\n", err)
		return 1
	}
	gptBackup, err := loadPartitionGPTMetadataBackup(gptAbsolute)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo leer el respaldo GPT: %v\n", err)
		return 1
	}
	comparison, err := diskinventory.ComparePartitionMetadataBackups(mbrBackup, gptBackup)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo comparar los mapas MBR/EBR y GPT: %v\n", err)
		return 1
	}
	if jsonOutput {
		return writeJSON(stdout, comparison)
	}
	writePartitionCompareText(stdout, comparison)
	return 0
}

func loadPartitionMBRMetadataBackup(path string) (diskinventory.MBRMetadataBackup, error) {
	return diskinventory.LoadMBRMetadataBackupArchive(path)
}

func loadPartitionGPTMetadataBackup(path string) (diskinventory.GPTMetadataBackup, error) {
	return diskinventory.LoadGPTMetadataBackupArchive(path)
}

func writePartitionCompareUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz partition-compare --mbr-backup <mbr.zip> --gpt-backup <gpt.zip> [--json]")
}

func writePartitionCompareText(w io.Writer, report diskinventory.PartitionMetadataBackupComparison) {
	fmt.Fprintln(w, "SOPTRAZ — COMPARACIÓN DE RESPALDOS MBR/EBR Y GPT")
	fmt.Fprintf(w, "Estado: %s | huella: %s\n", strings.ToUpper(report.Status), report.SourceStableID)
	fmt.Fprintf(w, "Capturas: MBR %s | GPT %s | orden: %s\n",
		report.MBRCapturedAt.Format("2006-01-02 15:04:05Z07:00"),
		report.GPTCapturedAt.Format("2006-01-02 15:04:05Z07:00"),
		report.CaptureChronology)
	fmt.Fprintf(w, "Volúmenes MBR: %d (lógicos %d) | particiones GPT: %d\n",
		report.MBRDataPartitionCount, report.MBRLogicalPartitionCount, report.GPTPartitionCount)
	fmt.Fprintf(w, "Rangos coincidentes: %d | solo MBR: %d | solo GPT: %d | límites idénticos: %s\n",
		report.MatchedRangeCount, len(report.MBROnly), len(report.GPTOnly),
		diskInventoryYesNoUnknown(report.LayoutRangesIdentical, true))
	for _, match := range report.RangeMatches {
		fmt.Fprintf(w, "  COINCIDE LBA %d-%d | MBR #%d tipo 0x%02X ↔ GPT #%d tipo %s\n",
			match.MBR.FirstLBA, match.MBR.LastLBA, match.MBR.Number, match.MBR.MBRType,
			match.GPT.Number, match.GPT.GPTTypeGUID)
	}
	for _, partition := range report.MBROnly {
		fmt.Fprintf(w, "  SOLO MBR LBA %d-%d | #%d tipo 0x%02X\n",
			partition.FirstLBA, partition.LastLBA, partition.Number, partition.MBRType)
	}
	for _, partition := range report.GPTOnly {
		fmt.Fprintf(w, "  SOLO GPT LBA %d-%d | #%d tipo %s\n",
			partition.FirstLBA, partition.LastLBA, partition.Number, partition.GPTTypeGUID)
	}
	fmt.Fprintln(w, "Restauración: deshabilitada | escrituras físicas: deshabilitadas")
	fmt.Fprintln(w, report.ScopeNote)
}

package cli

import (
	"bytes"
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

const partitionMetadataManifestMaxBytes = 64 << 10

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
	archive, manifestBytes, err := readPartitionMetadataBackupArchive(path, uint64(diskinventory.MBRMetadataBackupMaxArchiveBytes))
	if err != nil {
		return diskinventory.MBRMetadataBackup{}, err
	}
	var manifest diskinventory.MBRMetadataBackupManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return diskinventory.MBRMetadataBackup{}, fmt.Errorf("manifiesto MBR/EBR inválido: %w", err)
	}
	digest := sha256.Sum256(archive)
	return diskinventory.MBRMetadataBackup{
		Manifest:      manifest,
		Archive:       archive,
		ArchiveBytes:  uint64(len(archive)),
		ArchiveSHA256: hex.EncodeToString(digest[:]),
	}, nil
}

func loadPartitionGPTMetadataBackup(path string) (diskinventory.GPTMetadataBackup, error) {
	archive, manifestBytes, err := readPartitionMetadataBackupArchive(path, uint64(diskinventory.GPTMetadataBackupMaxArchiveBytes))
	if err != nil {
		return diskinventory.GPTMetadataBackup{}, err
	}
	var manifest diskinventory.GPTMetadataBackupManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return diskinventory.GPTMetadataBackup{}, fmt.Errorf("manifiesto GPT inválido: %w", err)
	}
	digest := sha256.Sum256(archive)
	return diskinventory.GPTMetadataBackup{
		Manifest:      manifest,
		Archive:       archive,
		ArchiveBytes:  uint64(len(archive)),
		ArchiveSHA256: hex.EncodeToString(digest[:]),
	}, nil
}

// readPartitionMetadataBackupArchive reads one bounded regular file. It does
// not extract archive entries to disk; the module validator checks all ZIP
// paths, sizes, hashes and partition structures before comparison.
func readPartitionMetadataBackupArchive(path string, maxArchiveBytes uint64) ([]byte, []byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("archivo no accesible: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Size() <= 0 || uint64(info.Size()) > maxArchiveBytes {
		return nil, nil, errors.New("el respaldo debe ser un archivo regular no vacío y estar dentro del límite de tamaño")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("no se pudo abrir el respaldo: %w", err)
	}
	defer file.Close()
	archive, err := io.ReadAll(io.LimitReader(file, int64(maxArchiveBytes)+1))
	if err != nil || uint64(len(archive)) != uint64(info.Size()) || uint64(len(archive)) > maxArchiveBytes {
		return nil, nil, errors.New("el respaldo está truncado, cambió durante la lectura o excede el tamaño permitido")
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, nil, errors.New("el archivo no es un ZIP válido")
	}
	var manifestBytes []byte
	manifestCount := 0
	for _, entry := range reader.File {
		if entry.Name != "manifest.json" {
			continue
		}
		manifestCount++
		if entry.FileInfo().IsDir() || entry.Mode()&os.ModeSymlink != 0 ||
			entry.UncompressedSize64 > partitionMetadataManifestMaxBytes {
			return nil, nil, errors.New("el manifiesto ZIP no es un archivo regular válido o supera 64 KiB")
		}
		opened, openErr := entry.Open()
		if openErr != nil {
			return nil, nil, errors.New("no se pudo abrir el manifiesto ZIP")
		}
		manifestBytes, err = io.ReadAll(io.LimitReader(opened, partitionMetadataManifestMaxBytes+1))
		closeErr := opened.Close()
		if err != nil || closeErr != nil || len(manifestBytes) == 0 ||
			len(manifestBytes) > partitionMetadataManifestMaxBytes {
			return nil, nil, errors.New("el manifiesto ZIP está truncado o supera 64 KiB")
		}
	}
	if manifestCount != 1 {
		return nil, nil, errors.New("el ZIP debe contener exactamente un manifest.json")
	}
	return archive, manifestBytes, nil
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

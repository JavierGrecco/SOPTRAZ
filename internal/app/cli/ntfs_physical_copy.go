package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func runNTFSPhysicalCopy(args []string, stdout, stderr io.Writer) int {
	var selection diskinventory.NTFSPartitionSelection
	var identity ntfsread.FileIdentity
	var streamName, destinationPath string
	var maximumBytes uint64
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--select", "--partition-scheme", "--partition-number", "--first-lba", "--last-lba", "--partition-signature-sha256", "--record", "--sequence", "--stream", "--destination", "--max-bytes":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSPhysicalCopyUsage(stderr)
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
			case "--record":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					fmt.Fprintln(stderr, "--record debe ser un número MFT decimal válido")
					return 2
				}
				identity.RecordNumber = parsed
			case "--sequence":
				parsed, err := strconv.ParseUint(value, 10, 16)
				if err != nil {
					fmt.Fprintln(stderr, "--sequence debe estar entre 0 y 65535")
					return 2
				}
				identity.SequenceNumber = uint16(parsed)
			case "--stream":
				if strings.TrimSpace(value) == "" {
					fmt.Fprintln(stderr, "--stream no puede estar vacío")
					return 2
				}
				streamName = value
			case "--destination":
				destinationPath = value
			case "--max-bytes":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--max-bytes debe ser un límite decimal mayor que cero")
					return 2
				}
				maximumBytes = parsed
			}
		case "--help", "-h":
			writeNTFSPhysicalCopyUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSPhysicalCopyUsage(stderr)
			return 2
		}
	}

	for _, option := range []string{
		"--select", "--partition-scheme", "--partition-number", "--first-lba",
		"--last-lba", "--partition-signature-sha256", "--record", "--sequence",
		"--destination", "--max-bytes",
	} {
		if !seen[option] {
			fmt.Fprintf(stderr, "falta la opción obligatoria %s\n", option)
			writeNTFSPhysicalCopyUsage(stderr)
			return 2
		}
	}
	if !diskinventory.ValidPhysicalDiskFingerprint(selection.DiskFingerprint) {
		fmt.Fprintln(stderr, "--select debe contener una huella sha256 estable del inventario físico")
		return 2
	}
	if !diskinventory.ValidNTFSPartitionSelection(selection) {
		fmt.Fprintln(stderr, "la firma, el esquema o el rango LBA de la partición NTFS no es válido")
		return 2
	}
	if strings.TrimSpace(destinationPath) == "" {
		fmt.Fprintln(stderr, "--destination no puede estar vacío")
		return 2
	}

	destinationAbs, err := filepath.Abs(destinationPath)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo normalizar el destino: %v\n", err)
		return 2
	}
	destination, err := os.OpenFile(destinationAbs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo crear un destino nuevo sin sobrescribir un archivo existente: %v\n", err)
		return 1
	}
	removePartial := true
	defer func() {
		_ = destination.Close()
		if removePartial {
			_ = os.Remove(destinationAbs)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	report, copyErr := diskinventory.CopyPhysicalPartitionNTFSStream(
		ctx, selection, identity, streamName, destination, maximumBytes,
	)
	if validationErr := diskinventory.ValidateNTFSStreamCopyReport(report); validationErr != nil {
		fmt.Fprintf(stderr, "el informe de copia no cumple su contrato read-only: %v\n", validationErr)
		return 1
	}
	if copyErr != nil || report.Status != diskinventory.NTFSInspectionAvailable {
		if copyErr != nil {
			if errors.Is(copyErr, context.Canceled) {
				fmt.Fprintln(stderr, "copia cancelada; el destino parcial se eliminará")
			} else {
				fmt.Fprintf(stderr, "no se pudo completar la copia NTFS: %v\n", copyErr)
			}
		}
		for _, finding := range report.Findings {
			fmt.Fprintf(stderr, "  [%s] %s\n", finding.Code, finding.Message)
		}
		return 1
	}
	if err := destination.Sync(); err != nil {
		fmt.Fprintf(stderr, "no se pudo sincronizar el destino: %v\n", err)
		return 1
	}
	if err := destination.Close(); err != nil {
		fmt.Fprintf(stderr, "no se pudo cerrar el destino: %v\n", err)
		return 1
	}
	removePartial = false

	fmt.Fprintln(stdout, "COPIA NTFS FÍSICA · SOLO LECTURA EN ORIGEN")
	fmt.Fprintf(stdout, "Registro MFT: %d · secuencia: %d\n", report.Identity.RecordNumber, report.Identity.SequenceNumber)
	if streamName == "" {
		fmt.Fprintln(stdout, "Stream: predeterminado ($DATA)")
	} else {
		fmt.Fprintf(stdout, "Stream ADS: %s\n", streamName)
	}
	fmt.Fprintf(stdout, "Bytes copiados: %d\nSHA-256: %s\nDestino: %s\n", report.BytesCopied, report.SHA256, destinationAbs)
	fmt.Fprintf(stdout, "Disco revalidado: %s · partición %d · %s LBA %d–%d\n",
		report.DiskFingerprint, report.PartitionNumber, report.PartitionScheme,
		report.PartitionFirstLBA, report.PartitionLastLBA)
	fmt.Fprintln(stdout, "El origen no fue modificado. Confirmá que el destino esté en otro dispositivo físico; el programa no puede probar esa independencia.")
	return 0
}

func writeNTFSPhysicalCopyUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-copy-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--stream NOMBRE]")
	fmt.Fprintln(w, "Copia un stream NTFS desde la partición física revalidada, por bloques y con SHA-256. El destino no se sobrescribe.")
	fmt.Fprintln(w, "No usar el mismo disco físico como origen y destino. Si la revalidación falla, el archivo parcial se descarta.")
}

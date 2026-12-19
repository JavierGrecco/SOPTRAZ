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

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

func runNTFSCopy(args []string, stdout, stderr io.Writer) int {
	var sourcePath, destinationPath, streamName string
	var offset, size, recordNumber, maxBytes uint64
	var sequence uint16
	var offsetSet, sizeSet, recordSet, sequenceSet, maxSet bool
	seen := make(map[string]bool)

	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--source", "--destination", "--offset", "--size", "--record", "--sequence", "--stream", "--max-bytes":
			option := args[index]
			if seen[option] || index+1 >= len(args) {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", option)
				writeNTFSCopyUsage(stderr)
				return 2
			}
			seen[option] = true
			value := args[index+1]
			index++
			switch option {
			case "--source":
				sourcePath = value
			case "--destination":
				destinationPath = value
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
					fmt.Fprintln(stderr, "--size debe ser mayor que cero")
					return 2
				}
				size, sizeSet = parsed, true
			case "--record":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil {
					fmt.Fprintln(stderr, "--record debe ser un número MFT decimal válido")
					return 2
				}
				recordNumber, recordSet = parsed, true
			case "--sequence":
				parsed, err := strconv.ParseUint(value, 10, 16)
				if err != nil {
					fmt.Fprintln(stderr, "--sequence debe estar entre 0 y 65535")
					return 2
				}
				sequence, sequenceSet = uint16(parsed), true
			case "--stream":
				if strings.TrimSpace(value) == "" {
					fmt.Fprintln(stderr, "--stream no puede estar vacío; omítelo para copiar el stream predeterminado")
					return 2
				}
				streamName = value
			case "--max-bytes":
				parsed, err := strconv.ParseUint(value, 10, 64)
				if err != nil || parsed == 0 || parsed > uint64(^uint64(0)>>1) {
					fmt.Fprintln(stderr, "--max-bytes debe ser un límite decimal mayor que cero")
					return 2
				}
				maxBytes, maxSet = parsed, true
			}
		case "--help", "-h":
			writeNTFSCopyUsage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", args[index])
			writeNTFSCopyUsage(stderr)
			return 2
		}
	}

	if sourcePath == "" || destinationPath == "" || !sizeSet || !recordSet || !sequenceSet || !maxSet {
		fmt.Fprintln(stderr, "debes indicar --source, --destination, --size, --record, --sequence y --max-bytes")
		writeNTFSCopyUsage(stderr)
		return 2
	}
	if !offsetSet {
		offset = 0
	}
	if offset > uint64(^uint64(0)>>1)-size {
		fmt.Fprintln(stderr, "el rango offset + size desborda el rango de archivos admitido")
		return 2
	}
	sourceAbs, sourceErr := filepath.Abs(sourcePath)
	destinationAbs, destinationErr := filepath.Abs(destinationPath)
	if sourceErr != nil || destinationErr != nil {
		fmt.Fprintln(stderr, "no se pudieron normalizar las rutas de origen y destino")
		return 2
	}
	if filepath.Clean(sourceAbs) == filepath.Clean(destinationAbs) {
		fmt.Fprintln(stderr, "el destino no puede ser la misma ruta que el origen")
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
		fmt.Fprintln(stderr, "el origen debe ser una imagen o un dispositivo, no un directorio")
		return 2
	}
	if info.Mode().IsRegular() && offset+size > uint64(info.Size()) {
		fmt.Fprintf(stderr, "el rango solicitado termina en %d, pero el archivo mide %d bytes\n", offset+size, info.Size())
		return 2
	}

	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo crear el destino sin sobrescribir archivos existentes: %v\n", err)
		return 1
	}
	removePartial := true
	defer func() {
		_ = destination.Close()
		if removePartial {
			_ = os.Remove(destinationPath)
		}
	}()

	reader, err := ntfsread.OpenReadOnly(io.NewSectionReader(source, int64(offset), int64(size)), size)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo abrir el rango seleccionado como NTFS de solo lectura: %v\n", err)
		return 1
	}
	defer reader.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	copied, digest, copyErr := reader.CopyStream(
		ctx,
		ntfsread.FileIdentity{RecordNumber: recordNumber, SequenceNumber: sequence},
		streamName,
		destination,
		maxBytes,
	)
	if copyErr != nil {
		if errors.Is(copyErr, context.Canceled) {
			fmt.Fprintln(stderr, "copia cancelada; el archivo parcial se descartará")
		} else {
			fmt.Fprintf(stderr, "no se pudo copiar el stream NTFS: %v\n", copyErr)
		}
		return 1
	}
	if err := destination.Sync(); err != nil {
		fmt.Fprintf(stderr, "no se pudo sincronizar el archivo de destino: %v\n", err)
		return 1
	}
	if err := destination.Close(); err != nil {
		fmt.Fprintf(stderr, "no se pudo cerrar el archivo de destino: %v\n", err)
		return 1
	}
	removePartial = false

	fmt.Fprintln(stdout, "COPIA DE STREAM NTFS — SOLO LECTURA EN ORIGEN")
	fmt.Fprintf(stdout, "Registro MFT: %d · secuencia: %d\n", recordNumber, sequence)
	if streamName == "" {
		fmt.Fprintln(stdout, "Stream: predeterminado ($DATA)")
	} else {
		fmt.Fprintf(stdout, "Stream ADS: %s\n", streamName)
	}
	fmt.Fprintf(stdout, "Bytes copiados: %d\nSHA-256: %s\nDestino: %s\n", copied, digest, destinationAbs)
	fmt.Fprintln(stdout, "El origen no fue modificado. Confirmá que el destino esté en otro dispositivo físico; esta operación no puede demostrar esa independencia.")
	return 0
}

func writeNTFSCopyUsage(w io.Writer) {
	fmt.Fprintln(w, "uso: soptraz ntfs-copy --source <imagen-o-dispositivo> --size BYTES --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--offset BYTES] [--stream NOMBRE]")
	fmt.Fprintln(w, "Copia un stream MFT identificado por número+secuencia, en bloques y con SHA-256. El destino debe ser almacenamiento independiente.")
	fmt.Fprintln(w, "El destino debe ser nuevo: nunca se sobrescribe un archivo existente. --stream selecciona un ADS; si se omite, copia $DATA predeterminado.")
}

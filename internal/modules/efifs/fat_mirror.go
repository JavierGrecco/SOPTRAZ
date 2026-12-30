package efifs

import (
	"context"
	"fmt"
	"strings"
)

const (
	maxFATMirrorAuditBytes = uint64(32 << 20)
	fatMirrorReadChunk     = 64 << 10
	maxFATMirrorOffsets    = 8
)

// inspectFATMirrors compares every byte of the two FAT copies only when the
// volume's BPB says mirroring is enabled. It never selects, copies or repairs
// a FAT. A mismatch or incomplete read is partial evidence, not a corruption
// verdict for the volume as a whole.
func inspectFATMirrors(ctx context.Context, volume *fatVolume) ([]Finding, bool) {
	if volume == nil || volume.reader == nil {
		return []Finding{{Code: "efi_fat_mirror_check_unavailable", Message: "No hay un lector válido para comprobar las copias FAT."}}, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return []Finding{{Code: "efi_fat_mirror_check_incomplete", Message: "La comprobación de las copias FAT se canceló antes de comenzar."}}, false
	}
	if volume.fatCount < 2 || volume.fatMirroringDisabled {
		return nil, true
	}
	if volume.fatCount != 2 {
		return []Finding{{Code: "efi_fat_mirror_geometry_unsupported", Message: "La cantidad de copias FAT no coincide con el modo de espejado admitido."}}, false
	}

	bytesPerFAT, ok := checkedMultiply(uint64(volume.fatSectors), uint64(volume.bytesPerSector))
	if !ok || bytesPerFAT == 0 {
		return []Finding{{Code: "efi_fat_mirror_geometry_invalid", Message: "El tamaño declarado de las copias FAT no es válido."}}, false
	}
	if bytesPerFAT > maxFATMirrorAuditBytes {
		return []Finding{{Code: "efi_fat_mirror_check_limited", Message: "Las copias FAT superan el presupuesto de comparación de 32 MiB; no se declara que estén sincronizadas."}}, false
	}

	bytesPerSector := uint64(volume.bytesPerSector)
	firstStart, ok := checkedMultiply(uint64(volume.reservedSectors), bytesPerSector)
	if !ok {
		return []Finding{{Code: "efi_fat_mirror_geometry_invalid", Message: "El inicio de la primera copia FAT excede los límites numéricos."}}, false
	}
	secondStart, ok := checkedFATAdd(firstStart, bytesPerFAT)
	if !ok || firstStart > volume.volumeBytes || secondStart > volume.volumeBytes ||
		bytesPerFAT > volume.volumeBytes-firstStart || bytesPerFAT > volume.volumeBytes-secondStart {
		return []Finding{{Code: "efi_fat_mirror_geometry_invalid", Message: "El rango de una de las copias FAT queda fuera del volumen delimitado."}}, false
	}

	first := make([]byte, fatMirrorReadChunk)
	second := make([]byte, fatMirrorReadChunk)
	var mismatchBytes uint64
	var mismatchRuns uint64
	var firstOffsets []string
	inMismatch := false

	for position := uint64(0); position < bytesPerFAT; {
		if err := ctx.Err(); err != nil {
			return []Finding{{Code: "efi_fat_mirror_check_incomplete", Message: "La comprobación de las copias FAT se interrumpió; no se declara que estén sincronizadas."}}, false
		}
		length := min(uint64(fatMirrorReadChunk), bytesPerFAT-position)
		left := first[:int(length)]
		right := second[:int(length)]
		if err := readExactAt(volume.reader, left, firstStart+position, volume.volumeBytes); err != nil {
			return []Finding{{Code: "efi_fat_mirror_check_incomplete", Message: "No se pudo leer de forma completa la primera copia FAT; el estado de espejado queda sin determinar."}}, false
		}
		if err := readExactAt(volume.reader, right, secondStart+position, volume.volumeBytes); err != nil {
			return []Finding{{Code: "efi_fat_mirror_check_incomplete", Message: "No se pudo leer de forma completa la segunda copia FAT; el estado de espejado queda sin determinar."}}, false
		}
		for index := 0; index < int(length); index++ {
			if left[index] != right[index] {
				mismatchBytes++
				if !inMismatch {
					mismatchRuns++
					if len(firstOffsets) < maxFATMirrorOffsets {
						firstOffsets = append(firstOffsets, fmt.Sprintf("%d", position+uint64(index)))
					}
				}
				inMismatch = true
			} else {
				inMismatch = false
			}
		}
		position += length
	}

	if mismatchBytes == 0 {
		return nil, true
	}
	message := fmt.Sprintf(
		"Las dos copias FAT difieren en %d bytes y %d tramos; primeros offsets relativos a la FAT: %s. No se eligió ni reparó ninguna copia.",
		mismatchBytes, mismatchRuns, strings.Join(firstOffsets, ", "),
	)
	return []Finding{{Code: "efi_fat_mirror_mismatch", Message: message}}, false
}

func checkedFATAdd(left, right uint64) (uint64, bool) {
	if right > ^uint64(0)-left {
		return 0, false
	}
	return left + right, true
}

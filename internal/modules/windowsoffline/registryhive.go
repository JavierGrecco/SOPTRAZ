package windowsoffline

import (
	"encoding/binary"
	"time"
)

const (
	RegistryHiveSchemaVersion = "1.0.0"

	RegistryHiveClean           = "clean"
	RegistryHiveDirtyUnreplayed = "dirty_unreplayed"
	RegistryHivePartial         = "partial"
	RegistryHiveCorrupt         = "corrupt"
	RegistryHiveUnsupported     = "unsupported"
	RegistryHiveUnavailable     = "unavailable"

	registryHiveBaseBlockSize = 4096
	registryHiveBinHeaderSize = 32
	registryHiveAlignment     = 4096
	registryHiveMaxBytes      = 256 << 20
	registryHiveMaxBins       = 1 << 16
	registryHiveMaxCells      = 2 << 20
)

type RegistryHiveInspection struct {
	SchemaVersion          string    `json:"schema_version"`
	GeneratedAt            time.Time `json:"generated_at"`
	Status                 string    `json:"status"`
	FileSizeBytes          int64     `json:"file_size_bytes"`
	MajorVersion           uint32    `json:"major_version"`
	MinorVersion           uint32    `json:"minor_version"`
	PrimarySequence        uint32    `json:"primary_sequence"`
	SecondarySequence      uint32    `json:"secondary_sequence"`
	BaseBlockChecksumValid bool      `json:"base_block_checksum_valid"`
	DeclaredBinsBytes      uint32    `json:"declared_bins_bytes"`
	HiveBinCount           int       `json:"hive_bin_count"`
	AllocatedCellCount     int       `json:"allocated_cell_count"`
	FreeCellCount          int       `json:"free_cell_count"`
	RootCellValidated      bool      `json:"root_cell_validated"`
	Warnings               []Warning `json:"warnings"`
	MutationsApplied       bool      `json:"mutations_applied"`
	DiskWritesEnabled      bool      `json:"disk_writes_enabled"`
	ToolsInvoked           bool      `json:"tools_invoked"`
	ScopeNote              string    `json:"scope_note"`
}

type registryHiveStructuralError struct {
	code    string
	message string
	status  string
}

func (err *registryHiveStructuralError) Error() string { return err.message }

// InspectRegistryHiveSnapshot validates only the REGF base block, hive-bin
// chain, cell boundaries and the root NK cell in a caller-owned memory snapshot.
// It never reads registry values, transaction logs or the source file.
func InspectRegistryHiveSnapshot(data []byte) RegistryHiveInspection {
	report := RegistryHiveInspection{
		SchemaVersion:     RegistryHiveSchemaVersion,
		GeneratedAt:       time.Now().UTC().Round(0),
		Status:            RegistryHiveUnavailable,
		FileSizeBytes:     int64(len(data)),
		Warnings:          []Warning{},
		MutationsApplied:  false,
		DiskWritesEnabled: false,
		ToolsInvoked:      false,
		ScopeNote:         "Validador estructural de una copia en memoria. No lee ni devuelve valores del Registro, no procesa LOG/LOG1/LOG2, no desbloquea ni monta volúmenes y no escribe el hive origen. Un estado clean solo confirma la estructura comprobada del bloque base, bins y celdas; no demuestra ausencia de manipulación ni validez semántica de todas las claves. El checksum XOR no es criptográfico. Una hive dirty_unreplayed no se debe consultar para afirmar valores actuales.",
	}
	if len(data) < registryHiveBaseBlockSize {
		report.Status = RegistryHiveCorrupt
		report.addRegistryWarning("registry_hive_base_block_truncated", "La captura no contiene el bloque base REGF completo de 4096 bytes.")
		return report
	}
	if !registryHiveSnapshotSizeAllowed(int64(len(data))) {
		report.Status = RegistryHiveUnsupported
		report.addRegistryWarning("registry_hive_size_limit", "La hive supera el límite de 256 MiB admitido para esta etapa.")
		return report
	}
	if string(data[:4]) != "regf" {
		report.Status = RegistryHiveCorrupt
		report.addRegistryWarning("registry_hive_signature_invalid", "La firma del bloque base no es REGF.")
		return report
	}

	report.PrimarySequence = binary.LittleEndian.Uint32(data[0x04:0x08])
	report.SecondarySequence = binary.LittleEndian.Uint32(data[0x08:0x0c])
	report.MajorVersion = binary.LittleEndian.Uint32(data[0x14:0x18])
	report.MinorVersion = binary.LittleEndian.Uint32(data[0x18:0x1c])
	fileType := binary.LittleEndian.Uint32(data[0x1c:0x20])
	fileFormat := binary.LittleEndian.Uint32(data[0x20:0x24])
	rootCell := binary.LittleEndian.Uint32(data[0x24:0x28])
	report.DeclaredBinsBytes = binary.LittleEndian.Uint32(data[0x28:0x2c])

	if report.MajorVersion != 1 || report.MinorVersion < 1 || report.MinorVersion > 6 {
		report.Status = RegistryHiveUnsupported
		report.addRegistryWarning("registry_hive_version_unsupported", "La versión REGF no está dentro de las generaciones admitidas (1.1 a 1.6).")
		return report
	}
	if fileType != 0 {
		report.Status = RegistryHiveUnsupported
		report.addRegistryWarning("registry_hive_not_primary", "El archivo no se identifica como una hive primaria; no se tratará un log como una hive.")
		return report
	}
	if fileFormat != 1 {
		report.Status = RegistryHiveUnsupported
		report.addRegistryWarning("registry_hive_format_unsupported", "El formato de archivo REGF no es el formato directo admitido.")
		return report
	}
	if report.DeclaredBinsBytes == 0 || report.DeclaredBinsBytes%registryHiveAlignment != 0 {
		report.Status = RegistryHiveCorrupt
		report.addRegistryWarning("registry_hive_bins_size_invalid", "El tamaño declarado de hive bins es cero o no está alineado a 4096 bytes.")
		return report
	}
	if report.DeclaredBinsBytes > registryHiveMaxBytes-registryHiveBaseBlockSize {
		report.Status = RegistryHiveUnsupported
		report.addRegistryWarning("registry_hive_bins_size_limit", "El tamaño declarado de hive bins supera el límite de 256 MiB admitido; no se clasifica la hive como corrupta.")
		return report
	}
	expectedSize := int64(registryHiveBaseBlockSize) + int64(report.DeclaredBinsBytes)
	if int64(len(data)) < expectedSize {
		report.Status = RegistryHiveCorrupt
		report.addRegistryWarning("registry_hive_snapshot_truncated", "La captura es menor que el tamaño de hive bins declarado en el bloque base.")
		return report
	}
	if rootCell == 0xffffffff || rootCell >= report.DeclaredBinsBytes {
		report.Status = RegistryHiveCorrupt
		report.addRegistryWarning("registry_hive_root_cell_invalid", "El desplazamiento de la clave raíz queda fuera de los hive bins.")
		return report
	}

	expectedChecksum := registryHiveBaseBlockChecksum(data[:registryHiveBaseBlockSize])
	actualChecksum := binary.LittleEndian.Uint32(data[0x1fc:0x200])
	report.BaseBlockChecksumValid = expectedChecksum == actualChecksum

	if err := inspectRegistryHiveBins(data[:expectedSize], report.DeclaredBinsBytes, rootCell, &report, registryHiveMaxBins, registryHiveMaxCells); err != nil {
		structural, ok := err.(*registryHiveStructuralError)
		if !ok {
			report.Status = RegistryHiveCorrupt
			report.addRegistryWarning("registry_hive_structure_invalid", "No se pudo validar la estructura de bins y celdas.")
			return report
		}
		if structural.status != "" {
			report.Status = structural.status
		} else {
			report.Status = RegistryHiveCorrupt
		}
		report.addRegistryWarning(structural.code, structural.message)
		return report
	}

	dirty := report.PrimarySequence != report.SecondarySequence || !report.BaseBlockChecksumValid
	if report.PrimarySequence != report.SecondarySequence {
		report.addRegistryWarning("registry_hive_sequence_mismatch", "Las secuencias primaria y secundaria no coinciden; la hive requiere recuperación y no se leerán valores.")
	}
	if !report.BaseBlockChecksumValid {
		report.addRegistryWarning("registry_hive_base_checksum_invalid", "El checksum del bloque base no coincide; puede haber una escritura interrumpida o corrupción. No se leerán valores.")
	}
	if dirty {
		report.Status = RegistryHiveDirtyUnreplayed
		return report
	}
	if int64(len(data)) > expectedSize {
		report.Status = RegistryHivePartial
		report.addRegistryWarning("registry_hive_trailing_slack", "La captura contiene bytes posteriores al tamaño de bins declarado; se ignoraron y la cobertura queda parcial.")
		return report
	}
	report.Status = RegistryHiveClean
	return report
}

func registryHiveSnapshotSizeAllowed(size int64) bool {
	return size >= registryHiveBaseBlockSize && size <= registryHiveMaxBytes
}

func (report *RegistryHiveInspection) addRegistryWarning(code, message string) {
	report.Warnings = append(report.Warnings, Warning{Code: code, Message: message})
}

func registryHiveBaseBlockChecksum(baseBlock []byte) uint32 {
	var checksum uint32
	for offset := 0; offset < 0x1fc; offset += 4 {
		checksum ^= binary.LittleEndian.Uint32(baseBlock[offset : offset+4])
	}
	switch checksum {
	case 0:
		return 1
	case 0xffffffff:
		return 0xfffffffe
	default:
		return checksum
	}
}

func inspectRegistryHiveBins(data []byte, binsSize, rootCell uint32, report *RegistryHiveInspection, maxBins, maxCells int) error {
	if uint64(registryHiveBaseBlockSize)+uint64(binsSize) > uint64(len(data)) {
		return &registryHiveStructuralError{
			code:    "registry_hive_bins_truncated",
			message: "La región de hive bins termina fuera de la captura.",
		}
	}
	var binOffset uint32
	for binOffset < binsSize {
		if report.HiveBinCount >= maxBins {
			return &registryHiveStructuralError{
				code:    "registry_hive_bin_limit",
				message: "La cantidad de hive bins supera el límite de inspección; no se clasifica la hive como corrupta.",
				status:  RegistryHiveUnsupported,
			}
		}
		absolute := uint64(registryHiveBaseBlockSize) + uint64(binOffset)
		if absolute+registryHiveBinHeaderSize > uint64(len(data)) {
			return &registryHiveStructuralError{
				code:    "registry_hive_bin_header_truncated",
				message: "El encabezado de un hive bin está truncado.",
			}
		}
		header := data[int(absolute) : int(absolute)+registryHiveBinHeaderSize]
		if string(header[:4]) != "hbin" {
			return &registryHiveStructuralError{
				code:    "registry_hive_bin_signature_invalid",
				message: "Se encontró un hive bin sin firma HBIN.",
			}
		}
		declaredOffset := binary.LittleEndian.Uint32(header[4:8])
		binSize := binary.LittleEndian.Uint32(header[8:12])
		if declaredOffset != binOffset || binSize < registryHiveAlignment ||
			binSize%registryHiveAlignment != 0 || binSize > binsSize-binOffset {
			return &registryHiveStructuralError{
				code:    "registry_hive_bin_bounds_invalid",
				message: "Un hive bin declara un offset o tamaño no contiguo, desalineado o fuera de la región indicada.",
			}
		}

		binStart := binOffset + registryHiveBinHeaderSize
		binEnd := binOffset + binSize
		cellOffset := binStart
		for cellOffset < binEnd {
			if report.AllocatedCellCount+report.FreeCellCount >= maxCells {
				return &registryHiveStructuralError{
					code:    "registry_hive_cell_limit",
					message: "La cantidad de celdas supera el límite de inspección; no se clasifica la hive como corrupta.",
					status:  RegistryHiveUnsupported,
				}
			}
			cellAbsolute := uint64(registryHiveBaseBlockSize) + uint64(cellOffset)
			if cellAbsolute+4 > uint64(len(data)) {
				return &registryHiveStructuralError{
					code:    "registry_hive_cell_header_truncated",
					message: "El encabezado de una celda está truncado.",
				}
			}
			rawSize := binary.LittleEndian.Uint32(data[int(cellAbsolute) : int(cellAbsolute)+4])
			signedSize := int64(int32(rawSize))
			allocated := signedSize < 0
			cellSize := signedSize
			if cellSize < 0 {
				cellSize = -cellSize
			}
			remaining := int64(binEnd - cellOffset)
			if cellSize < 8 || cellSize%8 != 0 || cellSize > remaining {
				return &registryHiveStructuralError{
					code:    "registry_hive_cell_bounds_invalid",
					message: "Una celda tiene tamaño inválido, desalineado o excede su hive bin.",
				}
			}
			if allocated {
				report.AllocatedCellCount++
			} else {
				report.FreeCellCount++
			}
			if cellOffset == rootCell {
				if !allocated {
					return &registryHiveStructuralError{
						code:    "registry_hive_root_cell_unallocated",
						message: "La referencia de raíz apunta a una celda libre.",
					}
				}
				payloadOffset := cellAbsolute + 4
				payloadLength := cellSize - 4
				if payloadLength < 0x4c || string(data[int(payloadOffset):int(payloadOffset)+2]) != "nk" {
					return &registryHiveStructuralError{
						code:    "registry_hive_root_key_invalid",
						message: "La celda raíz no contiene un nodo de clave NK válido.",
					}
				}
				nameLength := int64(binary.LittleEndian.Uint16(data[int(payloadOffset)+0x48 : int(payloadOffset)+0x4a]))
				if nameLength > payloadLength-0x4c {
					return &registryHiveStructuralError{
						code:    "registry_hive_root_name_truncated",
						message: "El nombre de la clave raíz excede la longitud de su celda.",
					}
				}
				report.RootCellValidated = true
			}
			cellOffset += uint32(cellSize)
		}
		if cellOffset != binEnd {
			return &registryHiveStructuralError{
				code:    "registry_hive_bin_cells_incomplete",
				message: "Las celdas no cubren exactamente el espacio restante del hive bin.",
			}
		}
		report.HiveBinCount++
		binOffset += binSize
	}
	if binOffset != binsSize || report.HiveBinCount == 0 {
		return &registryHiveStructuralError{
			code:    "registry_hive_bins_incomplete",
			message: "Los hive bins no cubren exactamente el tamaño declarado.",
		}
	}
	if !report.RootCellValidated {
		return &registryHiveStructuralError{
			code:    "registry_hive_root_cell_not_found",
			message: "No se encontró una celda raíz asignada en el offset declarado.",
		}
	}
	return nil
}

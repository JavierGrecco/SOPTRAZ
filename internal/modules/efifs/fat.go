package efifs

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	SchemaVersion                     = "1.0.0"
	maxRequestedPaths                 = 128
	StatusAvailable                   = "available"
	StatusPartial                     = "partial"
	StatusUnsupported                 = "unsupported"
	StatusCorrupt                     = "corrupt"
	StatusUnavailable                 = "unavailable"
	ArtifactPresent                   = "present"
	ArtifactPresentObservedIncomplete = "present_observed_incomplete"
	ArtifactNotFound                  = "not_found"
	ArtifactNotFoundIncomplete        = "not_found_incomplete"
	ArtifactAmbiguous                 = "ambiguous"
	ArtifactUnresolvable              = "unresolvable"
	ArtifactCorrupt                   = "corrupt"
	ArtifactUnsupported               = "unsupported"
	FAT16                             = "fat16"
	FAT32                             = "fat32"
	maxDirectoryBytes                 = uint64(4 << 20)
	maxDirectoryEntries               = 1 << 17
	maxDirectoryChainLength           = 1 << 16
	maxFileChainClusters              = uint64(1 << 18)
	maxBootArtifactBytes              = uint64(128 << 20)
	maxPathBytes                      = 1024
	maxPathComponents                 = 32
	maxLFNEntries                     = 20
)

var (
	ErrInvalidVolume     = errors.New("invalid FAT volume")
	ErrUnsupportedVolume = errors.New("unsupported FAT volume")
	ErrVolumeUnavailable = errors.New("FAT volume reader is unavailable")
	ErrVolumeReadFailed  = errors.New("FAT volume read failed")
)

type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Artifact struct {
	Path       string `json:"path"`
	Role       string `json:"role"`
	Status     string `json:"status"`
	SizeBytes  uint32 `json:"size_bytes,omitempty"`
	Attributes uint8  `json:"attributes,omitempty"`
	Cluster    uint32 `json:"cluster,omitempty"`
	Directory  bool   `json:"directory,omitempty"`
}

type Report struct {
	SchemaVersion     string     `json:"schema_version"`
	Status            string     `json:"status"`
	FATType           string     `json:"fat_type"`
	BytesPerSector    uint32     `json:"bytes_per_sector,omitempty"`
	SectorsPerCluster uint32     `json:"sectors_per_cluster,omitempty"`
	ClusterBytes      uint64     `json:"cluster_bytes,omitempty"`
	ClusterCount      uint32     `json:"cluster_count,omitempty"`
	PartitionBytes    uint64     `json:"partition_bytes"`
	VolumeBytes       uint64     `json:"volume_bytes,omitempty"`
	Artifacts         []Artifact `json:"artifacts"`
	Findings          []Finding  `json:"findings"`
	VolumeMounted     bool       `json:"volume_mounted"`
	FilesExecuted     bool       `json:"files_executed"`
	MutationsApplied  bool       `json:"mutations_applied"`
	ScopeNote         string     `json:"scope_note"`
}

type fatVolume struct {
	reader               io.ReaderAt
	partitionBytes       uint64
	volumeBytes          uint64
	bytesPerSector       uint32
	sectorsPerCluster    uint32
	clusterBytes         uint64
	reservedSectors      uint32
	fatCount             uint32
	fatSectors           uint32
	activeFAT            uint32
	fatMirroringDisabled bool
	rootEntryCount       uint32
	rootDirectoryOffset  uint64
	rootDirectoryBytes   uint64
	rootCluster          uint32
	dataOffset           uint64
	clusterCount         uint32
	fatType              string
	entrySize            uint32
}

type directoryEntry struct {
	name       string
	shortName  string
	attributes uint8
	cluster    uint32
	size       uint32
}

type longNameState struct {
	parts    map[int][]uint16
	total    int
	checksum byte
	valid    bool
}

func InspectEFIPaths(ctx context.Context, reader io.ReaderAt, partitionBytes uint64, paths []string) Report {
	report := Report{
		SchemaVersion:    SchemaVersion,
		Status:           StatusUnavailable,
		PartitionBytes:   partitionBytes,
		Artifacts:        []Artifact{},
		Findings:         []Finding{},
		VolumeMounted:    false,
		FilesExecuted:    false,
		MutationsApplied: false,
		ScopeNote:        "Inspección estructural de FAT16/FAT32 sobre un io.ReaderAt delimitado al volumen. Compara las copias FAT cuando el espejado está habilitado, con un límite de 32 MiB; una divergencia queda como evidencia parcial y no se elige ni repara ninguna copia. No monta el volumen, no modifica el sistema de archivos, no ejecuta archivos EFI y no demuestra por sí sola la capacidad real de iniciar.",
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if reader == nil || partitionBytes < 512 {
		report.addFinding("efi_volume_reader_unavailable", "No hay un lector de volumen válido o el tamaño es menor que un sector de arranque.")
		return report
	}
	if err := ctx.Err(); err != nil {
		report.Status = StatusPartial
		report.addFinding("efi_volume_inspection_interrupted", "La inspección se canceló antes de leer el volumen.")
		return report
	}
	volume, err := openFATVolume(reader, partitionBytes)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnsupportedVolume):
			report.Status = StatusUnsupported
			report.addFinding("efi_filesystem_unsupported", "El volumen no usa una variante FAT16/FAT32 admitida; SOPTRAZ no intenta montarlo ni convertirlo.")
		case errors.Is(err, ErrInvalidVolume):
			report.Status = StatusCorrupt
			report.addFinding("efi_filesystem_invalid", "El BPB o la geometría FAT no superó las comprobaciones estructurales.")
		case errors.Is(err, ErrVolumeReadFailed):
			report.Status = StatusUnavailable
			report.addFinding("efi_filesystem_read_failed", "La lectura del volumen falló; SOPTRAZ no clasifica el sistema de archivos como corrupto.")
		default:
			report.Status = StatusUnavailable
			report.addFinding("efi_filesystem_unavailable", "No se pudo leer el sector de arranque del volumen EFI.")
		}
		return report
	}
	report.FATType = volume.fatType
	report.BytesPerSector = volume.bytesPerSector
	report.SectorsPerCluster = volume.sectorsPerCluster
	report.ClusterBytes = volume.clusterBytes
	report.ClusterCount = volume.clusterCount
	report.VolumeBytes = volume.volumeBytes

	mirrorFindings, mirrorsComplete := inspectFATMirrors(ctx, volume)
	for _, finding := range mirrorFindings {
		report.addFinding(finding.Code, finding.Message)
	}
	if !mirrorsComplete {
		report.Status = StatusPartial
		report.addFinding("efi_path_inspection_deferred_fat_mirror_unresolved", "No se recorrieron directorios ni cadenas de clusters porque las copias FAT no pudieron validarse por completo; SOPTRAZ no elige una copia implícitamente.")
		return report
	}

	for index, path := range paths {
		if index >= maxRequestedPaths {
			break
		}
		if _, ok := splitSafePath(path); !ok {
			report.Status = StatusPartial
			report.addFinding("efi_path_rejected", "Una o más rutas EFI no superaron la validación y fueron omitidas.")
		}
	}
	requested := expandEFIPaths(paths)
	if len(paths) > maxRequestedPaths {
		report.Status = StatusPartial
		report.addFinding("efi_path_count_limit", "La consulta supera el máximo de 128 rutas EFI; se inspeccionó solo una cantidad acotada.")
	}
	if len(requested) == 0 {
		if len(paths) == 0 && report.Status != StatusPartial {
			report.Status = StatusAvailable
			report.addFinding("efi_paths_not_supplied", "No se recibieron rutas EFI para comprobar; no se infiere la presencia de cargadores.")
		} else {
			report.Status = StatusPartial
			report.addFinding("efi_paths_unresolvable", "No quedó ninguna ruta EFI válida para inspeccionar.")
		}
		return report
	}
	for _, path := range requested {
		if err := ctx.Err(); err != nil {
			report.Status = StatusPartial
			report.addFinding("efi_path_inspection_interrupted", "La lectura se interrumpió; algunas rutas EFI permanecen sin comprobar.")
			break
		}
		artifact, complete, finding := volume.inspectPath(ctx, path)
		report.Artifacts = append(report.Artifacts, artifact)
		if finding != nil {
			report.Findings = append(report.Findings, *finding)
		}
		if !complete {
			report.Status = StatusPartial
		}
	}
	if report.Status != StatusPartial {
		report.Status = StatusAvailable
	}
	return report
}

func openFATVolume(reader io.ReaderAt, partitionBytes uint64) (*fatVolume, error) {
	bootPrefix := make([]byte, 512)
	if err := readExactAt(reader, bootPrefix, 0, partitionBytes); err != nil {
		if errors.Is(err, ErrVolumeReadFailed) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: boot sector is outside the declared partition", ErrInvalidVolume)
	}
	bytesPerSector := binary.LittleEndian.Uint16(bootPrefix[11:13])
	if bytesPerSector != 512 && bytesPerSector != 1024 && bytesPerSector != 2048 && bytesPerSector != 4096 {
		return nil, fmt.Errorf("%w: bytes per sector is not supported", ErrUnsupportedVolume)
	}
	bootSector := bootPrefix
	if bytesPerSector > 512 {
		bootSector = make([]byte, int(bytesPerSector))
		if err := readExactAt(reader, bootSector, 0, partitionBytes); err != nil {
			if errors.Is(err, ErrVolumeReadFailed) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: full boot sector is outside the declared partition", ErrInvalidVolume)
		}
	}
	if bootSector[int(bytesPerSector)-2] != 0x55 || bootSector[int(bytesPerSector)-1] != 0xAA {
		return nil, fmt.Errorf("%w: missing FAT boot signature", ErrInvalidVolume)
	}

	sectorsPerCluster := uint32(bootSector[13])
	if sectorsPerCluster == 0 || sectorsPerCluster > 128 || sectorsPerCluster&(sectorsPerCluster-1) != 0 {
		return nil, fmt.Errorf("%w: invalid sectors-per-cluster value", ErrInvalidVolume)
	}
	reserved := uint32(binary.LittleEndian.Uint16(bootSector[14:16]))
	fatCount := uint32(bootSector[16])
	rootEntries := uint32(binary.LittleEndian.Uint16(bootSector[17:19]))
	totalSectors16 := uint32(binary.LittleEndian.Uint16(bootSector[19:21]))
	fatSectors16 := uint32(binary.LittleEndian.Uint16(bootSector[22:24]))
	media := bootSector[21]
	totalSectors := totalSectors16
	if totalSectors == 0 {
		totalSectors = binary.LittleEndian.Uint32(bootSector[32:36])
	}
	fatSectors := fatSectors16
	if fatSectors == 0 {
		fatSectors = binary.LittleEndian.Uint32(bootSector[36:40])
	}
	if reserved == 0 || (fatCount != 1 && fatCount != 2) || totalSectors == 0 || fatSectors == 0 || media < 0xF0 {
		return nil, fmt.Errorf("%w: invalid core BIOS Parameter Block fields", ErrInvalidVolume)
	}
	volumeBytes, ok := checkedMultiply(uint64(totalSectors), uint64(bytesPerSector))
	if !ok || volumeBytes > partitionBytes {
		return nil, fmt.Errorf("%w: declared FAT volume exceeds its containing partition", ErrInvalidVolume)
	}

	rootDirectoryBytes := uint64(rootEntries) * 32
	rootDirectorySectors := uint64(0)
	if rootDirectoryBytes > 0 {
		rootDirectorySectors = (rootDirectoryBytes + uint64(bytesPerSector) - 1) / uint64(bytesPerSector)
	}
	fatAreaSectors := uint64(fatCount) * uint64(fatSectors)
	firstDataSector := uint64(reserved) + fatAreaSectors + rootDirectorySectors
	if firstDataSector >= uint64(totalSectors) {
		return nil, fmt.Errorf("%w: data region is outside the volume", ErrInvalidVolume)
	}
	dataSectors := uint64(totalSectors) - firstDataSector
	clusterCount64 := dataSectors / uint64(sectorsPerCluster)
	if clusterCount64 == 0 || clusterCount64 > math.MaxUint32 {
		return nil, fmt.Errorf("%w: cluster count is invalid", ErrInvalidVolume)
	}
	var fatType string
	switch {
	case clusterCount64 < 4085:
		return nil, fmt.Errorf("%w: FAT12 is not supported for EFI inspection", ErrUnsupportedVolume)
	case clusterCount64 < 65525:
		fatType = FAT16
		if rootEntries == 0 || fatSectors16 == 0 || binary.LittleEndian.Uint32(bootSector[36:40]) != 0 {
			return nil, fmt.Errorf("%w: FAT16 fields are inconsistent", ErrInvalidVolume)
		}
	case clusterCount64 <= 0x0FFFFFF5:
		fatType = FAT32
		if rootEntries != 0 || fatSectors16 != 0 || binary.LittleEndian.Uint32(bootSector[36:40]) == 0 {
			return nil, fmt.Errorf("%w: FAT32 fields are inconsistent", ErrInvalidVolume)
		}
		if binary.LittleEndian.Uint16(bootSector[42:44]) != 0 {
			return nil, fmt.Errorf("%w: FAT32 version is not supported", ErrUnsupportedVolume)
		}
	default:
		return nil, fmt.Errorf("%w: FAT cluster count exceeds the implementation bound", ErrUnsupportedVolume)
	}
	clusterBytes := uint64(bytesPerSector) * uint64(sectorsPerCluster)
	if clusterBytes == 0 || clusterBytes > 512<<10 {
		return nil, fmt.Errorf("%w: cluster size is outside the supported bound", ErrUnsupportedVolume)
	}
	entrySize := uint32(2)
	activeFAT := uint32(0)
	fatMirroringDisabled := false
	rootCluster := uint32(0)
	if fatType == FAT32 {
		entrySize = 4
		extFlags := binary.LittleEndian.Uint16(bootSector[40:42])
		if extFlags&0x80 != 0 {
			fatMirroringDisabled = true
			activeFAT = uint32(extFlags & 0x0F)
			if activeFAT >= fatCount {
				return nil, fmt.Errorf("%w: active FAT index exceeds the number of FATs", ErrInvalidVolume)
			}
		}
		rootCluster = binary.LittleEndian.Uint32(bootSector[44:48]) & 0x0FFFFFFF
		if rootCluster < 2 || uint64(rootCluster) > clusterCount64+1 {
			return nil, fmt.Errorf("%w: FAT32 root cluster is outside the data region", ErrInvalidVolume)
		}
	}
	fatBytes := uint64(fatSectors) * uint64(bytesPerSector)
	requiredFATBytes := (clusterCount64 + 2) * uint64(entrySize)
	if requiredFATBytes > fatBytes {
		return nil, fmt.Errorf("%w: FAT is too small for the declared cluster count", ErrInvalidVolume)
	}
	volume := &fatVolume{
		reader:               reader,
		partitionBytes:       partitionBytes,
		volumeBytes:          volumeBytes,
		bytesPerSector:       uint32(bytesPerSector),
		sectorsPerCluster:    sectorsPerCluster,
		clusterBytes:         clusterBytes,
		reservedSectors:      reserved,
		fatCount:             fatCount,
		fatSectors:           fatSectors,
		activeFAT:            activeFAT,
		fatMirroringDisabled: fatMirroringDisabled,
		rootEntryCount:       rootEntries,
		rootDirectoryOffset:  (uint64(reserved) + fatAreaSectors) * uint64(bytesPerSector),
		rootDirectoryBytes:   rootDirectoryBytes,
		rootCluster:          rootCluster,
		dataOffset:           firstDataSector * uint64(bytesPerSector),
		clusterCount:         uint32(clusterCount64),
		fatType:              fatType,
		entrySize:            entrySize,
	}
	return volume, nil
}

func (volume *fatVolume) inspectPath(ctx context.Context, path string) (Artifact, bool, *Finding) {
	artifact := Artifact{Path: path, Role: classifyArtifact(path), Status: ArtifactUnresolvable}
	components, ok := splitSafePath(path)
	if !ok {
		return artifact, false, &Finding{Code: "efi_path_rejected", Message: "Una ruta EFI no superó la validación de componentes y fue omitida."}
	}
	root := true
	directoryCluster := volume.rootCluster
	for index, component := range components {
		if err := ctx.Err(); err != nil {
			artifact.Status = ArtifactNotFoundIncomplete
			return artifact, false, &Finding{Code: "efi_directory_read_interrupted", Message: "La consulta se canceló mientras se recorría un directorio FAT."}
		}
		directory, complete, err := volume.readDirectory(ctx, directoryCluster, root)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				artifact.Status = ArtifactNotFoundIncomplete
				return artifact, false, &Finding{Code: "efi_directory_read_interrupted", Message: "La lectura de un directorio FAT se canceló antes de completar la cadena."}
			}
			if errors.Is(err, ErrVolumeReadFailed) {
				artifact.Status = ArtifactNotFoundIncomplete
				return artifact, false, &Finding{Code: "efi_directory_read_failed", Message: "La lectura de un directorio FAT falló; la ausencia de la ruta queda sin determinar."}
			}
			artifact.Status = ArtifactCorrupt
			return artifact, false, &Finding{Code: "efi_directory_chain_invalid", Message: "La cadena de clusters de un directorio FAT está dañada o fuera de rango."}
		}
		matches := matchingEntries(directory, component)
		if len(matches) > 1 {
			artifact.Status = ArtifactAmbiguous
			return artifact, false, &Finding{Code: "efi_directory_name_ambiguous", Message: "Hay más de una entrada FAT que coincide con un componente de la ruta; SOPTRAZ no eligió una."}
		}
		if len(matches) == 0 {
			if !complete {
				artifact.Status = ArtifactNotFoundIncomplete
				return artifact, false, &Finding{Code: "efi_directory_scan_incomplete", Message: "Un directorio FAT no se pudo recorrer por completo; la ausencia de archivos no es concluyente."}
			}
			artifact.Status = ArtifactNotFound
			return artifact, true, &Finding{Code: "efi_artifact_not_found", Message: "La ruta solicitada no aparece en los directorios recorridos del volumen FAT."}
		}
		entry := matches[0]
		if index < len(components)-1 {
			if entry.attributes&0x10 == 0 || entry.cluster < 2 || uint64(entry.cluster) > uint64(volume.clusterCount)+1 {
				artifact.Status = ArtifactCorrupt
				return artifact, false, &Finding{Code: "efi_path_component_not_directory", Message: "Un componente intermedio de la ruta no es un directorio FAT válido."}
			}
			if !complete {
				artifact.Status = ArtifactPresentObservedIncomplete
				return artifact, false, &Finding{Code: "efi_directory_scan_incomplete", Message: "Se observó un componente de directorio, pero el directorio padre no se recorrió por completo."}
			}
			directoryCluster = entry.cluster
			root = false
			continue
		}
		if entry.attributes&0x10 != 0 {
			artifact.Status = ArtifactUnresolvable
			return artifact, false, &Finding{Code: "efi_artifact_is_directory", Message: "La ruta solicitada identifica un directorio, no un archivo EFI."}
		}
		if uint64(entry.size) > maxBootArtifactBytes {
			artifact.Status = ArtifactUnsupported
			return artifact, false, &Finding{Code: "efi_artifact_size_limit", Message: "El archivo EFI supera el límite de tamaño admitido para validar su asignación FAT."}
		}
		if entry.size == 0 || entry.cluster < 2 || uint64(entry.cluster) > uint64(volume.clusterCount)+1 {
			artifact.Status = ArtifactCorrupt
			return artifact, false, &Finding{Code: "efi_artifact_cluster_invalid", Message: "El archivo solicitado tiene un tamaño o cluster inicial inválido."}
		}
		if err := volume.validateFileChain(ctx, entry.cluster, uint64(entry.size)); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				artifact.Status = ArtifactNotFoundIncomplete
				return artifact, false, &Finding{Code: "efi_artifact_chain_interrupted", Message: "La validación de la cadena FAT del archivo se canceló antes de completarse."}
			}
			if errors.Is(err, ErrVolumeReadFailed) {
				artifact.Status = ArtifactNotFoundIncomplete
				return artifact, false, &Finding{Code: "efi_artifact_read_failed", Message: "La lectura de metadatos de asignación del archivo falló; su integridad queda desconocida."}
			}
			if errors.Is(err, ErrUnsupportedVolume) {
				artifact.Status = ArtifactUnsupported
				return artifact, false, &Finding{Code: "efi_artifact_chain_limit", Message: "La cadena del archivo supera los límites de inspección; no se declara válida ni corrupta."}
			}
			artifact.Status = ArtifactCorrupt
			return artifact, false, &Finding{Code: "efi_artifact_chain_invalid", Message: "La cadena FAT del archivo no cubre su tamaño declarado o contiene clusters inválidos."}
		}
		status := ArtifactPresent
		if !complete {
			status = ArtifactPresentObservedIncomplete
		}
		return artifactFromEntry(path, entry, status), complete, nil
	}
	return artifact, false, nil
}

func (volume *fatVolume) readDirectory(ctx context.Context, startCluster uint32, root bool) ([]directoryEntry, bool, error) {
	var raw []byte
	complete := true
	if root && volume.fatType == FAT16 {
		size := volume.rootDirectoryBytes
		if size > maxDirectoryBytes {
			size = maxDirectoryBytes
			complete = false
		}
		raw = make([]byte, int(size))
		if err := readExactAt(volume.reader, raw, volume.rootDirectoryOffset, volume.volumeBytes); err != nil {
			return nil, false, err
		}
	} else {
		if startCluster < 2 || uint64(startCluster) > uint64(volume.clusterCount)+1 {
			return nil, false, ErrInvalidVolume
		}
		var err error
		raw, complete, err = volume.readClusterChain(ctx, startCluster, maxDirectoryBytes)
		if err != nil {
			return nil, false, err
		}
	}
	entries, foundEnd := parseDirectoryEntries(raw)
	if len(entries) >= maxDirectoryEntries || !foundEnd && len(raw) >= int(maxDirectoryBytes) {
		complete = false
	}
	return entries, complete, nil
}

func (volume *fatVolume) readClusterChain(ctx context.Context, startCluster uint32, maximumBytes uint64) ([]byte, bool, error) {
	result := make([]byte, 0, min(maximumBytes, uint64(64<<10)))
	visited := make(map[uint32]struct{})
	cluster := startCluster
	for chainIndex := uint64(0); chainIndex < maxDirectoryChainLength; chainIndex++ {
		if err := ctx.Err(); err != nil {
			return result, false, err
		}
		if uint64(len(result)) >= maximumBytes {
			return result, false, nil
		}
		if cluster < 2 || uint64(cluster) > uint64(volume.clusterCount)+1 {
			return result, false, ErrInvalidVolume
		}
		if _, exists := visited[cluster]; exists {
			return result, false, ErrInvalidVolume
		}
		visited[cluster] = struct{}{}
		offset, err := volume.clusterOffset(cluster)
		if err != nil {
			return result, false, err
		}
		readLength := volume.clusterBytes
		if remaining := maximumBytes - uint64(len(result)); remaining < readLength {
			readLength = remaining
		}
		chunk := make([]byte, int(readLength))
		if err := readExactAt(volume.reader, chunk, offset, volume.volumeBytes); err != nil {
			return result, false, err
		}
		result = append(result, chunk...)
		next, err := volume.readFATEntry(cluster)
		if err != nil {
			return result, false, err
		}
		if volume.isEndOfChain(next) {
			return result, true, nil
		}
		if next == 0 || volume.isBadCluster(next) || next < 2 || uint64(next) > uint64(volume.clusterCount)+1 {
			return result, false, ErrInvalidVolume
		}
		cluster = next
	}
	return result, false, nil
}

func (volume *fatVolume) readFATEntry(cluster uint32) (uint32, error) {
	if uint64(cluster) > uint64(volume.clusterCount)+1 {
		return 0, ErrInvalidVolume
	}
	offset := uint64(volume.reservedSectors)*uint64(volume.bytesPerSector) +
		uint64(volume.activeFAT)*uint64(volume.fatSectors)*uint64(volume.bytesPerSector) +
		uint64(cluster)*uint64(volume.entrySize)
	raw := make([]byte, int(volume.entrySize))
	fatLimit := uint64(volume.fatSectors) * uint64(volume.bytesPerSector)
	fatStart := (uint64(volume.reservedSectors) + uint64(volume.activeFAT)*uint64(volume.fatSectors)) * uint64(volume.bytesPerSector)
	if offset < fatStart || offset-fatStart > fatLimit || uint64(len(raw)) > fatLimit-(offset-fatStart) {
		return 0, ErrInvalidVolume
	}
	if err := readExactAt(volume.reader, raw, offset, volume.volumeBytes); err != nil {
		return 0, err
	}
	if volume.fatType == FAT16 {
		return uint32(binary.LittleEndian.Uint16(raw)), nil
	}
	return binary.LittleEndian.Uint32(raw) & 0x0FFFFFFF, nil
}

func (volume *fatVolume) validateFileChain(ctx context.Context, firstCluster uint32, fileSize uint64) error {
	required := (fileSize + volume.clusterBytes - 1) / volume.clusterBytes
	if required == 0 || required > maxFileChainClusters {
		return ErrUnsupportedVolume
	}
	visited := make(map[uint32]struct{}, int(min(required, uint64(1<<16))))
	cluster := firstCluster
	for index := uint64(0); index < required; index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if cluster < 2 || uint64(cluster) > uint64(volume.clusterCount)+1 {
			return ErrInvalidVolume
		}
		if _, exists := visited[cluster]; exists {
			return ErrInvalidVolume
		}
		visited[cluster] = struct{}{}
		next, err := volume.readFATEntry(cluster)
		if err != nil {
			return err
		}
		if index+1 < required {
			if volume.isEndOfChain(next) || next < 2 || uint64(next) > uint64(volume.clusterCount)+1 ||
				next == 0 || volume.isBadCluster(next) {
				return ErrInvalidVolume
			}
			cluster = next
		} else if next == 0 || volume.isBadCluster(next) ||
			(!volume.isEndOfChain(next) && (next < 2 || uint64(next) > uint64(volume.clusterCount)+1)) {
			return ErrInvalidVolume
		}
	}
	return nil
}

func (volume *fatVolume) clusterOffset(cluster uint32) (uint64, error) {
	if cluster < 2 || uint64(cluster) > uint64(volume.clusterCount)+1 {
		return 0, ErrInvalidVolume
	}
	offset := volume.dataOffset + uint64(cluster-2)*volume.clusterBytes
	if offset < volume.dataOffset || offset > volume.volumeBytes || volume.clusterBytes > volume.volumeBytes-offset {
		return 0, ErrInvalidVolume
	}
	return offset, nil
}

func (volume *fatVolume) isEndOfChain(value uint32) bool {
	if volume.fatType == FAT16 {
		return value >= 0xFFF8
	}
	return value >= 0x0FFFFFF8
}

func (volume *fatVolume) isBadCluster(value uint32) bool {
	if volume.fatType == FAT16 {
		return value == 0xFFF7 || value >= 0xFFF0 && value <= 0xFFF6
	}
	return value == 0x0FFFFFF7 || value >= 0x0FFFFFF0 && value <= 0x0FFFFFF6
}

func parseDirectoryEntries(raw []byte) ([]directoryEntry, bool) {
	entries := make([]directoryEntry, 0)
	state := longNameState{}
	for offset := 0; offset+32 <= len(raw) && len(entries) < maxDirectoryEntries; offset += 32 {
		record := raw[offset : offset+32]
		first := record[0]
		if first == 0x00 {
			return entries, true
		}
		if first == 0xE5 {
			state = longNameState{}
			continue
		}
		attributes := record[11]
		if attributes == 0x0F {
			addLongNameFragment(&state, record)
			continue
		}
		if attributes&0x08 != 0 {
			state = longNameState{}
			continue
		}
		shortName := decodeShortName(record[:11], record[12])
		name := shortName
		if longName, ok := state.decode(record[:11]); ok {
			name = longName
		}
		state = longNameState{}
		if name == "" || name == "." || name == ".." {
			continue
		}
		clusterHigh := uint32(binary.LittleEndian.Uint16(record[20:22]))
		clusterLow := uint32(binary.LittleEndian.Uint16(record[26:28]))
		entries = append(entries, directoryEntry{
			name:       name,
			shortName:  shortName,
			attributes: attributes,
			cluster:    (clusterHigh << 16) | clusterLow,
			size:       binary.LittleEndian.Uint32(record[28:32]),
		})
	}
	return entries, false
}

func addLongNameFragment(state *longNameState, record []byte) {
	order := record[0]
	sequence := int(order & 0x1F)
	if sequence == 0 || sequence > maxLFNEntries || order&0xA0 != 0 || record[12] != 0 || binary.LittleEndian.Uint16(record[26:28]) != 0 {
		*state = longNameState{}
		return
	}
	if order&0x40 != 0 {
		*state = longNameState{parts: make(map[int][]uint16), total: sequence, checksum: record[13], valid: true}
	}
	if !state.valid || state.total == 0 || sequence > state.total || record[13] != state.checksum {
		state.valid = false
		return
	}
	if _, exists := state.parts[sequence]; exists {
		state.valid = false
		return
	}
	units := make([]uint16, 0, 13)
	for _, span := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
		for offset := span[0]; offset < span[1]; offset += 2 {
			units = append(units, binary.LittleEndian.Uint16(record[offset:offset+2]))
		}
	}
	state.parts[sequence] = units
}

func (state longNameState) decode(shortName []byte) (string, bool) {
	if !state.valid || state.total == 0 || len(state.parts) != state.total || lfnChecksum(shortName) != state.checksum {
		return "", false
	}
	units := make([]uint16, 0, state.total*13)
	for sequence := 1; sequence <= state.total; sequence++ {
		part, ok := state.parts[sequence]
		if !ok {
			return "", false
		}
		units = append(units, part...)
	}
	end := len(units)
	for index, unit := range units {
		if unit == 0 || unit == 0xFFFF {
			end = index
			break
		}
	}
	if end == 0 || end > 255 {
		return "", false
	}
	units = units[:end]
	for index, unit := range units {
		if unit >= 0xD800 && unit <= 0xDBFF {
			if index+1 >= len(units) || units[index+1] < 0xDC00 || units[index+1] > 0xDFFF {
				return "", false
			}
		} else if unit >= 0xDC00 && unit <= 0xDFFF {
			if index == 0 || units[index-1] < 0xD800 || units[index-1] > 0xDFFF {
				return "", false
			}
		}
	}
	value := string(utf16.Decode(units))
	if strings.ContainsAny(value, "/\\:") || value == "." || value == ".." {
		return "", false
	}
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return "", false
		}
	}
	return value, true
}

func lfnChecksum(shortName []byte) byte {
	var sum byte
	for _, value := range shortName {
		sum = ((sum & 1) << 7) + (sum >> 1) + value
	}
	return sum
}

func decodeShortName(raw []byte, caseFlags byte) string {
	if len(raw) != 11 {
		return ""
	}
	base := strings.TrimRight(string(raw[:8]), " ")
	extension := strings.TrimRight(string(raw[8:11]), " ")
	if caseFlags&0x08 != 0 {
		base = strings.ToLower(base)
	}
	if caseFlags&0x10 != 0 {
		extension = strings.ToLower(extension)
	}
	if extension == "" {
		return base
	}
	return base + "." + extension
}

func matchingEntries(entries []directoryEntry, name string) []directoryEntry {
	matches := make([]directoryEntry, 0, 1)
	for _, entry := range entries {
		if strings.EqualFold(entry.name, name) || strings.EqualFold(entry.shortName, name) {
			matches = append(matches, entry)
		}
	}
	return matches
}

func splitSafePath(path string) ([]string, bool) {
	path = strings.ReplaceAll(path, "/", "\\")
	path = strings.TrimSpace(path)
	if len(path) == 0 || len(path) > maxPathBytes || strings.Contains(path, ":") || strings.IndexByte(path, 0) >= 0 {
		return nil, false
	}
	trimmed := strings.Trim(path, "\\")
	parts := strings.Split(trimmed, "\\")
	if len(parts) < 2 || len(parts) > maxPathComponents || !strings.EqualFold(parts[0], "EFI") {
		return nil, false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return nil, false
		}
		for _, character := range part {
			if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
				return nil, false
			}
		}
	}
	return parts, true
}

func expandEFIPaths(paths []string) []string {
	out := make([]string, 0, min(len(paths), maxRequestedPaths)*2)
	seen := make(map[string]struct{})
	appendPath := func(path string) {
		parts, ok := splitSafePath(path)
		if !ok {
			return
		}
		canonical := "\\" + strings.Join(parts, "\\")
		key := strings.ToLower(canonical)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, canonical)
	}
	for index, path := range paths {
		if index >= maxRequestedPaths {
			break
		}
		appendPath(path)
		if normalized, ok := normalizeWindowsBootManagerPath(path); ok {
			appendPath(normalized)
		}
	}
	return out
}

func normalizeWindowsBootManagerPath(path string) (string, bool) {
	parts, ok := splitSafePath(path)
	if !ok || len(parts) < 4 {
		return "", false
	}
	lower := make([]string, len(parts))
	for index := range parts {
		lower[index] = strings.ToLower(parts[index])
	}
	if lower[len(lower)-1] != "bootmgfw.efi" || lower[1] != "microsoft" || lower[2] != "boot" {
		return "", false
	}
	return "\\" + strings.Join(parts[:len(parts)-1], "\\") + "\\BCD", true
}

func classifyArtifact(path string) string {
	lower := strings.ToLower(strings.ReplaceAll(path, "/", "\\"))
	switch {
	case strings.HasSuffix(lower, "\\efi\\microsoft\\boot\\bootmgfw.efi"):
		return "windows_boot_manager_candidate"
	case strings.HasSuffix(lower, "\\efi\\microsoft\\boot\\bcd"):
		return "windows_bcd_store_candidate"
	case strings.Contains(lower, "\\shim") || strings.Contains(lower, "\\grub"):
		return "linux_grub_or_shim_candidate"
	case strings.Contains(lower, "\\systemd-boot"):
		return "systemd_boot_candidate"
	case strings.HasSuffix(lower, "\\bootx64.efi") || strings.HasSuffix(lower, "\\bootaa64.efi") ||
		strings.HasSuffix(lower, "\\bootia32.efi"):
		return "uefi_fallback_candidate"
	default:
		return "efi_file_candidate"
	}
}

func artifactFromEntry(path string, entry directoryEntry, status string) Artifact {
	return Artifact{
		Path:       path,
		Role:       classifyArtifact(path),
		Status:     status,
		SizeBytes:  entry.size,
		Attributes: entry.attributes,
		Cluster:    entry.cluster,
		Directory:  entry.attributes&0x10 != 0,
	}
}

func (report *Report) addFinding(code, message string) {
	if report == nil || len(report.Findings) >= 64 {
		return
	}
	for _, existing := range report.Findings {
		if existing.Code == code {
			return
		}
	}
	report.Findings = append(report.Findings, Finding{Code: code, Message: message})
}

func readExactAt(reader io.ReaderAt, buffer []byte, offset, limit uint64) error {
	if offset > limit || uint64(len(buffer)) > limit-offset || offset > math.MaxInt64 {
		return fmt.Errorf("%w: read range exceeds the declared FAT volume", ErrInvalidVolume)
	}
	if len(buffer) == 0 {
		return nil
	}
	n, err := reader.ReadAt(buffer, int64(offset))
	if err != nil && !(errors.Is(err, io.EOF) && n == len(buffer)) {
		return fmt.Errorf("%w: %v", ErrVolumeReadFailed, err)
	}
	if n != len(buffer) {
		return fmt.Errorf("%w: short read returned %d of %d bytes", ErrVolumeReadFailed, n, len(buffer))
	}
	return nil
}

func checkedMultiply(a, b uint64) (uint64, bool) {
	if a != 0 && b > math.MaxUint64/a {
		return 0, false
	}
	return a * b, true
}

func formatFATVolumeBytes(value uint64) string { return fmt.Sprintf("%d", value) }

package efifs

import (
	"context"
	"errors"
	"io"
)

var (
	ErrEFIFilePathInvalid  = errors.New("EFI file path is invalid")
	ErrEFIFileNotFound     = errors.New("EFI file was not found")
	ErrEFIFileAmbiguous    = errors.New("EFI file path is ambiguous")
	ErrEFIFileIncomplete   = errors.New("EFI file path could not be resolved completely")
	ErrEFIFileIsDirectory  = errors.New("EFI path identifies a directory")
	ErrEFIFileTooLarge     = errors.New("EFI file exceeds the requested content limit")
)

// ReadEFIFileContent returns a bounded copy of one file from an already
// delimited FAT16/FAT32 volume. The caller owns the returned bytes and should
// clear them after use when they may contain sensitive configuration data.
// No filesystem is mounted and the source is never modified.
func ReadEFIFileContent(
	ctx context.Context,
	reader io.ReaderAt,
	partitionBytes uint64,
	path string,
	maximumBytes uint64,
) ([]byte, Artifact, error) {
	artifact := Artifact{Path: path, Role: classifyArtifact(path), Status: ArtifactUnresolvable}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, artifact, err
	}
	if maximumBytes == 0 || maximumBytes > maxBootArtifactBytes {
		return nil, artifact, ErrUnsupportedVolume
	}
	volume, err := openFATVolume(reader, partitionBytes)
	if err != nil {
		return nil, artifact, err
	}
	entry, err := volume.resolveFile(ctx, path, maximumBytes)
	if err != nil {
		switch {
		case errors.Is(err, ErrEFIFileNotFound):
			artifact.Status = ArtifactNotFound
		case errors.Is(err, ErrEFIFileAmbiguous):
			artifact.Status = ArtifactAmbiguous
		case errors.Is(err, ErrEFIFileTooLarge):
			artifact.Status = ArtifactUnsupported
		case errors.Is(err, ErrEFIFileIncomplete), errors.Is(err, ErrVolumeReadFailed),
			errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			artifact.Status = ArtifactNotFoundIncomplete
		case errors.Is(err, ErrInvalidVolume):
			artifact.Status = ArtifactCorrupt
		case errors.Is(err, ErrUnsupportedVolume):
			artifact.Status = ArtifactUnsupported
		}
		return nil, artifact, err
	}
	if uint64(entry.size) > maximumBytes {
		artifact.Status = ArtifactUnsupported
		return nil, artifact, ErrEFIFileTooLarge
	}
	data, err := volume.readFileContent(ctx, entry.cluster, uint64(entry.size))
	if err != nil {
		switch {
		case errors.Is(err, ErrVolumeReadFailed),
			errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			artifact.Status = ArtifactNotFoundIncomplete
		case errors.Is(err, ErrUnsupportedVolume):
			artifact.Status = ArtifactUnsupported
		default:
			artifact.Status = ArtifactCorrupt
		}
		return nil, artifact, err
	}
	artifact = artifactFromEntry(path, entry, ArtifactPresent)
	return data, artifact, nil
}

func (volume *fatVolume) resolveFile(ctx context.Context, path string, maximumBytes uint64) (directoryEntry, error) {
	components, ok := splitSafePath(path)
	if !ok {
		return directoryEntry{}, ErrEFIFilePathInvalid
	}
	root := true
	directoryCluster := volume.rootCluster
	for index, component := range components {
		if err := ctx.Err(); err != nil {
			return directoryEntry{}, err
		}
		directory, complete, err := volume.readDirectory(ctx, directoryCluster, root)
		if err != nil {
			return directoryEntry{}, err
		}
		if !complete {
			return directoryEntry{}, ErrEFIFileIncomplete
		}
		matches := matchingEntries(directory, component)
		if len(matches) == 0 {
			return directoryEntry{}, ErrEFIFileNotFound
		}
		if len(matches) != 1 {
			return directoryEntry{}, ErrEFIFileAmbiguous
		}
		entry := matches[0]
		if index < len(components)-1 {
			if entry.attributes&0x10 == 0 || entry.cluster < 2 ||
				uint64(entry.cluster) > uint64(volume.clusterCount)+1 {
				return directoryEntry{}, ErrInvalidVolume
			}
			directoryCluster = entry.cluster
			root = false
			continue
		}
		if entry.attributes&0x10 != 0 {
			return directoryEntry{}, ErrEFIFileIsDirectory
		}
		if entry.size == 0 || entry.cluster < 2 ||
			uint64(entry.cluster) > uint64(volume.clusterCount)+1 {
			return directoryEntry{}, ErrInvalidVolume
		}
		if uint64(entry.size) > maxBootArtifactBytes || uint64(entry.size) > maximumBytes {
			return directoryEntry{}, ErrEFIFileTooLarge
		}
		if err := volume.validateFileChain(ctx, entry.cluster, uint64(entry.size)); err != nil {
			return directoryEntry{}, err
		}
		return entry, nil
	}
	return directoryEntry{}, ErrEFIFilePathInvalid
}

func (volume *fatVolume) readFileContent(ctx context.Context, firstCluster uint32, fileSize uint64) ([]byte, error) {
	if fileSize == 0 || fileSize > maxBootArtifactBytes {
		return nil, ErrEFIFileTooLarge
	}
	required := (fileSize + volume.clusterBytes - 1) / volume.clusterBytes
	if required == 0 || required > maxFileChainClusters {
		return nil, ErrUnsupportedVolume
	}
	data := make([]byte, int(fileSize))
	visited := make(map[uint32]struct{}, int(min(required, uint64(1<<16))))
	cluster := firstCluster
	var written uint64
	for index := uint64(0); index < required; index++ {
		if err := ctx.Err(); err != nil {
			clear(data)
			return nil, err
		}
		if cluster < 2 || uint64(cluster) > uint64(volume.clusterCount)+1 {
			clear(data)
			return nil, ErrInvalidVolume
		}
		if _, exists := visited[cluster]; exists {
			clear(data)
			return nil, ErrInvalidVolume
		}
		visited[cluster] = struct{}{}
		offset, err := volume.clusterOffset(cluster)
		if err != nil {
			clear(data)
			return nil, err
		}
		length := volume.clusterBytes
		if remaining := fileSize - written; remaining < length {
			length = remaining
		}
		if err := readExactAt(volume.reader, data[int(written):int(written+length)], offset, volume.volumeBytes); err != nil {
			clear(data)
			return nil, err
		}
		written += length
		next, err := volume.readFATEntry(cluster)
		if err != nil {
			clear(data)
			return nil, err
		}
		if index+1 < required {
			if volume.isEndOfChain(next) || next == 0 || volume.isBadCluster(next) ||
				next < 2 || uint64(next) > uint64(volume.clusterCount)+1 {
				clear(data)
				return nil, ErrInvalidVolume
			}
			cluster = next
			continue
		}
		if next == 0 || volume.isBadCluster(next) ||
			(!volume.isEndOfChain(next) && (next < 2 || uint64(next) > uint64(volume.clusterCount)+1)) {
			clear(data)
			return nil, ErrInvalidVolume
		}
	}
	if written != fileSize {
		clear(data)
		return nil, io.ErrUnexpectedEOF
	}
	return data, nil
}

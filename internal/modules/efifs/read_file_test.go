package efifs

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestReadEFIFileContentReturnsExactBoundedFileBytes(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	want := bytes.Repeat([]byte("BCD!"), 1024)
	copy(fat16Cluster(image, 7), want[:fixtureBytesPerSector])
	copy(fat16Cluster(image, 8), want[fixtureBytesPerSector:2*fixtureBytesPerSector])
	copy(fat16Cluster(image, 9), want[2*fixtureBytesPerSector:3*fixtureBytesPerSector])
	copy(fat16Cluster(image, 10), want[3*fixtureBytesPerSector:4*fixtureBytesPerSector])
	copy(fat16Cluster(image, 11), want[4*fixtureBytesPerSector:5*fixtureBytesPerSector])
	copy(fat16Cluster(image, 12), want[5*fixtureBytesPerSector:6*fixtureBytesPerSector])
	copy(fat16Cluster(image, 13), want[6*fixtureBytesPerSector:7*fixtureBytesPerSector])
	copy(fat16Cluster(image, 14), want[7*fixtureBytesPerSector:8*fixtureBytesPerSector])

	got, artifact, err := ReadEFIFileContent(
		context.Background(), bytes.NewReader(image), uint64(len(image)),
		`\EFI\Microsoft\Boot\BCD`, 8*fixtureBytesPerSector,
	)
	if err != nil {
		t.Fatalf("ReadEFIFileContent() error = %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("read EFI file content differs from the exact file bytes")
	}
	if artifact.Status != ArtifactPresent || artifact.SizeBytes != uint32(len(want)) {
		t.Fatalf("unexpected artifact metadata: %+v", artifact)
	}
	clear(got)
}

func TestReadEFIFileContentRejectsMissingAmbiguousAndOversizedPaths(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	_, artifact, err := ReadEFIFileContent(
		context.Background(), bytes.NewReader(image), uint64(len(image)),
		`\EFI\Microsoft\Boot\missing.bcd`, 4096,
	)
	if !errors.Is(err, ErrEFIFileNotFound) || artifact.Status != ArtifactNotFound {
		t.Fatalf("missing file result = %+v, %v", artifact, err)
	}

	dir := fat16Cluster(image, 4)
	copy(dir[64:75], []byte("BCD        "))
	dir[75] = 0x20
	dir[64+26], dir[64+27] = 7, 0
	dir[64+28], dir[64+29], dir[64+30], dir[64+31] = 0, 16, 0, 0
	if _, artifact, err = ReadEFIFileContent(
		context.Background(), bytes.NewReader(image), uint64(len(image)),
		`\EFI\Microsoft\Boot\BCD`, 8192,
	); !errors.Is(err, ErrEFIFileAmbiguous) || artifact.Status != ArtifactAmbiguous {
		t.Fatalf("ambiguous file result = %+v, %v", artifact, err)
	}

	image = makeFAT16WindowsEFIImage()
	if _, artifact, err = ReadEFIFileContent(
		context.Background(), bytes.NewReader(image), uint64(len(image)),
		`\EFI\Microsoft\Boot\BCD`, 1024,
	); !errors.Is(err, ErrEFIFileTooLarge) || artifact.Status != ArtifactUnsupported {
		t.Fatalf("oversized file result = %+v, %v", artifact, err)
	}
}

func TestReadEFIFileContentHonorsCancellationAndRejectsUnsafePaths(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ReadEFIFileContent(
		ctx, bytes.NewReader(image), uint64(len(image)),
		`\EFI\Microsoft\Boot\BCD`, 4096,
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read error = %v, want context.Canceled", err)
	}
	if _, artifact, err := ReadEFIFileContent(
		context.Background(), bytes.NewReader(image), uint64(len(image)),
		`\EFI\..\Windows\BCD`, 4096,
	); !errors.Is(err, ErrEFIFilePathInvalid) || artifact.Status != ArtifactUnresolvable {
		t.Fatalf("unsafe path result = %+v, %v", artifact, err)
	}
}

func TestReadEFIFileContentDoesNotConvertPhysicalReadFailureIntoCorruption(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	reader := failAtReaderAt{source: bytes.NewReader(image), failAt: fixtureFAT16DataStart + 5*fixtureBytesPerSector}
	_, artifact, err := ReadEFIFileContent(
		context.Background(), reader, uint64(len(image)),
		`\EFI\Microsoft\Boot\BCD`, 4096,
	)
	if !errors.Is(err, ErrVolumeReadFailed) || artifact.Status != ArtifactNotFoundIncomplete {
		t.Fatalf("read failure result = %+v, %v", artifact, err)
	}
}

package efifs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestInspectFATMirrorsAcceptsIdenticalFAT16Copies(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	volume, err := openFATVolume(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	findings, complete := inspectFATMirrors(context.Background(), volume)
	if !complete || len(findings) != 0 {
		t.Fatalf("identical FAT copies were not accepted: complete=%t findings=%+v", complete, findings)
	}
}

func TestInspectFATMirrorsReportsDifferencesWithoutChoosingACopy(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	secondFATStart := (fixtureFAT16Reserved + fixtureFAT16Size) * fixtureBytesPerSector
	image[secondFATStart+123] ^= 0x40

	report := InspectEFIPaths(context.Background(), bytes.NewReader(image), uint64(len(image)), []string{"\\EFI\\Microsoft\\Boot\\bootmgfw.efi"})
	if report.Status != StatusPartial {
		t.Fatalf("FAT mirror mismatch status = %q, want partial", report.Status)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "efi_fat_mirror_mismatch" {
			found = true
			if !strings.Contains(finding.Message, "No se eligió ni reparó") {
				t.Fatalf("mirror mismatch message implies an unsafe resolution: %+v", finding)
			}
		}
	}
	if !found {
		t.Fatalf("FAT mirror mismatch was not reported: %+v", report.Findings)
	}
	if len(report.Artifacts) != 0 {
		t.Fatalf("mirror mismatch must stop before selecting either FAT for file-chain traversal: %+v", report.Artifacts)
	}
	deferred := false
	for _, finding := range report.Findings {
		if finding.Code == "efi_path_inspection_deferred_fat_mirror_unresolved" {
			deferred = true
		}
	}
	if !deferred {
		t.Fatal("file-chain inspection was not explicitly deferred after a mirror mismatch")
	}
}

func TestInspectFATMirrorsRespectsFAT32DisabledMirroringAndActiveCopy(t *testing.T) {
	image := makeFAT32EmptyVolume()
	// Bit 7 disables mirroring; the low nibble selects FAT copy 1.
	binary.LittleEndian.PutUint16(image[40:42], 0x0081)
	image[fixtureBytesPerSector+7] ^= 0x01

	volume, err := openFATVolume(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	if !volume.fatMirroringDisabled || volume.activeFAT != 1 {
		t.Fatalf("FAT32 active-copy metadata not preserved: %+v", volume)
	}
	findings, complete := inspectFATMirrors(context.Background(), volume)
	if !complete || len(findings) != 0 {
		t.Fatalf("disabled mirroring must not compare an inactive copy: complete=%t findings=%+v", complete, findings)
	}
}

func TestInspectFATMirrorsHonorsBudgetAndCancellation(t *testing.T) {
	oversized := &fatVolume{
		reader:          bytes.NewReader(nil),
		volumeBytes:     1 << 40,
		bytesPerSector:  512,
		fatCount:        2,
		fatSectors:      uint32(maxFATMirrorAuditBytes/512 + 1),
		reservedSectors: 1,
	}
	findings, complete := inspectFATMirrors(context.Background(), oversized)
	if complete || len(findings) != 1 || findings[0].Code != "efi_fat_mirror_check_limited" {
		t.Fatalf("oversized FAT copies were not bounded: complete=%t findings=%+v", complete, findings)
	}

	image := makeFAT16WindowsEFIImage()
	volume, err := openFATVolume(bytes.NewReader(image), uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	findings, complete = inspectFATMirrors(ctx, volume)
	if complete || len(findings) != 1 || findings[0].Code != "efi_fat_mirror_check_incomplete" {
		t.Fatalf("cancelled mirror check was not partial: complete=%t findings=%+v", complete, findings)
	}
}

func TestInspectFATMirrorsKeepsReadFailureAsIncompleteEvidence(t *testing.T) {
	image := makeFAT16WindowsEFIImage()
	fatBytes := fixtureFAT16Size * fixtureBytesPerSector
	secondFATStart := fixtureFAT16Reserved*fixtureBytesPerSector + fatBytes
	reader := mirrorFailAtReaderAt{source: bytes.NewReader(image), failAt: int64(secondFATStart)}
	volume, err := openFATVolume(reader, uint64(len(image)))
	if err != nil {
		t.Fatal(err)
	}
	findings, complete := inspectFATMirrors(context.Background(), volume)
	if complete || len(findings) != 1 || findings[0].Code != "efi_fat_mirror_check_incomplete" {
		t.Fatalf("read failure was not kept incomplete: complete=%t findings=%+v", complete, findings)
	}
	for _, finding := range findings {
		if finding.Code == "efi_fat_mirror_mismatch" {
			t.Fatal("a read error must not be presented as a proven FAT mismatch")
		}
	}
}

func TestInspectFATMirrorsTreatsOneFATAsNoMirrorRequired(t *testing.T) {
	volume := &fatVolume{reader: bytes.NewReader(nil), fatCount: 1}
	findings, complete := inspectFATMirrors(context.Background(), volume)
	if !complete || len(findings) != 0 {
		t.Fatalf("single-FAT volume should not require a mirror: complete=%t findings=%+v", complete, findings)
	}
}

type mirrorFailAtReaderAt struct {
	source *bytes.Reader
	failAt int64
}

func (reader mirrorFailAtReaderAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset >= reader.failAt {
		return 0, errors.New("injected mirror read failure")
	}
	return reader.source.ReadAt(buffer, offset)
}

package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

const (
	DefaultUSNDesktopMaxBytes   = uint64(16 << 20)
	HardUSNDesktopMaxBytes      = uint64(32 << 20)
	DefaultUSNDesktopMaxRecords = uint64(1_000)
	HardUSNDesktopMaxRecords    = uint64(5_000)
)

var (
	ErrUSNJournalSourceRequired = errors.New("se requiere una imagen o dispositivo de origen")
	ErrUSNJournalRangeInvalid   = errors.New("el rango NTFS seleccionado no es válido")
	ErrUSNJournalLimitsInvalid  = errors.New("los límites de la cronología USN exceden el máximo de Desktop")
)

type USNJournalRequest struct {
	SourcePath string    `json:"source_path"`
	Offset     uint64    `json:"offset"`
	Size       uint64    `json:"size"`
	Since      time.Time `json:"since,omitempty"`
	MaxBytes   uint64    `json:"max_bytes,omitempty"`
	MaxRecords uint64    `json:"max_records,omitempty"`
}

type USNJournalResponse struct {
	Report ntfsread.USNScanReport `json:"report"`
	Events []ntfsread.USNEvent    `json:"events"`
}

// ScanUSNJournal reuses the same bounded NTFS reader as the CLI. SourcePath
// is opened read-only and only the caller-selected byte range is exposed.
func validateUSNJournalRequest(request *USNJournalRequest) error {
	if request == nil {
		return ErrUSNJournalSourceRequired
	}
	request.SourcePath = strings.TrimSpace(request.SourcePath)
	if request.SourcePath == "" {
		return ErrUSNJournalSourceRequired
	}
	const maxInt64 = uint64(1<<63 - 1)
	if request.Size == 0 || request.Size > maxInt64 || request.Offset > maxInt64-request.Size {
		return ErrUSNJournalRangeInvalid
	}
	if request.MaxBytes == 0 {
		request.MaxBytes = DefaultUSNDesktopMaxBytes
	}
	if request.MaxRecords == 0 {
		request.MaxRecords = DefaultUSNDesktopMaxRecords
	}
	if request.MaxBytes > HardUSNDesktopMaxBytes || request.MaxRecords > HardUSNDesktopMaxRecords {
		return ErrUSNJournalLimitsInvalid
	}
	return nil
}

func ScanUSNJournal(ctx context.Context, request USNJournalRequest) (USNJournalResponse, error) {
	if err := validateUSNJournalRequest(&request); err != nil {
		return USNJournalResponse{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return USNJournalResponse{}, err
	}

	source, err := os.Open(request.SourcePath)
	if err != nil {
		return USNJournalResponse{}, fmt.Errorf("no se pudo abrir el origen en modo lectura: %w", err)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return USNJournalResponse{}, fmt.Errorf("no se pudo consultar el origen: %w", err)
	}
	if info.IsDir() {
		return USNJournalResponse{}, ErrUSNJournalSourceRequired
	}
	if info.Mode().IsRegular() && request.Offset+request.Size > uint64(info.Size()) {
		return USNJournalResponse{}, ErrUSNJournalRangeInvalid
	}

	section := io.NewSectionReader(source, int64(request.Offset), int64(request.Size))
	reader, err := ntfsread.OpenReadOnly(section, request.Size)
	if err != nil {
		return USNJournalResponse{}, fmt.Errorf("no se pudo abrir el rango seleccionado como NTFS de solo lectura: %w", err)
	}
	defer reader.Close()

	response := USNJournalResponse{Events: make([]ntfsread.USNEvent, 0, int(min(request.MaxRecords, uint64(1_000))))}
	report, scanErr := reader.ScanUSNJournal(ctx, ntfsread.USNScanOptions{
		Since: request.Since, MaxBytes: request.MaxBytes, MaxRecords: request.MaxRecords,
	}, func(event ntfsread.USNEvent) error {
		response.Events = append(response.Events, event)
		return nil
	})
	response.Report = report
	if scanErr != nil && response.Report.SchemaVersion == "" {
		return response, scanErr
	}
	// A report with a schema version contains its own partial/unavailable
	// status and warnings; preserve it instead of rejecting the Wails promise.
	return response, nil
}

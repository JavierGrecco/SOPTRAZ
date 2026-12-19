package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

const (
	DefaultLogFileDesktopMaxBytes   = uint64(64 << 20)
	HardLogFileDesktopMaxBytes      = uint64(64 << 20)
	DefaultLogFileDesktopMaxRecords = uint64(2_500)
	HardLogFileDesktopMaxRecords    = uint64(10_000)
)

var (
	ErrLogFileSourceRequired = errors.New("se requiere una imagen o dispositivo de origen")
	ErrLogFileRangeInvalid   = errors.New("el rango NTFS seleccionado no es válido")
	ErrLogFileLimitsInvalid  = errors.New("los límites de $LogFile exceden el máximo de Desktop")
)

type LogFileRequest struct {
	SourcePath string `json:"source_path"`
	Offset     uint64 `json:"offset"`
	Size       uint64 `json:"size"`
	MaxBytes   uint64 `json:"max_bytes,omitempty"`
	MaxRecords uint64 `json:"max_records,omitempty"`
}

type LogFileResponse struct {
	Report       ntfsread.LogFileScanReport     `json:"report"`
	Records      []ntfsread.LogFileEvent        `json:"records"`
	Transactions []ntfsread.LogFileTransaction `json:"transactions"`
}

func validateLogFileRequest(request *LogFileRequest) error {
	if request == nil {
		return ErrLogFileSourceRequired
	}
	request.SourcePath = strings.TrimSpace(request.SourcePath)
	if request.SourcePath == "" {
		return ErrLogFileSourceRequired
	}
	const maxInt64 = uint64(1<<63 - 1)
	if request.Size == 0 || request.Size > maxInt64 || request.Offset > maxInt64-request.Size {
		return ErrLogFileRangeInvalid
	}
	if request.MaxBytes == 0 {
		request.MaxBytes = DefaultLogFileDesktopMaxBytes
	}
	if request.MaxRecords == 0 {
		request.MaxRecords = DefaultLogFileDesktopMaxRecords
	}
	if request.MaxBytes > HardLogFileDesktopMaxBytes || request.MaxRecords > HardLogFileDesktopMaxRecords {
		return ErrLogFileLimitsInvalid
	}
	return nil
}

// ScanLogFile reuses the shared bounded NTFS/$LogFile scanner used by CLI.
// It opens the caller-selected byte range read-only and never replays records.
func ScanLogFile(ctx context.Context, request LogFileRequest) (LogFileResponse, error) {
	if err := validateLogFileRequest(&request); err != nil {
		return LogFileResponse{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return LogFileResponse{}, err
	}

	source, err := os.Open(request.SourcePath)
	if err != nil {
		return LogFileResponse{}, fmt.Errorf("no se pudo abrir el origen en modo lectura: %w", err)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return LogFileResponse{}, fmt.Errorf("no se pudo consultar el origen: %w", err)
	}
	if info.IsDir() {
		return LogFileResponse{}, ErrLogFileSourceRequired
	}
	if info.Mode().IsRegular() && request.Offset+request.Size > uint64(info.Size()) {
		return LogFileResponse{}, ErrLogFileRangeInvalid
	}

	section := io.NewSectionReader(source, int64(request.Offset), int64(request.Size))
	reader, err := ntfsread.OpenReadOnly(section, request.Size)
	if err != nil {
		return LogFileResponse{}, fmt.Errorf("no se pudo abrir el rango seleccionado como NTFS de solo lectura: %w", err)
	}
	defer reader.Close()

	response := LogFileResponse{
		Records:      make([]ntfsread.LogFileEvent, 0, int(min(request.MaxRecords, uint64(1_000)))),
		Transactions: make([]ntfsread.LogFileTransaction, 0, 128),
	}
	report, scanErr := reader.ScanLogFile(ctx, ntfsread.LogFileScanOptions{
		MaxBytes: request.MaxBytes, MaxRecords: request.MaxRecords,
	}, func(event ntfsread.LogFileEvent) error {
		response.Records = append(response.Records, event)
		return nil
	}, func(transaction ntfsread.LogFileTransaction) error {
		response.Transactions = append(response.Transactions, transaction)
		return nil
	})
	response.Report = report
	if scanErr != nil && response.Report.SchemaVersion == "" {
		return response, scanErr
	}
	return response, nil
}

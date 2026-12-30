package diskinventory

import (
	"context"
	"errors"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/ntfsread"
)

var ErrNTFSJournalSelectionInvalid = errors.New("la selección física NTFS para consultar diarios no es válida")

// ScanPhysicalPartitionNTFSUSNJournal reads the retained $UsnJrnl:$J stream
// from one revalidated physical partition. It never accepts a caller path or
// byte offset; the physical provider resolves those from the fresh partition table.
func ScanPhysicalPartitionNTFSUSNJournal(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.USNScanOptions,
	emit func(ntfsread.USNEvent) error,
) (ntfsread.USNScanReport, error) {
	if !validNTFSPartitionSelection(selection) || emit == nil {
		return ntfsread.USNScanReport{}, ErrNTFSJournalSelectionInvalid
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return scanPhysicalPartitionNTFSUSNNative(ctx, selection, options, emit)
}

// ScanPhysicalPartitionNTFSLogFile inspects the retained NTFS transaction log
// through the same verified physical-partition selection as the MFT reader.
func ScanPhysicalPartitionNTFSLogFile(
	ctx context.Context,
	selection NTFSPartitionSelection,
	options ntfsread.LogFileScanOptions,
	emitRecord func(ntfsread.LogFileEvent) error,
	emitTransaction func(ntfsread.LogFileTransaction) error,
) (ntfsread.LogFileScanReport, error) {
	if !validNTFSPartitionSelection(selection) || emitRecord == nil || emitTransaction == nil {
		return ntfsread.LogFileScanReport{}, ErrNTFSJournalSelectionInvalid
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return scanPhysicalPartitionNTFSLogFileNative(ctx, selection, options, emitRecord, emitTransaction)
}

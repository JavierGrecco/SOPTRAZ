package desktop

import (
	"errors"
	"testing"
)

func TestValidateLogFileRequest(t *testing.T) {
	cases := []struct {
		name    string
		request LogFileRequest
		want    error
	}{
		{name: "missing source", request: LogFileRequest{Size: 4096}, want: ErrLogFileSourceRequired},
		{name: "missing size", request: LogFileRequest{SourcePath: "disk.img"}, want: ErrLogFileRangeInvalid},
		{name: "offset overflow", request: LogFileRequest{SourcePath: "disk.img", Offset: ^uint64(0), Size: 1}, want: ErrLogFileRangeInvalid},
		{name: "size exceeds int64", request: LogFileRequest{SourcePath: "disk.img", Size: uint64(1) << 63}, want: ErrLogFileRangeInvalid},
		{name: "byte cap", request: LogFileRequest{SourcePath: "disk.img", Size: 4096, MaxBytes: HardLogFileDesktopMaxBytes + 1}, want: ErrLogFileLimitsInvalid},
		{name: "record cap", request: LogFileRequest{SourcePath: "disk.img", Size: 4096, MaxRecords: HardLogFileDesktopMaxRecords + 1}, want: ErrLogFileLimitsInvalid},
		{name: "valid defaults", request: LogFileRequest{SourcePath: " disk.img ", Size: 4096}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request := test.request
			err := validateLogFileRequest(&request)
			if !errors.Is(err, test.want) {
				t.Fatalf("validateLogFileRequest() error = %v, want %v", err, test.want)
			}
			if err == nil {
				if request.SourcePath != "disk.img" {
					t.Fatalf("source path was not normalized: %q", request.SourcePath)
				}
				if request.MaxBytes != DefaultLogFileDesktopMaxBytes || request.MaxRecords != DefaultLogFileDesktopMaxRecords {
					t.Fatalf("defaults not applied: %+v", request)
				}
			}
		})
	}
}

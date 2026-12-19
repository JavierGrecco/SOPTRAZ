package desktop

import (
	"errors"
	"testing"
)

func TestValidateUSNJournalRequest(t *testing.T) {
	cases := []struct {
		name    string
		request USNJournalRequest
		want    error
	}{
		{name: "missing source", request: USNJournalRequest{Size: 4096}, want: ErrUSNJournalSourceRequired},
		{name: "missing size", request: USNJournalRequest{SourcePath: "disk.img"}, want: ErrUSNJournalRangeInvalid},
		{name: "offset overflow", request: USNJournalRequest{SourcePath: "disk.img", Offset: ^uint64(0), Size: 1}, want: ErrUSNJournalRangeInvalid},
		{name: "size exceeds int64", request: USNJournalRequest{SourcePath: "disk.img", Size: uint64(1) << 63}, want: ErrUSNJournalRangeInvalid},
		{name: "byte cap", request: USNJournalRequest{SourcePath: "disk.img", Size: 4096, MaxBytes: HardUSNDesktopMaxBytes + 1}, want: ErrUSNJournalLimitsInvalid},
		{name: "record cap", request: USNJournalRequest{SourcePath: "disk.img", Size: 4096, MaxRecords: HardUSNDesktopMaxRecords + 1}, want: ErrUSNJournalLimitsInvalid},
		{name: "valid defaults", request: USNJournalRequest{SourcePath: " disk.img ", Size: 4096}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request := test.request
			err := validateUSNJournalRequest(&request)
			if !errors.Is(err, test.want) {
				t.Fatalf("validateUSNJournalRequest() error = %v, want %v", err, test.want)
			}
			if err == nil {
				if request.SourcePath != "disk.img" {
					t.Fatalf("source path was not normalized: %q", request.SourcePath)
				}
				if request.MaxBytes != DefaultUSNDesktopMaxBytes || request.MaxRecords != DefaultUSNDesktopMaxRecords {
					t.Fatalf("defaults not applied: %+v", request)
				}
			}
		})
	}
}

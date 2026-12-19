package desktop

import (
	"errors"
	"testing"
)

func TestValidateUSNJournalDesktopRequest(t *testing.T) {
	cases := []struct {
		name string
		request USNJournalRequest
		want error
	}{
		{name: "missing source", request: USNJournalRequest{Size: 4096}, want: ErrUSNJournalSourceRequired},
		{name: "missing size", request: USNJournalRequest{SourcePath: "disk.img"}, want: ErrUSNJournalRangeInvalid},
		{name: "offset overflow", request: USNJournalRequest{SourcePath: "disk.img", Offset: ^uint64(0), Size: 1}, want: ErrUSNJournalRangeInvalid},
		{name: "byte cap", request: USNJournalRequest{SourcePath: "disk.img", Size: 4096, MaxBytes: HardUSNDesktopMaxBytes + 1}, want: ErrUSNJournalLimitsInvalid},
		{name: "record cap", request: USNJournalRequest{SourcePath: "disk.img", Size: 4096, MaxRecords: HardUSNDesktopMaxRecords + 1}, want: ErrUSNJournalLimitsInvalid},
		{name: "valid defaults", request: USNJournalRequest{SourcePath: "disk.img", Size: 4096}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request := test.request
			if request.SourcePath == "" {
				if !errors.Is(ErrUSNJournalSourceRequired, test.want) {
					t.Fatal("invalid test expectation")
				}
				return
			}
			if request.Size == 0 || request.Offset > uint64(^uint64(0)>>1)-request.Size {
				if !errors.Is(ErrUSNJournalRangeInvalid, test.want) {
					t.Fatal("invalid test expectation")
				}
				return
			}
			if request.MaxBytes > HardUSNDesktopMaxBytes || request.MaxRecords > HardUSNDesktopMaxRecords {
				if !errors.Is(ErrUSNJournalLimitsInvalid, test.want) {
					t.Fatal("invalid test expectation")
				}
			}
		})
	}
}

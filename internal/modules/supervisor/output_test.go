package supervisor

import (
	"bytes"
	"errors"
	"sync"
	"testing"
)

func TestOutputCaptureRetainsOnlyConfiguredBytes(t *testing.T) {
	capture, err := NewOutputCapture(4)
	if err != nil {
		t.Fatalf("NewOutputCapture() error = %v", err)
	}

	if written, err := capture.Write([]byte("abcd")); err != nil || written != 4 {
		t.Fatalf("Write(exact limit) = (%d, %v), want (4, nil)", written, err)
	}
	select {
	case <-capture.LimitReached():
		t.Fatal("limit signal fired before the stream exceeded the limit")
	default:
	}

	if written, err := capture.Write([]byte("efgh")); err != nil || written != 4 {
		t.Fatalf("Write(over limit) = (%d, %v), want (4, nil)", written, err)
	}
	if !capture.Overflowed() {
		t.Fatal("Overflowed() = false after bytes were discarded")
	}
	if got := capture.Bytes(); !bytes.Equal(got, []byte("abcd")) {
		t.Fatalf("Bytes() = %q, want retained prefix %q", got, "abcd")
	}
	select {
	case <-capture.LimitReached():
	default:
		t.Fatal("limit signal was not closed after overflow")
	}
}

func TestOutputCaptureBytesAreDetached(t *testing.T) {
	capture, err := NewOutputCapture(8)
	if err != nil {
		t.Fatalf("NewOutputCapture() error = %v", err)
	}
	if _, err := capture.Write([]byte("safe")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	first := capture.Bytes()
	first[0] = 'X'
	if got := capture.Bytes(); string(got) != "safe" {
		t.Fatalf("modifying returned bytes changed the capture: %q", got)
	}
}

func TestOutputCaptureRejectsInvalidLimits(t *testing.T) {
	for _, limit := range []int64{0, -1, MaxProcessStdoutBytes + 1} {
		if _, err := NewOutputCapture(limit); !errors.Is(err, ErrInvalidOutputCaptureLimit) {
			t.Errorf("NewOutputCapture(%d) error = %v, want ErrInvalidOutputCaptureLimit", limit, err)
		}
	}
}

func TestOutputCaptureIsSafeForConcurrentWriters(t *testing.T) {
	const (
		limit   = 128
		workers = 8
		chunk   = 64
	)
	capture, err := NewOutputCapture(limit)
	if err != nil {
		t.Fatalf("NewOutputCapture() error = %v", err)
	}

	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func(value byte) {
			defer group.Done()
			payload := bytes.Repeat([]byte{value}, chunk)
			for attempt := 0; attempt < 4; attempt++ {
				if written, writeErr := capture.Write(payload); writeErr != nil || written != len(payload) {
					t.Errorf("Write() = (%d, %v), want (%d, nil)", written, writeErr, len(payload))
					return
				}
			}
		}(byte(worker + 1))
	}
	group.Wait()

	if got := len(capture.Bytes()); got != limit {
		t.Fatalf("retained byte count = %d, want exactly %d", got, limit)
	}
	if !capture.Overflowed() {
		t.Fatal("concurrent writes exceeded the limit but Overflowed() is false")
	}
	select {
	case <-capture.LimitReached():
	default:
		t.Fatal("concurrent overflow did not signal LimitReached")
	}
}

func TestValidateCapturedOutputAcceptsDeclaredFormats(t *testing.T) {
	tests := []struct {
		name   string
		format string
		output []byte
	}{
		{name: "no output", format: "none"},
		{name: "utf8 text", format: "text", output: []byte("versión disponible\n")},
		{name: "strict json object", format: "json", output: []byte("{\"version\":\"5.24.1\"}")},
		{name: "jsonl records with crlf", format: "jsonl", output: []byte("{\"id\":1}\r\n{\"id\":2}\n")},
		{name: "empty jsonl", format: "jsonl"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile := validProcessProfile()
			profile.OutputFormat = test.format
			if err := ValidateCapturedOutput(profile, test.output); err != nil {
				t.Fatalf("ValidateCapturedOutput() error = %v", err)
			}
		})
	}
}

func TestValidateCapturedOutputRejectsInvalidFormatsAndPayloads(t *testing.T) {
	tests := []struct {
		name    string
		format  string
		output  []byte
		wantErr error
	}{
		{name: "unexpected none output", format: "none", output: []byte("unexpected")},
		{name: "invalid text utf8", format: "text", output: []byte{0xff, 0xfe}},
		{name: "duplicate json key", format: "json", output: []byte("{\"role\":1,\"\\u0072ole\":2}")},
		{name: "multiple json values", format: "json", output: []byte("{} {}")},
		{name: "invalid jsonl record", format: "jsonl", output: []byte("{\"id\":1}\n{\"id\":}\n")},
		{name: "unknown format", format: "binary", output: []byte("bytes"), wantErr: ErrInvalidProcessProfile},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile := validProcessProfile()
			profile.OutputFormat = test.format
			wantErr := test.wantErr
			if wantErr == nil {
				wantErr = ErrInvalidProcessOutput
			}
			if err := ValidateCapturedOutput(profile, test.output); !errors.Is(err, wantErr) {
				t.Fatalf("ValidateCapturedOutput() error = %v, want %v", err, wantErr)
			}
		})
	}
}

func TestValidateCapturedOutputEnforcesProfileLimit(t *testing.T) {
	profile := validProcessProfile()
	profile.MaxStdoutBytes = 4
	if err := ValidateCapturedOutput(profile, []byte("12345")); !errors.Is(err, ErrProcessOutputLimitExceeded) {
		t.Fatalf("ValidateCapturedOutput() error = %v, want ErrProcessOutputLimitExceeded", err)
	}
}


func FuzzValidateCapturedOutputDoesNotPanic(f *testing.F) {
	f.Add([]byte("{}"), uint8(2))
	f.Add([]byte("{\"role\":1,\"role\":2}"), uint8(2))
	f.Add([]byte("{\"id\":1}\n{\"id\":2}\n"), uint8(3))
	f.Add([]byte{0xff, 0xfe}, uint8(1))
	f.Add([]byte{}, uint8(0))

	f.Fuzz(func(t *testing.T, output []byte, formatChoice uint8) {
		if int64(len(output)) > MaxProcessStdoutBytes {
			return
		}
		profile := validProcessProfile()
		profile.MaxStdoutBytes = MaxProcessStdoutBytes
		switch formatChoice % 4 {
		case 0:
			profile.OutputFormat = "none"
		case 1:
			profile.OutputFormat = "text"
		case 2:
			profile.OutputFormat = "json"
		case 3:
			profile.OutputFormat = "jsonl"
		}
		_ = ValidateCapturedOutput(profile, output)
	})
}

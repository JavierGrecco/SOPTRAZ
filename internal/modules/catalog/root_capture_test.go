package catalog

import (
	"errors"
	"testing"
)

func TestRootMetadataCaptureRejectsConflictingBytesForSameVersion(t *testing.T) {
	transport, err := newRootMetadataCaptureTransport("https://metadata.example.test/metadata", nil)
	if err != nil {
		t.Fatalf("create root metadata capture: %v", err)
	}

	transport.recordRoot(7, []byte("first signed root"))
	transport.recordRoot(7, []byte("different signed root"))

	captured, err := transport.take()
	if !errors.Is(err, ErrConflictingRootCapture) {
		t.Fatalf("take() error = %v, want ErrConflictingRootCapture", err)
	}
	if len(captured) != 1 || string(captured[0].metadata) != "first signed root" {
		t.Fatalf("captured roots = %#v, want the first detached candidate only", captured)
	}

	// Taking a failed capture consumes its state; the next refresh starts clean.
	if next, err := transport.take(); err != nil || len(next) != 0 {
		t.Fatalf("second take() = %#v, %v; want an empty clean capture", next, err)
	}
}


func TestRootMetadataCaptureEquivocationOverridesEarlierCaptureFailure(t *testing.T) {
	transport, err := newRootMetadataCaptureTransport("https://metadata.example.test/metadata", nil)
	if err != nil {
		t.Fatalf("create root metadata capture: %v", err)
	}

	transport.recordError(errors.New("temporary capture I/O failure"))
	transport.recordRoot(7, []byte("first signed root"))
	transport.recordRoot(7, []byte("different signed root"))

	if _, err := transport.take(); !errors.Is(err, ErrConflictingRootCapture) {
		t.Fatalf("take() error = %v, want equivocation to outrank the earlier I/O failure", err)
	}
}

func TestRootMetadataCaptureAcceptsIdenticalRepeatedBytes(t *testing.T) {
	transport, err := newRootMetadataCaptureTransport("https://metadata.example.test/metadata", nil)
	if err != nil {
		t.Fatalf("create root metadata capture: %v", err)
	}

	transport.recordRoot(7, []byte("same signed root"))
	transport.recordRoot(7, []byte("same signed root"))

	captured, err := transport.take()
	if err != nil {
		t.Fatalf("take() error = %v", err)
	}
	if len(captured) != 1 || string(captured[0].metadata) != "same signed root" {
		t.Fatalf("captured roots = %#v, want one identical candidate", captured)
	}
}

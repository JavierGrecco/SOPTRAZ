package supervisor

import (
	"errors"
	"fmt"
	"sync"
	"unicode/utf8"

	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

var (
	ErrInvalidOutputCaptureLimit  = errors.New("límite de captura de salida inválido")
	ErrProcessOutputLimitExceeded = errors.New("la herramienta superó el límite de salida permitido")
	ErrInvalidProcessOutput       = errors.New("la salida de la herramienta no cumple el formato declarado")
)

// OutputCapture is a concurrency-safe, bounded io.Writer for one process stream.
// It keeps at most limit bytes, discards any excess while continuing to drain
// the pipe, and closes LimitReached exactly once when the limit is exceeded.
// A future runner must cancel the complete process tree when that signal fires.
type OutputCapture struct {
	mu           sync.Mutex
	limit        int64
	buffer       []byte
	overflowed   bool
	limitReached chan struct{}
	signalOnce   sync.Once
}

// NewOutputCapture creates a bounded capture for one stdout or stderr stream.
// The caller must pass the limit from a validated ProcessProfile.
func NewOutputCapture(limit int64) (*OutputCapture, error) {
	if limit < 1 || limit > MaxProcessStdoutBytes {
		return nil, fmt.Errorf("%w: debe estar entre 1 y %d bytes", ErrInvalidOutputCaptureLimit, MaxProcessStdoutBytes)
	}
	capacity := limit
	if capacity > 4096 {
		capacity = 4096
	}
	return &OutputCapture{
		limit:        limit,
		buffer:       make([]byte, 0, int(capacity)),
		limitReached: make(chan struct{}),
	}, nil
}

// Write retains only the bytes that fit. It deliberately reports the whole
// input as consumed so os/exec keeps draining the child pipe instead of
// blocking the process or allocating an unbounded buffer.
func (capture *OutputCapture) Write(value []byte) (int, error) {
	if capture == nil {
		return 0, ErrInvalidOutputCaptureLimit
	}
	capture.mu.Lock()
	remaining := capture.limit - int64(len(capture.buffer))
	if remaining > 0 {
		retained := len(value)
		if int64(retained) > remaining {
			retained = int(remaining)
		}
		capture.buffer = append(capture.buffer, value[:retained]...)
	}
	if int64(len(value)) > remaining {
		capture.overflowed = true
	}
	overflowed := capture.overflowed
	capture.mu.Unlock()

	if overflowed {
		capture.signalOnce.Do(func() { close(capture.limitReached) })
	}
	return len(value), nil
}

// Bytes returns a copy of the retained prefix. The returned slice is detached
// from the capture and may be safely modified by the caller.
func (capture *OutputCapture) Bytes() []byte {
	if capture == nil {
		return nil
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	return append([]byte(nil), capture.buffer...)
}

// Overflowed reports whether any bytes were discarded because the stream
// exceeded its configured limit.
func (capture *OutputCapture) Overflowed() bool {
	if capture == nil {
		return false
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	return capture.overflowed
}

// LimitReached is closed once the first write exceeds the configured limit.
// A runner should select on this channel and terminate the entire process tree.
func (capture *OutputCapture) LimitReached() <-chan struct{} {
	if capture == nil {
		return nil
	}
	return capture.limitReached
}

// ValidateCapturedOutput checks the stdout against a validated process profile.
// JSON is decoded with SOPTRAZ's strict decoder, which rejects duplicate keys,
// invalid UTF-8, unpaired surrogates and additional top-level values.
func ValidateCapturedOutput(profile ProcessProfile, output []byte) error {
	if err := profile.Validate(); err != nil {
		return err
	}
	if int64(len(output)) > profile.MaxStdoutBytes {
		return ErrProcessOutputLimitExceeded
	}

	switch profile.OutputFormat {
	case "none":
		if len(output) != 0 {
			return fmt.Errorf("%w: el perfil declara que no debe existir stdout", ErrInvalidProcessOutput)
		}
	case "text":
		if !utf8.Valid(output) {
			return fmt.Errorf("%w: el stdout no es UTF-8 válido", ErrInvalidProcessOutput)
		}
	case "json":
		if _, err := strictjson.Decode(output); err != nil {
			return fmt.Errorf("%w: JSON inválido: %v", ErrInvalidProcessOutput, err)
		}
	case "jsonl":
		if err := validateJSONLines(output); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: formato %q no admitido", ErrInvalidProcessOutput, profile.OutputFormat)
	}
	return nil
}

func validateJSONLines(output []byte) error {
	for lineNumber, start := 1, 0; start < len(output); lineNumber++ {
		end := start
		for end < len(output) && output[end] != '\n' {
			end++
		}
		line := output[start:end]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) != 0 {
			if _, err := strictjson.Decode(line); err != nil {
				return fmt.Errorf("%w: JSONL línea %d inválida: %v", ErrInvalidProcessOutput, lineNumber, err)
			}
		}
		if end == len(output) {
			break
		}
		start = end + 1
	}
	return nil
}

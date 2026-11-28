package trustedtime

import (
	"context"
	"fmt"
)

// TrustedTimeBatchProvider returns one fresh evidence sample per configured
// source. Each interval must include the provider's protocol-specific
// acquisition latency and be projected no earlier than the provider's return.
// Consumers may apply an additional freshness policy after acquisition.
type TrustedTimeBatchProvider interface {
	ObserveBatch(ctx context.Context) ([]Evidence, error)
}

// TimedEvidenceBatch is a process-local provider result. Its monotonic
// completion marker is deliberately private and is never serialized. The
// evidence intervals must already be projected to this marker.
type TimedEvidenceBatch struct {
	observations     []Evidence
	completedAtNanos int64
}

// NewTimedEvidenceBatch marks evidence as projected through the instant this
// function reads the suspend-aware monotonic clock. Providers should call it
// only after completing authentication and projecting their intervals through
// the same logical completion point.
func NewTimedEvidenceBatch(observations []Evidence) (TimedEvidenceBatch, error) {
	completedAtNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: no se pudo registrar el fin de la tanda: %w", ErrInvalidFreshBatch, err)
	}
	return newTimedEvidenceBatchAt(observations, completedAtNanos)
}

// Evidence returns a copy so callers cannot mutate a completed provider batch.
func (batch TimedEvidenceBatch) Evidence() []Evidence {
	return append([]Evidence(nil), batch.observations...)
}

// TimedTrustedTimeBatchProvider optionally reports the exact monotonic
// completion point to avoid counting protocol latency twice. Providers that
// implement only TrustedTimeBatchProvider are timestamped immediately after
// ObserveBatch returns and must project their intervals through that point.
type TimedTrustedTimeBatchProvider interface {
	TrustedTimeBatchProvider
	ObserveTimedBatch(ctx context.Context) (TimedEvidenceBatch, error)
}

func newTimedEvidenceBatchAt(observations []Evidence, completedAtNanos int64) (TimedEvidenceBatch, error) {
	if completedAtNanos < 0 || len(observations) == 0 {
		return TimedEvidenceBatch{}, ErrInvalidFreshBatch
	}
	copied := make([]Evidence, len(observations))
	for index, observation := range observations {
		canonical, err := observation.Canonical()
		if err != nil {
			return TimedEvidenceBatch{}, fmt.Errorf("%w: observación %d: %w", ErrInvalidFreshBatch, index, err)
		}
		copied[index] = canonical
	}
	return TimedEvidenceBatch{
		observations:     copied,
		completedAtNanos: completedAtNanos,
	}, nil
}

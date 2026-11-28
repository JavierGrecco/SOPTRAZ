package trustedtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidFreshBatch  = errors.New("lote temporal fresco inválido")
	ErrFreshBatchConsumed = errors.New("el lote temporal fresco ya fue consumido")
)

type freshBatchState struct {
	mu           sync.Mutex
	observations []Evidence
	completedAt  time.Time
	consumed     bool
}

// FreshBatch is a single-use, process-local wrapper around one freshly
// authenticated provider exchange. Its fields are intentionally unexported so
// callers cannot turn persisted historical evidence into a fresh batch.
type FreshBatch struct {
	state *freshBatchState
}

// ObserveFreshBatch obtains a new batch from the configured protocol provider.
// The completion timestamp carries Go's monotonic reading; it is used only to
// conservatively age the upper bound before policy evaluation, never as UTC.
func ObserveFreshBatch(ctx context.Context, provider TrustedTimeBatchProvider) (FreshBatch, error) {
	if ctx == nil {
		return FreshBatch{}, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidFreshBatch)
	}
	if provider == nil {
		return FreshBatch{}, fmt.Errorf("%w: falta proveedor temporal", ErrInvalidFreshBatch)
	}
	observations, err := provider.ObserveBatch(ctx)
	if err != nil {
		return FreshBatch{}, err
	}
	if err := ctx.Err(); err != nil {
		return FreshBatch{}, err
	}
	if len(observations) == 0 {
		return FreshBatch{}, ErrNoTimeEvidence
	}
	copied := append([]Evidence(nil), observations...)
	return FreshBatch{state: &freshBatchState{
		observations: copied,
		completedAt:  time.Now(),
	}}, nil
}

// Evaluate consumes this batch exactly once. It preserves the original lower
// bound and advances only the upper bound by monotonic elapsed time since the
// provider completed. This widens uncertainty conservatively; Policy rejects
// an excessively old batch using its explicit MaximumUncertainty setting.
func (batch FreshBatch) Evaluate(policy Policy, lastAccepted *AcceptedTime) (AcceptedTime, error) {
	if batch.state == nil {
		return AcceptedTime{}, ErrInvalidFreshBatch
	}
	batch.state.mu.Lock()
	if batch.state.consumed {
		batch.state.mu.Unlock()
		return AcceptedTime{}, ErrFreshBatchConsumed
	}
	batch.state.consumed = true
	observations := append([]Evidence(nil), batch.state.observations...)
	completedAt := batch.state.completedAt
	batch.state.mu.Unlock()

	if completedAt.IsZero() {
		return AcceptedTime{}, ErrInvalidFreshBatch
	}
	elapsed := time.Since(completedAt)
	if elapsed < 0 {
		return AcceptedTime{}, ErrInvalidFreshBatch
	}
	for index := range observations {
		if observations[index].Interval.Latest.IsZero() {
			return AcceptedTime{}, fmt.Errorf("%w: falta el límite superior de la observación %d", ErrInvalidFreshBatch, index)
		}
		observations[index].Interval.Latest = observations[index].Interval.Latest.Add(elapsed)
	}
	return policy.Evaluate(observations, lastAccepted)
}

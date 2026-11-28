package trustedtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidFreshBatch       = errors.New("lote temporal fresco inválido")
	ErrFreshBatchConsumed      = errors.New("el lote temporal fresco ya fue consumido")
	ErrMonotonicClockRegressed = errors.New("el reloj monotónico suspend-aware retrocedió")
)

type freshBatchState struct {
	mu               sync.Mutex
	observations     []Evidence
	completedAtNanos int64
	consumed         bool
}

// FreshBatch is a single-use, process-local wrapper around one freshly
// authenticated provider exchange. Its fields are intentionally unexported so
// callers cannot turn persisted historical evidence into a fresh batch.
type FreshBatch struct {
	state *freshBatchState
}

// ObserveFreshBatch obtains a new batch from the configured protocol provider.
// The completion timestamp comes from the platform's suspend-aware monotonic counter; it is used only to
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
	completedAtNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return FreshBatch{}, fmt.Errorf("%w: no se pudo leer el reloj monotónico que incluye suspensión: %w", ErrInvalidFreshBatch, err)
	}
	copied := append([]Evidence(nil), observations...)
	return FreshBatch{state: &freshBatchState{
		observations:     copied,
		completedAtNanos: completedAtNanos,
	}}, nil
}

// Evaluate consumes this batch exactly once. It preserves the original lower
// bound and advances only the upper bound by suspend-aware monotonic elapsed
// time since the provider completed. This widens uncertainty conservatively; Policy rejects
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
	completedAtNanos := batch.state.completedAtNanos
	batch.state.mu.Unlock()

	if completedAtNanos < 0 {
		return AcceptedTime{}, ErrInvalidFreshBatch
	}
	currentNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return AcceptedTime{}, fmt.Errorf("%w: no se pudo medir el tiempo transcurrido: %w", ErrInvalidFreshBatch, err)
	}
	if currentNanos < completedAtNanos {
		return AcceptedTime{}, ErrMonotonicClockRegressed
	}
	elapsed := time.Duration(currentNanos - completedAtNanos)
	for index := range observations {
		if observations[index].Interval.Latest.IsZero() {
			return AcceptedTime{}, fmt.Errorf("%w: falta el límite superior de la observación %d", ErrInvalidFreshBatch, index)
		}
		observations[index].Interval.Latest = observations[index].Interval.Latest.Add(elapsed)
	}
	return policy.Evaluate(observations, lastAccepted)
}

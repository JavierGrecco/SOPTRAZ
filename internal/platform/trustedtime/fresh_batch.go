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

// ObserveFreshBatch obtains a new batch and binds it to the provider's
// monotonic completion point. A timed provider supplies the exact point at
// which its intervals were projected. A legacy provider is timestamped
// immediately after ObserveBatch returns and must project through that point.
func ObserveFreshBatch(ctx context.Context, provider TrustedTimeBatchProvider) (FreshBatch, error) {
	if ctx == nil {
		return FreshBatch{}, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidFreshBatch)
	}
	if provider == nil {
		return FreshBatch{}, fmt.Errorf("%w: falta proveedor temporal", ErrInvalidFreshBatch)
	}
	startedAtNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return FreshBatch{}, fmt.Errorf("%w: no se pudo iniciar el reloj monotónico que incluye suspensión: %w", ErrInvalidFreshBatch, err)
	}

	var providerBatch TimedEvidenceBatch
	if timedProvider, ok := provider.(TimedTrustedTimeBatchProvider); ok {
		providerBatch, err = timedProvider.ObserveTimedBatch(ctx)
	} else {
		var observations []Evidence
		observations, err = provider.ObserveBatch(ctx)
		if err == nil {
			returnedAtNanos, clockErr := suspendAwareMonotonicNanos()
			if clockErr != nil {
				return FreshBatch{}, fmt.Errorf("%w: no se pudo registrar el retorno del proveedor: %w", ErrInvalidFreshBatch, clockErr)
			}
			providerBatch, err = newTimedEvidenceBatchAt(observations, returnedAtNanos)
		}
	}
	if err != nil {
		return FreshBatch{}, err
	}
	returnedAtNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return FreshBatch{}, fmt.Errorf("%w: no se pudo medir el retorno del proveedor: %w", ErrInvalidFreshBatch, err)
	}
	if err := ctx.Err(); err != nil {
		return FreshBatch{}, err
	}
	if providerBatch.completedAtNanos < startedAtNanos ||
		providerBatch.completedAtNanos > returnedAtNanos ||
		len(providerBatch.observations) == 0 {
		return FreshBatch{}, fmt.Errorf("%w: el instante de finalización del proveedor está fuera de la llamada actual", ErrInvalidFreshBatch)
	}

	return FreshBatch{state: &freshBatchState{
		observations:     append([]Evidence(nil), providerBatch.observations...),
		completedAtNanos: providerBatch.completedAtNanos,
	}}, nil
}

// Evaluate consumes this batch exactly once. Provider latency is already
// represented in the provider's intervals and is never added again. Only the
// suspend-aware monotonic elapsed time after provider completion advances the
// upper bound; Policy rejects a stale batch if its uncertainty exceeds the
// configured MaximumUncertainty.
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

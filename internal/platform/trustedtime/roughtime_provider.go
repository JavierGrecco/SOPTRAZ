package trustedtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tannerryan/roughtime/protocol"
)

const (
	MinRoughtimeWitnesses              = 3
	MaxRoughtimeWitnesses              = 8
	MaxRoughtimeEndpoints              = 4
	defaultRoughtimeExchangeTimeout    = 2 * time.Second
	defaultRoughtimeMeasurementTimeout = 45 * time.Second
	maxRoughtimeExchangeTimeout        = 10 * time.Second
	maxRoughtimeMeasurementTimeout     = 3 * time.Minute
	maxRoughtimeRadius                 = time.Minute
	defaultRoughtimeRetryInterval      = time.Second
	maxRoughtimeRetryInterval          = 24 * time.Hour
)

var (
	ErrInvalidRoughtimeConfig = errors.New("configuración Roughtime inválida")
	ErrRoughtimeExchange      = errors.New("falló el intercambio Roughtime")
	ErrRoughtimeVerification  = errors.New("respuesta Roughtime no válida")
	ErrRoughtimeRadius        = errors.New("incertidumbre Roughtime superior al límite")
	ErrRoughtimeMeasurement   = errors.New("medición Roughtime incompleta")
	ErrRoughtimeBackoffActive = errors.New("el servidor Roughtime está en espera de reintento")
)

type RoughtimeEndpoint struct {
	Transport string
	Address   string
}

type RoughtimeWitness struct {
	Source    Source
	PublicKey []byte
	Endpoints []RoughtimeEndpoint
}

type RoughtimeProviderConfig struct {
	Witnesses          []RoughtimeWitness
	ExchangeTimeout    time.Duration
	MeasurementTimeout time.Duration
	MaxRadius          time.Duration
}

type RoughtimeProvider struct {
	witnesses          []RoughtimeWitness
	exchangeTimeout    time.Duration
	measurementTimeout time.Duration
	maxRadius          time.Duration

	mu          sync.Mutex
	retryStates map[string]roughtimeRetryState
}

type roughtimeRetryState struct {
	failures uint32
	retryAt  time.Time
}

type roughtimeObservation struct {
	receivedAtNanos int64
	rtt             time.Duration
	digest          string
}

// NewRoughtimeProvider accepts only locally pinned Ed25519 roots and strict
// RFC 10049 v1. It does not infer operator identity from DNS or IP addresses.
// Keep the returned provider instance for the lifetime of the client: retry
// backoff is tracked per configured witness in memory and resets only after a
// properly signed response. Durable retry state is not yet part of this API.
func NewRoughtimeProvider(config RoughtimeProviderConfig) (*RoughtimeProvider, error) {
	if len(config.Witnesses) < MinRoughtimeWitnesses || len(config.Witnesses) > MaxRoughtimeWitnesses {
		return nil, fmt.Errorf("%w: se requieren entre %d y %d testigos", ErrInvalidRoughtimeConfig, MinRoughtimeWitnesses, MaxRoughtimeWitnesses)
	}
	if config.ExchangeTimeout <= 0 {
		config.ExchangeTimeout = defaultRoughtimeExchangeTimeout
	}
	if config.ExchangeTimeout > maxRoughtimeExchangeTimeout {
		return nil, fmt.Errorf("%w: ExchangeTimeout supera %s", ErrInvalidRoughtimeConfig, maxRoughtimeExchangeTimeout)
	}
	if config.MeasurementTimeout <= 0 {
		config.MeasurementTimeout = defaultRoughtimeMeasurementTimeout
	}
	if config.MeasurementTimeout <= config.ExchangeTimeout || config.MeasurementTimeout > maxRoughtimeMeasurementTimeout {
		return nil, fmt.Errorf("%w: MeasurementTimeout inválido", ErrInvalidRoughtimeConfig)
	}
	if config.MaxRadius <= 0 || config.MaxRadius > maxRoughtimeRadius {
		return nil, fmt.Errorf("%w: MaxRadius inválido", ErrInvalidRoughtimeConfig)
	}

	witnesses := make([]RoughtimeWitness, len(config.Witnesses))
	sourceIDs, operators, keys, anchors := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, input := range config.Witnesses {
		if err := input.Source.Validate(); err != nil {
			return nil, fmt.Errorf("%w: testigo %d: %v", ErrInvalidRoughtimeConfig, i, err)
		}
		if input.Source.Kind != SourceRoughtime || input.Source.Assurance != AssuranceAttested ||
			input.Source.OperatorID == "" || input.Source.TrustAnchorID == "" {
			return nil, fmt.Errorf("%w: identidad Roughtime incompleta para %q", ErrInvalidRoughtimeConfig, input.Source.ID)
		}
		if len(input.PublicKey) != 32 {
			return nil, fmt.Errorf("%w: raíz Ed25519 inválida", ErrInvalidRoughtimeConfig)
		}
		fingerprint := sha256.Sum256(input.PublicKey)
		if input.Source.KeyID != hex.EncodeToString(fingerprint[:]) {
			return nil, fmt.Errorf("%w: KeyID no coincide con la raíz fijada para %q", ErrInvalidRoughtimeConfig, input.Source.ID)
		}
		if sourceIDs[input.Source.ID] || operators[input.Source.OperatorID] || keys[string(input.PublicKey)] || anchors[input.Source.TrustAnchorID] {
			return nil, fmt.Errorf("%w: Source.ID, OperatorID, raíz o TrustAnchorID duplicado", ErrInvalidRoughtimeConfig)
		}
		if len(input.Endpoints) == 0 || len(input.Endpoints) > MaxRoughtimeEndpoints {
			return nil, fmt.Errorf("%w: endpoints inválidos para %q", ErrInvalidRoughtimeConfig, input.Source.ID)
		}
		endpoints := make([]RoughtimeEndpoint, len(input.Endpoints))
		seen := map[string]bool{}
		for j, endpoint := range input.Endpoints {
			normalized, err := normalizeRoughtimeEndpoint(endpoint)
			if err != nil {
				return nil, fmt.Errorf("%w: endpoint %d: %v", ErrInvalidRoughtimeConfig, j, err)
			}
			key := normalized.Transport + "://" + normalized.Address
			if seen[key] {
				return nil, fmt.Errorf("%w: endpoint duplicado", ErrInvalidRoughtimeConfig)
			}
			seen[key] = true
			endpoints[j] = normalized
		}
		witnesses[i] = RoughtimeWitness{Source: input.Source, PublicKey: append([]byte(nil), input.PublicKey...), Endpoints: endpoints}
		sourceIDs[input.Source.ID], operators[input.Source.OperatorID], keys[string(input.PublicKey)], anchors[input.Source.TrustAnchorID] = true, true, true, true
	}
	return &RoughtimeProvider{
		witnesses: witnesses, exchangeTimeout: config.ExchangeTimeout,
		measurementTimeout: config.MeasurementTimeout, maxRadius: config.MaxRadius,
		retryStates: make(map[string]roughtimeRetryState),
	}, nil
}

func normalizeRoughtimeEndpoint(endpoint RoughtimeEndpoint) (RoughtimeEndpoint, error) {
	transport := strings.ToLower(strings.TrimSpace(endpoint.Transport))
	if transport != "udp" && transport != "tcp" {
		return RoughtimeEndpoint{}, errors.New("Transport debe ser udp o tcp")
	}
	address := strings.TrimSpace(endpoint.Address)
	if address == "" || address != endpoint.Address || len(address) > 512 {
		return RoughtimeEndpoint{}, errors.New("Address inválido")
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return RoughtimeEndpoint{}, errors.New("Address debe ser host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != portText {
		return RoughtimeEndpoint{}, errors.New("puerto inválido")
	}
	normalizedHost, err := normalizeRoughtimeHost(host)
	if err != nil {
		return RoughtimeEndpoint{}, err
	}
	return RoughtimeEndpoint{Transport: transport, Address: net.JoinHostPort(normalizedHost, strconv.Itoa(port))}, nil
}

func normalizeRoughtimeHost(host string) (string, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.String(), nil
	}
	if strings.ContainsAny(host, "[]:%/\\?#@") {
		return "", errors.New("host Roughtime inválido")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || len(host) > 253 {
		return "", errors.New("host Roughtime inválido")
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("nombre DNS Roughtime inválido")
		}
		for _, char := range []byte(label) {
			if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
				return "", errors.New("nombre DNS Roughtime inválido")
			}
		}
	}
	return host, nil
}

// roughtimeEndpointAttempts adds the RFC 10049 TCP fallback immediately after
// each UDP endpoint. An explicitly configured TCP endpoint is not attempted
// twice. A signed-but-invalid reply is never hidden by trying another path.
func roughtimeEndpointAttempts(endpoints []RoughtimeEndpoint) []RoughtimeEndpoint {
	attempts := make([]RoughtimeEndpoint, 0, len(endpoints)*2)
	seen := make(map[string]struct{}, len(endpoints)*2)
	add := func(endpoint RoughtimeEndpoint) {
		key := endpoint.Transport + "://" + endpoint.Address
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		attempts = append(attempts, endpoint)
	}
	for _, endpoint := range endpoints {
		add(endpoint)
		if endpoint.Transport == "udp" {
			add(RoughtimeEndpoint{Transport: "tcp", Address: endpoint.Address})
		}
	}
	return attempts
}

// roughtimeRetryDelay follows RFC 10049 Section 5: a 1-second initial
// interval, factor 1.5, and a 24-hour cap.
func roughtimeRetryDelay(failures uint32) time.Duration {
	if failures == 0 {
		return 0
	}
	delay := defaultRoughtimeRetryInterval
	for attempt := uint32(1); attempt < failures; attempt++ {
		if delay >= maxRoughtimeRetryInterval*2/3 {
			return maxRoughtimeRetryInterval
		}
		delay += delay / 2
	}
	if delay > maxRoughtimeRetryInterval {
		return maxRoughtimeRetryInterval
	}
	return delay
}

func (provider *RoughtimeProvider) retryRemaining(sourceID string, now time.Time) (time.Duration, bool) {
	if provider == nil {
		return 0, false
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	state, exists := provider.retryStates[sourceID]
	if !exists {
		return 0, false
	}
	remaining := state.retryAt.Sub(now)
	return remaining, remaining > 0
}

func (provider *RoughtimeProvider) recordRoughtimeFailure(sourceID string) {
	if provider == nil {
		return
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.retryStates == nil {
		provider.retryStates = make(map[string]roughtimeRetryState)
	}
	state := provider.retryStates[sourceID]
	if state.failures < ^uint32(0) {
		state.failures++
	}
	state.retryAt = time.Now().Add(roughtimeRetryDelay(state.failures))
	provider.retryStates[sourceID] = state
}

func (provider *RoughtimeProvider) recordVerifiedRoughtimeResponse(sourceID string) {
	if provider == nil {
		return
	}
	provider.mu.Lock()
	delete(provider.retryStates, sourceID)
	provider.mu.Unlock()
}

// ObserveBatch runs two sequential passes in one causal chain and the same
// random witness order. It returns no partial batch on any protocol failure.
// Suspend-aware monotonic elapsed time after receipt and the measured RTT
// project the signed server interval to measurement completion. The measured
// RTT includes suspend time during the exchange; local wall time is not a
// trusted reference.
func (p *RoughtimeProvider) ObserveBatch(ctx context.Context) ([]Evidence, error) {
	batch, err := p.ObserveTimedBatch(ctx)
	if err != nil {
		return nil, err
	}
	return batch.Evidence(), nil
}

// ObserveTimedBatch returns evidence projected through its exact monotonic
// completion point. FreshBatch uses that marker to age only time spent after
// the Roughtime measurement and evidence projection have finished.
func (p *RoughtimeProvider) ObserveTimedBatch(ctx context.Context) (TimedEvidenceBatch, error) {
	if p == nil {
		return TimedEvidenceBatch{}, ErrInvalidRoughtimeConfig
	}
	if ctx == nil {
		return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
	}
	if err := ctx.Err(); err != nil {
		return TimedEvidenceBatch{}, err
	}
	measureCtx, cancel := context.WithTimeout(ctx, p.measurementTimeout)
	defer cancel()

	order, err := randomizedWitnessOrder(len(p.witnesses))
	if err != nil {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: %w", ErrRoughtimeMeasurement, err)
	}
	chain := protocol.Chain{Mode: protocol.Strict}
	samples := make([]roughtimeObservation, 0, 2*len(order))
	seenNonces := map[string]bool{}

	availableOrder := make([]int, 0, len(order))
	for _, witnessIndex := range order {
		witness := p.witnesses[witnessIndex]
		if _, blocked := p.retryRemaining(witness.Source.ID, time.Now()); blocked {
			continue
		}
		availableOrder = append(availableOrder, witnessIndex)
	}
	if len(availableOrder) < MinRoughtimeWitnesses {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: quedan %d testigos disponibles; se requieren al menos %d", ErrRoughtimeBackoffActive, len(availableOrder), MinRoughtimeWitnesses)
	}
	order = availableOrder

	for pass := 0; pass < 2; pass++ {
		for _, witnessIndex := range order {
			witness := p.witnesses[witnessIndex]
			if err := measureCtx.Err(); err != nil {
				if ctx.Err() == nil {
					p.recordRoughtimeFailure(witness.Source.ID)
				}
				return TimedEvidenceBatch{}, err
			}

			var completed protocol.ChainLink
			var sample roughtimeObservation
			ok := false
			failedEndpoints := 0
			for _, endpoint := range roughtimeEndpointAttempts(witness.Endpoints) {
				link, err := chain.NextRequest([]protocol.Version{protocol.Version1}, witness.PublicKey, rand.Reader)
				if err != nil {
					return TimedEvidenceBatch{}, fmt.Errorf("%w: %w", ErrRoughtimeMeasurement, err)
				}
				if seenNonces[string(link.Nonce)] {
					return TimedEvidenceBatch{}, ErrRoughtimeVerification
				}
				seenNonces[string(link.Nonce)] = true
				requestStartedNanos, err := suspendAwareMonotonicNanos()
				if err != nil {
					return TimedEvidenceBatch{}, fmt.Errorf("%w: leer reloj antes del intercambio: %w", ErrRoughtimeMeasurement, err)
				}
				reply, rtt, received, err := roughtimeRoundTrip(measureCtx, endpoint, link.Request, p.exchangeTimeout)
				if err != nil {
					if measureCtx.Err() != nil {
						if ctx.Err() == nil {
							p.recordRoughtimeFailure(witness.Source.ID)
						}
						return TimedEvidenceBatch{}, measureCtx.Err()
					}
					failedEndpoints++
					continue
				}
				_, radius, err := protocol.VerifyReply([]protocol.Version{protocol.Version1}, reply, witness.PublicKey, link.Nonce, link.Request)
				if err != nil {
					p.recordRoughtimeFailure(witness.Source.ID)
					if errors.Is(err, protocol.ErrDelegationWindow) {
						return TimedEvidenceBatch{}, fmt.Errorf("%w: testigo %q: %w", ErrRoughtimeVerification, witness.Source.ID, protocol.ErrDelegationWindow)
					}
					return TimedEvidenceBatch{}, fmt.Errorf("%w: testigo %q", ErrRoughtimeVerification, witness.Source.ID)
				}
				// A properly signed response resets the retry schedule, even when
				// its reported uncertainty is too wide for this local policy.
				p.recordVerifiedRoughtimeResponse(witness.Source.ID)
				if radius <= 0 || radius > p.maxRadius {
					return TimedEvidenceBatch{}, fmt.Errorf("%w: %q informa %s; máximo %s", ErrRoughtimeRadius, witness.Source.ID, radius, p.maxRadius)
				}
				if rtt < 0 || received.IsZero() {
					return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
				}
				receivedAtNanos, err := suspendAwareMonotonicNanos()
				if err != nil {
					return TimedEvidenceBatch{}, fmt.Errorf("%w: leer reloj al recibir respuesta: %w", ErrRoughtimeMeasurement, err)
				}
				if receivedAtNanos < requestStartedNanos {
					return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
				}
				measuredRTT := time.Duration(receivedAtNanos - requestStartedNanos)
				if rtt > measuredRTT {
					measuredRTT = rtt
				}
				link.Response = append([]byte(nil), reply...)
				completed = link
				sample = roughtimeObservation{receivedAtNanos: receivedAtNanos, rtt: measuredRTT, digest: digestSHA256(reply)}
				ok = true
				break
			}
			if !ok {
				p.recordRoughtimeFailure(witness.Source.ID)
				return TimedEvidenceBatch{}, fmt.Errorf("%w: testigo %q; %d transportes sin respuesta", ErrRoughtimeExchange, witness.Source.ID, failedEndpoints)
			}
			chain.Append(completed)
			samples = append(samples, sample)
		}
	}

	bounds, err := chain.VerifyBounds()
	if err != nil {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: cadena causal: %w", ErrRoughtimeVerification, err)
	}
	if len(bounds) != 2*len(order) || len(samples) != len(bounds) {
		return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
	}
	if err := measureCtx.Err(); err != nil {
		return TimedEvidenceBatch{}, err
	}

	finishedNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: leer reloj al cerrar la tanda: %w", ErrRoughtimeMeasurement, err)
	}
	evidence := make([]Evidence, 0, len(order))
	for i, witnessIndex := range order {
		index := len(order) + i
		if finishedNanos < samples[index].receivedAtNanos {
			return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
		}
		elapsed := time.Duration(finishedNanos - samples[index].receivedAtNanos)
		bound, sample := bounds[index], samples[index]
		item, err := (Evidence{
			Interval: Interval{
				Earliest: bound.Midpoint.Add(-bound.Radius).Add(elapsed),
				Latest:   bound.Midpoint.Add(bound.Radius).Add(sample.rtt).Add(elapsed),
			},
			Source:         p.witnesses[witnessIndex].Source,
			EvidenceSHA256: sample.digest,
		}).Canonical()
		if err != nil {
			return TimedEvidenceBatch{}, fmt.Errorf("%w: %v", ErrRoughtimeMeasurement, err)
		}
		evidence = append(evidence, item)
	}
	completedNanos, err := suspendAwareMonotonicNanos()
	if err != nil {
		return TimedEvidenceBatch{}, fmt.Errorf("%w: leer reloj tras proyectar evidencia: %w", ErrRoughtimeMeasurement, err)
	}
	if completedNanos < finishedNanos {
		return TimedEvidenceBatch{}, ErrRoughtimeMeasurement
	}
	// Projection and canonicalization above happen after the measurement's
	// finish sample. Advance both interval bounds to the exact batch-completion
	// marker so FreshBatch will add only time that passes after this point.
	postProjectionElapsed := time.Duration(completedNanos - finishedNanos)
	if postProjectionElapsed > 0 {
		for index := range evidence {
			evidence[index].Interval.Earliest = evidence[index].Interval.Earliest.Add(postProjectionElapsed)
			evidence[index].Interval.Latest = evidence[index].Interval.Latest.Add(postProjectionElapsed)
		}
	}
	return newTimedEvidenceBatchAt(evidence, completedNanos)
}

func roughtimeRoundTrip(ctx context.Context, endpoint RoughtimeEndpoint, request []byte, timeout time.Duration) ([]byte, time.Duration, time.Time, error) {
	exchangeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if endpoint.Transport == "udp" {
		return protocol.RoundTripUDP(exchangeCtx, endpoint.Address, request, timeout)
	}
	return protocol.RoundTripTCP(exchangeCtx, endpoint.Address, request, timeout)
}

func randomizedWitnessOrder(count int) ([]int, error) {
	if count < MinRoughtimeWitnesses {
		return nil, ErrInsufficientIndependentSources
	}
	order := make([]int, count)
	for i := range order {
		order[i] = i
	}
	for i := count - 1; i > 0; i-- {
		selected, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		j := int(selected.Int64())
		order[i], order[j] = order[j], order[i]
	}
	return order, nil
}

func digestSHA256(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

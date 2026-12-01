package sqlitetuf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
)

const (
	MaxTrustedTimeObservationsBytes = 64 * 1024
	trustedTimeStorageLayout        = "2006-01-02T15:04:05.000000000Z"
)

var (
	ErrInvalidTrustedTimeState  = errors.New("estado de tiempo confiable inválido")
	ErrCorruptTrustedTimeState  = errors.New("estado de tiempo confiable almacenado dañado")
	ErrTrustedTimeStateConflict = errors.New("el estado de tiempo confiable cambió concurrentemente")
	ErrTrustedTimeRegression    = errors.New("el high-water de tiempo confiable no puede retroceder")
)

// TrustedTimeState is the durable high-water accepted by the caller's
// configured trustedtime.Policy. Revision is a local compare-and-swap token;
// Accepted contains only the canonical interval and source provenance.
type TrustedTimeState struct {
	Revision int64
	Accepted trustedtime.AcceptedTime
}

type trustedTimeStateQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// LoadLastAcceptedTrustedTime returns nil when this repository has never
// accepted authenticated/attested time. It validates the stored digest,
// canonical JSON, source evidence structure and exact interval intersection;
// it does not re-authenticate historical protocol responses.
func (store *Store) LoadLastAcceptedTrustedTime(ctx context.Context, repositoryID string) (*TrustedTimeState, error) {
	if store == nil || store.db == nil {
		return nil, ErrInvalidTrustStore
	}
	if ctx == nil {
		return nil, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidTrustedTimeState)
	}
	if repositoryID == "" {
		return nil, fmt.Errorf("%w: ID de repositorio vacío", ErrInvalidTrustedTimeState)
	}
	var exists int
	if err := store.db.QueryRowContext(ctx, "SELECT 1 FROM repositories WHERE id = ?", repositoryID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRepositoryNotFound
	} else if err != nil {
		return nil, fmt.Errorf("%w: comprobar repositorio: %v", ErrInvalidTrustStore, err)
	}
	return loadLastAcceptedTrustedTime(ctx, store.db, repositoryID)
}

// CommitLastAcceptedTrustedTime persists a value already accepted by the
// caller's configured trustedtime.Policy. expectedRevision is the revision
// returned by LoadLastAcceptedTrustedTime, or zero when no state exists.
// The transaction rejects stale writers and any backward movement of the
// conservative upper bound. It deliberately stores no local wall-clock time.
func (store *Store) CommitLastAcceptedTrustedTime(
	ctx context.Context,
	repositoryID string,
	expectedRevision int64,
	accepted trustedtime.AcceptedTime,
) (TrustedTimeState, error) {
	if store == nil || store.db == nil {
		return TrustedTimeState{}, ErrInvalidTrustStore
	}
	if ctx == nil {
		return TrustedTimeState{}, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidTrustedTimeState)
	}
	if repositoryID == "" || expectedRevision < 0 {
		return TrustedTimeState{}, fmt.Errorf("%w: ID de repositorio o revisión esperada inválidos", ErrInvalidTrustedTimeState)
	}

	canonical, err := accepted.Canonical()
	if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: evidencia aceptada no canónica: %w", ErrInvalidTrustedTimeState, err)
	}
	observationsJSON, err := json.Marshal(canonical.Observations)
	if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: serializar procedencia temporal: %v", ErrInvalidTrustedTimeState, err)
	}
	if len(observationsJSON) < 2 || len(observationsJSON) > MaxTrustedTimeObservationsBytes {
		return TrustedTimeState{}, fmt.Errorf("%w: procedencia temporal supera %d bytes", ErrInvalidTrustedTimeState, MaxTrustedTimeObservationsBytes)
	}
	observationsDigest := sha256.Sum256(observationsJSON)
	observationsSHA256 := hex.EncodeToString(observationsDigest[:])
	earliest, err := formatTrustedTimeBound(canonical.Interval.Earliest)
	if err != nil {
		return TrustedTimeState{}, err
	}
	latest, err := formatTrustedTimeBound(canonical.Interval.Latest)
	if err != nil {
		return TrustedTimeState{}, err
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: iniciar commit temporal: %v", ErrInvalidTrustStore, err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM repositories WHERE id = ?", repositoryID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return TrustedTimeState{}, ErrRepositoryNotFound
	} else if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: comprobar repositorio de tiempo: %v", ErrInvalidTrustStore, err)
	}

	current, err := loadLastAcceptedTrustedTime(ctx, tx, repositoryID)
	if err != nil {
		return TrustedTimeState{}, err
	}
	currentRevision := int64(0)
	if current != nil {
		currentRevision = current.Revision
	}
	if currentRevision != expectedRevision {
		return TrustedTimeState{}, ErrTrustedTimeStateConflict
	}
	if current != nil && canonical.Interval.Latest.Before(current.Accepted.Interval.Latest) {
		return TrustedTimeState{}, ErrTrustedTimeRegression
	}
	if currentRevision == math.MaxInt64 {
		return TrustedTimeState{}, fmt.Errorf("%w: se agotó el contador de revisiones", ErrInvalidTrustedTimeState)
	}
	nextRevision := currentRevision + 1

	if current == nil {
		_, err = tx.ExecContext(ctx,
			"INSERT INTO trusted_time_state (repository_id, revision, interval_earliest, interval_latest, observations_json, observations_sha256) VALUES (?, ?, ?, ?, ?, ?)",
			repositoryID, nextRevision, earliest, latest, observationsJSON, observationsSHA256,
		)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx,
			"UPDATE trusted_time_state SET revision = ?, interval_earliest = ?, interval_latest = ?, observations_json = ?, observations_sha256 = ? WHERE repository_id = ? AND revision = ?",
			nextRevision, earliest, latest, observationsJSON, observationsSHA256, repositoryID, expectedRevision,
		)
		if err == nil {
			var affected int64
			affected, err = result.RowsAffected()
			if err == nil && affected != 1 {
				err = ErrTrustedTimeStateConflict
			}
		}
	}
	if err != nil {
		if errors.Is(err, ErrTrustedTimeStateConflict) {
			return TrustedTimeState{}, err
		}
		return TrustedTimeState{}, fmt.Errorf("%w: persistir high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	if err := tx.Commit(); err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: confirmar high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	return TrustedTimeState{Revision: nextRevision, Accepted: canonical}, nil
}

func loadLastAcceptedTrustedTime(
	ctx context.Context,
	queryer trustedTimeStateQueryer,
	repositoryID string,
) (*TrustedTimeState, error) {
	var revision int64
	var earliestText, latestText, observationsSHA256 string
	var observationsJSON []byte
	err := queryer.QueryRowContext(ctx,
		"SELECT revision, interval_earliest, interval_latest, observations_json, observations_sha256 FROM trusted_time_state WHERE repository_id = ?",
		repositoryID,
	).Scan(&revision, &earliestText, &latestText, &observationsJSON, &observationsSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: leer high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	if revision < 1 || len(observationsJSON) < 2 || len(observationsJSON) > MaxTrustedTimeObservationsBytes {
		return nil, ErrCorruptTrustedTimeState
	}

	earliest, err := parseTrustedTimeBound(earliestText)
	if err != nil {
		return nil, fmt.Errorf("%w: límite inferior: %v", ErrCorruptTrustedTimeState, err)
	}
	latest, err := parseTrustedTimeBound(latestText)
	if err != nil {
		return nil, fmt.Errorf("%w: límite superior: %v", ErrCorruptTrustedTimeState, err)
	}
	if latest.Before(earliest) {
		return nil, ErrCorruptTrustedTimeState
	}

	digest := sha256.Sum256(observationsJSON)
	if hex.EncodeToString(digest[:]) != observationsSHA256 {
		return nil, fmt.Errorf("%w: el digest de procedencia no coincide", ErrCorruptTrustedTimeState)
	}
	if _, err := strictjson.Decode(observationsJSON); err != nil {
		return nil, fmt.Errorf("%w: JSON de procedencia inválido", ErrCorruptTrustedTimeState)
	}

	decoder := json.NewDecoder(bytes.NewReader(observationsJSON))
	decoder.DisallowUnknownFields()
	var observations []trustedtime.Evidence
	if err := decoder.Decode(&observations); err != nil {
		return nil, fmt.Errorf("%w: decodificar procedencia: %v", ErrCorruptTrustedTimeState, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: contenido adicional en procedencia", ErrCorruptTrustedTimeState)
	}

	accepted, err := (trustedtime.AcceptedTime{
		Interval:     trustedtime.Interval{Earliest: earliest, Latest: latest},
		Observations: observations,
	}).Canonical()
	if err != nil {
		return nil, fmt.Errorf("%w: validar evidencia persistida: %v", ErrCorruptTrustedTimeState, err)
	}
	canonicalJSON, err := json.Marshal(accepted.Observations)
	if err != nil || !bytes.Equal(canonicalJSON, observationsJSON) {
		return nil, fmt.Errorf("%w: la procedencia no está en su forma canónica", ErrCorruptTrustedTimeState)
	}
	return &TrustedTimeState{Revision: revision, Accepted: accepted}, nil
}

func formatTrustedTimeBound(value time.Time) (string, error) {
	canonical := value.UTC().Round(0)
	if canonical.IsZero() || canonical.Year() < 1 || canonical.Year() > 9999 {
		return "", fmt.Errorf("%w: límite temporal fuera del rango persistible", ErrInvalidTrustedTimeState)
	}
	return canonical.Format(trustedTimeStorageLayout), nil
}

func parseTrustedTimeBound(value string) (time.Time, error) {
	if len(value) != 30 {
		return time.Time{}, fmt.Errorf("formato temporal no canónico")
	}
	parsed, err := time.Parse(trustedTimeStorageLayout, value)
	if err != nil || parsed.Year() < 1 || parsed.Format(trustedTimeStorageLayout) != value {
		return time.Time{}, fmt.Errorf("formato temporal no canónico")
	}
	return parsed.UTC().Round(0), nil
}

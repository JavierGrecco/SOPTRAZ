// Package sqlitetuf stores the durable local trust state for authenticated TUF
// repositories. Cryptographic verification remains the responsibility of the
// catalog and trusted-time provider layers.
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
)

const (
	maxTrustedTimeObservationsBytes = 64 * 1024
	trustedTimeStorageTimeLayout   = "2006-01-02T15:04:05.000000000Z"
)

var (
	ErrTrustedTimeStateInvalid = errors.New("estado de tiempo confiable inválido")
	ErrTrustedTimeConflict     = errors.New("el estado de tiempo confiable cambió concurrentemente")
	ErrTrustedTimeRegression   = errors.New("el límite superior del tiempo confiable no puede retroceder")
)

// TrustedTimeState is the durable anti-rollback floor for one repository.
// Accepted contains historical evidence and provenance; it is not fresh
// evidence and must never be re-authorized as a new provider observation.
type TrustedTimeState struct {
	Revision int64
	Accepted trustedtime.AcceptedTime
}

type trustedTimeQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type encodedTrustedTimeState struct {
	earliest     string
	latest       string
	observations []byte
	digest       string
}

func encodeTrustedTimeState(accepted trustedtime.AcceptedTime) (encodedTrustedTimeState, error) {
	canonical, err := accepted.Canonical()
	if err != nil {
		return encodedTrustedTimeState{}, fmt.Errorf("%w: %w", ErrTrustedTimeStateInvalid, err)
	}

	earliest, err := formatTrustedTimeBound(canonical.Interval.Earliest)
	if err != nil {
		return encodedTrustedTimeState{}, err
	}
	latest, err := formatTrustedTimeBound(canonical.Interval.Latest)
	if err != nil {
		return encodedTrustedTimeState{}, err
	}

	observations, err := json.Marshal(canonical.Observations)
	if err != nil {
		return encodedTrustedTimeState{}, fmt.Errorf("%w: serializar procedencia: %v", ErrTrustedTimeStateInvalid, err)
	}
	if len(observations) < 2 || len(observations) > maxTrustedTimeObservationsBytes {
		return encodedTrustedTimeState{}, fmt.Errorf("%w: tamaño de procedencia fuera de límite", ErrTrustedTimeStateInvalid)
	}
	digest := sha256.Sum256(observations)

	return encodedTrustedTimeState{
		earliest:     earliest,
		latest:       latest,
		observations: observations,
		digest:       hex.EncodeToString(digest[:]),
	}, nil
}

func formatTrustedTimeBound(value time.Time) (string, error) {
	value = value.UTC().Round(0)
	if value.IsZero() || value.Year() < 0 || value.Year() > 9999 {
		return "", fmt.Errorf("%w: límite temporal fuera del rango UTC admitido", ErrTrustedTimeStateInvalid)
	}
	formatted := value.Format(trustedTimeStorageTimeLayout)
	if len(formatted) != 30 {
		return "", fmt.Errorf("%w: no se pudo normalizar el límite temporal", ErrTrustedTimeStateInvalid)
	}
	return formatted, nil
}

func parseTrustedTimeBound(value string) (time.Time, error) {
	if len(value) != 30 {
		return time.Time{}, fmt.Errorf("%w: límite temporal persistido mal formado", ErrCorruptTrustStore)
	}
	parsed, err := time.Parse(trustedTimeStorageTimeLayout, value)
	if err != nil || parsed.Format(trustedTimeStorageTimeLayout) != value {
		return time.Time{}, fmt.Errorf("%w: límite temporal persistido mal formado", ErrCorruptTrustStore)
	}
	return parsed.UTC().Round(0), nil
}

func decodeTrustedTimeState(revision int64, earliestText, latestText string, observations, digest []byte) (TrustedTimeState, error) {
	if revision < 1 || len(observations) < 2 || len(observations) > maxTrustedTimeObservationsBytes {
		return TrustedTimeState{}, ErrCorruptTrustStore
	}
	if len(digest) != sha256.Size*2 {
		return TrustedTimeState{}, ErrCorruptTrustStore
	}
	decodedDigest, err := hex.DecodeString(string(digest))
	if err != nil || hex.EncodeToString(decodedDigest) != string(digest) {
		return TrustedTimeState{}, ErrCorruptTrustStore
	}
	actualDigest := sha256.Sum256(observations)
	if !bytes.Equal(decodedDigest, actualDigest[:]) {
		return TrustedTimeState{}, fmt.Errorf("%w: digest de evidencia temporal incorrecto", ErrCorruptTrustStore)
	}

	earliest, err := parseTrustedTimeBound(earliestText)
	if err != nil {
		return TrustedTimeState{}, err
	}
	latest, err := parseTrustedTimeBound(latestText)
	if err != nil {
		return TrustedTimeState{}, err
	}

	decoder := json.NewDecoder(bytes.NewReader(observations))
	decoder.DisallowUnknownFields()
	var evidence []trustedtime.Evidence
	if err := decoder.Decode(&evidence); err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: procedencia temporal inválida", ErrCorruptTrustStore)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return TrustedTimeState{}, fmt.Errorf("%w: datos adicionales en procedencia temporal", ErrCorruptTrustStore)
	}

	accepted := trustedtime.AcceptedTime{
		Interval: trustedtime.Interval{Earliest: earliest, Latest: latest},
		Observations: evidence,
	}
	canonical, err := accepted.Canonical()
	if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: evidencia temporal persistida inválida", ErrCorruptTrustStore)
	}
	canonicalJSON, err := json.Marshal(canonical.Observations)
	if err != nil || !bytes.Equal(canonicalJSON, observations) {
		return TrustedTimeState{}, fmt.Errorf("%w: procedencia temporal no canónica", ErrCorruptTrustStore)
	}
	return TrustedTimeState{Revision: revision, Accepted: canonical}, nil
}

func loadLastAcceptedTrustedTime(ctx context.Context, queryer trustedTimeQueryer, repositoryID string) (*TrustedTimeState, error) {
	var revision int64
	var earliest, latest string
	var observations, digest []byte
	err := queryer.QueryRowContext(ctx,
		"SELECT revision, interval_earliest, interval_latest, observations_json, observations_sha256 "+
			"FROM trusted_time_state WHERE repository_id = ?",
		repositoryID,
	).Scan(&revision, &earliest, &latest, &observations, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: leer high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	state, err := decodeTrustedTimeState(revision, earliest, latest, observations, digest)
	if err != nil {
		return nil, err
	}
	return &state, nil
}

// LoadLastAcceptedTrustedTime returns the historical anti-rollback floor.
// It performs no network access and does not make cached evidence fresh.
func (store *Store) LoadLastAcceptedTrustedTime(ctx context.Context, repositoryID string) (*TrustedTimeState, error) {
	if store == nil || store.db == nil {
		return nil, ErrInvalidTrustStore
	}
	if ctx == nil {
		return nil, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidTrustStore)
	}
	if repositoryID == "" {
		return nil, ErrInvalidRepository
	}

	tx, err := store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("%w: iniciar lectura del tiempo confiable: %v", ErrInvalidTrustStore, err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM repositories WHERE id = ?", repositoryID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRepositoryNotFound
	} else if err != nil {
		return nil, fmt.Errorf("%w: comprobar repositorio: %v", ErrInvalidTrustStore, err)
	}
	state, err := loadLastAcceptedTrustedTime(ctx, tx, repositoryID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("%w: confirmar lectura del tiempo confiable: %v", ErrInvalidTrustStore, err)
	}
	return state, nil
}

// CommitTrustedTime atomically advances the repository's accepted-time
// high-water mark. The caller must obtain fresh, protocol-authenticated
// observations and apply trustedtime.Policy before calling this method.
// expectedRevision is zero when no state exists, otherwise it must equal the
// currently persisted revision.
func (store *Store) CommitTrustedTime(
	ctx context.Context,
	repositoryID string,
	expectedRevision int64,
	accepted trustedtime.AcceptedTime,
) (TrustedTimeState, error) {
	if store == nil || store.db == nil {
		return TrustedTimeState{}, ErrInvalidTrustStore
	}
	if ctx == nil {
		return TrustedTimeState{}, fmt.Errorf("%w: el contexto no puede ser nil", ErrInvalidTrustStore)
	}
	if repositoryID == "" {
		return TrustedTimeState{}, ErrInvalidRepository
	}
	if expectedRevision < 0 || expectedRevision == math.MaxInt64 {
		return TrustedTimeState{}, ErrTrustedTimeStateInvalid
	}
	encoded, err := encodeTrustedTimeState(accepted)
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
		return TrustedTimeState{}, fmt.Errorf("%w: comprobar repositorio: %v", ErrInvalidTrustStore, err)
	}

	previous, err := loadLastAcceptedTrustedTime(ctx, tx, repositoryID)
	if err != nil {
		return TrustedTimeState{}, err
	}
	currentRevision := int64(0)
	if previous != nil {
		currentRevision = previous.Revision
		if accepted.Interval.Latest.Before(previous.Accepted.Interval.Latest) {
			return TrustedTimeState{}, ErrTrustedTimeRegression
		}
	}
	if currentRevision != expectedRevision {
		return TrustedTimeState{}, ErrTrustedTimeConflict
	}

	nextRevision := currentRevision + 1
	if previous == nil {
		_, err = tx.ExecContext(ctx,
			"INSERT INTO trusted_time_state "+
				"(repository_id, revision, interval_earliest, interval_latest, observations_json, observations_sha256) "+
				"VALUES (?, ?, ?, ?, ?, ?)",
			repositoryID, nextRevision, encoded.earliest, encoded.latest, encoded.observations, encoded.digest,
		)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx,
			"UPDATE trusted_time_state SET revision = ?, interval_earliest = ?, interval_latest = ?, "+
				"observations_json = ?, observations_sha256 = ? WHERE repository_id = ? AND revision = ?",
			nextRevision, encoded.earliest, encoded.latest, encoded.observations, encoded.digest,
			repositoryID, currentRevision,
		)
		if err == nil {
			var affected int64
			affected, err = result.RowsAffected()
			if err == nil && affected != 1 {
				err = ErrTrustedTimeConflict
			}
		}
	}
	if err != nil {
		if errors.Is(err, ErrTrustedTimeConflict) {
			return TrustedTimeState{}, err
		}
		return TrustedTimeState{}, fmt.Errorf("%w: persistir high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	if err := tx.Commit(); err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: confirmar high-water temporal: %v", ErrInvalidTrustStore, err)
	}
	canonical, err := accepted.Canonical()
	if err != nil {
		return TrustedTimeState{}, fmt.Errorf("%w: normalizar resultado temporal: %v", ErrInvalidTrustStore, err)
	}
	return TrustedTimeState{Revision: nextRevision, Accepted: canonical}, nil
}

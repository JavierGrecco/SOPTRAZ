package catalog

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"sort"
	"sync"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/strictjson"
	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"
)

const (
	MaxTimestampMetadataBytes  int64 = 16_384
	MaxSnapshotMetadataBytes   int64 = 2_000_000
	MaxTargetsMetadataBytes    int64 = 5_000_000
	MaxTargetBytes             int64 = 512 << 20
	MaxArtifactDescriptorBytes int64 = 1 << 20
)

var (
	ErrMetadataSequence         = errors.New("secuencia de metadata TUF inválida")
	ErrInvalidTimestamp         = errors.New("metadata timestamp TUF inválida")
	ErrInvalidSnapshot          = errors.New("metadata snapshot TUF inválida")
	ErrInvalidTargets           = errors.New("metadata targets TUF inválida")
	ErrInvalidTarget            = errors.New("target TUF inválido")
	ErrTargetNotFound           = errors.New("target TUF no encontrado")
	ErrInvalidTargetDescriptor  = errors.New("descriptor artifact v1 inválido en metadata TUF")
	ErrTargetDescriptorMismatch = errors.New("descriptor artifact v1 no coincide con el target TUF")
	ErrTargetHashMismatch       = errors.New("los bytes del target no coinciden con todos los hashes TUF firmados")
)

type metadataPhase uint8

const (
	phaseRoot metadataPhase = iota
	phaseTimestamp
	phaseSnapshot
	phaseTargets
)

// MetadataSession validates a single ordered TUF refresh. Any failed step
// poisons the session so partially updated TrustedMetadata cannot be reused.
type MetadataSession struct {
	mu      sync.Mutex
	trusted *trustedmetadata.TrustedMetadata
	phase   metadataPhase
	failure error
}

// verifiedTargetHash preserves each digest authenticated by TUF. Artifact v1
// currently requires SHA-256, while TUF may additionally require SHA-512.
type verifiedTargetHash struct {
	algorithm string
	digest    []byte
}

// VerifiedTarget exposes the artifact v1 binding while retaining the complete
// signed TUF hash set privately for byte-stream verification during materialization.
type VerifiedTarget struct {
	Path   string
	Length int64
	SHA256 string
	hashes []verifiedTargetHash
}

// verifiedTargetFromMetadata validates and detaches every target hash supported
// by go-tuf v2.5.0. Unknown algorithms are rejected rather than silently ignored.
func verifiedTargetFromMetadata(targetPath string, target *metadata.TargetFiles) (VerifiedTarget, error) {
	if target == nil {
		return VerifiedTarget{}, ErrTargetNotFound
	}
	if target.Length <= 0 || target.Length > MaxTargetBytes {
		return VerifiedTarget{}, fmt.Errorf("%w: longitud fuera del límite", ErrInvalidTarget)
	}
	if len(target.Hashes) == 0 {
		return VerifiedTarget{}, fmt.Errorf("%w: no se declararon hashes TUF", ErrInvalidTarget)
	}

	algorithms := make([]string, 0, len(target.Hashes))
	for algorithm := range target.Hashes {
		algorithms = append(algorithms, algorithm)
	}
	sort.Strings(algorithms)

	verified := VerifiedTarget{Path: targetPath, Length: target.Length}
	for _, algorithm := range algorithms {
		digest := target.Hashes[algorithm]
		var expectedLength int
		switch algorithm {
		case "sha256":
			expectedLength = sha256.Size
		case "sha512":
			expectedLength = sha512.Size
		default:
			return VerifiedTarget{}, fmt.Errorf("%w: algoritmo hash TUF no soportado %q", ErrInvalidTarget, algorithm)
		}
		if len(digest) != expectedLength {
			return VerifiedTarget{}, fmt.Errorf("%w: digest %s tiene longitud %d, se esperaba %d", ErrInvalidTarget, algorithm, len(digest), expectedLength)
		}
		verified.hashes = append(verified.hashes, verifiedTargetHash{
			algorithm: algorithm,
			digest:    append([]byte(nil), digest...),
		})
		if algorithm == "sha256" {
			verified.SHA256 = hex.EncodeToString(digest)
		}
	}
	if verified.SHA256 == "" {
		return VerifiedTarget{}, fmt.Errorf("%w: se requiere SHA-256 para el descriptor artifact v1", ErrInvalidTarget)
	}
	return verified, nil
}

func (target VerifiedTarget) contentHashes() []artifact.ContentHash {
	hashes := make([]artifact.ContentHash, len(target.hashes))
	for index, expected := range target.hashes {
		hashes[index] = artifact.ContentHash{
			Algorithm: expected.algorithm,
			Digest:    append([]byte(nil), expected.digest...),
		}
	}
	return hashes
}

// verifiedTargetReader computes every signed digest over the exact stream that
// is handed to the private materializer. It reports a mismatch before the
// materializer can publish the completed staging file.
type verifiedTargetReader struct {
	source    io.Reader
	length    int64
	hashes    []verifiedTargetHash
	hashers   []hash.Hash
	read      int64
	finalized bool
}

func newVerifiedTargetReader(source io.Reader, target VerifiedTarget) (io.Reader, error) {
	if source == nil || target.Length <= 0 || len(target.hashes) == 0 {
		return nil, ErrInvalidTarget
	}
	reader := &verifiedTargetReader{
		source:  source,
		length:  target.Length,
		hashes:  make([]verifiedTargetHash, len(target.hashes)),
		hashers: make([]hash.Hash, len(target.hashes)),
	}
	seen := make(map[string]struct{}, len(target.hashes))
	sha256Value := ""
	for index, expected := range target.hashes {
		if _, exists := seen[expected.algorithm]; exists {
			return nil, ErrInvalidTarget
		}
		seen[expected.algorithm] = struct{}{}
		reader.hashes[index] = verifiedTargetHash{
			algorithm: expected.algorithm,
			digest:    append([]byte(nil), expected.digest...),
		}
		switch expected.algorithm {
		case "sha256":
			if len(expected.digest) != sha256.Size {
				return nil, ErrInvalidTarget
			}
			reader.hashers[index] = sha256.New()
			sha256Value = hex.EncodeToString(expected.digest)
		case "sha512":
			if len(expected.digest) != sha512.Size {
				return nil, ErrInvalidTarget
			}
			reader.hashers[index] = sha512.New()
		default:
			return nil, ErrInvalidTarget
		}
	}
	if sha256Value == "" || sha256Value != target.SHA256 {
		return nil, ErrInvalidTarget
	}
	return reader, nil
}

func (reader *verifiedTargetReader) Read(buffer []byte) (int, error) {
	if reader == nil || reader.source == nil {
		return 0, ErrInvalidTarget
	}
	if reader.finalized {
		return 0, io.EOF
	}
	count, readErr := reader.source.Read(buffer)
	if count < 0 || count > len(buffer) {
		reader.finalized = true
		return 0, ErrInvalidTarget
	}
	if count > 0 {
		reader.read += int64(count)
		if reader.read > reader.length {
			reader.finalized = true
			return count, ErrTargetHashMismatch
		}
		for _, hasher := range reader.hashers {
			if _, err := hasher.Write(buffer[:count]); err != nil {
				reader.finalized = true
				return count, err
			}
		}
	}
	if readErr == io.EOF {
		reader.finalized = true
		if reader.read != reader.length {
			return count, ErrTargetHashMismatch
		}
		for index, expected := range reader.hashes {
			if !hmac.Equal(reader.hashers[index].Sum(nil), expected.digest) {
				return count, ErrTargetHashMismatch
			}
		}
	}
	return count, readErr
}

func (session *MetadataSession) UpdateTimestamp(raw []byte) error {
	return session.apply(phaseRoot, phaseTimestamp, raw, MaxTimestampMetadataBytes, ErrInvalidTimestamp, func() error {
		_, err := session.trusted.UpdateTimestamp(raw)
		return err
	})
}

func (session *MetadataSession) UpdateSnapshot(raw []byte) error {
	return session.apply(phaseTimestamp, phaseSnapshot, raw, MaxSnapshotMetadataBytes, ErrInvalidSnapshot, func() error {
		_, err := session.trusted.UpdateSnapshot(raw, false)
		return err
	})
}

func (session *MetadataSession) UpdateTargets(raw []byte) error {
	return session.apply(phaseSnapshot, phaseTargets, raw, MaxTargetsMetadataBytes, ErrInvalidTargets, func() error {
		_, err := session.trusted.UpdateTargets(raw)
		return err
	})
}

func (session *MetadataSession) apply(
	expected metadataPhase,
	next metadataPhase,
	raw []byte,
	maxBytes int64,
	failureKind error,
	update func() error,
) error {
	if session == nil {
		return fmt.Errorf("%w: sesión no inicializada", ErrMetadataSequence)
	}
	session.mu.Lock()
	defer session.mu.Unlock()

	if session.failure != nil {
		return session.failure
	}
	if session.trusted == nil || session.phase != expected {
		session.failure = fmt.Errorf("%w: fase actual %d, requerida %d", ErrMetadataSequence, session.phase, expected)
		return session.failure
	}
	if len(raw) == 0 || int64(len(raw)) > maxBytes {
		session.failure = fmt.Errorf("%w: tamaño del documento fuera del límite de %d bytes", failureKind, maxBytes)
		return session.failure
	}
	if err := update(); err != nil {
		session.failure = fmt.Errorf("%w: %v", failureKind, err)
		return session.failure
	}
	session.phase = next
	return nil
}

// decodeArtifactDescriptor applies SOPTRAZ's strict JSON policy before
// decoding the exact artifact v1 contract embedded in TUF target custom metadata.
func decodeArtifactDescriptor(raw json.RawMessage) (artifact.Descriptor, error) {
	var descriptor artifact.Descriptor
	if len(raw) == 0 || int64(len(raw)) > MaxArtifactDescriptorBytes {
		return descriptor, fmt.Errorf("%w: custom ausente o fuera del límite de %d bytes", ErrInvalidTargetDescriptor, MaxArtifactDescriptorBytes)
	}
	if _, err := strictjson.Decode(raw); err != nil {
		return descriptor, fmt.Errorf("%w: JSON estricto: %v", ErrInvalidTargetDescriptor, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&descriptor); err != nil {
		return artifact.Descriptor{}, fmt.Errorf("%w: %v", ErrInvalidTargetDescriptor, err)
	}
	if err := descriptor.Validate(); err != nil {
		return artifact.Descriptor{}, fmt.Errorf("%w: %v", ErrInvalidTargetDescriptor, err)
	}
	return descriptor, nil
}

// targetLocked retrieves a target while the caller holds session.mu.
func (session *MetadataSession) targetLocked(targetPath string) (VerifiedTarget, *metadata.TargetFiles, error) {
	if session.failure != nil {
		return VerifiedTarget{}, nil, session.failure
	}
	if session.trusted == nil || session.phase != phaseTargets {
		return VerifiedTarget{}, nil, fmt.Errorf("%w: targets no fue autenticado", ErrMetadataSequence)
	}
	if err := artifact.ValidateRelativePath(targetPath); err != nil {
		return VerifiedTarget{}, nil, fmt.Errorf("%w: %v", ErrInvalidTarget, err)
	}

	topTargets := session.trusted.Targets[metadata.TARGETS]
	if topTargets == nil {
		return VerifiedTarget{}, nil, fmt.Errorf("%w: rol targets ausente", ErrMetadataSequence)
	}
	target := topTargets.Signed.Targets[targetPath]
	if target == nil {
		return VerifiedTarget{}, nil, ErrTargetNotFound
	}
	verified, err := verifiedTargetFromMetadata(targetPath, target)
	if err != nil {
		return VerifiedTarget{}, nil, err
	}
	return verified, target, nil
}

// Target returns an artifact entry only after timestamp, snapshot and top-level
// targets metadata have passed go-tuf verification. It does not by itself prove
// that the complete artifact v1 descriptor is bound to that target; use
// VerifyDescriptor before resolving or considering the artifact installable.
func (session *MetadataSession) Target(targetPath string) (VerifiedTarget, error) {
	if session == nil {
		return VerifiedTarget{}, fmt.Errorf("%w: sesión no inicializada", ErrMetadataSequence)
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	verified, _, err := session.targetLocked(targetPath)
	return verified, err
}

// VerifyDescriptor requires the TUF-signed target custom metadata to contain
// the exact artifact v1 descriptor. TUF's signed target length and SHA-256 must
// also match the descriptor. This binds version, platform, architecture,
// license, provenance, path, size and digest to the authenticated target.
func verifySignedArtifactTarget(targetPath string, target *metadata.TargetFiles, descriptor artifact.Descriptor) (VerifiedTarget, error) {
	if err := descriptor.Validate(); err != nil {
		return VerifiedTarget{}, fmt.Errorf("%w: %v", ErrInvalidTargetDescriptor, err)
	}
	if err := artifact.ValidateRelativePath(targetPath); err != nil {
		return VerifiedTarget{}, fmt.Errorf("%w: %v", ErrInvalidTarget, err)
	}
	if target == nil {
		return VerifiedTarget{}, ErrTargetNotFound
	}
	verified, err := verifiedTargetFromMetadata(targetPath, target)
	if err != nil {
		return VerifiedTarget{}, err
	}
	if target.Custom == nil {
		return VerifiedTarget{}, fmt.Errorf("%w: el target no publica custom artifact v1", ErrInvalidTargetDescriptor)
	}
	signedDescriptor, err := decodeArtifactDescriptor(*target.Custom)
	if err != nil {
		return VerifiedTarget{}, err
	}
	if signedDescriptor != descriptor || verified.Length != descriptor.SizeBytes || verified.SHA256 != descriptor.SHA256 {
		return VerifiedTarget{}, ErrTargetDescriptorMismatch
	}
	return verified, nil
}

// VerifyDescriptor verifies the top-level target and binds its complete artifact
// descriptor to the TUF-signed custom metadata.
func (session *MetadataSession) VerifyDescriptor(descriptor artifact.Descriptor) (VerifiedTarget, error) {
	if session == nil {
		return VerifiedTarget{}, fmt.Errorf("%w: sesión no inicializada", ErrMetadataSequence)
	}

	session.mu.Lock()
	defer session.mu.Unlock()
	_, target, err := session.targetLocked(descriptor.RelativePath)
	if err != nil {
		return VerifiedTarget{}, err
	}
	return verifySignedArtifactTarget(descriptor.RelativePath, target, descriptor)
}

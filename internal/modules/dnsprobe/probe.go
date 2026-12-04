// Package dnsprobe provides an explicit, bounded DNS lookup diagnostic.
package dnsprobe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	SchemaVersion        = "1.0.0"
	MinTimeout           = 500 * time.Millisecond
	MaxTimeout           = 10 * time.Second
	DefaultTimeout       = 3 * time.Second
	MaxResolvedAddresses = 8
)

const (
	DNSResolved = "resolved"
	DNSFailed   = "failed"
)

var (
	ErrInvalidName    = errors.New("invalid DNS name")
	ErrInvalidTimeout = fmt.Errorf("timeout must be between %s and %s", MinTimeout, MaxTimeout)
)

// Result is a privacy-conscious result of one explicit lookup through the
// operating system's configured resolver.
type Result struct {
	SchemaVersion      string    `json:"schema_version"`
	GeneratedAt        time.Time `json:"generated_at"`
	Name               string    `json:"name"`
	DNSStatus          string    `json:"dns_status"`
	DNSDurationMS      float64   `json:"dns_duration_ms"`
	ResolvedAddresses  []string  `json:"resolved_addresses"`
	AddressesTruncated bool      `json:"addresses_truncated"`
	ErrorCode          string    `json:"error_code,omitempty"`
	TimeoutMS          int64     `json:"timeout_ms"`
	ActiveNetworkTest  bool      `json:"active_network_test"`
	MutationsApplied   bool      `json:"mutations_applied"`
	ScopeNote          string    `json:"scope_note"`
	PrivacyNotice      string    `json:"privacy_notice"`
}

// IPResolver is injectable so tests never need Internet or host DNS access.
type IPResolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

// Probe performs one logical LookupIPAddr operation through the configured
// resolver. The operating system resolver may itself issue A/AAAA requests,
// use search domains, or retry according to its own policy.
func Probe(ctx context.Context, name string, timeout time.Duration, resolver IPResolver) (Result, error) {
	if err := ValidateName(name); err != nil {
		return Result{}, err
	}
	if timeout < MinTimeout || timeout > MaxTimeout {
		return Result{}, ErrInvalidTimeout
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}

	started := time.Now()
	result := Result{
		SchemaVersion:     SchemaVersion,
		GeneratedAt:       started.UTC(),
		Name:              name,
		DNSStatus:         DNSFailed,
		ResolvedAddresses: []string{},
		TimeoutMS:         timeout.Milliseconds(),
		ActiveNetworkTest: true,
		MutationsApplied:  false,
		ScopeNote:         "Prueba activa solicitada por el técnico: realiza una consulta lógica al resolver configurado en el sistema y devuelve registros de dirección disponibles. El sistema operativo puede emitir varias consultas DNS, aplicar dominios de búsqueda o reintentos propios. No cambia la configuración.",
		PrivacyNotice:     "El nombre consultado y las direcciones devueltas se incluyen porque fueron solicitados para esta prueba. Revisar el resultado antes de compartirlo.",
	}

	probeContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dnsStarted := time.Now()
	addresses, lookupErr := resolver.LookupIPAddr(probeContext, name)
	result.DNSDurationMS = elapsedMilliseconds(dnsStarted)
	if lookupErr != nil {
		result.ErrorCode = classifyDNSError(probeContext, lookupErr)
		return result, nil
	}
	for _, address := range addresses {
		if address.IP == nil || address.IP.To16() == nil {
			continue
		}
		value := address.IP.String()
		if address.Zone != "" {
			value += "%" + address.Zone
		}
		if len(result.ResolvedAddresses) < MaxResolvedAddresses {
			result.ResolvedAddresses = append(result.ResolvedAddresses, value)
		} else {
			result.AddressesTruncated = true
		}
	}
	if len(result.ResolvedAddresses) == 0 {
		result.ErrorCode = "dns_no_addresses"
		return result, nil
	}
	result.DNSStatus = DNSResolved
	return result, nil
}

// ValidateName rejects IP literals and malformed DNS host names before any
// resolver is called. Internationalized names must be supplied in IDNA ASCII
// form (punycode); single-label local names and a final root dot are accepted.
func ValidateName(name string) error {
	if name == "" || name != strings.TrimSpace(name) || len(name) > 254 ||
		strings.ContainsAny(name, "\r\n\t /\\:@[]%") || net.ParseIP(name) != nil {
		return ErrInvalidName
	}
	value := strings.TrimSuffix(name, ".")
	if value == "" || len(value) > 253 {
		return ErrInvalidName
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ErrInvalidName
		}
		for _, character := range label {
			if (character >= 'a' && character <= 'z') ||
				(character >= 'A' && character <= 'Z') ||
				(character >= '0' && character <= '9') ||
				character == '-' {
				continue
			}
			return ErrInvalidName
		}
	}
	return nil
}

func classifyDNSError(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "dns_timeout"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled"
	}
	var dnsError *net.DNSError
	if errors.As(err, &dnsError) && dnsError.IsNotFound {
		return "dns_name_not_found"
	}
	if errors.As(err, &dnsError) && dnsError.IsTemporary {
		return "dns_temporary_failure"
	}
	if timeoutError, ok := err.(net.Error); ok && timeoutError.Timeout() {
		return "dns_timeout"
	}
	return "dns_lookup_failed"
}

func elapsedMilliseconds(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

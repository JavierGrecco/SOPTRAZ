// Package networkprobe provides a bounded, user-directed TCP connectivity check.
package networkprobe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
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
	DNSNotRequired = "not_required"
	DNSResolved    = "resolved"
	DNSFailed      = "failed"

	TCPConnected    = "connected"
	TCPFailed       = "failed"
	TCPNotAttempted = "not_attempted"
)

var (
	ErrInvalidTarget  = errors.New("destino inválido: se requiere host:puerto")
	ErrInvalidTimeout = fmt.Errorf("tiempo límite fuera de rango: debe estar entre %s y %s", MinTimeout, MaxTimeout)
)

type Result struct {
	SchemaVersion      string    `json:"schema_version"`
	GeneratedAt        time.Time `json:"generated_at"`
	Target             string    `json:"target"`
	Host               string    `json:"host"`
	Port               uint16    `json:"port"`
	DNSStatus          string    `json:"dns_status"`
	DNSDurationMS      float64   `json:"dns_duration_ms,omitempty"`
	ResolvedAddresses  []string  `json:"resolved_addresses"`
	AddressesTruncated bool      `json:"addresses_truncated"`
	TCPStatus          string    `json:"tcp_status"`
	AttemptCount       int       `json:"attempt_count"`
	ConnectedAddress   string    `json:"connected_address,omitempty"`
	TCPDurationMS      float64   `json:"tcp_duration_ms,omitempty"`
	ErrorStage         string    `json:"error_stage,omitempty"`
	ErrorCode          string    `json:"error_code,omitempty"`
	TimeoutMS          int64     `json:"timeout_ms"`
	ActiveNetworkTest  bool      `json:"active_network_test"`
	ScopeNote          string    `json:"scope_note"`
	PrivacyNotice      string    `json:"privacy_notice"`
}

type IPResolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

type TCPDialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}

// Probe resolves a hostname when necessary and performs exactly one TCP
// connection attempt against the first returned address. It never scans ports,
// retries, changes network configuration, or sends application-layer data.
func Probe(ctx context.Context, target string, timeout time.Duration, resolver IPResolver, dialer TCPDialer) (Result, error) {
	host, port, portNumber, err := parseTarget(target)
	if err != nil {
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
	if dialer == nil {
		dialer = &net.Dialer{}
	}

	started := time.Now()
	result := Result{
		SchemaVersion:     SchemaVersion,
		GeneratedAt:       started.UTC(),
		Target:            target,
		Host:              host,
		Port:              portNumber,
		DNSStatus:         DNSNotRequired,
		ResolvedAddresses: []string{},
		TCPStatus:         TCPNotAttempted,
		TimeoutMS:         timeout.Milliseconds(),
		ActiveNetworkTest: true,
		ScopeNote:         "Prueba activa solicitada por el técnico: una resolución DNS como máximo y un único intento de conexión TCP al primer destino resuelto. No escanea puertos, no reintenta, no envía datos de aplicación y no modifica la configuración.",
		PrivacyNotice:     "El destino y las direcciones resueltas se incluyen porque fueron solicitados para esta prueba. Revisar el resultado antes de compartirlo.",
	}

	probeContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialHost := host
	if ip := net.ParseIP(strings.Split(host, "%")[0]); ip == nil {
		result.DNSStatus = DNSResolved
		dnsStarted := time.Now()
		addresses, lookupErr := resolver.LookupIPAddr(probeContext, host)
		result.DNSDurationMS = elapsedMilliseconds(dnsStarted)
		if lookupErr != nil {
			result.DNSStatus = DNSFailed
			result.ErrorStage = "dns"
			result.ErrorCode = classifyDNSError(probeContext, lookupErr)
			return result, nil
		}
		if len(addresses) == 0 {
			result.DNSStatus = DNSFailed
			result.ErrorStage = "dns"
			result.ErrorCode = "dns_no_addresses"
			return result, nil
		}
		for _, address := range addresses {
			if address.IP == nil {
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
			result.DNSStatus = DNSFailed
			result.ErrorStage = "dns"
			result.ErrorCode = "dns_no_valid_addresses"
			return result, nil
		}
		dialHost = result.ResolvedAddresses[0]
	}

	dialAddress := net.JoinHostPort(dialHost, port)
	result.AttemptCount = 1
	tcpStarted := time.Now()
	connection, dialErr := dialer.DialContext(probeContext, "tcp", dialAddress)
	result.TCPDurationMS = elapsedMilliseconds(tcpStarted)
	if dialErr != nil {
		result.TCPStatus = TCPFailed
		result.ErrorStage = "tcp"
		result.ErrorCode = classifyTCPError(probeContext, dialErr)
		return result, nil
	}
	if connection != nil {
		_ = connection.Close()
	}
	result.TCPStatus = TCPConnected
	result.ConnectedAddress = dialAddress
	return result, nil
}

// ValidateTarget checks the exact host:port shape before any resolver or dialer is invoked.
func ValidateTarget(target string) error {
	_, _, _, err := parseTarget(target)
	return err
}

func parseTarget(target string) (host, port string, portNumber uint16, err error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t ") {
		return "", "", 0, ErrInvalidTarget
	}
	host, port, err = net.SplitHostPort(trimmed)
	if err != nil || strings.TrimSpace(host) == "" || port == "" {
		return "", "", 0, ErrInvalidTarget
	}
	value, parseErr := strconv.Atoi(port)
	if parseErr != nil || value < 1 || value > 65535 {
		return "", "", 0, ErrInvalidTarget
	}
	if strings.Contains(host, "%") {
		address := strings.Split(host, "%")[0]
		if net.ParseIP(address) == nil {
			return "", "", 0, ErrInvalidTarget
		}
	}
	return host, strconv.Itoa(value), uint16(value), nil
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

func classifyTCPError(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled"
	}
	if timeoutError, ok := err.(net.Error); ok && timeoutError.Timeout() {
		return "timeout"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "connection refused"), strings.Contains(message, "actively refused"):
		return "connection_refused"
	case strings.Contains(message, "network is unreachable"), strings.Contains(message, "no route to host"):
		return "network_unreachable"
	default:
		return "connection_failed"
	}
}

func elapsedMilliseconds(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

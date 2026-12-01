package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/networkprobe"
)

type networkProbeFunc func(context.Context, string, time.Duration) (networkprobe.Result, error)

func runNetworkTest(args []string, stdout, stderr io.Writer) int {
	return runNetworkTestWithProbe(args, stdout, stderr, func(ctx context.Context, target string, timeout time.Duration) (networkprobe.Result, error) {
		return networkprobe.Probe(ctx, target, timeout, nil, nil)
	})
}

func runNetworkTestWithProbe(args []string, stdout, stderr io.Writer, probe networkProbeFunc) int {
	target := ""
	timeout := networkprobe.DefaultTimeout
	jsonOutput := false
	seen := map[string]bool{}

	for index := 1; index < len(args); index++ {
		argument := args[index]
		switch argument {
		case "--json":
			if seen[argument] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen[argument] = true
			jsonOutput = true
		case "--target", "--timeout":
			if seen[argument] || index+1 >= len(args) || strings.HasPrefix(args[index+1], "--") {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", argument)
				fmt.Fprintln(stderr, "uso: soptraz network-test --target host:puerto [--timeout 500ms..10s] [--json]")
				return 2
			}
			seen[argument] = true
			value := args[index+1]
			index++
			if argument == "--target" {
				target = value
				continue
			}
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed < networkprobe.MinTimeout || parsed > networkprobe.MaxTimeout {
				fmt.Fprintf(stderr, "tiempo límite inválido: debe estar entre %s y %s\n", networkprobe.MinTimeout, networkprobe.MaxTimeout)
				return 2
			}
			timeout = parsed
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz network-test --target host:puerto [--timeout 500ms..10s] [--json]")
			return 2
		}
	}
	if target == "" {
		fmt.Fprintln(stderr, "falta el destino. Debe indicar un único host:puerto.")
		fmt.Fprintln(stderr, "uso: soptraz network-test --target host:puerto [--timeout 500ms..10s] [--json]")
		return 2
	}
	if err := networkprobe.ValidateTarget(target); err != nil {
		fmt.Fprintln(stderr, "destino inválido: utilice un único host:puerto, por ejemplo 192.168.1.1:443")
		return 2
	}
	if probe == nil {
		fmt.Fprintln(stderr, "la prueba de red no está disponible")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := probe(ctx, target, timeout)
	if err != nil {
		switch {
		case errors.Is(err, networkprobe.ErrInvalidTarget):
			fmt.Fprintln(stderr, "destino inválido: utilice un único host:puerto, por ejemplo 192.168.1.1:443")
			return 2
		case errors.Is(err, networkprobe.ErrInvalidTimeout):
			fmt.Fprintf(stderr, "tiempo límite inválido: debe estar entre %s y %s\n", networkprobe.MinTimeout, networkprobe.MaxTimeout)
			return 2
		default:
			fmt.Fprintf(stderr, "no se pudo iniciar la prueba de red (%s)\n", classifyProbeSetupError(err))
			return 1
		}
	}
	if jsonOutput {
		if code := writeJSON(stdout, result); code != 0 {
			return code
		}
	} else {
		writeNetworkTestText(stdout, result)
	}
	if result.TCPStatus == networkprobe.TCPConnected {
		return 0
	}
	return 1
}

func writeNetworkTestText(w io.Writer, result networkprobe.Result) {
	fmt.Fprintln(w, "PRUEBA DE CONECTIVIDAD TCP")
	fmt.Fprintf(w, "Destino: %s\n", result.Target)
	switch result.DNSStatus {
	case networkprobe.DNSNotRequired:
		fmt.Fprintln(w, "DNS: no requerido (se indicó una dirección IP)")
	case networkprobe.DNSResolved:
		fmt.Fprintf(w, "DNS: resuelto en %.2f ms\n", result.DNSDurationMS)
		for _, address := range result.ResolvedAddresses {
			fmt.Fprintf(w, "  Dirección: %s\n", address)
		}
		if result.AddressesTruncated {
			fmt.Fprintln(w, "  Se omitieron direcciones adicionales por el límite de seguridad")
		}
	case networkprobe.DNSFailed:
		fmt.Fprintf(w, "DNS: falló (%s)\n", result.ErrorCode)
	}
	switch result.TCPStatus {
	case networkprobe.TCPConnected:
		fmt.Fprintf(w, "Conexión TCP: establecida en %.2f ms\n", result.TCPDurationMS)
		fmt.Fprintf(w, "Destino conectado: %s\n", result.ConnectedAddress)
	case networkprobe.TCPFailed:
		fmt.Fprintf(w, "Conexión TCP: falló (%s)\n", result.ErrorCode)
	case networkprobe.TCPNotAttempted:
		fmt.Fprintln(w, "Conexión TCP: no intentada")
	}
	fmt.Fprintf(w, "Intentos TCP: %d\n", result.AttemptCount)
	fmt.Fprintf(w, "Tiempo límite: %d ms\n", result.TimeoutMS)
	fmt.Fprintf(w, "Alcance: %s\n", result.ScopeNote)
	fmt.Fprintf(w, "Privacidad: %s\n", result.PrivacyNotice)
}

func classifyProbeSetupError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "tiempo agotado"
	}
	if errors.Is(err, net.ErrClosed) {
		return "conexión cerrada"
	}
	return "error interno"
}

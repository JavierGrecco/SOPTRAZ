package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/dnsprobe"
)

type dnsProbeFunc func(context.Context, string, time.Duration) (dnsprobe.Result, error)

func runDNSTest(args []string, stdout, stderr io.Writer) int {
	return runDNSTestWithProbe(args, stdout, stderr, func(ctx context.Context, name string, timeout time.Duration) (dnsprobe.Result, error) {
		return dnsprobe.Probe(ctx, name, timeout, nil)
	})
}

func runDNSTestWithProbe(args []string, stdout, stderr io.Writer, probe dnsProbeFunc) int {
	name := ""
	timeout := dnsprobe.DefaultTimeout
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
		case "--name", "--timeout":
			if seen[argument] || index+1 >= len(args) || strings.HasPrefix(args[index+1], "--") {
				fmt.Fprintf(stderr, "falta un valor válido para %s\n", argument)
				fmt.Fprintln(stderr, "uso: soptraz dns-test --name host [--timeout 500ms..10s] [--json]")
				return 2
			}
			seen[argument] = true
			value := args[index+1]
			index++
			if argument == "--name" {
				name = value
				continue
			}
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed < dnsprobe.MinTimeout || parsed > dnsprobe.MaxTimeout {
				fmt.Fprintf(stderr, "tiempo límite inválido: debe estar entre %s y %s\n", dnsprobe.MinTimeout, dnsprobe.MaxTimeout)
				return 2
			}
			timeout = parsed
		default:
			fmt.Fprintf(stderr, "opción no reconocida: %s\n", argument)
			fmt.Fprintln(stderr, "uso: soptraz dns-test --name host [--timeout 500ms..10s] [--json]")
			return 2
		}
	}
	if name == "" {
		fmt.Fprintln(stderr, "falta el nombre que se desea consultar.")
		fmt.Fprintln(stderr, "uso: soptraz dns-test --name host [--timeout 500ms..10s] [--json]")
		return 2
	}
	if err := dnsprobe.ValidateName(name); err != nil {
		fmt.Fprintln(stderr, "nombre DNS inválido: indique un nombre de host válido; los nombres internacionalizados deben estar en formato IDNA ASCII.")
		return 2
	}
	if probe == nil {
		fmt.Fprintln(stderr, "la prueba DNS no está disponible")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := probe(ctx, name, timeout)
	if err != nil {
		switch {
		case errors.Is(err, dnsprobe.ErrInvalidName):
			fmt.Fprintln(stderr, "nombre DNS inválido: indique un nombre de host válido.")
			return 2
		case errors.Is(err, dnsprobe.ErrInvalidTimeout):
			fmt.Fprintf(stderr, "tiempo límite inválido: debe estar entre %s y %s\n", dnsprobe.MinTimeout, dnsprobe.MaxTimeout)
			return 2
		default:
			fmt.Fprintln(stderr, "no se pudo iniciar la consulta DNS (error interno)")
			return 1
		}
	}
	if jsonOutput {
		if code := writeJSON(stdout, result); code != 0 {
			return code
		}
	} else {
		writeDNSTestText(stdout, result)
	}
	if result.DNSStatus == dnsprobe.DNSResolved {
		return 0
	}
	return 1
}

func writeDNSTestText(w io.Writer, result dnsprobe.Result) {
	fmt.Fprintln(w, "PRUEBA DNS")
	fmt.Fprintf(w, "Nombre: %s\n", result.Name)
	if result.DNSStatus == dnsprobe.DNSResolved {
		fmt.Fprintf(w, "Resolución: correcta (%.2f ms)\n", result.DNSDurationMS)
		for _, address := range result.ResolvedAddresses {
			fmt.Fprintf(w, "  Dirección: %s\n", address)
		}
		if result.AddressesTruncated {
			fmt.Fprintln(w, "  Se omitieron direcciones adicionales por el límite de seguridad")
		}
	} else {
		fmt.Fprintf(w, "Resolución: falló (%s)\n", result.ErrorCode)
	}
	fmt.Fprintf(w, "Tiempo límite: %d ms\n", result.TimeoutMS)
	fmt.Fprintf(w, "Alcance: %s\n", result.ScopeNote)
	fmt.Fprintf(w, "Privacidad: %s\n", result.PrivacyNotice)
}

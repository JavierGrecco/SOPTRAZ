package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/fieldinventory"
)

const (
	telemetrySnapshotTimeout      = 5 * time.Second
	DefaultTelemetryWatchInterval = 10 * time.Second
	MinTelemetryWatchInterval     = 10 * time.Second
	MaxTelemetryWatchInterval     = time.Hour
)

// runTelemetry keeps the low-impact telemetry stream separate from pc-check:
// it only exports the small, fixed fieldinventory telemetry contract.
func runTelemetry(args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "uso: soptraz telemetry <snapshot|watch> ...")
		return 2
	}
	switch args[1] {
	case "snapshot":
		return runTelemetrySnapshot(args[2:], stdout, stderr)
	case "watch":
		return runTelemetryWatch(args[2:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "subcomando telemetry desconocido: %s\n", args[1])
		fmt.Fprintln(stderr, "uso: soptraz telemetry <snapshot|watch> ...")
		return 2
	}
}

func runTelemetrySnapshot(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "--json" {
		fmt.Fprintln(stderr, "uso: soptraz telemetry snapshot --json")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), telemetrySnapshotTimeout)
	defer cancel()

	snapshot := fieldinventory.CollectTelemetry(ctx)
	if err := snapshot.Validate(); err != nil {
		fmt.Fprintf(stderr, "snapshot de telemetría inválido: %v\n", err)
		return 1
	}
	return writeJSON(stdout, snapshot)
}

func runTelemetryWatch(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("telemetry watch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	interval := flags.Duration("interval", DefaultTelemetryWatchInterval, "intervalo de captura (10s–1h)")
	format := flags.String("format", "ndjson", "formato de salida; solo se admite ndjson")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "telemetry watch no acepta argumentos posicionales")
		return 2
	}
	if *format != "ndjson" {
		fmt.Fprintln(stderr, "--format solo admite ndjson")
		return 2
	}
	if *interval < MinTelemetryWatchInterval || *interval > MaxTelemetryWatchInterval {
		fmt.Fprintf(stderr, "--interval debe estar entre %s y %s\n", MinTelemetryWatchInterval, MaxTelemetryWatchInterval)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := runTelemetryWatchLoop(ctx, *interval, stdout, fieldinventory.CollectTelemetry); err != nil {
		fmt.Fprintf(stderr, "telemetry watch finalizó con error: %v\n", err)
		return 1
	}
	return 0
}

// runTelemetryWatchLoop emits one immediate JSON record and then one per
// interval. It accepts an injected collector so cancellation and NDJSON
// framing can be tested without waiting on a wall-clock interval.
func runTelemetryWatchLoop(
	ctx context.Context,
	interval time.Duration,
	output io.Writer,
	collect func(context.Context) fieldinventory.TelemetrySnapshot,
) error {
	if ctx == nil {
		return errors.New("telemetry watch context is required")
	}
	if output == nil || collect == nil {
		return errors.New("telemetry watch output and collector are required")
	}
	if interval < MinTelemetryWatchInterval || interval > MaxTelemetryWatchInterval {
		return fmt.Errorf("telemetry watch interval must be between %s and %s", MinTelemetryWatchInterval, MaxTelemetryWatchInterval)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	return runTelemetryWatchLoopWithTicks(ctx, ticker.C, output, collect)
}

// runTelemetryWatchLoopWithTicks contains the production emitter while
// allowing tests to supply deterministic ticks. The first record is emitted
// exactly once by runTelemetryWatchWithTicks before waiting for the next tick.
func runTelemetryWatchLoopWithTicks(
	ctx context.Context,
	ticks <-chan time.Time,
	output io.Writer,
	collect func(context.Context) fieldinventory.TelemetrySnapshot,
) error {
	if ctx == nil || ticks == nil || output == nil || collect == nil {
		return errors.New("telemetry watch loop dependencies are required")
	}
	emit := func() error {
		if ctx.Err() != nil {
			return nil
		}
		sampleContext, cancel := context.WithTimeout(ctx, telemetrySnapshotTimeout)
		snapshot := collect(sampleContext)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err := snapshot.Validate(); err != nil {
			return fmt.Errorf("validate telemetry snapshot: %w", err)
		}
		if err := json.NewEncoder(output).Encode(snapshot); err != nil {
			return fmt.Errorf("write telemetry NDJSON record: %w", err)
		}
		return nil
	}
	return runTelemetryWatchWithTicks(ctx, ticks, emit)
}

func runTelemetryWatchWithTicks(
	ctx context.Context,
	ticks <-chan time.Time,
	emit func() error,
) error {
	if ctx == nil || ticks == nil || emit == nil {
		return errors.New("telemetry watch loop dependencies are required")
	}
	if err := emit(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
			if err := emit(); err != nil {
				return err
			}
		}
	}
}

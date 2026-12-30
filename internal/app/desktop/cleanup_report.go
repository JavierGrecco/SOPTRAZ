package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/cleanup"
)

const CleanupCollectionTimeout = 8 * time.Second

var ErrCleanupRunnerRequired = errors.New("se requiere una fuente de inspección de limpieza")

type CleanupRunner interface {
	Collect(context.Context) cleanup.Report
}

type nativeCleanupRunner struct{}

func NewNativeCleanupRunner() CleanupRunner {
	return nativeCleanupRunner{}
}

func (nativeCleanupRunner) Collect(parent context.Context) cleanup.Report {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, CleanupCollectionTimeout)
	defer cancel()
	return cleanup.Collect(ctx, cleanup.NewNativeSource(), time.Now().UTC())
}

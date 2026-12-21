//go:build !windows

package bindings

import (
	"context"

	"github.com/JavierGrecco/SOPTRAZ/internal/modules/diskinventory"
)

func verifyNTFSExportDestinationNative(context.Context, string, string) error {
	return diskinventory.ErrSourceUnsupported
}

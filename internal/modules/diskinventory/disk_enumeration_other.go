//go:build !windows

package diskinventory

import (
	"context"
)

// enumeratePhysicalDisksNative is unsupported outside Windows in this
// increment. Other platforms do not return fabricated Windows disk numbers.
func enumeratePhysicalDisksNative(context.Context) (PhysicalDiskEnumeration, error) {
	return PhysicalDiskEnumeration{}, ErrSourceUnsupported
}

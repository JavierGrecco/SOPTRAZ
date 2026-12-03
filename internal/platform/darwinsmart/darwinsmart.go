package darwinsmart

import (
	"errors"
	"strings"
)

const (
	ATADataSize         = 512
	ATAIdentifyDataSize = 512
	NVMeDataSize        = 512
)

var (
	ErrInvalidDevice             = errors.New("seleccioná un disco completo (no partición) con nombre diskN")
	ErrDeviceNotFound            = errors.New("macOS no encontró el disco seleccionado")
	ErrProviderUnsupported       = errors.New("el disco seleccionado no expone un provider ATA o NVMe SMART compatible")
	ErrPermissionDenied          = errors.New("macOS denegó el acceso de lectura a la interfaz SMART nativa")
	ErrReadFailed                = errors.New("no se pudo leer la información SMART del disco")
	ErrUnsupported               = errors.New("la captura SMART nativa solo está disponible en macOS")
	ErrCGODisabled               = errors.New("la captura SMART nativa requiere una compilación macOS con cgo habilitado")
	ErrInvalidProviderRegistryID = errors.New("el RegistryEntryID esperado del provider ATA no es válido")
	ErrProviderChanged           = errors.New("el provider ATA cambió o no coincide con el RegistryEntryID esperado")
)

type NVMeCapture struct {
	Data [NVMeDataSize]byte
}

// ATAIdentifyCapture contains the exact 512-byte IDENTIFY DEVICE response.
// Callers must parse it locally and must not serialize or log the raw buffer.
type ATAIdentifyCapture struct {
	Data [ATAIdentifyDataSize]byte `json:"-"`
}

func (capture ATAIdentifyCapture) String() string {
	return "ATAIdentifyCapture{Data:<redacted>}"
}

func (capture ATAIdentifyCapture) GoString() string {
	return capture.String()
}

type Capture struct {
	Data                [ATADataSize]byte
	Thresholds          [ATADataSize]byte
	ThresholdsAvailable bool
}

// normalizeBSDName accepts only a whole-disk BSD name. Partitions, raw-device
// aliases and arbitrary paths are deliberately rejected before entering IOKit.
func normalizeBSDName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if strings.HasPrefix(name, "/dev/") {
		name = strings.TrimPrefix(name, "/dev/")
	}
	if len(name) < 5 || len(name) > 14 || !strings.HasPrefix(name, "disk") {
		return "", ErrInvalidDevice
	}
	digits := name[4:]
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return "", ErrInvalidDevice
		}
	}
	if digits == "" {
		return "", ErrInvalidDevice
	}
	return name, nil
}

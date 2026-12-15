//go:build linux

package graphics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	linuxDRMRoot           = "/sys/class/drm"
	maxSysfsAttributeBytes = 512
)

type linuxSource struct {
	root string
}

func NewNativeSource() Source { return linuxSource{root: linuxDRMRoot} }

func (source linuxSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	root := source.root
	if root == "" {
		root = linuxDRMRoot
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		if errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, ErrSourceUnsupported
		}
		return Snapshot{}, fmt.Errorf("%w: no se pudo enumerar DRM/sysfs", ErrSourceUnavailable)
	}

	snapshot := Snapshot{Source: "linux-drm-sysfs", Adapters: []Adapter{}, Warnings: []Warning{}}
	cardCount := 0
	for _, entry := range entries {
		if !isDRMCardName(entry.Name()) {
			continue
		}
		cardCount++
		if err := ctx.Err(); err != nil {
			return snapshot, err
		}
		if len(snapshot.Adapters) >= MaxAdapters {
			snapshot.Truncated = true
			break
		}
		adapter, warnings, ok := readLinuxDRMAdapter(filepath.Join(root, entry.Name()))
		snapshot.Warnings = append(snapshot.Warnings, warnings...)
		if ok {
			snapshot.Adapters = append(snapshot.Adapters, adapter)
		}
	}
	if cardCount == 0 {
		return snapshot, ErrSourceUnsupported
	}
	if len(snapshot.Adapters) == 0 && len(snapshot.Warnings) == 0 {
		return snapshot, ErrSourceUnavailable
	}
	return snapshot, nil
}

func readLinuxDRMAdapter(cardPath string) (Adapter, []Warning, bool) {
	devicePath := filepath.Join(cardPath, "device")
	info, err := os.Stat(devicePath)
	if err != nil || !info.IsDir() {
		return Adapter{}, []Warning{{
			Code: "linux_drm_device_unavailable", Count: 1,
			Message: "Un nodo DRM no permitió resolver el dispositivo asociado.",
		}}, false
	}

	adapter := Adapter{APIs: []string{}}
	var warnings []Warning
	if raw, readErr := readLinuxSysfsAttribute(filepath.Join(devicePath, "vendor")); readErr == nil {
		adapter.VendorID = parseLinuxPCIIdentifier(raw)
	} else {
		warnings = append(warnings, Warning{Code: "linux_gpu_vendor_id_unavailable", Count: 1, Message: "Un adaptador no expuso un identificador de fabricante PCI verificable."})
	}
	if raw, readErr := readLinuxSysfsAttribute(filepath.Join(devicePath, "device")); readErr == nil {
		adapter.DeviceID = parseLinuxPCIIdentifier(raw)
	} else {
		warnings = append(warnings, Warning{Code: "linux_gpu_device_id_unavailable", Count: 1, Message: "Un adaptador no expuso un identificador de dispositivo PCI verificable."})
	}
	adapter.Vendor = linuxVendorName(adapter.VendorID)

	for _, attribute := range []string{"product_name", "name"} {
		if raw, readErr := readLinuxSysfsAttribute(filepath.Join(devicePath, attribute)); readErr == nil && strings.TrimSpace(raw) != "" {
			adapter.Name = strings.TrimSpace(raw)
			break
		}
	}
	if adapter.Name == "" {
		switch {
		case adapter.Vendor != "":
			adapter.Name = adapter.Vendor + " GPU"
		case adapter.VendorID != "":
			adapter.Name = "GPU " + adapter.VendorID
		default:
			adapter.Name = "Adaptador gráfico DRM"
		}
	}

	driverPath := filepath.Join(devicePath, "driver")
	if target, linkErr := os.Readlink(driverPath); linkErr == nil {
		driverName := filepath.Base(target)
		if isSafeSysfsToken(driverName) {
			adapter.DriverName = driverName
			adapter.DriverLayer = "kernel"
		}
		if raw, versionErr := readLinuxSysfsAttribute(filepath.Join(driverPath, "module", "version")); versionErr == nil {
			adapter.DriverVersion = strings.TrimSpace(raw)
		}
	} else {
		warnings = append(warnings, Warning{Code: "linux_gpu_driver_unbound_or_unavailable", Count: 1, Message: "No se pudo confirmar un controlador de kernel enlazado al adaptador."})
	}
	return adapter, warnings, true
}

func readLinuxSysfsAttribute(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSysfsAttributeBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxSysfsAttributeBytes {
		return "", fmt.Errorf("atributo sysfs supera el límite")
	}
	return strings.TrimSpace(string(data)), nil
}

func isDRMCardName(value string) bool {
	if !strings.HasPrefix(value, "card") || len(value) <= len("card") {
		return false
	}
	for _, character := range value[len("card"):] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func parseLinuxPCIIdentifier(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "0x")
	if len(value) != 4 {
		return ""
	}
	if _, err := strconv.ParseUint(value, 16, 16); err != nil {
		return ""
	}
	return value
}

func linuxVendorName(identifier string) string {
	switch identifier {
	case "8086":
		return "Intel"
	case "1002":
		return "AMD"
	case "10de":
		return "NVIDIA"
	case "106b":
		return "Apple"
	case "1af4":
		return "Red Hat / Virtio"
	default:
		return ""
	}
}

func isSafeSysfsToken(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '_' || character == '-' || character == '.') {
			return false
		}
	}
	return true
}

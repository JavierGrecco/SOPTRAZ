//go:build windows

package windowsstartup

import (
	"context"
	"errors"
	"runtime"

	"golang.org/x/sys/windows/registry"
)

const (
	runPath         = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"
	runOncePath     = "Software\\Microsoft\\Windows\\CurrentVersion\\RunOnce"
	maxValuesPerKey = 512
)

type nativeSource struct{}

type registryKeySpec struct {
	root     registry.Key
	path     string
	kind     string
	scope    string
	view     string
	viewFlag uint32
}

// Snapshot reads only value names and registry value types. GetValue receives
// a nil buffer, so the data that Windows would execute is never retrieved.
func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{CollectionStatus: "available", Entries: []Entry{}, Warnings: []Warning{}}
	for _, spec := range startupRegistryKeys() {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = "partial"
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "startup_collection_interrupted", Message: "La consulta se interrumpió; el resultado contiene solo claves inspeccionadas."})
			break
		}
		entries, found, missing, warnings, truncated := inspectRegistryKey(ctx, spec)
		if found {
			snapshot.InspectedKeys++
		} else if missing {
			snapshot.MissingKeys++
		}
		remaining := MaxEntries - len(snapshot.Entries)
		if len(entries) > remaining {
			entries = entries[:remaining]
			truncated = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "startup_report_entry_limit", Message: "Se alcanzó el límite global de entradas; las fuentes restantes no se inspeccionaron."})
		}
		snapshot.Entries = append(snapshot.Entries, entries...)
		snapshot.Warnings = append(snapshot.Warnings, warnings...)
		if truncated {
			snapshot.Truncated = true
			snapshot.Warnings = append(snapshot.Warnings, Warning{Code: "startup_registry_key_limit", Message: "Se alcanzó un límite de enumeración y parte de las entradas no pudo incluirse; la cobertura es parcial."})
		}
		if snapshot.Truncated && len(snapshot.Entries) >= MaxEntries {
			break
		}
	}
	if len(snapshot.Warnings) > 0 || snapshot.Truncated {
		snapshot.CollectionStatus = "partial"
	}
	return snapshot, nil
}

func startupRegistryKeys() []registryKeySpec {
	specs := []registryKeySpec{
		{root: registry.CURRENT_USER, path: runPath, kind: "run", scope: "current_user", view: "shared"},
		{root: registry.CURRENT_USER, path: runOncePath, kind: "run_once", scope: "current_user", view: "shared"},
	}
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		specs = append(specs,
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runPath, kind: "run", scope: "machine", view: "64_bit", viewFlag: registry.WOW64_64KEY},
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runOncePath, kind: "run_once", scope: "machine", view: "64_bit", viewFlag: registry.WOW64_64KEY},
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runPath, kind: "run", scope: "machine", view: "32_bit", viewFlag: registry.WOW64_32KEY},
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runOncePath, kind: "run_once", scope: "machine", view: "32_bit", viewFlag: registry.WOW64_32KEY},
		)
	} else {
		specs = append(specs,
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runPath, kind: "run", scope: "machine", view: "native"},
			registryKeySpec{root: registry.LOCAL_MACHINE, path: runOncePath, kind: "run_once", scope: "machine", view: "native"},
		)
	}
	return specs
}

// The separate missing result prevents an access-denied key from being
// misreported as a key that does not exist.
func inspectRegistryKey(ctx context.Context, spec registryKeySpec) ([]Entry, bool, bool, []Warning, bool) {
	access := uint32(registry.QUERY_VALUE) | spec.viewFlag
	key, err := registry.OpenKey(spec.root, spec.path, access)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, true, nil, false
	}
	if err != nil {
		return nil, false, false, []Warning{{Code: "startup_registry_query_denied", Message: "Windows no permitió consultar una o más claves de inicio; esas fuentes permanecen desconocidas."}}, false
	}
	defer key.Close()
	info, err := key.Stat()
	if err != nil {
		return nil, true, false, []Warning{{Code: "startup_registry_metadata_unavailable", Message: "No se pudieron consultar los metadatos de una clave de inicio; no se infiere que esté vacía."}}, false
	}
	if info.ValueCount > maxValuesPerKey {
		return nil, true, false, nil, true
	}
	if err := ctx.Err(); err != nil {
		return nil, true, false, []Warning{{Code: "startup_collection_interrupted", Message: "La consulta de una clave de inicio se interrumpió."}}, false
	}
	names, err := key.ReadValueNames(0)
	if err != nil {
		return nil, true, false, []Warning{{Code: "startup_registry_values_unavailable", Message: "Windows no permitió enumerar todos los nombres de una clave de inicio."}}, false
	}
	entries := make([]Entry, 0, len(names))
	warnings := []Warning{}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			warnings = append(warnings, Warning{Code: "startup_collection_interrupted", Message: "La enumeración de entradas se interrumpió; el resultado es parcial."})
			break
		}
		if name == "" {
			warnings = append(warnings, Warning{Code: "startup_unnamed_value", Message: "Se omitió un valor de registro sin nombre."})
			continue
		}
		_, valueType, typeErr := key.GetValue(name, nil)
		typeName := registryValueType(valueType)
		if typeErr != nil {
			typeName = "unknown"
			warnings = append(warnings, Warning{Code: "startup_value_type_unavailable", Message: "No se pudo consultar el tipo de uno o más valores; no se leyó su contenido."})
		}
		entries = append(entries, Entry{Name: name, Kind: spec.kind, Scope: spec.scope, RegistryView: spec.view, ValueType: typeName})
	}
	return entries, true, false, warnings, false
}

func registryValueType(value uint32) string {
	switch value {
	case registry.SZ:
		return "REG_SZ"
	case registry.EXPAND_SZ:
		return "REG_EXPAND_SZ"
	case registry.BINARY:
		return "REG_BINARY"
	case registry.DWORD:
		return "REG_DWORD"
	case registry.DWORD_BIG_ENDIAN:
		return "REG_DWORD_BIG_ENDIAN"
	case registry.QWORD:
		return "REG_QWORD"
	case registry.MULTI_SZ:
		return "REG_MULTI_SZ"
	case registry.NONE:
		return "REG_NONE"
	case registry.LINK, registry.RESOURCE_LIST, registry.FULL_RESOURCE_DESCRIPTOR, registry.RESOURCE_REQUIREMENTS_LIST:
		return "REG_OTHER"
	default:
		return "unknown"
	}
}

//go:build windows

package windowssoftware

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const maxSubkeysPerRegistryKey = MaxEntries + 1

type nativeSource struct{}

type uninstallKeySpec struct {
	root     registry.Key
	path     string
	scope    string
	view     string
	viewFlag uint32
}

// Snapshot reads only identifying uninstall metadata. It never reads
// UninstallString, QuietUninstallString, installation paths, product IDs or commands.
func (nativeSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}

	out := Snapshot{
		CollectionStatus: "available",
		Entries:          []Entry{},
		Warnings:         []Warning{},
	}
	warningSeen := make(map[string]struct{}, MaxWarnings)
	addWarning := func(code, message string) {
		if _, exists := warningSeen[code]; exists || len(out.Warnings) >= MaxWarnings {
			return
		}
		warningSeen[code] = struct{}{}
		out.Warnings = append(out.Warnings, Warning{Code: code, Message: message})
	}

	for _, spec := range uninstallRegistryKeys() {
		if err := ctx.Err(); err != nil {
			out.CollectionStatus = "partial"
			addWarning("software_collection_interrupted", "La enumeración se interrumpió antes de consultar todas las vistas.")
			break
		}

		key, err := registry.OpenKey(spec.root, spec.path, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS|spec.viewFlag)
		if errors.Is(err, registry.ErrNotExist) {
			out.MissingKeys++
			continue
		}
		if err != nil {
			out.CollectionStatus = "partial"
			addWarning("software_registry_query_denied", "Windows no permitió consultar una vista del registro; esa fuente permanece desconocida.")
			continue
		}
		out.InspectedKeys++
		names, namesErr := key.ReadSubKeyNames(maxSubkeysPerRegistryKey)
		_ = key.Close()
		if namesErr != nil {
			out.CollectionStatus = "partial"
			addWarning("software_registry_enumeration_failed", "No se pudieron enumerar todas las aplicaciones de una vista del registro.")
			continue
		}
		if len(names) > MaxEntries {
			out.Truncated = true
			names = names[:MaxEntries]
		}

		for _, child := range names {
			if err := ctx.Err(); err != nil {
				out.CollectionStatus = "partial"
				addWarning("software_collection_interrupted", "La enumeración se interrumpió; el resultado contiene solo las entradas inspeccionadas.")
				break
			}
			if out.InspectedApplications >= MaxEntries {
				out.Truncated = true
				break
			}

			subkey, openErr := registry.OpenKey(spec.root, spec.path+"\\"+child, registry.QUERY_VALUE|spec.viewFlag)
			if openErr != nil {
				out.CollectionStatus = "partial"
				addWarning("software_application_key_unavailable", "No se pudieron consultar los metadatos de una entrada de aplicación.")
				continue
			}
			entry, include, warningCode := readUninstallEntry(subkey, spec)
			_ = subkey.Close()
			if warningCode != "" {
				out.CollectionStatus = "partial"
				addWarning(warningCode, warningMessage(warningCode))
			}
			if include {
				out.Entries = append(out.Entries, entry)
				out.InspectedApplications++
			}
		}
	}

	if out.Truncated || len(out.Warnings) > 0 {
		out.CollectionStatus = "partial"
	}
	return out, nil
}

func uninstallRegistryKeys() []uninstallKeySpec {
	const path = "Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall"
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		return []uninstallKeySpec{
			{root: registry.LOCAL_MACHINE, path: path, scope: ScopeMachine, view: RegistryView64, viewFlag: registry.WOW64_64KEY},
			{root: registry.LOCAL_MACHINE, path: path, scope: ScopeMachine, view: RegistryView32, viewFlag: registry.WOW64_32KEY},
			{root: registry.CURRENT_USER, path: path, scope: ScopeCurrentUser, view: RegistryView64, viewFlag: registry.WOW64_64KEY},
			{root: registry.CURRENT_USER, path: path, scope: ScopeCurrentUser, view: RegistryView32, viewFlag: registry.WOW64_32KEY},
		}
	}
	return []uninstallKeySpec{
		{root: registry.LOCAL_MACHINE, path: path, scope: ScopeMachine, view: RegistryViewNative},
		{root: registry.CURRENT_USER, path: path, scope: ScopeCurrentUser, view: RegistryViewNative},
	}
}

func readUninstallEntry(key registry.Key, spec uninstallKeySpec) (Entry, bool, string) {
	name, _, err := key.GetStringValue("DisplayName")
	if errors.Is(err, registry.ErrNotExist) || (err == nil && strings.TrimSpace(name) == "") {
		return Entry{}, false, ""
	}
	if err != nil {
		return Entry{}, false, "software_display_name_unavailable"
	}

	hidden, known, flagErr := readRegistryDWORD(key, "SystemComponent")
	if flagErr != "" {
		return Entry{}, false, "software_component_flag_unavailable"
	}
	if known && hidden == 1 {
		return Entry{}, false, ""
	}

	parent, _, parentErr := key.GetStringValue("ParentKeyName")
	if parentErr == nil && strings.TrimSpace(parent) != "" {
		return Entry{}, false, ""
	}
	if parentErr != nil && !errors.Is(parentErr, registry.ErrNotExist) {
		return Entry{}, false, "software_parent_metadata_unavailable"
	}

	version, _, versionErr := key.GetStringValue("DisplayVersion")
	if versionErr != nil && !errors.Is(versionErr, registry.ErrNotExist) {
		version = ""
	}
	publisher, _, publisherErr := key.GetStringValue("Publisher")
	if publisherErr != nil && !errors.Is(publisherErr, registry.ErrNotExist) {
		publisher = ""
	}
	flag, flagKnown, flagErr := readRegistryDWORD(key, "WindowsInstaller")
	if flagErr != "" {
		flagKnown = false
	}

	installer := InstallerUnknown
	if flagKnown {
		if flag == 1 {
			installer = InstallerMSI
		} else {
			installer = InstallerNotMSI
		}
	}
	return Entry{
		DisplayName:      name,
		DisplayVersion:   version,
		Publisher:        publisher,
		InstallScope:     spec.scope,
		RegistryView:     spec.view,
		InstallerType:    installer,
		RestoreReadiness: RestoreReadinessInventoryOnly,
	}, true, ""
}

func readRegistryDWORD(key registry.Key, name string) (uint64, bool, string) {
	value, kind, err := key.GetIntegerValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, ""
	}
	if err != nil || kind != registry.DWORD {
		return 0, false, "software_registry_value_unavailable"
	}
	return value, true, ""
}

func warningMessage(code string) string {
	switch code {
	case "software_display_name_unavailable":
		return "Se omitió una entrada cuyo nombre no pudo consultarse."
	case "software_component_flag_unavailable":
		return "No se pudo determinar si una entrada es un componente oculto; se omitió por prudencia."
	case "software_parent_metadata_unavailable":
		return "No se pudo determinar si una entrada es subordinada; se omitió por prudencia."
	default:
		return "Uno o más metadatos del registro no pudieron consultarse; la cobertura permanece parcial."
	}
}

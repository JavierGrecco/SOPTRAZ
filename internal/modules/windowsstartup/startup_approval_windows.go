//go:build windows

package windowsstartup

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const startupApprovedPath = "Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\StartupApproved"

type startupApprovalRegistryKeySpec struct {
	root      registry.Key
	path      string
	lookupKey startupApprovalLookupKey
	viewFlag  uint32
}

func startupApprovalRegistryKeys() []startupApprovalRegistryKeySpec {
	userRun := startupApprovalLookupKey{scope: "current_user", view: "shared", category: "Run"}
	userFolder := startupApprovalLookupKey{scope: "current_user", view: "not_applicable", category: "StartupFolder"}
	machineFolder := startupApprovalLookupKey{scope: "machine", view: "not_applicable", category: "StartupFolder"}
	specs := []startupApprovalRegistryKeySpec{
		{root: registry.CURRENT_USER, path: startupApprovedPath + "\\Run", lookupKey: userRun},
		{root: registry.CURRENT_USER, path: startupApprovedPath + "\\StartupFolder", lookupKey: userFolder},
	}
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		specs = append(specs,
			startupApprovalRegistryKeySpec{
				root: registry.LOCAL_MACHINE, path: startupApprovedPath + "\\Run",
				lookupKey: startupApprovalLookupKey{scope: "machine", view: "64_bit", category: "Run"},
				viewFlag:  registry.WOW64_64KEY,
			},
			startupApprovalRegistryKeySpec{
				root: registry.LOCAL_MACHINE, path: startupApprovedPath + "\\Run32",
				lookupKey: startupApprovalLookupKey{scope: "machine", view: "32_bit", category: "Run32"},
				viewFlag:  registry.WOW64_64KEY,
			},
			startupApprovalRegistryKeySpec{
				root: registry.LOCAL_MACHINE, path: startupApprovedPath + "\\StartupFolder",
				lookupKey: machineFolder,
				viewFlag:  registry.WOW64_64KEY,
			},
		)
	} else {
		specs = append(specs,
			startupApprovalRegistryKeySpec{
				root: registry.LOCAL_MACHINE, path: startupApprovedPath + "\\Run",
				lookupKey: startupApprovalLookupKey{scope: "machine", view: "native", category: "Run"},
			},
			startupApprovalRegistryKeySpec{
				root: registry.LOCAL_MACHINE, path: startupApprovedPath + "\\StartupFolder",
				lookupKey: machineFolder,
			},
		)
	}
	return specs
}

// applyStartupApprovalStates correlates only known startup source names.
// Missing records are not treated as enabled.
func applyStartupApprovalStates(ctx context.Context, entries []Entry) []Warning {
	if ctx == nil {
		ctx = context.Background()
	}
	targets := make(map[startupApprovalLookupKey][]int)
	for i := range entries {
		lookup, ok := startupApprovalLookupForEntry(entries[i])
		if !ok {
			entries[i].ApprovalState = StartupApprovalNotApplicable
			continue
		}
		entries[i].ApprovalState = StartupApprovalUnknown
		targets[lookup] = append(targets[lookup], i)
	}
	warnings := []Warning{}
	for _, spec := range startupApprovalRegistryKeys() {
		indices := targets[spec.lookupKey]
		if len(indices) == 0 {
			continue
		}
		if ctx.Err() != nil {
			warnings = append(warnings, Warning{
				Code:    "startup_approval_collection_interrupted",
				Message: "La consulta de StartupApproved se interrumpió; los estados no verificados permanecen desconocidos.",
			})
			break
		}
		key, err := registry.OpenKey(spec.root, spec.path, uint32(registry.QUERY_VALUE)|spec.viewFlag)
		if errors.Is(err, registry.ErrNotExist) {
			for _, i := range indices {
				entries[i].ApprovalState = StartupApprovalNotRecorded
			}
			continue
		}
		if err != nil {
			warnings = append(warnings, Warning{
				Code:    "startup_approval_query_failed",
				Message: "Windows no permitió consultar una ubicación StartupApproved; la habilitación registrada permanece desconocida.",
			})
			continue
		}
		info, statErr := key.Stat()
		if statErr != nil || info.ValueCount > maxValuesPerKey {
			_ = key.Close()
			warnings = append(warnings, Warning{
				Code:    "startup_approval_metadata_unavailable",
				Message: "No se pudo validar el tamaño de una ubicación StartupApproved; sus estados permanecen desconocidos.",
			})
			continue
		}
		names, namesErr := key.ReadValueNames(0)
		if namesErr != nil {
			_ = key.Close()
			warnings = append(warnings, Warning{
				Code:    "startup_approval_values_unavailable",
				Message: "Windows no permitió enumerar una ubicación StartupApproved; sus estados permanecen desconocidos.",
			})
			continue
		}
		matched := make(map[int]bool, len(indices))
		complete := true
		for _, name := range names {
			if ctx.Err() != nil {
				complete = false
				warnings = append(warnings, Warning{
					Code:    "startup_approval_collection_interrupted",
					Message: "La consulta de StartupApproved se interrumpió; los estados no verificados permanecen desconocidos.",
				})
				break
			}
			for _, i := range indices {
				if !strings.EqualFold(entries[i].Name, name) {
					continue
				}
				matched[i] = true
				size, valueType, queryErr := key.GetValue(name, nil)
				if queryErr != nil || size != 12 || valueType != registry.BINARY {
					entries[i].ApprovalState = StartupApprovalUnknown
					warnings = append(warnings, Warning{
						Code:    "startup_approval_value_unrecognized",
						Message: "Un valor StartupApproved no coincide con el formato binario acotado reconocido; su estado permanece desconocido.",
					})
					continue
				}
				data := make([]byte, 12)
				readSize, readType, readErr := key.GetValue(name, data)
				if readErr != nil || readSize != len(data) || readType != registry.BINARY {
					entries[i].ApprovalState = StartupApprovalUnknown
					warnings = append(warnings, Warning{
						Code:    "startup_approval_value_unavailable",
						Message: "No se pudo leer el estado binario acotado de una entrada StartupApproved.",
					})
					continue
				}
				entries[i].ApprovalState = parseStartupApproval(entries[i].Kind, data)
				if entries[i].ApprovalState == StartupApprovalUnknown {
					warnings = append(warnings, Warning{
						Code:    "startup_approval_value_unrecognized",
						Message: "Un valor StartupApproved contiene un patrón no reconocido; no se infiere si la entrada está habilitada.",
					})
				}
			}
		}
		_ = key.Close()
		if complete {
			for _, i := range indices {
				if !matched[i] {
					entries[i].ApprovalState = StartupApprovalNotRecorded
				}
			}
		}
	}
	return warnings
}

//go:build windows

package securityposture

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsAuditPolicySource = "advapi32.AuditQuerySystemPolicy"
	policyAuditSuccess       = uint32(0x00000001)
	policyAuditFailure       = uint32(0x00000002)
	policyAuditNone          = uint32(0x00000004)
	validPolicyAuditFlags    = policyAuditSuccess | policyAuditFailure
)

var (
	auditAdvapi32DLL           = windows.NewLazySystemDLL("advapi32.dll")
	auditQuerySystemPolicyProc = auditAdvapi32DLL.NewProc("AuditQuerySystemPolicy")
	auditFreeProc              = auditAdvapi32DLL.NewProc("AuditFree")
)

type auditPolicyInformation struct {
	AuditSubCategoryGUID windows.GUID
	AuditingInformation  uint32
	AuditCategoryGUID    windows.GUID
}

type nativeProvider struct{}

func NewNativeProvider() Provider { return nativeProvider{} }

// Snapshot reads only the machine/system audit policy. It never enables a
// privilege and never binds AuditSet* or AdjustTokenPrivileges.
func (nativeProvider) Snapshot(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		return Snapshot{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if err := auditQuerySystemPolicyProc.Find(); err != nil {
		return Snapshot{}, ErrUnavailable
	}
	if err := auditFreeProc.Find(); err != nil {
		return Snapshot{}, ErrUnavailable
	}

	requested := make([]windows.GUID, len(policyDefinitions))
	for index, definition := range policyDefinitions {
		requested[index] = definition.guid()
	}
	if len(requested) == 0 {
		return Snapshot{}, ErrUnavailable
	}

	var returned **auditPolicyInformation
	result, _, callErr := auditQuerySystemPolicyProc.Call(
		uintptr(unsafe.Pointer(&requested[0])),
		uintptr(len(requested)),
		uintptr(unsafe.Pointer(&returned)),
	)
	runtime.KeepAlive(requested)
	if result == 0 {
		if returned != nil {
			_, _, _ = auditFreeProc.Call(uintptr(unsafe.Pointer(returned)))
		}
		if errors.Is(callErr, windows.ERROR_ACCESS_DENIED) {
			return Snapshot{}, ErrPermissionDenied
		}
		if callErr != nil {
			return Snapshot{}, fmt.Errorf("%w: AuditQuerySystemPolicy: %v", ErrUnavailable, callErr)
		}
		return Snapshot{}, ErrUnavailable
	}
	if returned == nil {
		return Snapshot{}, ErrUnavailable
	}
	defer func() {
		_, _, _ = auditFreeProc.Call(uintptr(unsafe.Pointer(returned)))
	}()

	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}

	rawPolicies, decodeErr := decodeAuditPolicyPointerBuffer(returned, requested)
	if decodeErr != nil {
		return Snapshot{}, decodeErr
	}
	snapshot := Snapshot{
		Source:           windowsAuditPolicySource,
		PolicyScope:      "system",
		CollectionStatus: StatusOK,
		Policies:         make([]PolicyObservation, 0, len(policyDefinitions)),
		Warnings:         []string{},
	}
	for index, definition := range policyDefinitions {
		if err := ctx.Err(); err != nil {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, "La consulta fue interrumpida; las subcategorías no procesadas quedan desconocidas.")
			break
		}
		raw := rawPolicies[index]
		if raw.AuditSubCategoryGUID != requested[index] {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, "Windows devolvió una subcategoría de auditoría fuera del orden esperado; esa observación queda desconocida.")
			snapshot.Policies = append(snapshot.Policies, PolicyObservation{ID: definition.id, Status: ObservationUnknown})
			continue
		}
		success, failure, known := decodeAuditPolicyFlags(raw.AuditingInformation)
		if !known {
			snapshot.CollectionStatus = StatusPartial
			snapshot.Warnings = append(snapshot.Warnings, "Una subcategoría devolvió flags de auditoría no reconocidos; no se infiere su estado.")
			snapshot.Policies = append(snapshot.Policies, PolicyObservation{ID: definition.id, Status: ObservationUnknown})
			continue
		}
		snapshot.Policies = append(snapshot.Policies, PolicyObservation{
			ID:             definition.id,
			SuccessAudited: &success,
			FailureAudited: &failure,
			Status:         ObservationKnown,
		})
	}
	if len(snapshot.Policies) != len(policyDefinitions) {
		snapshot.CollectionStatus = StatusPartial
	}
	return snapshot, nil
}

// decodeAuditPolicyPointerBuffer follows the native layout: an array of record
// pointers followed by the records. AuditFree owns the complete allocation.
func decodeAuditPolicyPointerBuffer(returned **auditPolicyInformation, requested []windows.GUID) ([]auditPolicyInformation, error) {
	if returned == nil || len(requested) == 0 {
		return nil, ErrUnavailable
	}
	pointers := unsafe.Slice(returned, len(requested))
	records := make([]auditPolicyInformation, len(requested))
	seen := make(map[*auditPolicyInformation]struct{}, len(requested))
	for index, recordPointer := range pointers {
		if recordPointer == nil {
			return nil, fmt.Errorf("%w: Windows devolvió un puntero de política nulo", ErrUnavailable)
		}
		if _, duplicate := seen[recordPointer]; duplicate {
			return nil, fmt.Errorf("%w: Windows devolvió dos veces una estructura de política", ErrUnavailable)
		}
		seen[recordPointer] = struct{}{}
		record := *recordPointer
		if record.AuditSubCategoryGUID != requested[index] {
			return nil, fmt.Errorf("%w: el GUID de política devuelto no coincide con la solicitud", ErrUnavailable)
		}
		records[index] = record
	}
	runtime.KeepAlive(pointers)
	return records, nil
}

func decodeAuditPolicyFlags(flags uint32) (success bool, failure bool, known bool) {
	if flags == 0 {
		return false, false, false
	}
	if flags == policyAuditNone {
		return false, false, true
	}
	if flags & ^validPolicyAuditFlags != 0 {
		return false, false, false
	}
	return flags&policyAuditSuccess != 0, flags&policyAuditFailure != 0, true
}

func (definition policyDefinition) guid() windows.GUID {
	return windows.GUID{
		Data1: definition.guidData1(),
		Data2: 0x69ae,
		Data3: 0x11d9,
		Data4: [8]byte{0xbe, 0xd3, 0x50, 0x50, 0x54, 0x50, 0x30, 0x30},
	}
}

func (definition policyDefinition) guidData1() uint32 {
	switch definition.id {
	case "logon":
		return 0x0cce9215
	case "logoff":
		return 0x0cce9216
	case "account-lockout":
		return 0x0cce9217
	case "special-logon":
		return 0x0cce921b
	case "other-logon":
		return 0x0cce921c
	case "file-system":
		return 0x0cce921d
	case "wfp-connection":
		return 0x0cce9226
	case "process-creation":
		return 0x0cce922b
	case "audit-policy-change":
		return 0x0cce922f
	case "user-account-management":
		return 0x0cce9235
	case "security-group-management":
		return 0x0cce9237
	case "detailed-file-share":
		return 0x0cce9244
	case "removable-storage":
		return 0x0cce9245
	default:
		return 0
	}
}

//go:build !darwin

package darwinaclprobe

func inspectDescriptor(uintptr) (State, error) {
	return StateUnknown, ErrACLInspectionUnavailable
}

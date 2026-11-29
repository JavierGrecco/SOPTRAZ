//go:build darwin && !cgo

package darwinaclprobe

import "os"

func inspectDescriptor(uintptr) (State, error) {
	return StateUnknown, ErrACLInspectionUnavailable
}

func setEmptyExtendedACLForTest(*os.File) error {
	return ErrACLInspectionUnavailable
}

func removeACLForTest(*os.File) error {
	return ErrACLInspectionUnavailable
}

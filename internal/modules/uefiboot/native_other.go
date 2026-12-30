//go:build !windows

package uefiboot

func NewNativeSource() Source { return unavailableSource{} }

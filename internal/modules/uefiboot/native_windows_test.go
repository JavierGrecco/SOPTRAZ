//go:build windows

package uefiboot

import (
	"context"
	"testing"
	"time"
)

func TestWindowsNativeUEFIBootReportSmokeReadOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	report := Collect(ctx, NewNativeSource())
	if report.Status != StatusAvailable && report.Status != StatusPartial &&
		report.Status != StatusUnavailable && report.Status != StatusUnsupported {
		t.Fatalf("unexpected native UEFI report status: %q", report.Status)
	}
	if report.MutationsApplied || report.FirmwareWritesEnabled {
		t.Fatal("native UEFI inventory must remain read-only")
	}
	if len(report.BootOrder) > MaxBootOptions || len(report.Options) > MaxBootOptions {
		t.Fatal("native UEFI inventory exceeded the bounded option count")
	}
}

func TestValidVariableNameUsesClosedAllowlist(t *testing.T) {
	for _, name := range []string{"BootOrder", "BootCurrent", "BootNext", "Boot0000", "Boot00AF", "BootFFFF"} {
		if !validVariableName(name) {
			t.Fatalf("valid UEFI variable name rejected: %s", name)
		}
	}
	for _, name := range []string{"Boot000g", "Boot000", "Boot12345", "BootOrderExtra", "SecureBoot", "PK"} {
		if validVariableName(name) {
			t.Fatalf("unexpected UEFI variable name accepted: %s", name)
		}
	}
}

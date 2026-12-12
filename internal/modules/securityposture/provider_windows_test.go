//go:build windows

package securityposture

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDecodeAuditPolicyFlags(t *testing.T) {
	tests := []struct {
		name        string
		flags       uint32
		wantSuccess bool
		wantFailure bool
		wantKnown   bool
	}{
		{name: "unchanged is unknown", flags: 0, wantKnown: false},
		{name: "explicit none", flags: policyAuditNone, wantKnown: true},
		{name: "success", flags: policyAuditSuccess, wantSuccess: true, wantKnown: true},
		{name: "failure", flags: policyAuditFailure, wantFailure: true, wantKnown: true},
		{name: "both", flags: validPolicyAuditFlags, wantSuccess: true, wantFailure: true, wantKnown: true},
		{name: "unknown flag", flags: 0x8, wantKnown: false},
		{name: "reserved bits", flags: 0x80000000, wantKnown: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			success, failure, known := decodeAuditPolicyFlags(test.flags)
			if success != test.wantSuccess || failure != test.wantFailure || known != test.wantKnown {
				t.Fatalf("decodeAuditPolicyFlags(%#x) = %t/%t/%t, want %t/%t/%t",
					test.flags, success, failure, known, test.wantSuccess, test.wantFailure, test.wantKnown)
			}
		})
	}
}

func TestAuditSubcategoryGUIDsAreUniqueAndRecognized(t *testing.T) {
	seen := make(map[uint32]string, len(policyDefinitions))
	for _, definition := range policyDefinitions {
		guid := definition.guid()
		if guid.Data1 == 0 {
			t.Fatalf("policy %q has no GUID", definition.id)
		}
		if previous, duplicate := seen[guid.Data1]; duplicate {
			t.Fatalf("policies %q and %q share GUID %08x", previous, definition.id, guid.Data1)
		}
		seen[guid.Data1] = definition.id
		if guid.Data2 != 0x69ae || guid.Data3 != 0x11d9 || guid.Data4 != [8]byte{0xbe, 0xd3, 0x50, 0x50, 0x54, 0x50, 0x30, 0x30} {
			t.Fatalf("policy %q has an invalid GUID suffix: %#v", definition.id, guid)
		}
	}
}

func TestDecodeAuditPolicyPointerBufferUsesPointerArray(t *testing.T) {
	requested := []windows.GUID{
		(policyDefinition{id: "logon"}).guid(),
		(policyDefinition{id: "logoff"}).guid(),
	}
	records := []auditPolicyInformation{
		{AuditSubCategoryGUID: requested[0], AuditingInformation: validPolicyAuditFlags},
		{AuditSubCategoryGUID: requested[1], AuditingInformation: policyAuditSuccess},
	}
	pointers := []*auditPolicyInformation{&records[0], &records[1]}
	decoded, err := decodeAuditPolicyPointerBuffer(&pointers[0], requested)
	runtime.KeepAlive(records)
	runtime.KeepAlive(pointers)
	if err != nil {
		t.Fatalf("decodeAuditPolicyPointerBuffer: %v", err)
	}
	if len(decoded) != 2 || decoded[0].AuditingInformation != validPolicyAuditFlags || decoded[1].AuditingInformation != policyAuditSuccess {
		t.Fatalf("decoded records = %#v", decoded)
	}
}

func TestDecodeAuditPolicyPointerBufferRejectsMalformedArrays(t *testing.T) {
	requested := (policyDefinition{id: "logon"}).guid()
	t.Run("nil entry", func(t *testing.T) {
		pointers := []*auditPolicyInformation{nil}
		if _, err := decodeAuditPolicyPointerBuffer(&pointers[0], []windows.GUID{requested}); err == nil {
			t.Fatal("expected nil record pointer to fail")
		}
		runtime.KeepAlive(pointers)
	})
	t.Run("duplicate pointer", func(t *testing.T) {
		record := &auditPolicyInformation{AuditSubCategoryGUID: requested}
		pointers := []*auditPolicyInformation{record, record}
		if _, err := decodeAuditPolicyPointerBuffer(&pointers[0], []windows.GUID{requested, requested}); err == nil {
			t.Fatal("expected duplicate pointer to fail")
		}
		runtime.KeepAlive(pointers)
	})
	t.Run("mismatched GUID", func(t *testing.T) {
		record := &auditPolicyInformation{AuditSubCategoryGUID: (policyDefinition{id: "logoff"}).guid()}
		pointers := []*auditPolicyInformation{record}
		if _, err := decodeAuditPolicyPointerBuffer(&pointers[0], []windows.GUID{requested}); err == nil {
			t.Fatal("expected mismatched GUID to fail")
		}
		runtime.KeepAlive(pointers)
	})
}

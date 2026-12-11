//go:build windows

package securityposture

import "testing"

func TestDecodeAuditPolicyFlags(t *testing.T) {
	tests := []struct {
		name        string
		flags       uint32
		wantSuccess bool
		wantFailure bool
		wantKnown   bool
	}{
		{name: "none", flags: 0, wantKnown: true},
		{name: "success", flags: policyAuditSuccess, wantSuccess: true, wantKnown: true},
		{name: "failure", flags: policyAuditFailure, wantFailure: true, wantKnown: true},
		{name: "both", flags: validPolicyAuditFlags, wantSuccess: true, wantFailure: true, wantKnown: true},
		{name: "unknown flag", flags: 0x4, wantKnown: false},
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
		if guid.Data2 != 0x69ae || guid.Data3 != 0x11d9 {
			t.Fatalf("policy %q has an invalid GUID prefix: %#v", definition.id, guid)
		}
	}
}

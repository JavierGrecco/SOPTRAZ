package securityposture

import "testing"

func boolValue(value bool) *bool { return &value }

func TestSuggestedAuditFlagsAreSpecificToSubcategoryAndProfile(t *testing.T) {
	tests := []struct {
		id string
		profile string
		success bool
		failure bool
	}{
		{id: "logon", profile: ProfileWorkstationStandard, success: true, failure: true},
		{id: "logoff", profile: ProfileWorkstationStandard, success: true, failure: false},
		{id: "account-lockout", profile: ProfileWorkstationStandard, success: false, failure: true},
		{id: "special-logon", profile: ProfileWorkstationStandard, success: true, failure: false},
		{id: "process-creation", profile: ProfileWorkstationPrivileged, success: true, failure: false},
		{id: "removable-storage", profile: ProfileWorkstationShared, success: true, failure: true},
		{id: "detailed-file-share", profile: ProfileServer, success: false, failure: true},
	}
	for _, test := range tests {
		success, failure := suggestedAuditFlags(test.id, test.profile)
		if success == nil || failure == nil || *success != test.success || *failure != test.failure {
			t.Errorf("%s/%s suggestions = %v/%v, want %t/%t", test.id, test.profile, success, failure, test.success, test.failure)
		}
	}
	if success, failure := suggestedAuditFlags("process-creation", ProfileWorkstationStandard); success != nil || failure != nil {
		t.Fatal("process creation should remain optional on a standard workstation")
	}
	if success, failure := suggestedAuditFlags("file-system", ProfileHighValue); success != nil || failure != nil {
		t.Fatal("file auditing requires selected SACL scope and must not suggest blanket flags")
	}
	if success, failure := suggestedAuditFlags("wfp-connection", ProfileServer); success != nil || failure != nil {
		t.Fatal("WFP requires volume and privacy review before suggesting policy flags")
	}
}

func TestProfileValidation(t *testing.T) {
	for _, profile := range []string{ProfileWorkstationStandard, ProfileWorkstationShared, ProfileWorkstationPrivileged, ProfileServer, ProfileHighValue} {
		if !ValidProfile(profile) {
			t.Errorf("profile %q should be valid", profile)
		}
	}
	if ValidProfile("unknown") {
		t.Fatal("unknown profile accepted")
	}
}

func TestUnknownObservationStaysUnknown(t *testing.T) {
	observation := PolicyObservation{ID: "logon", Status: ObservationUnknown}
	if state := stateForObservation(observation); state != StateUnknown {
		t.Fatalf("state = %q, want unknown", state)
	}
	if state := stateForObservation(PolicyObservation{ID: "logon", Status: ObservationKnown, SuccessAudited: boolValue(false), FailureAudited: boolValue(false)}); state != StateNotConfigured {
		t.Fatalf("no audit state = %q, want not_configured", state)
	}
}
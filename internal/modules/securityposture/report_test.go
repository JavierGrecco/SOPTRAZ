package securityposture

import (
	"context"
	"testing"
)

func boolValue(value bool) *bool { return &value }

func TestSuggestedAuditFlagsAreSpecificToSubcategoryAndProfile(t *testing.T) {
	tests := []struct {
		id      string
		profile string
		success bool
		failure bool
	}{
		{id: "logon", profile: ProfileWorkstationStandard, success: true, failure: true},
		{id: "logoff", profile: ProfileWorkstationStandard, success: true, failure: false},
		{id: "account-lockout", profile: ProfileWorkstationStandard, success: false, failure: true},
		{id: "special-logon", profile: ProfileWorkstationStandard, success: true, failure: false},
		{id: "process-creation", profile: ProfileWorkstationPrivileged, success: true, failure: false},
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

func TestReviewRequiredControlsDoNotEmitUnscopedAuditFlags(t *testing.T) {
	tests := []struct {
		id      string
		profile string
	}{
		{id: "process-creation", profile: ProfileWorkstationShared},
		{id: "file-system", profile: ProfileHighValue},
		{id: "removable-storage", profile: ProfileWorkstationShared},
		{id: "wfp-connection", profile: ProfileServer},
		{id: "detailed-file-share", profile: ProfileServer},
	}
	observation := PolicyObservation{
		Status:         ObservationKnown,
		SuccessAudited: boolValue(false),
		FailureAudited: boolValue(false),
	}
	for _, test := range tests {
		rule := defaultProfileRule(test.id, test.profile)
		if rule.decision != DecisionReviewRequired {
			t.Fatalf("%s/%s decision = %q, want review_required", test.id, test.profile, rule.decision)
		}
		success, failure := suggestedAuditFlags(test.id, test.profile)
		if success != nil || failure != nil {
			t.Errorf("%s/%s emitted unscoped audit flags: %v/%v", test.id, test.profile, success, failure)
		}
		if coverage := recommendationCoverage(observation, rule, success, failure); coverage != CoverageReview {
			t.Errorf("%s/%s coverage = %q, want review_required", test.id, test.profile, coverage)
		}
	}
}

func TestRecommendationPriorityIsQualitativeAndProfileAware(t *testing.T) {
	tests := []struct {
		id       string
		profile  string
		decision string
		priority string
	}{
		{id: "logon", profile: ProfileWorkstationStandard, decision: DecisionRecommended, priority: PriorityBaseline},
		{id: "process-creation", profile: ProfileServer, decision: DecisionRecommended, priority: PriorityRoleSpecific},
		{id: "process-creation", profile: ProfileWorkstationShared, decision: DecisionReviewRequired, priority: PriorityScopeReview},
		{id: "removable-storage", profile: ProfileWorkstationShared, decision: DecisionReviewRequired, priority: PriorityScopeReview},
		{id: "wfp-connection", profile: ProfileServer, decision: DecisionReviewRequired, priority: PriorityScopeReview},
		{id: "detailed-file-share", profile: ProfileWorkstationStandard, decision: DecisionNotRecommended, priority: PriorityNotApplicable},
		{id: "other-logon", profile: ProfileWorkstationStandard, decision: DecisionOptional, priority: PriorityOptional},
	}
	for _, test := range tests {
		rule := defaultProfileRule(test.id, test.profile)
		if rule.decision != test.decision || rule.priority != test.priority {
			t.Errorf("%s/%s = decision %q priority %q; want %q/%q", test.id, test.profile, rule.decision, rule.priority, test.decision, test.priority)
		}
	}
}


func TestBuildControlsOrdersByAttentionPriorityThenID(t *testing.T) {
	report := buildControls(Report{Profile: ProfileServer}, nil)
	if len(report.Controls) != len(policyDefinitions) {
		t.Fatalf("controls = %d, want %d", len(report.Controls), len(policyDefinitions))
	}
	for index := 1; index < len(report.Controls); index++ {
		previous, current := report.Controls[index-1], report.Controls[index]
		previousRank, currentRank := priorityRank(previous.Priority), priorityRank(current.Priority)
		if previousRank > currentRank {
			t.Fatalf("priority order regressed from %q (%s) to %q (%s)", previous.ID, previous.Priority, current.ID, current.Priority)
		}
		if previousRank == currentRank && previous.ID > current.ID {
			t.Fatalf("controls in priority group %q are not sorted by ID: %q before %q", previous.Priority, previous.ID, current.ID)
		}
	}
	if report.Controls[0].Priority != PriorityBaseline {
		t.Fatalf("first attention group = %q, want baseline", report.Controls[0].Priority)
	}
	roleIndex := -1
	scopeIndex := -1
	optionalIndex := -1
	for index, control := range report.Controls {
		switch control.Priority {
		case PriorityRoleSpecific:
			if roleIndex == -1 {
				roleIndex = index
			}
		case PriorityScopeReview:
			if scopeIndex == -1 {
				scopeIndex = index
			}
		case PriorityOptional:
			if optionalIndex == -1 {
				optionalIndex = index
			}
		}
	}
	if roleIndex < 0 || scopeIndex < 0 || optionalIndex < 0 {
		t.Fatalf("test profile did not exercise every priority group: %#v", report.Controls)
	}
	if !(roleIndex < scopeIndex && scopeIndex < optionalIndex) {
		t.Fatalf("priority groups are not ordered role -> scope review -> optional: role=%d scope=%d optional=%d", roleIndex, scopeIndex, optionalIndex)
	}
	if report.Controls[roleIndex].ID != "process-creation" {
		t.Fatalf("first role-specific control = %q, want process-creation", report.Controls[roleIndex].ID)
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
	if state := currentStateForObservation(observation); state != StateUnknown {
		t.Fatalf("state = %q, want unknown", state)
	}
	if state := currentStateForObservation(PolicyObservation{ID: "logon", Status: ObservationKnown, SuccessAudited: boolValue(false), FailureAudited: boolValue(false)}); state != StateNotConfigured {
		t.Fatalf("no audit state = %q, want not_configured", state)
	}
}

func TestCurrentStateAndRecommendationCoverageAreSeparate(t *testing.T) {
	enabledSuccess := PolicyObservation{
		ID:             "special-logon",
		Status:         ObservationKnown,
		SuccessAudited: boolValue(true),
		FailureAudited: boolValue(false),
	}
	if state := currentStateForObservation(enabledSuccess); state != StateConfigured {
		t.Fatalf("success-only policy current state = %q, want configured", state)
	}
	rule := defaultProfileRule("special-logon", ProfileWorkstationStandard)
	success, failure := suggestedAuditFlags("special-logon", ProfileWorkstationStandard)
	if coverage := recommendationCoverage(enabledSuccess, rule, success, failure); coverage != CoverageMeets {
		t.Fatalf("special-logon coverage = %q, want meets recommendation", coverage)
	}

	logon := PolicyObservation{
		ID:             "logon",
		Status:         ObservationKnown,
		SuccessAudited: boolValue(true),
		FailureAudited: boolValue(false),
	}
	rule = defaultProfileRule("logon", ProfileWorkstationStandard)
	success, failure = suggestedAuditFlags("logon", ProfileWorkstationStandard)
	if coverage := recommendationCoverage(logon, rule, success, failure); coverage != CoveragePartial {
		t.Fatalf("logon coverage = %q, want partial", coverage)
	}
}

func TestRecommendationCoverageDoesNotInventScope(t *testing.T) {
	knownOff := PolicyObservation{
		ID:             "file-system",
		Status:         ObservationKnown,
		SuccessAudited: boolValue(false),
		FailureAudited: boolValue(false),
	}
	rule := defaultProfileRule("file-system", ProfileHighValue)
	success, failure := suggestedAuditFlags("file-system", ProfileHighValue)
	if coverage := recommendationCoverage(knownOff, rule, success, failure); coverage != CoverageReview {
		t.Fatalf("file-system coverage = %q, want review_required", coverage)
	}

	unsupported := PolicyObservation{ID: "logon", Status: ObservationUnknown}
	rule = defaultProfileRule("logon", ProfileWorkstationStandard)
	success, failure = suggestedAuditFlags("logon", ProfileWorkstationStandard)
	if coverage := recommendationCoverage(unsupported, rule, success, failure); coverage != CoverageUnknown {
		t.Fatalf("unknown data coverage = %q, want unknown", coverage)
	}
}

type snapshotProvider struct {
	snapshot Snapshot
}

func (provider snapshotProvider) Snapshot(context.Context) (Snapshot, error) {
	return provider.snapshot, nil
}

func TestCollectReportsPartialWhenAnyPolicyObservationIsUnknown(t *testing.T) {
	observations := make([]PolicyObservation, 0, len(policyDefinitions))
	for _, definition := range policyDefinitions {
		if definition.id == "logon" {
			observations = append(observations, PolicyObservation{ID: definition.id, Status: ObservationUnknown})
			continue
		}
		observations = append(observations, PolicyObservation{
			ID:             definition.id,
			SuccessAudited: boolValue(false),
			FailureAudited: boolValue(false),
			Status:         ObservationKnown,
		})
	}
	report := Collect(context.Background(), snapshotProvider{snapshot: Snapshot{
		CollectionStatus: StatusOK,
		Policies:         observations,
	}}, ProfileWorkstationStandard)
	if report.CollectionStatus != StatusPartial {
		t.Fatalf("collection status = %q, want partial", report.CollectionStatus)
	}
	for _, control := range report.Controls {
		if control.ID == "logon" {
			if control.CurrentState != StateUnknown || control.RecommendationCoverage != CoverageUnknown {
				t.Fatalf("unknown observation was presented as a finding: %#v", control)
			}
			return
		}
	}
	t.Fatal("logon control missing")
}

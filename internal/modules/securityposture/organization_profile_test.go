package securityposture

import (
	"context"
	"strings"
	"testing"
)

func validOrganizationProfileForTest() OrganizationProfile {
	return OrganizationProfile{
		SchemaVersion: OrganizationProfileSchemaVersion,
		ID:            "office-confidential-workstations",
		Name:          "Estaciones de trabajo confidenciales",
		Version:       "1.0.0",
		BaseProfile:   ProfileWorkstationStandard,
		Context: OrganizationBusinessContext{
			DataSensitivity:            DataSensitivityConfidential,
			RemovableMediaPolicy:       RemovableMediaRestricted,
			SharedResourceRole:         SharedResourcesClient,
			CentralLogStrategy:         CentralLogCentralized,
			TargetCentralRetentionDays: 90,
		},
		Controls: []OrganizationControlIntent{
			{ID: "process-creation", Intent: OrganizationIntentRequired, Rationale: "La empresa necesita trazabilidad adicional de procesos."},
			{ID: "file-system", Intent: OrganizationIntentRequired, Rationale: "La empresa necesita auditar carpetas de datos críticos.", ScopeReference: "critical-business-folders"},
			{ID: "removable-storage", Intent: OrganizationIntentRequired, Rationale: "La empresa restringe USB y revisa intentos de acceso.", ScopeReference: "managed-removable-media"},
		},
	}
}

func TestOrganizationProfileValidation(t *testing.T) {
	profile := validOrganizationProfileForTest()
	if err := profile.Validate(); err != nil {
		t.Fatalf("valid organization profile rejected: %v", err)
	}
}

func TestOrganizationProfileRejectsInvalidDeclarations(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*OrganizationProfile)
	}{
		{name: "invalid identifier", mutate: func(p *OrganizationProfile) { p.ID = "../company" }},
		{name: "invalid display name", mutate: func(p *OrganizationProfile) { p.Name = " Empresa\n" }},
		{name: "invalid version", mutate: func(p *OrganizationProfile) { p.Version = "01.0.0" }},
		{name: "overlong version", mutate: func(p *OrganizationProfile) { p.Version = strings.Repeat("1", 33) + ".0.0" }},
		{name: "invalid UTF-8 name", mutate: func(p *OrganizationProfile) { p.Name = string([]byte{0xff, 0xfe, 0xfd}) }},
		{name: "bidirectional override in display name", mutate: func(p *OrganizationProfile) { p.Name = "Empresa\u202e confidencial" }},
		{name: "zero-width format character in display name", mutate: func(p *OrganizationProfile) { p.Name = "Empresa\u200b confidencial" }},
		{name: "format control in control rationale", mutate: func(p *OrganizationProfile) { p.Controls[0].Rationale = "La empresa\u2066 necesita trazabilidad." }},
		{name: "unknown base role", mutate: func(p *OrganizationProfile) { p.BaseProfile = "unknown" }},
		{name: "unknown data sensitivity", mutate: func(p *OrganizationProfile) { p.Context.DataSensitivity = "secret" }},
		{name: "negative retention", mutate: func(p *OrganizationProfile) { p.Context.TargetCentralRetentionDays = -1 }},
		{name: "retention without central logging", mutate: func(p *OrganizationProfile) {
			p.Context.CentralLogStrategy = CentralLogLocalOnly
		}},
		{name: "duplicate control", mutate: func(p *OrganizationProfile) {
			p.Controls = append(p.Controls, p.Controls[0])
		}},
		{name: "unknown control", mutate: func(p *OrganizationProfile) { p.Controls[0].ID = "unknown-control" }},
		{name: "unknown intent", mutate: func(p *OrganizationProfile) { p.Controls[0].Intent = "enable_everything" }},
		{name: "missing sensitive scope", mutate: func(p *OrganizationProfile) { p.Controls[1].ScopeReference = "" }},
		{name: "path-like scope reference", mutate: func(p *OrganizationProfile) { p.Controls[1].ScopeReference = "../private" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile := validOrganizationProfileForTest()
			test.mutate(&profile)
			if err := profile.Validate(); err == nil {
				t.Fatal("invalid organization declaration was accepted")
			}
		})
	}
}

func TestOrganizationContextConsiderationsAreSpecificAndReadOnly(t *testing.T) {
	profile := validOrganizationProfileForTest()
	profile.Context.DataSensitivity = DataSensitivityRegulated
	profile.Context.RemovableMediaPolicy = RemovableMediaBlocked
	profile.Context.SharedResourceRole = SharedResourcesBoth
	profile.Context.CentralLogStrategy = CentralLogCentralized
	profile.Context.TargetCentralRetentionDays = 90
	report, err := CollectForOrganization(context.Background(), snapshotProvider{snapshot: Snapshot{
		Source: "fixture", PolicyScope: "system", CollectionStatus: StatusOK,
	}}, profile)
	if err != nil {
		t.Fatalf("CollectForOrganization: %v", err)
	}
	if report.SchemaVersion != "1.2.0" || len(report.OrganizationContextConsiderations) != 4 {
		t.Fatalf("unexpected report version or considerations: version=%s considerations=%#v", report.SchemaVersion, report.OrganizationContextConsiderations)
	}
	byID := make(map[string]OrganizationContextConsideration, len(report.OrganizationContextConsiderations))
	for _, item := range report.OrganizationContextConsiderations {
		if item.Priority != PriorityScopeReview || item.Title == "" || item.Recommendation == "" || item.Rationale == "" || len(item.ValidationSteps) == 0 {
			t.Fatalf("incomplete contextual consideration: %#v", item)
		}
		byID[item.ID] = item
	}
	for _, id := range []string{"critical-data-audit-scope", "central-retention-verification", "removable-media-enforcement-and-audit", "shared-resource-audit-scope"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("missing consideration %q", id)
		}
	}
	if !strings.Contains(byID["central-retention-verification"].Context, "90 días") {
		t.Fatalf("declared retention objective not explained: %#v", byID["central-retention-verification"])
	}
	if !strings.Contains(byID["removable-media-enforcement-and-audit"].Rationale, "no demuestra lectura ni copia") {
		t.Fatalf("USB evidence limitation missing: %#v", byID["removable-media-enforcement-and-audit"])
	}
	for _, control := range report.Controls {
		if control.SuggestedSuccessAudit != nil && (control.ID == "file-system" || control.ID == "removable-storage" || control.ID == "detailed-file-share") {
			t.Fatalf("context recommendation must not create automatic audit flags: %#v", control)
		}
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("context recommendations must remain read-only: %#v", report)
	}
}

func TestOrganizationContextConsiderationsRespectUnknownAndMissingContext(t *testing.T) {
	profile := validOrganizationProfileForTest()
	profile.Context = OrganizationBusinessContext{
		DataSensitivity:      DataSensitivityUnknown,
		RemovableMediaPolicy: RemovableMediaUnknown,
		SharedResourceRole:   SharedResourcesUnknown,
		CentralLogStrategy:   CentralLogUnknown,
	}
	report, err := CollectForOrganization(context.Background(), snapshotProvider{}, profile)
	if err != nil {
		t.Fatalf("CollectForOrganization: %v", err)
	}
	if len(report.OrganizationContextConsiderations) != 0 {
		t.Fatalf("unknown context must not generate inferred recommendations: %#v", report.OrganizationContextConsiderations)
	}
}
func TestCollectForOrganizationSeparatesIntentFromObservedPolicy(t *testing.T) {
	profile := validOrganizationProfileForTest()
	observations := make([]PolicyObservation, 0, len(policyDefinitions))
	for _, definition := range policyDefinitions {
		observations = append(observations, PolicyObservation{
			ID:             definition.id,
			SuccessAudited: boolValue(false),
			FailureAudited: boolValue(false),
			Status:         ObservationKnown,
		})
	}
	report, err := CollectForOrganization(context.Background(), snapshotProvider{snapshot: Snapshot{
		Source:           "fixture",
		PolicyScope:      "system",
		CollectionStatus: StatusOK,
		Policies:         observations,
	}}, profile)
	if err != nil {
		t.Fatalf("CollectForOrganization: %v", err)
	}
	if report.SchemaVersion != "1.2.0" || report.OrganizationProfile == nil ||
		report.OrganizationProfile.VerificationStatus != OrganizationProfileDeclaredOnly {
		t.Fatalf("organization declaration status was not preserved: %#v", report.OrganizationProfile)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatalf("organization report must remain read-only: %#v", report)
	}

	var fileSystem, processCreation *Control
	for index := range report.Controls {
		switch report.Controls[index].ID {
		case "file-system":
			fileSystem = &report.Controls[index]
		case "process-creation":
			processCreation = &report.Controls[index]
		}
	}
	var removableStorage *Control
	for index := range report.Controls {
		if report.Controls[index].ID == "removable-storage" {
			removableStorage = &report.Controls[index]
			break
		}
	}
	if fileSystem == nil || fileSystem.OrganizationIntent != OrganizationIntentRequired ||
		fileSystem.OrganizationAlignment != OrganizationAlignmentReviewRequired ||
		fileSystem.OrganizationScopeReference != "critical-business-folders" ||
		fileSystem.SuggestedSuccessAudit != nil || fileSystem.SuggestedFailureAudit != nil {
		t.Fatalf("file system intent was incorrectly treated as an automatic audit setting: %#v", fileSystem)
	}
	if removableStorage == nil || removableStorage.OrganizationAlignment != OrganizationAlignmentReviewRequired ||
		removableStorage.SuggestedSuccessAudit != nil || removableStorage.SuggestedFailureAudit != nil {
		t.Fatalf("removable-storage intent must remain an explicit scope review: %#v", removableStorage)
	}
	if processCreation == nil || processCreation.OrganizationAlignment != OrganizationAlignmentConflict {
		t.Fatalf("conflict with the standard role rule was not exposed: %#v", processCreation)
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "conflicto") {
		t.Fatalf("report should explain the policy conflict: %#v", report.Warnings)
	}
}

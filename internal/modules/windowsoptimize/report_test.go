package windowsoptimize

import (
	"strings"
	"testing"
)

func TestIdentifyReleaseUsesBuildNotDisplayLabel(t *testing.T) {
	cases := []struct {
		build      uint32
		family     string
		release    string
		recognized bool
	}{
		{19044, "Windows 10", "21H2", true},
		{19045, "Windows 10", "22H2", true},
		{22631, "Windows 11", "23H2", true},
		{26100, "Windows 11", "24H2", true},
		{26200, "Windows 11", "25H2", true},
		{28000, "Windows 11", "26H1", true},
		{26300, "Windows 11", "26H2", true},
		{26301, "", "", false},
		{99999, "", "", false},
	}
	for _, tc := range cases {
		family, release, recognized := IdentifyRelease(tc.build)
		if family != tc.family || release != tc.release || recognized != tc.recognized {
			t.Errorf("IdentifyRelease(%d) = %q/%q/%v", tc.build, family, release, recognized)
		}
	}
}

func TestBuildReportNeverEnablesMutationsOrBlindServiceDisable(t *testing.T) {
	version := WindowsVersion{Build: 26200, Edition: "Professional", Architecture: "amd64"}
	delayed := true
	trigger := false
	report := BuildReport(
		version,
		map[string]string{"WSearch": "running", "SysMain": "running", "XblAuthManager": "stopped"},
		map[string]ServiceConfig{
			"WSearch":        {Observed: true, QueryStatus: "available", StartMode: "automatic", DelayedAutoStart: &delayed},
			"SysMain":        {Observed: true, QueryStatus: "available", StartMode: "automatic", TriggerStart: &trigger},
			"XblAuthManager": {Observed: true, QueryStatus: "available", StartMode: "manual"},
		},
		"partial",
		nil,
	)
	if !report.Windows.Recognized || report.Windows.Release != "25H2" {
		t.Fatalf("version mapping not preserved: %#v", report.Windows)
	}
	if report.ExecutionEnabled || report.MutationsApplied {
		t.Fatal("report enabled execution or claimed mutations")
	}
	for _, item := range report.Recommendations {
		if item.ExecutionEnabled || strings.Contains(strings.ToLower(item.RecommendedDecision), "deshabilitar ahora") {
			t.Errorf("recommendation is executable or blind: %#v", item)
		}
	}
	if report.ServiceCollection != "partial" {
		t.Fatalf("service collection = %q, want partial", report.ServiceCollection)
	}
}

func TestUnknownBuildDoesNotProduceRecommendations(t *testing.T) {
	report := BuildReport(WindowsVersion{Build: 99999}, map[string]string{"WSearch": "running"}, nil, "ok", nil)
	if report.Status != "unsupported_build" || report.Windows.Recognized || len(report.Recommendations) != 0 {
		t.Fatalf("unknown build was treated as supported: %#v", report)
	}
}

func TestSupportNotesHandleWindows10LTSCSeparately(t *testing.T) {
	win10 := supportNote(WindowsVersion{Family: "Windows 10", Release: "22H2", Edition: "Professional"})
	if !strings.Contains(win10, "14-10-2025") || !strings.Contains(win10, "ESU") {
		t.Fatalf("Windows 10 22H2 support note incomplete: %q", win10)
	}
	enterpriseLTSC := supportNote(WindowsVersion{Family: "Windows 10", Release: "21H2", Edition: "EnterpriseS"})
	if !strings.Contains(enterpriseLTSC, "12-01-2027") {
		t.Fatalf("Windows 10 Enterprise LTSC support note incomplete: %q", enterpriseLTSC)
	}
	iotLTSC := supportNote(WindowsVersion{Family: "Windows 10", Release: "21H2", Edition: "IoTEnterpriseS"})
	if !strings.Contains(iotLTSC, "13-01-2032") {
		t.Fatalf("Windows 10 IoT Enterprise LTSC support note incomplete: %q", iotLTSC)
	}
	win11Pro := supportNote(WindowsVersion{Family: "Windows 11", Release: "24H2", Edition: "Professional"})
	if !strings.Contains(win11Pro, "13-10-2026") {
		t.Fatalf("Windows 11 24H2 Pro support note incomplete: %q", win11Pro)
	}
	win11Ent := supportNote(WindowsVersion{Family: "Windows 11", Release: "24H2", Edition: "Enterprise"})
	if !strings.Contains(win11Ent, "12-10-2027") {
		t.Fatalf("Windows 11 Enterprise support note incomplete: %q", win11Ent)
	}
}

func TestRecommendationShowsCurrentStateAndConfigWithoutExposingCommandDetails(t *testing.T) {
	delayed := true
	trigger := true
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Enterprise"},
		map[string]string{"WSearch": "running"},
		map[string]ServiceConfig{"WSearch": {
			Observed: true, QueryStatus: "available", StartMode: "automatic",
			DelayedAutoStart: &delayed, TriggerStart: &trigger,
		}},
		"ok",
		[]string{"warning"},
	)
	var search *Recommendation
	for i := range report.Recommendations {
		if report.Recommendations[i].ServiceName == "WSearch" {
			search = &report.Recommendations[i]
			break
		}
	}
	if search == nil || search.Presence != "present" || search.CurrentState != "running" ||
		search.CurrentStartMode != "automatic_delayed" || search.ReviewStatus != "observe_only" ||
		search.DelayedAutoStart == nil || !*search.DelayedAutoStart ||
		search.TriggerStart == nil || !*search.TriggerStart {
		t.Fatalf("service observation was not included: %#v", search)
	}
	if !strings.Contains(search.RecommendedDecision, "inicio por activación") {
		t.Fatalf("trigger-start configuration was not preserved: %q", search.RecommendedDecision)
	}
	if len(report.ServiceConfigWarnings) != 1 {
		t.Fatalf("warnings = %#v", report.ServiceConfigWarnings)
	}
}

func TestUnknownTriggerStartBlocksStartupRecommendations(t *testing.T) {
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Professional"},
		map[string]string{"Fax": "running"},
		map[string]ServiceConfig{
			"Fax": {Observed: true, QueryStatus: "available", StartMode: "automatic", TriggerStart: nil},
		},
		"partial",
		nil,
	)
	for _, item := range report.Recommendations {
		if item.ServiceName == "Fax" {
			if item.ReviewStatus != "insufficient_evidence" ||
				!strings.Contains(item.RecommendedDecision, "no permitió confirmar") {
				t.Fatalf("unknown trigger-start state became a recommendation: %#v", item)
			}
			return
		}
	}
	t.Fatal("Fax recommendation was not found")
}

func TestMissingOrUnqueryableServicesNeverBecomeDisableRecommendations(t *testing.T) {
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Professional"},
		nil,
		map[string]ServiceConfig{
			"WSearch": {Observed: false, QueryStatus: "not_found"},
			"Fax":     {Observed: false, QueryStatus: "permission_or_query_error"},
		},
		"partial",
		nil,
	)
	byName := make(map[string]Recommendation, len(report.Recommendations))
	for _, item := range report.Recommendations {
		byName[item.ServiceName] = item
	}
	if got := byName["WSearch"]; got.Presence != "not_present" || got.ReviewStatus != "not_applicable" ||
		!strings.Contains(got.RecommendedDecision, "no está instalado") {
		t.Fatalf("absent service was not marked not applicable: %#v", got)
	}
	if got := byName["Fax"]; got.Presence != "unknown" || got.ReviewStatus != "insufficient_evidence" ||
		!strings.Contains(got.RecommendedDecision, "No recomendar cambios") {
		t.Fatalf("unqueryable service was treated as eligible: %#v", got)
	}
}

func TestConditionalServiceReviewRequiresCompleteDependencyEvidence(t *testing.T) {
	triggerStart := false
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Professional"},
		map[string]string{"Fax": "running"},
		map[string]ServiceConfig{
			"Fax": {
				Observed: true, QueryStatus: "available", StartMode: "automatic",
				TriggerStart: &triggerStart, Dependencies: []string{"RpcSs"},
				DependenciesKnown: true, DependentServicesKnown: false,
			},
		},
		"partial",
		nil,
	)
	for _, item := range report.Recommendations {
		if item.ServiceName == "Fax" {
			if item.ReviewStatus != "insufficient_evidence" ||
				!strings.Contains(item.RecommendedDecision, "topología directa") {
				t.Fatalf("incomplete dependency evidence was treated as sufficient: %#v", item)
			}
			if !item.DependenciesKnown || item.DependentServicesKnown {
				t.Fatalf("dependency coverage flags were not preserved: %#v", item)
			}
			return
		}
	}
	t.Fatal("Fax recommendation was not found")
}

func TestDependentServicesBlockConditionalServiceReview(t *testing.T) {
	triggerStart := false
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Professional"},
		map[string]string{"Fax": "running"},
		map[string]ServiceConfig{
			"Fax": {
				Observed: true, QueryStatus: "available", StartMode: "automatic",
				TriggerStart: &triggerStart, Dependencies: []string{"RpcSs"},
				DependenciesKnown: true, DependentServiceCount: 2, DependentServicesKnown: true,
			},
		},
		"ok",
		nil,
	)
	for _, item := range report.Recommendations {
		if item.ServiceName == "Fax" {
			if item.ReviewStatus != "insufficient_evidence" ||
				!strings.Contains(item.RecommendedDecision, "2 servicio(s)") ||
				item.DependentServiceCount != 2 {
				t.Fatalf("dependent services did not block a conditional review: %#v", item)
			}
			return
		}
	}
	t.Fatal("Fax recommendation was not found")
}

func TestNoDependentServicesAllowsOnlyConditionalReview(t *testing.T) {
	triggerStart := false
	report := BuildReport(
		WindowsVersion{Build: 26100, Edition: "Professional"},
		map[string]string{"Fax": "running"},
		map[string]ServiceConfig{
			"Fax": {
				Observed: true, QueryStatus: "available", StartMode: "automatic",
				TriggerStart: &triggerStart, Dependencies: []string{"RpcSs"},
				DependenciesKnown: true, DependentServicesKnown: true,
			},
		},
		"ok",
		nil,
	)
	for _, item := range report.Recommendations {
		if item.ServiceName == "Fax" {
			if item.ReviewStatus != "conditional_review" || !item.DependenciesKnown ||
				item.DependentServiceCount != 0 || !item.DependentServicesKnown || item.ExecutionEnabled {
				t.Fatalf("complete empty dependency assessment was not preserved as a non-executable review: %#v", item)
			}
			return
		}
	}
	t.Fatal("Fax recommendation was not found")
}

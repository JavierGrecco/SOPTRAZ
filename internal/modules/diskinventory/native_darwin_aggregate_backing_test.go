//go:build darwin

package diskinventory

import (
	"strings"
	"testing"
)

func TestSummarizeDarwinAggregateBackingEvidenceCountsAppleStorageLayers(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		{RegistryID: 1, Class: "AppleRAIDStripeSet"},
		{RegistryID: 2, Class: "AppleRAIDMirrorSet"},
		{RegistryID: 3, Class: "AppleLVMGroup"},
		{RegistryID: 4, Class: "AppleLVMVolume", IsMedia: true},
		{RegistryID: 5, Class: "AppleRAIDMember"},
		{RegistryID: 6, Class: "IOMedia", IsMedia: true},
	}}
	got := summarizeDarwinAggregateBackingEvidence(graph)
	if got.AppleRAIDSetCount != 2 || got.AppleLVMGroupCount != 1 || got.AppleLVMVolumeCount != 1 {
		t.Fatalf("aggregate backing evidence = %#v", got)
	}
}

func TestDarwinAggregateBackingFindingsBlockUnresolvedMemberAndExtentRoles(t *testing.T) {
	findings := darwinAggregateBackingFindings(darwinAggregateBackingEvidence{
		AppleRAIDSetCount:   2,
		AppleLVMGroupCount:  1,
		AppleLVMVolumeCount: 3,
	}, "destino APFS")
	if len(findings) != 2 {
		t.Fatalf("findings = %#v, want separate RAID and LVM blockers", findings)
	}
	expected := map[string][]string{
		"darwin_appleraid_member_roles_unresolved":   {"destino APFS", "spares", "miembros esperados"},
		"darwin_applelvm_extent_mapping_unavailable": {"destino APFS", "extents", "volumen lógico"},
	}
	for _, finding := range findings {
		if finding.Severity != "blocker" {
			t.Errorf("%s severity = %q", finding.Code, finding.Severity)
		}
		needles, ok := expected[finding.Code]
		if !ok {
			t.Errorf("unexpected aggregate finding %q", finding.Code)
			continue
		}
		for _, needle := range needles {
			if !strings.Contains(finding.Message, needle) {
				t.Errorf("%s omitted %q: %q", finding.Code, needle, finding.Message)
			}
		}
		delete(expected, finding.Code)
	}
	if len(expected) != 0 {
		t.Fatalf("missing aggregate blockers: %#v", expected)
	}
	if got := darwinAggregateBackingFindings(darwinAggregateBackingEvidence{}, "origen"); len(got) != 0 {
		t.Fatalf("plain storage graph unexpectedly received aggregate blockers: %#v", got)
	}
}

//go:build darwin

package diskinventory

import (
	"fmt"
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

func TestSummarizeDarwinRAIDRosterMatchesDeclaredMembersWithoutClassifyingExtraParents(t *testing.T) {
	const setUUID = "00000000-0000-4000-8000-000000000001"
	const memberA = "00000000-0000-4000-8000-000000000002"
	const memberB = "00000000-0000-4000-8000-000000000003"
	const extraParent = "00000000-0000-4000-8000-000000000004"
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		{
			RegistryID: 1, Class: "AppleRAIDMirrorSet", ParentIDs: []uint64{2, 3, 4},
			RAIDProperties: darwinIOKitRAIDProperties{
				SetUUID: darwinIOKitStringField{Present: true, Valid: true, Value: setUUID},
				ExpectedMemberUUIDs: darwinIOKitStringArrayField{
					Present: true, Valid: true, Values: []string{memberA, memberB},
				},
			},
		},
		{RegistryID: 2, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
			MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: memberA},
		}},
		{RegistryID: 3, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
			MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: memberB},
		}},
		{RegistryID: 4, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
			MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: extraParent},
		}},
	}}
	got := summarizeDarwinRAIDRoster(graph)
	if got.SetCount != 1 || got.ValidRosterCount != 1 || got.CompleteRosterCount != 1 ||
		got.UnresolvedRosterCount != 0 || got.ExpectedMemberCount != 2 ||
		got.MatchedMemberCount != 2 || got.UnclassifiedParentCount != 1 {
		t.Fatalf("RAID roster summary = %#v", got)
	}
	encoded := fmt.Sprint(got)
	for _, secret := range []string{setUUID, memberA, memberB, extraParent} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("private RAID UUID %q leaked into summary: %q", secret, encoded)
		}
	}
}

func TestSummarizeDarwinRAIDRosterFailsClosedForIncompleteOrAmbiguousMetadata(t *testing.T) {
	tests := map[string]darwinIOKitClassGraph{
		"legacy set without v2 roster": {Nodes: []darwinIOKitClassNode{
			{RegistryID: 1, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{2}},
			{RegistryID: 2, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
				MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000002"},
			}},
		}},
		"missing expected member": {Nodes: []darwinIOKitClassNode{
			{RegistryID: 1, Class: "AppleRAIDConcatSet", ParentIDs: []uint64{2},
				RAIDProperties: darwinIOKitRAIDProperties{ExpectedMemberUUIDs: darwinIOKitStringArrayField{
					Present: true, Valid: true, Values: []string{"00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000003"},
				}}},
			{RegistryID: 2, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
				MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000002"},
			}},
		}},
		"duplicate member services": {Nodes: []darwinIOKitClassNode{
			{RegistryID: 1, Class: "AppleRAIDStripeSet", ParentIDs: []uint64{2, 3},
				RAIDProperties: darwinIOKitRAIDProperties{ExpectedMemberUUIDs: darwinIOKitStringArrayField{
					Present: true, Valid: true, Values: []string{"00000000-0000-4000-8000-000000000002"},
				}}},
			{RegistryID: 2, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
				MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000002"},
			}},
			{RegistryID: 3, Class: "AppleRAIDMember", RAIDProperties: darwinIOKitRAIDProperties{
				MemberUUID: darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000002"},
			}},
		}},
		"duplicate roster UUID": {Nodes: []darwinIOKitClassNode{
			{RegistryID: 1, Class: "AppleRAIDMirrorSet", RAIDProperties: darwinIOKitRAIDProperties{
				ExpectedMemberUUIDs: darwinIOKitStringArrayField{
					Present: true, Valid: true, Values: []string{"00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000002"},
				}},
			}},
		}},
		"missing member sentinel": {Nodes: []darwinIOKitClassNode{
			{RegistryID: 1, Class: "AppleRAIDMirrorSet", RAIDProperties: darwinIOKitRAIDProperties{
				ExpectedMemberUUIDs: darwinIOKitStringArrayField{
					Present: true, Valid: true, Values: []string{darwinAppleRAIDMissingUUID},
				}},
			}},
		}},
	}
	for name, graph := range tests {
		t.Run(name, func(t *testing.T) {
			got := summarizeDarwinRAIDRoster(graph)
			if got.SetCount != 1 || got.CompleteRosterCount != 0 || got.UnresolvedRosterCount != 1 {
				t.Fatalf("incomplete RAID roster was accepted: %#v", got)
			}
		})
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

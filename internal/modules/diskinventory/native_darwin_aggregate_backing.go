//go:build darwin

package diskinventory

import (
	"fmt"
	"strings"
)

// darwinAggregateBackingEvidence records aggregate storage layers whose
// IORegistry ancestry is not, by itself, an exact map of the media used by
// the mounted volume.
type darwinRAIDRosterSummary struct {
	SetCount                int
	ValidRosterCount        int
	CompleteRosterCount     int
	UnresolvedRosterCount   int
	ExpectedMemberCount     int
	MatchedMemberCount      int
	UnclassifiedParentCount int
}

func (summary *darwinRAIDRosterSummary) add(other darwinRAIDRosterSummary) {
	summary.SetCount += other.SetCount
	summary.ValidRosterCount += other.ValidRosterCount
	summary.CompleteRosterCount += other.CompleteRosterCount
	summary.UnresolvedRosterCount += other.UnresolvedRosterCount
	summary.ExpectedMemberCount += other.ExpectedMemberCount
	summary.MatchedMemberCount += other.MatchedMemberCount
	summary.UnclassifiedParentCount += other.UnclassifiedParentCount
}

type darwinAggregateBackingEvidence struct {
	AppleRAIDSetCount   int
	AppleLVMGroupCount  int
	AppleLVMVolumeCount int
	RAIDRoster          darwinRAIDRosterSummary
}

func summarizeDarwinAggregateBackingEvidence(graph darwinIOKitClassGraph) darwinAggregateBackingEvidence {
	var evidence darwinAggregateBackingEvidence
	evidence.RAIDRoster = summarizeDarwinRAIDRoster(graph)
	for _, node := range graph.Nodes {
		switch node.Class {
		case "AppleRAIDSet", "AppleRAIDConcatSet", "AppleRAIDMirrorSet", "AppleRAIDStripeSet":
			evidence.AppleRAIDSetCount++
		case "AppleLVMGroup":
			evidence.AppleLVMGroupCount++
		case "AppleLVMVolume":
			evidence.AppleLVMVolumeCount++
		}
	}
	return evidence
}

// summarizeDarwinRAIDRoster checks whether the v2 AppleRAID-Members UUID list
// published on each set is represented by its direct AppleRAID member services.
// Additional parents are counted but never automatically classified as spares.
func summarizeDarwinRAIDRoster(graph darwinIOKitClassGraph) darwinRAIDRosterSummary {
	var summary darwinRAIDRosterSummary
	nodes := make(map[uint64]darwinIOKitClassNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodes[node.RegistryID] = node
	}
	for _, set := range graph.Nodes {
		if !isDarwinAppleRAIDSetClass(set.Class) {
			continue
		}
		summary.SetCount++
		roster := set.RAIDProperties.ExpectedMemberUUIDs
		if !roster.Present || !roster.Valid || len(roster.Values) == 0 {
			summary.UnresolvedRosterCount++
			continue
		}
		summary.ValidRosterCount++
		expected := make(map[string]struct{}, len(roster.Values))
		validRoster := true
		for _, value := range roster.Values {
			normalized := strings.ToLower(strings.TrimSpace(value))
			if !validDarwinAppleRAIDMemberUUID(value) {
				validRoster = false
				continue
			}
			if _, duplicate := expected[normalized]; duplicate {
				validRoster = false
				continue
			}
			expected[normalized] = struct{}{}
		}
		summary.ExpectedMemberCount += len(expected)
		observed := make(map[string]int, len(expected))
		for _, parentID := range set.ParentIDs {
			parent, exists := nodes[parentID]
			if !exists || !isDarwinAppleRAIDServiceClass(parent.Class) ||
				!parent.RAIDProperties.MemberUUID.Present ||
				!parent.RAIDProperties.MemberUUID.Valid ||
				strings.TrimSpace(parent.RAIDProperties.MemberUUID.Value) == "" {
				summary.UnclassifiedParentCount++
				validRoster = false
				continue
			}
			memberUUID := strings.ToLower(strings.TrimSpace(parent.RAIDProperties.MemberUUID.Value))
			if _, isExpectedMember := expected[memberUUID]; !isExpectedMember {
				// An extra parent may be a spare, but the graph edge alone
				// cannot prove that role.
				summary.UnclassifiedParentCount++
				continue
			}
			observed[memberUUID]++
		}
		for memberUUID := range expected {
			if observed[memberUUID] == 1 {
				summary.MatchedMemberCount++
			} else {
				validRoster = false
			}
		}
		for _, count := range observed {
			if count != 1 {
				validRoster = false
			}
		}
		if validRoster {
			summary.CompleteRosterCount++
		} else {
			summary.UnresolvedRosterCount++
		}
	}
	return summary
}

// darwinAggregateBackingFindings separates a structurally traversable graph
// from a complete, exact backing map. AppleRAID parent edges include both
// data members and spares; an LVM group's parent edges do not expose the
// per-volume extent-to-member mapping.
func darwinAggregateBackingFindings(evidence darwinAggregateBackingEvidence, scope string) []Finding {
	findings := make([]Finding, 0, 2)
	if evidence.AppleRAIDSetCount > 0 {
		findings = append(findings, Finding{
			Code:     "darwin_appleraid_member_roles_unresolved",
			Severity: "blocker",
			Message: fmt.Sprintf(
				"El grafo de %s contiene %d observación(es) de sets AppleRAID. Apple conecta miembros de datos y posibles spares como padres. Se contrastó la lista v2 AppleRAID-Members en %d/%d sets; UUID de miembros esperados=%d, contrastados con un único servicio=%d, rosters sin verificar=%d y padres adicionales/no clasificados=%d. Un padre adicional no se presume spare y los sets legacy/incompletos siguen bloqueados. Estas ramas aún no constituyen un mapa físico exacto. No se consulta AppleRAIDUserClient ni se abre el controlador en forma exclusiva.",
				scope, evidence.AppleRAIDSetCount,
				evidence.RAIDRoster.CompleteRosterCount, evidence.RAIDRoster.SetCount,
				evidence.RAIDRoster.ExpectedMemberCount, evidence.RAIDRoster.MatchedMemberCount,
				evidence.RAIDRoster.UnresolvedRosterCount, evidence.RAIDRoster.UnclassifiedParentCount,
			),
		})
	}
	if evidence.AppleLVMGroupCount > 0 || evidence.AppleLVMVolumeCount > 0 {
		findings = append(findings, Finding{
			Code:     "darwin_applelvm_extent_mapping_unavailable",
			Severity: "blocker",
			Message: fmt.Sprintf(
				"El grafo de %s contiene %d observación(es) AppleLVMGroup y %d AppleLVMVolume. Apple mantiene extents por volumen y asigna cada extent a un índice de miembro; el padre AppleLVMGroup expone el conjunto de miembros, no qué miembros usa este volumen lógico. No se puede tratar a todos los miembros del grupo como backing exacto sin un mapa de extents verificable. No se consulta AppleRAIDUserClient ni se abre el controlador en forma exclusiva.",
				scope, evidence.AppleLVMGroupCount, evidence.AppleLVMVolumeCount,
			),
		})
	}
	return findings
}

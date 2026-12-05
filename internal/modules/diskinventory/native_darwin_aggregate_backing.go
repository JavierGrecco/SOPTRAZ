//go:build darwin

package diskinventory

import "fmt"

// darwinAggregateBackingEvidence records aggregate storage layers whose
// IORegistry ancestry is not, by itself, an exact map of the media used by
// the mounted volume.
type darwinAggregateBackingEvidence struct {
	AppleRAIDSetCount   int
	AppleLVMGroupCount  int
	AppleLVMVolumeCount int
}

func summarizeDarwinAggregateBackingEvidence(graph darwinIOKitClassGraph) darwinAggregateBackingEvidence {
	var evidence darwinAggregateBackingEvidence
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
				"El grafo de %s contiene %d observación(es) de sets AppleRAID. Apple conecta tanto miembros de datos como spares al set; la ascendencia IORegistry por sí sola no distingue esos roles ni acredita todos los miembros esperados. Estas ramas son candidatos posibles, no un mapa exacto de backing. No se consulta AppleRAIDUserClient ni se abre el controlador en forma exclusiva.",
				scope, evidence.AppleRAIDSetCount,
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

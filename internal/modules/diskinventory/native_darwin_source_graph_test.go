//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeDarwinSourceMediaGraphInspector struct {
	*fakeDarwinRegistryInspector
	summary     darwinSourceMediaGraphSummary
	inspectErr  error
	inspectedAs string
}

func (inspector *fakeDarwinSourceMediaGraphInspector) InspectSourceMediaGraph(
	_ context.Context,
	bsdName string,
) (darwinSourceMediaGraphSummary, error) {
	inspector.inspectedAs = bsdName
	return inspector.summary, inspector.inspectErr
}

func sourceGraphProviderNode(id uint64) darwinIOKitClassNode {
	return darwinIOKitClassNode{
		RegistryID: id, Class: "IOAHCIBlockStorageDevice", IsBlockStorageDevice: true,
		StorageCharacteristics: darwinIOKitStorageCharacteristics{
			Protocol: darwinIOKitProtocolCharacteristics{
				Present: true, IsDictionary: true,
				PhysicalInterconnect:         darwinIOKitStringField{Present: true, Valid: true, Value: "SATA"},
				PhysicalInterconnectLocation: darwinIOKitStringField{Present: true, Valid: true, Value: "Internal"},
			},
		},
	}
}

func sourceGraphMedia(id uint64, name string, whole bool, size uint64, parents ...uint64) darwinIOKitClassNode {
	return darwinIOKitClassNode{
		RegistryID: id, Class: "IOMedia", IsMedia: true, ParentIDs: parents,
		MediaProperties: darwinIOKitMediaProperties{
			BSDName: darwinIOKitStringField{Present: true, Valid: true, Value: name},
			Content: darwinIOKitStringField{Present: true, Valid: true, Value: "GUID_partition_scheme"},
			Whole:   darwinIOKitBooleanField{Present: true, Valid: true, Value: whole},
			Size:    darwinIOKitNumberField{Present: true, Valid: true, Value: size},
		},
	}
}

func TestSummarizeDarwinSourceMediaGraphFindsWholeRootATAEndpointWithoutPromotingIdentity(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		sourceGraphMedia(10, "disk4", true, 1<<40, 20),
		{RegistryID: 20, Class: "IOBlockStorageDriver", ParentIDs: []uint64{30}},
		sourceGraphProviderNode(30),
	}}
	summary, err := summarizeDarwinSourceMediaGraph(context.Background(), graph, 10, "disk4", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.Complete || !summary.RootMediaPropertiesValid || !summary.RootWholeMedia ||
		!summary.StorageProjectionComplete || !summary.ATAIdentifyTargetDiscoveryComplete ||
		!summary.RootATAIdentifyCandidate || summary.ATAIdentifyTargetCount != 1 {
		t.Fatalf("whole source graph evidence was incomplete: %#v", summary)
	}
}

func TestSummarizeDarwinSourceMediaGraphDoesNotTreatPartitionAsWholeRoot(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		sourceGraphMedia(10, "disk4s2", false, 1<<39, 20),
		{RegistryID: 20, Class: "IOGUIDPartitionScheme", ParentIDs: []uint64{30}},
		sourceGraphMedia(30, "disk4", true, 1<<40, 40),
		{RegistryID: 40, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50}},
		sourceGraphProviderNode(50),
	}}
	summary, err := summarizeDarwinSourceMediaGraph(context.Background(), graph, 10, "disk4s2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.GraphComplete || !summary.StorageProjectionComplete ||
		!summary.RootMediaPropertiesValid || summary.RootWholeMedia ||
		summary.RootATAIdentifyCandidate || summary.ATAIdentifyTargetCount != 1 {
		t.Fatalf("partition graph was confused with the containing whole disk: %#v", summary)
	}
}

func TestDarwinSourceInspectsSourceGraphButKeepsPhysicalIdentityBlocked(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinSourceMediaGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
		summary: darwinSourceMediaGraphSummary{
			NodeCount: 3, MediaNodeCount: 1, DriverCount: 1, ProviderCount: 1, ResolvedDriverCount: 1,
			ProvidersResolved: true, GraphComplete: true, RootMediaPropertiesValid: true,
			RootWholeMedia: true, RootCapacityBytes: 1 << 40,
			StorageProjectionComplete: true, ProjectedNodeCount: 1, ATAIdentifyTargetCount: 1,
			ATAIdentifyTargetDiscoveryComplete: true, RootATAIdentifyCandidate: true, Complete: true,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if registry.inspectedAs != "disk4" {
		t.Fatalf("source graph inspected with BSD name %q", registry.inspectedAs)
	}
	var message string
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_source_media_graph_observed" {
			message = finding.Message
		}
	}
	for _, expected := range []string{"Whole=true", "candidato ATA de la propia raíz=true", "captura IDENTIFY intentada=false"} {
		if !strings.Contains(message, expected) {
			t.Fatalf("source graph evidence omitted %q: %q", expected, message)
		}
	}
	if snapshot.SourceWholePhysicalDisk || snapshot.TopologyComplete ||
		len(snapshot.Source.PhysicalMedia) != 0 || snapshot.CollectionStatus != CollectionPartial {
		t.Fatalf("source graph observation promoted physical inventory: %#v", snapshot)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_physical_topology_unresolved") {
		t.Fatal("physical topology blocker was removed")
	}
}

func TestDarwinSourceReportsSourceGraphCaptureFailure(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinSourceMediaGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
		inspectErr:                  errors.New("simulated registry failure"),
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_source_media_graph_unavailable") ||
		snapshot.SourceWholePhysicalDisk || snapshot.TopologyComplete {
		t.Fatalf("source graph failure was not kept blocked: %#v", snapshot)
	}
}

func TestDarwinSourcePropagatesSourceGraphCancellation(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinSourceMediaGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
		inspectErr:                  context.Canceled,
	}
	_, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("source graph cancellation returned %v", err)
	}
}

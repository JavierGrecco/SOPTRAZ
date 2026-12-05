//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/JavierGrecco/SOPTRAZ/internal/platform/darwinsmart"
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

func TestSummarizeDarwinSourceMediaGraphAcceptsAppleLVMVolumeAndCountsAggregateLayers(t *testing.T) {
	root := sourceGraphMedia(10, "disk4", true, 1<<40, 20)
	root.Class = "AppleLVMVolume"
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		root,
		{RegistryID: 20, Class: "AppleLVMGroup", ParentIDs: []uint64{30, 40}},
		{RegistryID: 30, Class: "AppleRAIDMember", ParentIDs: []uint64{31}},
		sourceGraphMedia(31, "disk2", true, 1<<40),
		{RegistryID: 40, Class: "AppleRAIDMember", ParentIDs: []uint64{41}},
		sourceGraphMedia(41, "disk3", true, 1<<40),
		{RegistryID: 50, Class: "AppleRAIDMirrorSet"},
	}}
	summary, err := summarizeDarwinSourceMediaGraph(context.Background(), graph, 10, "disk4", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.RootMediaPropertiesValid || !summary.RootWholeMedia || !summary.StorageProjectionComplete {
		t.Fatalf("AppleLVMVolume was not accepted as an IOMedia root: %#v", summary)
	}
	if summary.AppleLVMGroupCount != 1 || summary.AppleLVMVolumeCount != 1 || summary.AppleRAIDSetCount != 1 {
		t.Fatalf("Apple aggregate backing evidence was not retained: %#v", summary)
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
			AppleRAIDSetCount: 1, AppleLVMGroupCount: 1, AppleLVMVolumeCount: 1,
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
	if !hasDarwinFinding(snapshot.Findings, "darwin_appleraid_member_roles_unresolved") ||
		!hasDarwinFinding(snapshot.Findings, "darwin_applelvm_extent_mapping_unavailable") {
		t.Fatalf("aggregate backing-role blockers were not reported: %#v", snapshot.Findings)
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

func TestSummarizeDarwinSourceMediaGraphCapturesOnlyControllerScopedNVMeIdentity(t *testing.T) {
	graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
		sourceGraphMedia(10, "disk4", true, 1<<40, 20),
		{RegistryID: 20, Class: "IOBlockStorageDriver", ParentIDs: []uint64{30}},
		darwinNVMeProviderNode(30, darwinIOKitBooleanField{Present: true, Valid: true, Value: true}),
	}}
	readCalls := 0
	summary, err := summarizeDarwinSourceMediaGraph(
		context.Background(), graph, 10, "disk4", nil,
		func(_ context.Context, bsdName string, providerID uint64) ([darwinsmart.NVMeIdentifyDataSize]byte, error) {
			readCalls++
			if bsdName != "disk4" || providerID != 30 {
				t.Fatalf("NVMe controller read selector/provider = %q/%d", bsdName, providerID)
			}
			return validDarwinNVMeControllerIdentify(), nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if readCalls != 1 || !summary.NVMeIdentifyTargetDiscoveryComplete ||
		summary.NVMeIdentifyTargetCount != 1 || !summary.NVMeControllerIdentityCaptureAttempted ||
		!summary.NVMeControllerIdentityCaptureComplete || summary.NVMeControllerReadSucceededCount != 1 ||
		summary.NVMeControllerReadFailedCount != 0 || summary.NVMeControllerMalformedCount != 0 ||
		summary.NVMeControllerIdentityAvailableCount != 1 {
		t.Fatalf("NVMe controller capture summary is incomplete: %#v", summary)
	}
	root := summary.RootNVMeControllerIdentityObservation
	if root == nil || root.MediaCount != 1 || root.MaximumValidNamespaceID != 3 ||
		!root.IdentityAvailable || !validPhysicalFingerprint(root.fingerprintValue()) {
		t.Fatalf("root NVMe controller identity was not retained at controller scope: %#v", root)
	}
	if !summary.GraphComplete || !summary.RootWholeMedia || !summary.StorageProjectionComplete {
		t.Fatalf("controller observation changed structural graph evidence: %#v", summary)
	}
	if strings.Contains(fmt.Sprintf("%#v", *root), root.fingerprintValue()) ||
		strings.Contains(fmt.Sprint(*root), root.fingerprintValue()) {
		t.Fatalf("controller fingerprint escaped through formatting: %#v", root)
	}
}

//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeDarwinRegistryInspector struct {
	mounted                bool
	complete               bool
	err                    error
	source                 string
	names                  []string
	physicalStores         []string
	physicalStoresIsAPFS   bool
	physicalStoresComplete bool
	physicalStoresErr      error
	physicalStoresInput    string
}

func (inspector *fakeDarwinRegistryInspector) SourceMounted(_ context.Context, source string, names []string) (bool, bool, error) {
	inspector.source = source
	inspector.names = append([]string(nil), names...)
	return inspector.mounted, inspector.complete, inspector.err
}

func (inspector *fakeDarwinRegistryInspector) PhysicalStoresForBSDName(_ context.Context, name string) ([]string, bool, bool, error) {
	inspector.physicalStoresInput = name
	return append([]string(nil), inspector.physicalStores...), inspector.physicalStoresIsAPFS,
		inspector.physicalStoresComplete, inspector.physicalStoresErr
}

type fakeDarwinStoreGraphInspector struct {
	*fakeDarwinRegistryInspector
	summaries      map[string]darwinAPFSStoreGraphSummary
	errors         map[string]error
	inspected      []string
	captureCalls   int
	captured       []darwinATAIdentifyTarget
	captureSummary darwinATAIdentityCaptureSummary
	captureErr     error
}

func (inspector *fakeDarwinStoreGraphInspector) InspectAPFSStoreGraph(
	_ context.Context,
	storeBSDName string,
) (darwinAPFSStoreGraphSummary, error) {
	inspector.inspected = append(inspector.inspected, storeBSDName)
	if err := inspector.errors[storeBSDName]; err != nil {
		return darwinAPFSStoreGraphSummary{}, err
	}
	summary, exists := inspector.summaries[storeBSDName]
	if !exists {
		return darwinAPFSStoreGraphSummary{}, errors.New("missing fake Store graph observation")
	}
	return summary, nil
}

func (inspector *fakeDarwinStoreGraphInspector) CaptureATAIdentityTargets(
	_ context.Context,
	targets []darwinATAIdentifyTarget,
) (darwinATAIdentityCaptureSummary, error) {
	inspector.captureCalls++
	inspector.captured = append([]darwinATAIdentifyTarget(nil), targets...)
	return inspector.captureSummary, inspector.captureErr
}

type fakeDarwinInventoryIO struct {
	sourceRdev      uint64
	sourceIsBlock   bool
	sourceErr       error
	resolvedPath    string
	resolveErr      error
	isDirectory     bool
	directoryErr    error
	mounts          []darwinMountInfo
	mountListOK     bool
	mountListErr    error
	mountedDeviceID map[string]uint64
}

func (io fakeDarwinInventoryIO) StatBlock(path string) (uint64, bool, error) {
	if path == "/dev/disk4" {
		return io.sourceRdev, io.sourceIsBlock, io.sourceErr
	}
	if value, exists := io.mountedDeviceID[path]; exists {
		return value, true, nil
	}
	return 0, false, errors.New("unexpected device path")
}

func (io fakeDarwinInventoryIO) EvalSymlinks(string) (string, error) {
	return io.resolvedPath, io.resolveErr
}

func (io fakeDarwinInventoryIO) IsDir(string) (bool, error) {
	return io.isDirectory, io.directoryErr
}

func (io fakeDarwinInventoryIO) ReadMounts() ([]darwinMountInfo, bool, error) {
	return io.mounts, io.mountListOK, io.mountListErr
}

func validDarwinInventoryIO() fakeDarwinInventoryIO {
	return fakeDarwinInventoryIO{
		sourceRdev:    0x104,
		sourceIsBlock: true,
		resolvedPath:  "/Volumes/Recovery/case-01",
		isDirectory:   true,
		mounts: []darwinMountInfo{{
			Filesystem: "apfs",
			MountPoint: "/Volumes/Recovery",
			Source:     "/dev/disk5s1",
			ReadOnly:   false,
		}},
		mountListOK: true,
	}
}

func TestDarwinSourceReportsMountFactsButNeverCertifiesPhysicalTopology(t *testing.T) {
	io := validDarwinInventoryIO()
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CollectionStatus != CollectionPartial || snapshot.TopologyComplete {
		t.Fatalf("Darwin mount-only inventory reported complete topology: %#v", snapshot)
	}
	if snapshot.Destination.Filesystem != "apfs" || !snapshot.Destination.ReadOnlyKnown || snapshot.Destination.ReadOnly {
		t.Fatalf("destination mount facts were not preserved: %#v", snapshot.Destination)
	}
	if !snapshot.DestinationLocalBlockFS {
		t.Fatal("local APFS mount backed by /dev was not identified as local")
	}
	if snapshot.SourceWholePhysicalDisk || snapshot.SourceUseCheckComplete {
		t.Fatalf("mount-only adapter overclaimed source safety: %#v", snapshot)
	}
	if len(snapshot.Source.PhysicalMedia) != 0 || len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatal("mount-only adapter fabricated physical media identities")
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_physical_topology_unresolved") {
		t.Fatalf("physical topology blocker missing: %#v", snapshot.Findings)
	}
}

func TestDarwinSourceReportsReadOnlyDestination(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].ReadOnly = true
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Destination.ReadOnlyKnown || !snapshot.Destination.ReadOnly {
		t.Fatalf("read-only destination was not observed: %#v", snapshot.Destination)
	}
}

func TestDarwinSourceOnlyMarksExactObservedSourceMount(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].Source = "/dev/disk4"
	io.mountedDeviceID = map[string]uint64{"/dev/disk4": io.sourceRdev}
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.SourceMounted || snapshot.SourceUseCheckComplete {
		t.Fatalf("source mount observation or incomplete-coverage state wrong: %#v", snapshot)
	}
}

func TestDarwinSourceBlocksWhenDestinationMountCannotBeResolved(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts = []darwinMountInfo{{
		Filesystem: "apfs",
		MountPoint: "/Volumes/Other",
		Source:     "/dev/disk5s1",
	}}
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Destination.ReadOnlyKnown || snapshot.Destination.Filesystem != "" {
		t.Fatalf("unknown destination mount was represented as known: %#v", snapshot.Destination)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_destination_mount_unresolved") {
		t.Fatalf("destination mount blocker missing: %#v", snapshot.Findings)
	}
}

func TestDarwinSourceBlocksAmbiguousDestinationMount(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts = append(io.mounts, darwinMountInfo{
		Filesystem: "hfs",
		MountPoint: "/Volumes/Recovery",
		Source:     "/dev/disk6",
		ReadOnly:   true,
	})
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Destination.ReadOnlyKnown || !hasDarwinFinding(snapshot.Findings, "darwin_destination_mount_ambiguous") {
		t.Fatalf("ambiguous mount was not blocked: %#v", snapshot)
	}
}

func TestDarwinSourceMarksIncompleteMountEnumeration(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mountListOK = false
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CollectionStatus != CollectionPartial || !snapshot.Destination.ReadOnlyKnown ||
		!hasDarwinFinding(snapshot.Findings, "darwin_mount_table_incomplete") {
		t.Fatalf("incomplete mount table was not represented accurately: %#v", snapshot)
	}
}

func TestDarwinSourceDoesNotTreatNetworkMountAsLocalBlockStorage(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].Source = "server:/export/recovery"
	snapshot, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.DestinationLocalBlockFS {
		t.Fatalf("network mount was considered local: %#v", snapshot.Destination)
	}
}

func TestDarwinSourceRejectsNonBlockDevice(t *testing.T) {
	io := validDarwinInventoryIO()
	io.sourceIsBlock = false
	if _, err := (darwinSource{io: io}).Inspect(context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01"); !errors.Is(err, ErrNotBlockDevice) {
		t.Fatalf("non-block source returned %v", err)
	}
}

func TestDarwinSourceHonorsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (darwinSource{io: validDarwinInventoryIO()}).Inspect(ctx, "/dev/disk4", "/Volumes/Recovery/case-01"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context returned %v", err)
	}
}

func TestSelectDarwinDestinationMountUsesLongestPathAndDetectsTies(t *testing.T) {
	mounts := []darwinMountInfo{
		{Filesystem: "apfs", MountPoint: "/", Source: "/dev/disk1"},
		{Filesystem: "apfs", MountPoint: "/Volumes/Recovery", Source: "/dev/disk5s1"},
	}
	selected, found, ambiguous := selectDarwinDestinationMount(mounts, "/Volumes/Recovery/case-01")
	if !found || ambiguous || selected.Source != "/dev/disk5s1" {
		t.Fatalf("longest mountpoint not selected: %#v found=%v ambiguous=%v", selected, found, ambiguous)
	}
	mounts = append(mounts, darwinMountInfo{Filesystem: "hfs", MountPoint: "/Volumes/Recovery", Source: "/dev/disk6"})
	if _, found, ambiguous := selectDarwinDestinationMount(mounts, "/Volumes/Recovery/case-01"); found || !ambiguous {
		t.Fatalf("conflicting mountpoint tie not blocked: found=%v ambiguous=%v", found, ambiguous)
	}
}

func hasDarwinFinding(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestDarwinSourceDetectsMountedPartitionOfSourceThroughIORegistry(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].Source = "/dev/disk4s2"
	registry := &fakeDarwinRegistryInspector{mounted: true, complete: true}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.SourceMounted {
		t.Fatalf("IOKit ancestor match did not mark the source as mounted: %#v", snapshot)
	}
	if snapshot.SourceUseCheckComplete {
		t.Fatal("a positive mount relationship must not claim the full source-use check is complete")
	}
	if registry.source != "disk4" || len(registry.names) != 1 || registry.names[0] != "disk4s2" {
		t.Fatalf("unexpected BSD names passed to IOKit inspector: source=%q mounts=%v", registry.source, registry.names)
	}
}

func TestDarwinSourceEnumeratesAllAPFSStoresButKeepsPhysicalBackingBlocked(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinRegistryInspector{
		complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
		physicalStores: []string{"disk2s2", "disk3s2"},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if registry.physicalStoresInput != "disk5s1" {
		t.Fatalf("APFS enumeration used the wrong mounted BSD volume: %q", registry.physicalStoresInput)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_apfs_stores_backing_unresolved") {
		t.Fatalf("APFS store discovery did not preserve the physical-backing blocker: %#v", snapshot.Findings)
	}
	if snapshot.CollectionStatus != CollectionPartial || snapshot.TopologyComplete {
		t.Fatalf("APFS store names were incorrectly treated as a complete physical inventory: %#v", snapshot)
	}
	if len(snapshot.Source.PhysicalMedia) != 0 || len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatal("BSD store names were promoted to physical hardware identities")
	}
}

func TestDarwinSourceInspectsEveryAPFSStoreGraphButKeepsBackingBlocked(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinStoreGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
			complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
			physicalStores: []string{"disk2s2", "disk3s2"},
		},
		summaries: map[string]darwinAPFSStoreGraphSummary{
			"disk2s2": {
				NodeCount: 15, MediaNodeCount: 4, DriverCount: 1, ProviderCount: 1, ResolvedDriverCount: 1,
				AppleRAIDSetCount: 1, AppleLVMGroupCount: 1, AppleLVMVolumeCount: 1,
				GraphComplete: true, RootMediaPropertiesValid: true, ProvidersResolved: true,
				StorageProjectionComplete: true, ProjectedNodeCount: 3, ProjectedEdgeCount: 2, Complete: true,
			},
			"disk3s2": {
				NodeCount: 11, MediaNodeCount: 3, DriverCount: 1, ProviderCount: 1, ResolvedDriverCount: 1,
				GraphComplete: false, RootMediaPropertiesValid: false, ProvidersResolved: true, Complete: false,
			},
		},
		errors: map[string]error{},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(registry.inspected, ","), "disk2s2") ||
		!strings.Contains(strings.Join(registry.inspected, ","), "disk3s2") ||
		len(registry.inspected) != 2 {
		t.Fatalf("runtime did not inspect every APFS Store: %v", registry.inspected)
	}
	var message string
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_apfs_stores_backing_unresolved" {
			message = finding.Message
			break
		}
	}
	for _, expected := range []string{"inspecciones completas 1/2", "grafos estructuralmente completos 1/2",
		"raíces IOMedia válidas 1/2",
		"proyecciones estructurales completas 1/2 (nodos=3, aristas=2)", "Stores con todos los drivers resueltos 2/2",
		"drivers resueltos a provider único=2/2", "proyecciones estructurales completas 1/2 (nodos=3, aristas=2)",
		"nodos capturados=26", "IOMedia=7", "drivers=2", "providers=2"} {
		if !strings.Contains(message, expected) {
			t.Fatalf("runtime graph evidence omitted %q: %q", expected, message)
		}
	}
	for _, storeName := range []string{"disk2s2", "disk3s2"} {
		if strings.Contains(message, storeName) {
			t.Fatalf("raw BSD name leaked into runtime finding: %q", message)
		}
	}
	if snapshot.CollectionStatus != CollectionPartial || snapshot.TopologyComplete {
		t.Fatalf("Store graph observations incorrectly completed physical topology: %#v", snapshot)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_appleraid_member_roles_unresolved") ||
		!hasDarwinFinding(snapshot.Findings, "darwin_applelvm_extent_mapping_unavailable") {
		t.Fatalf("aggregate backing-role blockers were not reported for APFS destination: %#v", snapshot.Findings)
	}
	if len(snapshot.Source.PhysicalMedia) != 0 || len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatal("observed Store graph nodes were promoted to PhysicalMedia")
	}
}

func TestDarwinSourceCountsStoreGraphInspectionErrorsWithoutTreatingThemAsNegative(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinStoreGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
			complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
			physicalStores: []string{"disk2s2", "disk3s2"},
		},
		summaries: map[string]darwinAPFSStoreGraphSummary{
			"disk2s2": {
				NodeCount: 15, MediaNodeCount: 4, DriverCount: 1, ProviderCount: 1, ResolvedDriverCount: 1,
				GraphComplete: true, RootMediaPropertiesValid: true, ProvidersResolved: true,
				StorageProjectionComplete: true, ProjectedNodeCount: 3, ProjectedEdgeCount: 2, Complete: true,
			},
		},
		errors: map[string]error{
			"disk3s2": errors.New("simulated IOKit property read failure"),
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	var message string
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_apfs_stores_backing_unresolved" {
			message = finding.Message
			break
		}
	}
	for _, expected := range []string{
		"inspeccionó 1 grafos read-only",
		"inspecciones completas 1/2",
		"grafos estructuralmente completos 1/2",
		"raíces IOMedia válidas 1/2",
	} {
		if !strings.Contains(message, expected) {
			t.Fatalf("Store graph inspection error was not reflected in %q: %q", expected, message)
		}
	}
	if strings.Contains(message, "disk2s2") || strings.Contains(message, "disk3s2") {
		t.Fatalf("raw BSD name leaked into runtime finding: %q", message)
	}
	if snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial ||
		len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatalf("failed Store inspection weakened the physical-backing blocker: %#v", snapshot)
	}
}

func TestDarwinSourcePropagatesStoreGraphInspectionCancellation(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinStoreGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
			complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
			physicalStores: []string{"disk2s2"},
		},
		errors: map[string]error{"disk2s2": context.Canceled},
	}
	_, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Store graph cancellation was ignored: %v", err)
	}
}

func TestDarwinSourceBlocksIncompleteAPFSStoreEnumeration(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinRegistryInspector{
		complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: false,
		physicalStores: []string{"disk2s2"},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_apfs_store_enumeration_incomplete") {
		t.Fatalf("incomplete APFS store enumeration was not blocked: %#v", snapshot.Findings)
	}
	if snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial {
		t.Fatalf("incomplete APFS enumeration advanced the assessment: %#v", snapshot)
	}
}

func TestDarwinSourceKeepsUnknownWhenIORegistryParentWalkIsIncomplete(t *testing.T) {
	io := validDarwinInventoryIO()
	registry := &fakeDarwinRegistryInspector{complete: false}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.SourceMounted || snapshot.SourceUseCheckComplete {
		t.Fatalf("incomplete IOKit traversal was interpreted as a negative proof: %#v", snapshot)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_registry_mount_check_incomplete") {
		t.Fatalf("missing incomplete IOKit traversal finding: %#v", snapshot.Findings)
	}
}

func TestDarwinBSDNameValidationRejectsPathsAndMalformedIdentifiers(t *testing.T) {
	valid := []string{"disk0", "disk4s2", "disk12s3s1"}
	for _, name := range valid {
		if !validDarwinBSDName(name) {
			t.Errorf("valid BSD disk name rejected: %q", name)
		}
	}
	invalid := []string{"", "rdisk4", "disk", "disk4s", "disk4/../disk5", "disk-1", "disk4x1"}
	for _, name := range invalid {
		if validDarwinBSDName(name) {
			t.Errorf("invalid BSD disk name accepted: %q", name)
		}
	}
	if name, ok := darwinBSDNameFromDevicePath("/dev/disk4s2"); !ok || name != "disk4s2" {
		t.Fatalf("absolute device path was not normalized: name=%q ok=%v", name, ok)
	}
	if _, ok := darwinBSDNameFromDevicePath("/dev/../dev/disk4"); ok {
		t.Fatal("non-canonical device path was accepted")
	}
}

func newFakeDarwinStorageAPI(t *testing.T, parents map[uint32][]uint32) (*darwinStorageAPI, map[uint32]int, map[uint32][]uint32) {
	t.Helper()
	ids := make(map[uint32]uint64)
	for node := range parents {
		ids[node] = uint64(node) * 10
		for _, parent := range parents[node] {
			ids[parent] = uint64(parent) * 10
		}
	}
	iterators := make(map[uint32][]uint32)
	positions := make(map[uint32]int)
	releases := make(map[uint32]int)
	nextIterator := uint32(10000)
	api := &darwinStorageAPI{
		registryEntryID: func(entry uint32, id *uint64) int32 {
			value, ok := ids[entry]
			if !ok {
				return -1
			}
			*id = value
			return 0
		},
		parentIterator: func(entry uint32, _ *byte, iterator *uint32) int32 {
			nextIterator++
			*iterator = nextIterator
			iterators[*iterator] = append([]uint32(nil), parents[entry]...)
			return 0
		},
		iteratorNext: func(iterator uint32) uint32 {
			items := iterators[iterator]
			position := positions[iterator]
			if position >= len(items) {
				return 0
			}
			positions[iterator] = position + 1
			return items[position]
		},
		objectRelease: func(object uint32) int32 {
			releases[object]++
			return 0
		},
	}
	return api, releases, iterators
}

func TestDarwinIOKitParentWalkResolvesMultipleAPFSStoreParentsAndReleasesRefs(t *testing.T) {
	parents := map[uint32][]uint32{
		1: {2, 3},
		2: {4},
		3: {4},
		4: {},
	}
	api, releases, iterators := newFakeDarwinStorageAPI(t, parents)
	matched, complete, err := api.mediaHasAncestor(context.Background(), 1, 40)
	if err != nil {
		t.Fatal(err)
	}
	if !matched || !complete {
		t.Fatalf("multi-parent APFS ancestry was not resolved: matched=%v complete=%v", matched, complete)
	}
	if releases[2] != 1 || releases[3] != 1 || releases[4] != 2 {
		t.Fatalf("parent references were not released exactly once: %#v", releases)
	}
	if len(iterators) != 3 {
		t.Fatalf("expected parent iterators for three non-leaf nodes, got %d", len(iterators))
	}
	for iterator := range iterators {
		if releases[iterator] != 1 {
			t.Errorf("iterator %d was not released exactly once: %#v", iterator, releases)
		}
	}
	if releases[1] != 0 {
		t.Fatal("mediaHasAncestor released the root handle owned by its caller")
	}
}

func TestDarwinIOKitParentWalkMarksFailedBranchIncomplete(t *testing.T) {
	parents := map[uint32][]uint32{1: {2}, 2: {}}
	api, releases, _ := newFakeDarwinStorageAPI(t, parents)
	api.parentIterator = func(uint32, *byte, *uint32) int32 {
		return -1
	}
	matched, complete, err := api.mediaHasAncestor(context.Background(), 1, 999)
	if err != nil {
		t.Fatal(err)
	}
	if matched || complete {
		t.Fatalf("failed parent enumeration was treated as a negative proof: matched=%v complete=%v", matched, complete)
	}
	if releases[1] != 0 {
		t.Fatal("mediaHasAncestor released the root handle owned by its caller")
	}
}

func TestDarwinIOKitParentWalkHonorsCancellationAndReleasesPendingRefs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	parents := map[uint32][]uint32{1: {2}, 2: {}}
	api, releases, iterators := newFakeDarwinStorageAPI(t, parents)
	api.iteratorNext = func(iterator uint32) uint32 {
		cancel()
		return 2
	}
	matched, complete, err := api.mediaHasAncestor(ctx, 1, 999)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled traversal returned %v", err)
	}
	if matched || complete {
		t.Fatalf("cancelled traversal returned a usable negative result: matched=%v complete=%v", matched, complete)
	}
	if releases[2] != 1 {
		t.Fatalf("pending parent reference was not released: %#v", releases)
	}
	for iterator := range iterators {
		if releases[iterator] != 1 {
			t.Errorf("iterator %d leaked after cancellation: %#v", iterator, releases)
		}
	}
}

func TestDarwinIOKitParentWalkBoundsRepeatedRegistryEdges(t *testing.T) {
	duplicates := make([]uint32, maxDarwinRegistryEdges+1)
	for index := range duplicates {
		duplicates[index] = 2
	}
	api, releases, _ := newFakeDarwinStorageAPI(
		t,
		map[uint32][]uint32{1: duplicates, 2: {}},
	)
	matched, complete, err := api.mediaHasAncestor(context.Background(), 1, 999)
	if err != nil {
		t.Fatal(err)
	}
	if matched || complete {
		t.Fatalf("excessive repeated registry edges were treated as complete: matched=%v complete=%v", matched, complete)
	}
	if releases[2] != maxDarwinRegistryEdges+1 {
		t.Fatalf("all returned duplicate/overflow references were not released: got=%d want=%d", releases[2], maxDarwinRegistryEdges+1)
	}
}

func TestDarwinIOKitParentWalkTreatsEmptyParentIteratorAsTerminal(t *testing.T) {
	api, releases, iterators := newFakeDarwinStorageAPI(t, map[uint32][]uint32{1: {}})
	matched, complete, err := api.mediaHasAncestor(context.Background(), 1, 999)
	if err != nil {
		t.Fatal(err)
	}
	if matched || !complete {
		t.Fatalf("empty successful parent iterator was not treated as terminal: matched=%v complete=%v", matched, complete)
	}
	if releases[1] != 0 {
		t.Fatal("mediaHasAncestor released the root handle owned by its caller")
	}
	for iterator := range iterators {
		if releases[iterator] != 1 {
			t.Errorf("terminal parent iterator %d was not released: %#v", iterator, releases)
		}
	}
}

func TestDarwinNativeIOKitMountedVolumeAncestrySmoke(t *testing.T) {
	mounts, _, err := (osDarwinInventoryIO{}).ReadMounts()
	if err != nil {
		t.Fatalf("getfsstat could not enumerate mounted filesystems: %v", err)
	}
	api, err := loadDarwinStorageAPI()
	if err != nil {
		t.Fatalf("could not load public Disk Arbitration/IOKit APIs: %v", err)
	}
	session := api.sessionCreate(0)
	if session == 0 {
		t.Fatal("Disk Arbitration did not create a session")
	}
	defer api.cfRelease(session)

	var media uint32
	var selectedName string
	for _, mount := range mounts {
		name, ok := darwinBSDNameFromDevicePath(mount.Source)
		if !ok {
			continue
		}
		candidate, candidateErr := api.mediaForBSDName(session, name)
		if candidateErr != nil {
			t.Logf("mounted BSD device %s was not resolvable: %v", name, candidateErr)
			continue
		}
		media = candidate
		selectedName = name
		break
	}
	if media == 0 {
		t.Fatal("macOS runner exposed no mounted /dev/disk BSD source through getfsstat")
	}
	defer func() {
		if err := api.releaseObject(media); err != nil {
			t.Errorf("could not release IOMedia %s: %v", selectedName, err)
		}
	}()

	entryID, err := api.registryID(media)
	if err != nil {
		t.Fatalf("IOKit did not return a RegistryEntryID for %s: %v", selectedName, err)
	}
	if entryID == 0 {
		t.Fatalf("IOKit returned an empty RegistryEntryID for %s", selectedName)
	}

	matched, complete, err := api.mediaHasAncestor(context.Background(), media, 0)
	if err != nil {
		t.Fatalf("IOKit parent traversal returned an unexpected error: %v", err)
	}
	if matched {
		t.Fatal("a nonzero RegistryEntryID unexpectedly matched the reserved zero ID")
	}
	if !complete {
		t.Fatalf("IOKit could not complete the bounded parent walk for mounted volume %s", selectedName)
	}
	t.Logf("read-only IOKit ancestry scan completed for %s; this does not prove exclusivity or physical-disk identity", selectedName)
}

func TestDarwinATAIdentityOverlapDetectsOnlyPositiveDeviceWWNMatches(t *testing.T) {
	fingerprint := "sha256:" + strings.Repeat("a", 64)
	source := &darwinATAIdentityObservation{
		MediaRegistryID: 10, ProviderRegistryID: 20,
		DeviceInstanceID: darwinRegistryInstanceID(10), CapacityBytes: 1 << 40,
		fingerprint: fingerprint,
	}
	matching := []darwinATAIdentityObservation{{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: fingerprint,
	}}
	if !darwinATAIdentityOverlap(source, matching) {
		t.Fatal("matching device-scoped WWN fingerprints did not report observed overlap")
	}

	nonMatching := []darwinATAIdentityObservation{{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: "sha256:" + strings.Repeat("b", 64),
	}}
	if darwinATAIdentityOverlap(source, nonMatching) {
		t.Fatal("different fingerprints reported a positive overlap")
	}
	if darwinATAIdentityOverlap(nil, matching) {
		t.Fatal("missing source evidence reported a positive overlap")
	}
	invalid := []darwinATAIdentityObservation{{fingerprint: "unknown"}}
	if darwinATAIdentityOverlap(source, invalid) {
		t.Fatal("invalid destination fingerprint reported a positive overlap")
	}
}

type fakeDarwinATAOverlapRegistry struct {
	*fakeDarwinStoreGraphInspector
	sourceSummary  darwinSourceMediaGraphSummary
	sourceName     string
	mountedSummary darwinSourceMediaGraphSummary
	mountedErr     error
	mountedName    string
}

func (registry *fakeDarwinATAOverlapRegistry) InspectSourceMediaGraph(
	_ context.Context,
	bsdName string,
) (darwinSourceMediaGraphSummary, error) {
	registry.sourceName = bsdName
	return registry.sourceSummary, nil
}

func (registry *fakeDarwinATAOverlapRegistry) InspectMountedMediaGraph(
	_ context.Context,
	bsdName string,
) (darwinSourceMediaGraphSummary, error) {
	registry.mountedName = bsdName
	return registry.mountedSummary, registry.mountedErr
}

func TestDarwinSourceBlocksPositiveATAWWNMatchWithAPFSDestination(t *testing.T) {
	fingerprint := "sha256:" + strings.Repeat("c", 64)
	sourceObservation := darwinATAIdentityObservation{
		MediaRegistryID: 10, ProviderRegistryID: 20,
		DeviceInstanceID: darwinRegistryInstanceID(10), CapacityBytes: 1 << 40,
		fingerprint: fingerprint,
	}
	destinationObservation := darwinATAIdentityObservation{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: fingerprint,
	}
	io := validDarwinInventoryIO()
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
				complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
				physicalStores: []string{"disk5s2"},
			},
			summaries: map[string]darwinAPFSStoreGraphSummary{
				"disk5s2": {
					ATAIdentityObservations:      []darwinATAIdentityObservation{destinationObservation},
					ATAIdentityWWNAvailableCount: 1,
				},
			},
			errors: map[string]error{},
		},
		sourceSummary: darwinSourceMediaGraphSummary{
			GraphComplete: true, RootMediaPropertiesValid: true, RootWholeMedia: true,
			RootATAIdentityObservation:   &sourceObservation,
			ATAIdentityWWNAvailableCount: 1,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if registry.sourceName != "disk4" {
		t.Fatalf("source graph used unexpected BSD name %q", registry.sourceName)
	}
	var overlap Finding
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_source_destination_ata_wwn_match" {
			overlap = finding
			break
		}
	}
	if overlap.Code == "" || overlap.Severity != "blocker" {
		t.Fatalf("positive ATA WWN overlap was not a blocker: %#v", snapshot.Findings)
	}
	if strings.Contains(overlap.Message, fingerprint) || snapshot.TopologyComplete ||
		snapshot.CollectionStatus != CollectionPartial ||
		len(snapshot.Source.PhysicalMedia) != 0 || len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatalf("identity overlap leaked a fingerprint or promoted physical inventory: %#v", snapshot)
	}
}

func TestDarwinSourceDoesNotTreatDifferentATAWWNsAsProofOfIndependence(t *testing.T) {
	sourceFingerprint := "sha256:" + strings.Repeat("d", 64)
	destinationFingerprint := "sha256:" + strings.Repeat("e", 64)
	sourceObservation := darwinATAIdentityObservation{
		MediaRegistryID: 10, ProviderRegistryID: 20,
		DeviceInstanceID: darwinRegistryInstanceID(10), CapacityBytes: 1 << 40,
		fingerprint: sourceFingerprint,
	}
	destinationObservation := darwinATAIdentityObservation{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: destinationFingerprint,
	}
	io := validDarwinInventoryIO()
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
				complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
				physicalStores: []string{"disk5s2"},
			},
			summaries: map[string]darwinAPFSStoreGraphSummary{
				"disk5s2": {ATAIdentityObservations: []darwinATAIdentityObservation{destinationObservation}},
			},
			errors: map[string]error{},
		},
		sourceSummary: darwinSourceMediaGraphSummary{
			GraphComplete: true, RootMediaPropertiesValid: true, RootWholeMedia: true,
			RootATAIdentityObservation: &sourceObservation,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if hasDarwinFinding(snapshot.Findings, "darwin_source_destination_ata_wwn_match") {
		t.Fatal("different WWN fingerprints should not create a positive overlap finding")
	}
	if snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial ||
		snapshot.SourceWholePhysicalDisk || snapshot.SourceUseCheckComplete {
		t.Fatalf("different fingerprints were treated as proof of independence: %#v", snapshot)
	}
}

func TestDarwinSourceBlocksPositiveATAWWNMatchWithNonAPFSDestination(t *testing.T) {
	fingerprint := "sha256:" + strings.Repeat("f", 64)
	sourceObservation := darwinATAIdentityObservation{
		MediaRegistryID: 10, ProviderRegistryID: 20,
		DeviceInstanceID: darwinRegistryInstanceID(10), CapacityBytes: 1 << 40,
		fingerprint: fingerprint,
	}
	destinationObservation := darwinATAIdentityObservation{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: fingerprint,
	}
	io := validDarwinInventoryIO()
	io.mounts[0].Filesystem = "hfs"
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
			summaries:                   map[string]darwinAPFSStoreGraphSummary{},
			errors:                      map[string]error{},
		},
		sourceSummary: darwinSourceMediaGraphSummary{
			GraphComplete: true, RootMediaPropertiesValid: true, RootWholeMedia: true,
			RootATAIdentityObservation: &sourceObservation,
		},
		mountedSummary: darwinSourceMediaGraphSummary{
			ATAIdentityObservations: []darwinATAIdentityObservation{destinationObservation},
			ATAIdentifyTargetCount:  1, ATAIdentifyTargetDiscoveryComplete: true,
			ATAIdentityCaptureAttempted: true, ATAIdentityReadSucceededCount: 1,
			ATAIdentityWWNAvailableCount: 1,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if registry.mountedName != "disk5s1" {
		t.Fatalf("destination graph used unexpected BSD name %q", registry.mountedName)
	}
	var overlap Finding
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_source_destination_ata_wwn_match" {
			overlap = finding
			break
		}
	}
	if overlap.Code == "" || overlap.Severity != "blocker" {
		t.Fatalf("positive non-APFS ATA WWN overlap was not a blocker: %#v", snapshot.Findings)
	}
	if strings.Contains(overlap.Message, fingerprint) || snapshot.TopologyComplete ||
		snapshot.CollectionStatus != CollectionPartial ||
		len(snapshot.Source.PhysicalMedia) != 0 || len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatalf("non-APFS identity overlap leaked a fingerprint or promoted physical inventory: %#v", snapshot)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_destination_media_graph_observed") {
		t.Fatalf("non-APFS destination graph observation was not reported: %#v", snapshot.Findings)
	}
}

func TestDarwinSourceDoesNotTreatDifferentNonAPFSATAWWNsAsIndependence(t *testing.T) {
	sourceObservation := darwinATAIdentityObservation{
		MediaRegistryID: 10, ProviderRegistryID: 20,
		DeviceInstanceID: darwinRegistryInstanceID(10), CapacityBytes: 1 << 40,
		fingerprint: "sha256:" + strings.Repeat("1", 64),
	}
	destinationObservation := darwinATAIdentityObservation{
		MediaRegistryID: 30, ProviderRegistryID: 40,
		DeviceInstanceID: darwinRegistryInstanceID(30), CapacityBytes: 2 << 40,
		fingerprint: "sha256:" + strings.Repeat("2", 64),
	}
	io := validDarwinInventoryIO()
	io.mounts[0].Filesystem = "exfat"
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
			summaries:                   map[string]darwinAPFSStoreGraphSummary{},
			errors:                      map[string]error{},
		},
		sourceSummary: darwinSourceMediaGraphSummary{
			RootWholeMedia: true, RootMediaPropertiesValid: true,
			RootATAIdentityObservation: &sourceObservation,
		},
		mountedSummary: darwinSourceMediaGraphSummary{
			ATAIdentityObservations: []darwinATAIdentityObservation{destinationObservation},
			ATAIdentifyTargetCount:  1, ATAIdentifyTargetDiscoveryComplete: true,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if hasDarwinFinding(snapshot.Findings, "darwin_source_destination_ata_wwn_match") {
		t.Fatal("different non-APFS WWN fingerprints should not create a positive overlap finding")
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_destination_media_graph_observed") ||
		snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial ||
		snapshot.SourceWholePhysicalDisk || snapshot.SourceUseCheckComplete {
		t.Fatalf("different non-APFS fingerprints were treated as proof of independence: %#v", snapshot)
	}
}

func TestDarwinSourceKeepsNonAPFSDestinationBlockedWhenGraphInspectionFails(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].Filesystem = "hfs"
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
			summaries:                   map[string]darwinAPFSStoreGraphSummary{},
			errors:                      map[string]error{},
		},
		mountedErr: errors.New("simulated destination IOKit failure"),
		sourceSummary: darwinSourceMediaGraphSummary{
			RootWholeMedia: true, RootMediaPropertiesValid: true,
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_destination_media_graph_unavailable") ||
		snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial ||
		len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatalf("destination graph failure weakened the fail-closed state: %#v", snapshot)
	}
}

func TestDarwinSourcePropagatesNonAPFSDestinationGraphCancellation(t *testing.T) {
	io := validDarwinInventoryIO()
	io.mounts[0].Filesystem = "exfat"
	registry := &fakeDarwinATAOverlapRegistry{
		fakeDarwinStoreGraphInspector: &fakeDarwinStoreGraphInspector{
			fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{complete: true},
			summaries:                   map[string]darwinAPFSStoreGraphSummary{},
			errors:                      map[string]error{},
		},
		mountedErr: context.Canceled,
	}
	_, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("destination graph cancellation was ignored: %v", err)
	}
}

func TestDarwinSourceDeduplicatesAPFSATAReadsAcrossPhysicalStores(t *testing.T) {
	target := darwinATAIdentifyTarget{
		MediaRegistryID:    100,
		DriverRegistryID:   200,
		ProviderRegistryID: 300,
		BSDName:            "disk7",
		CapacityBytes:      2 << 40,
	}
	fingerprint := "sha256:" + strings.Repeat("9", 64)
	identity := darwinATAIdentityObservation{
		MediaRegistryID: target.MediaRegistryID, ProviderRegistryID: target.ProviderRegistryID,
		DeviceInstanceID: darwinRegistryInstanceID(target.MediaRegistryID),
		CapacityBytes:    target.CapacityBytes, fingerprint: fingerprint,
	}
	io := validDarwinInventoryIO()
	registry := &fakeDarwinStoreGraphInspector{
		fakeDarwinRegistryInspector: &fakeDarwinRegistryInspector{
			complete: true, physicalStoresIsAPFS: true, physicalStoresComplete: true,
			physicalStores: []string{"disk5s2", "disk6s2"},
		},
		summaries: map[string]darwinAPFSStoreGraphSummary{
			"disk5s2": {ATAIdentifyTargetDiscoveryComplete: true, ATAIdentifyTargetCount: 1,
				ATAIdentifyTargets: []darwinATAIdentifyTarget{target}},
			"disk6s2": {ATAIdentifyTargetDiscoveryComplete: true, ATAIdentifyTargetCount: 1,
				ATAIdentifyTargets: []darwinATAIdentifyTarget{target}},
		},
		errors: map[string]error{},
		captureSummary: darwinATAIdentityCaptureSummary{
			CandidateCount: 1, ReadSucceededCount: 1, WWNAvailableCount: 1,
			CaptureComplete: true, Observations: []darwinATAIdentityObservation{identity},
		},
	}
	snapshot, err := (darwinSource{io: io, registry: registry}).Inspect(
		context.Background(), "/dev/disk4", "/Volumes/Recovery/case-01",
	)
	if err != nil {
		t.Fatal(err)
	}
	if registry.captureCalls != 1 || len(registry.captured) != 1 || registry.captured[0] != target {
		t.Fatalf("duplicate Store references were not captured once: calls=%d targets=%#v", registry.captureCalls, registry.captured)
	}
	if !hasDarwinFinding(snapshot.Findings, "darwin_apfs_stores_backing_unresolved") ||
		snapshot.TopologyComplete || snapshot.CollectionStatus != CollectionPartial ||
		len(snapshot.Destination.PhysicalMedia) != 0 {
		t.Fatalf("deduplicated identity capture promoted incomplete physical topology: %#v", snapshot)
	}
	var message string
	for _, finding := range snapshot.Findings {
		if finding.Code == "darwin_apfs_stores_backing_unresolved" {
			message = finding.Message
		}
	}
	for _, expected := range []string{
		"medios únicos por RegistryEntryID de instancia=1",
		"duplicados de grafo omitidos=1",
		"captura agregada intentada=true",
		"lecturas correctas=1",
		"WWN device-scope válidos=1",
	} {
		if !strings.Contains(message, expected) {
			t.Fatalf("aggregate ATA capture diagnostic omitted %q: %q", expected, message)
		}
	}
}

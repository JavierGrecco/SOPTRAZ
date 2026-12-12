//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unsafe"
)

type fakeDarwinIOKitClassGraphReader struct {
	ids                          map[uint32]uint64
	classes                      map[uint32]string
	parents                      map[uint32][]uint32
	idErr                        map[uint32]error
	classErr                     map[uint32]error
	parentErr                    map[uint32]error
	conformsToBlockStorageDevice map[uint32]bool
	conformsToIOMedia            map[uint32]bool
	conformsErr                  map[uint32]error
	mediaProperties              map[uint32]darwinIOKitMediaProperties
	mediaPropertiesErr           map[uint32]error
	mediaPropertiesReads         map[uint32]int
	raidProperties               map[uint32]darwinIOKitRAIDProperties
	raidPropertiesErr            map[uint32]error
	raidPropertiesReads          map[uint32]int
	characteristics              map[uint32]darwinIOKitStorageCharacteristics
	characteristicsErr           map[uint32]error
	characteristicsReads         map[uint32]int
	releaseErr                   map[uint32]error
	releases                     map[uint32]int
}

func (reader *fakeDarwinIOKitClassGraphReader) registryID(entry uint32) (uint64, error) {
	if err := reader.idErr[entry]; err != nil {
		return 0, err
	}
	id := reader.ids[entry]
	if id == 0 {
		return 0, errors.New("missing RegistryEntryID")
	}
	return id, nil
}

func (reader *fakeDarwinIOKitClassGraphReader) ClassName(entry uint32) (string, error) {
	if err := reader.classErr[entry]; err != nil {
		return "", err
	}
	name := reader.classes[entry]
	if name == "" {
		return "", errors.New("missing IOKit class")
	}
	return name, nil
}

func (reader *fakeDarwinIOKitClassGraphReader) ConformsTo(entry uint32, class string) (bool, error) {
	if class != "IOBlockStorageDevice" && class != "IOMedia" {
		return false, errors.New("unexpected IOKit conformance class")
	}
	if err := reader.conformsErr[entry]; err != nil {
		return false, err
	}
	if class == "IOMedia" {
		return reader.conformsToIOMedia[entry], nil
	}
	return reader.conformsToBlockStorageDevice[entry], nil
}

func (reader *fakeDarwinIOKitClassGraphReader) MediaProperties(entry uint32) (darwinIOKitMediaProperties, error) {
	reader.mediaPropertiesReads[entry]++
	if err := reader.mediaPropertiesErr[entry]; err != nil {
		return darwinIOKitMediaProperties{}, err
	}
	return reader.mediaProperties[entry], nil
}

func (reader *fakeDarwinIOKitClassGraphReader) RAIDProperties(entry uint32, _ string) (darwinIOKitRAIDProperties, error) {
	reader.raidPropertiesReads[entry]++
	if err := reader.raidPropertiesErr[entry]; err != nil {
		return darwinIOKitRAIDProperties{}, err
	}
	return reader.raidProperties[entry], nil
}

func (reader *fakeDarwinIOKitClassGraphReader) StorageCharacteristics(entry uint32) (darwinIOKitStorageCharacteristics, error) {
	reader.characteristicsReads[entry]++
	if err := reader.characteristicsErr[entry]; err != nil {
		return darwinIOKitStorageCharacteristics{}, err
	}
	return reader.characteristics[entry], nil
}

func (reader *fakeDarwinIOKitClassGraphReader) Parents(ctx context.Context, entry uint32) ([]uint32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := reader.parentErr[entry]; err != nil {
		return nil, err
	}
	return append([]uint32(nil), reader.parents[entry]...), nil
}

func (reader *fakeDarwinIOKitClassGraphReader) Release(entry uint32) error {
	reader.releases[entry]++
	return reader.releaseErr[entry]
}

func validFakeDarwinIOKitClassGraphReader() *fakeDarwinIOKitClassGraphReader {
	return &fakeDarwinIOKitClassGraphReader{
		ids: map[uint32]uint64{1: 10, 2: 20, 3: 30, 4: 40},
		classes: map[uint32]string{
			1: "IOMedia",
			2: "AppleRAIDSet",
			3: "IOBlockStorageDriver",
			4: "IOBlockStorageDevice",
		},
		parents: map[uint32][]uint32{
			1: {2, 3},
			2: {4},
			3: {4},
			4: {},
		},
		idErr:                        map[uint32]error{},
		classErr:                     map[uint32]error{},
		parentErr:                    map[uint32]error{},
		conformsToBlockStorageDevice: map[uint32]bool{4: true},
		conformsToIOMedia:            map[uint32]bool{1: true},
		conformsErr:                  map[uint32]error{},
		mediaProperties:              map[uint32]darwinIOKitMediaProperties{},
		mediaPropertiesErr:           map[uint32]error{},
		mediaPropertiesReads:         map[uint32]int{},
		raidProperties:               map[uint32]darwinIOKitRAIDProperties{},
		raidPropertiesErr:            map[uint32]error{},
		raidPropertiesReads:          map[uint32]int{},
		characteristics:              map[uint32]darwinIOKitStorageCharacteristics{},
		characteristicsErr:           map[uint32]error{},
		characteristicsReads:         map[uint32]int{},
		releaseErr:                   map[uint32]error{},
		releases:                     map[uint32]int{},
	}
}

func TestCollectDarwinIOKitClassGraphReadsPublishedRAIDPropertiesOnlyOnRAIDServices(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.classes[4] = "AppleRAIDMember"
	reader.conformsToBlockStorageDevice[4] = false
	reader.raidProperties[2] = darwinIOKitRAIDProperties{
		SetUUID: darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000001"},
		ExpectedMemberUUIDs: darwinIOKitStringArrayField{
			Present: true, Valid: true, Values: []string{
				"00000000-0000-4000-8000-000000000002",
				"00000000-0000-4000-8000-000000000003",
			},
		},
	}
	reader.raidProperties[4] = darwinIOKitRAIDProperties{
		MemberUUID:   darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000002"},
		SetUUID:      darwinIOKitStringField{Present: true, Valid: true, Value: "00000000-0000-4000-8000-000000000001"},
		MemberStatus: darwinIOKitStringField{Present: true, Valid: true, Value: "Online"},
	}
	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[uint64]darwinIOKitClassNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		byID[node.RegistryID] = node
	}
	set := byID[20]
	member := byID[40]
	if !set.RAIDProperties.ExpectedMemberUUIDs.Present ||
		!set.RAIDProperties.ExpectedMemberUUIDs.Valid ||
		len(set.RAIDProperties.ExpectedMemberUUIDs.Values) != 2 {
		t.Fatalf("set member roster was not retained: %#v", set.RAIDProperties.ExpectedMemberUUIDs)
	}
	if !member.RAIDProperties.MemberUUID.Valid ||
		member.RAIDProperties.MemberStatus.Value != "Online" {
		t.Fatalf("member properties were not retained: %#v", member.RAIDProperties)
	}
	if reader.raidPropertiesReads[2] != 1 || reader.raidPropertiesReads[4] != 1 ||
		reader.raidPropertiesReads[1] != 0 || reader.raidPropertiesReads[3] != 0 {
		t.Fatalf("RAID properties were read outside the AppleRAID service family: %#v", reader.raidPropertiesReads)
	}
}

func TestCollectDarwinIOKitClassGraphFailsClosedWhenRAIDPropertyReadFails(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	wantErr := errors.New("IOKit RAID property read failed")
	reader.raidPropertiesErr[2] = wantErr
	if _, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1); !errors.Is(err, wantErr) {
		t.Fatalf("RAID property read error was ignored: %v", err)
	}
	if reader.releases[2] != 1 {
		t.Fatalf("RAID service reference was not released after read failure: %#v", reader.releases)
	}
}

func TestNearestDarwinIOKitBlockStorageProviderAllowsIntermediateParents(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.ids[5] = 50
	reader.classes[5] = "IOService"
	reader.parents[3] = []uint32{5}
	reader.parents[5] = []uint32{4}
	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := nearestDarwinIOKitBlockStorageProvider(graph, 30)
	if err != nil {
		t.Fatal(err)
	}
	if provider.RegistryID != 40 || !provider.IsBlockStorageDevice {
		t.Fatalf("nearest conforming provider = %#v, want RegistryEntryID 40", provider)
	}
	if graph.Nodes[0].RegistryID != 10 || !graph.Nodes[0].IsMedia {
		t.Fatalf("root IOMedia conformance was not retained: %#v", graph.Nodes[0])
	}
	if reader.mediaPropertiesReads[1] != 1 || reader.mediaPropertiesReads[2] != 0 ||
		reader.mediaPropertiesReads[3] != 0 || reader.mediaPropertiesReads[4] != 0 {
		t.Fatalf("IOMedia properties were read from non-media nodes: %#v", reader.mediaPropertiesReads)
	}
}

func TestNearestDarwinIOKitBlockStorageProviderRejectsAmbiguousAndIncompletePaths(t *testing.T) {
	t.Run("two equally close providers", func(t *testing.T) {
		graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
			{RegistryID: 30, Class: "IOBlockStorageDriver", ParentIDs: []uint64{50, 60}},
			{RegistryID: 50, Class: "ProviderA", IsBlockStorageDevice: true},
			{RegistryID: 60, Class: "ProviderB", IsBlockStorageDevice: true},
		}}
		if _, err := nearestDarwinIOKitBlockStorageProvider(graph, 30); !errors.Is(err, errDarwinTopologyIncomplete) {
			t.Fatalf("ambiguous block-storage ancestors were accepted: %v", err)
		}
	})
	t.Run("missing provider edge", func(t *testing.T) {
		graph := darwinIOKitClassGraph{Nodes: []darwinIOKitClassNode{
			{RegistryID: 30, Class: "IOBlockStorageDriver", ParentIDs: []uint64{99}},
		}}
		if _, err := nearestDarwinIOKitBlockStorageProvider(graph, 30); !errors.Is(err, errDarwinTopologyIncomplete) {
			t.Fatalf("missing provider node was accepted: %v", err)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		graph := darwinIOKitClassGraph{CycleDetected: true, Nodes: []darwinIOKitClassNode{
			{RegistryID: 30, Class: "IOBlockStorageDriver", ParentIDs: []uint64{40}},
			{RegistryID: 40, Class: "IOService", ParentIDs: []uint64{30}},
		}}
		if _, err := nearestDarwinIOKitBlockStorageProvider(graph, 30); !errors.Is(err, errDarwinTopologyIncomplete) {
			t.Fatalf("cyclic provider graph was accepted: %v", err)
		}
	})
}

func TestCollectDarwinIOKitClassGraphRecognizesAppleLVMVolumeAsIOMedia(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.classes[1] = "AppleLVMVolume"
	reader.conformsToIOMedia[1] = true

	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) == 0 {
		t.Fatal("AppleLVMVolume did not enter the captured IOMedia graph")
	}
	root := graph.Nodes[0]
	for _, node := range graph.Nodes {
		if node.RegistryID == 10 {
			root = node
			break
		}
	}
	if root.Class != "AppleLVMVolume" || !root.IsMedia {
		t.Fatalf("AppleLVMVolume was not retained through IOMedia conformance: %#v", root)
	}
	if reader.mediaPropertiesReads[1] != 1 {
		t.Fatalf("AppleLVMVolume direct media properties were not read once: %#v", reader.mediaPropertiesReads)
	}
}

func TestCollectDarwinIOKitClassGraphRecognizesEmbeddedNVMeBlockProviderByConformance(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.classes[4] = "IOEmbeddedNVMeBlockDevice"

	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := nearestDarwinIOKitBlockStorageProvider(graph, 30)
	if err != nil {
		t.Fatal(err)
	}
	if provider.RegistryID != 40 || provider.Class != "IOEmbeddedNVMeBlockDevice" || !provider.IsBlockStorageDevice || provider.IsMedia {
		t.Fatalf("embedded NVMe provider classification = %#v", provider)
	}
	if reader.characteristicsReads[4] != 1 {
		t.Fatalf("embedded NVMe Device Characteristics reads = %d, want 1", reader.characteristicsReads[4])
	}
	for entry, reads := range reader.characteristicsReads {
		if entry != 4 && reads != 0 {
			t.Fatalf("storage characteristics read from non-provider entry %d: %d", entry, reads)
		}
	}
	if reader.releases[2] != 1 || reader.releases[3] != 1 || reader.releases[4] != 2 {
		t.Fatalf("IOKit parent references were not released exactly once per acquired edge: %#v", reader.releases)
	}
}

func TestReleaseDarwinIOKitClassGraphHandlesPreservesUnderlyingReleaseError(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	wantErr := errors.New("IOObjectRelease failed")
	reader.releaseErr[2] = wantErr

	err := releaseDarwinIOKitClassGraphHandles(reader, []uint32{1, 2})
	if !errors.Is(err, wantErr) {
		t.Fatalf("release error was not preserved: %v", err)
	}
	if reader.releases[1] != 1 || reader.releases[2] != 1 {
		t.Fatalf("release helper did not attempt every owned reference: %#v", reader.releases)
	}
}

func TestCollectDarwinIOKitClassGraphWalksEveryProviderBranch(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	if graph.CycleDetected || len(graph.Nodes) != 4 {
		t.Fatalf("unexpected IOKit class graph: %#v", graph)
	}
	if graph.Nodes[0].RegistryID != 10 || graph.Nodes[0].Class != "IOMedia" ||
		!reflect.DeepEqual(graph.Nodes[0].ParentIDs, []uint64{20, 30}) {
		t.Fatalf("root node did not preserve both provider parents: %#v", graph.Nodes[0])
	}
	if graph.Nodes[1].RegistryID != 20 || graph.Nodes[1].Class != "AppleRAIDSet" ||
		!reflect.DeepEqual(graph.Nodes[1].ParentIDs, []uint64{40}) {
		t.Fatalf("RAID branch was not collected: %#v", graph.Nodes[1])
	}
	if graph.Nodes[2].RegistryID != 30 || graph.Nodes[2].Class != "IOBlockStorageDriver" ||
		!reflect.DeepEqual(graph.Nodes[2].ParentIDs, []uint64{40}) {
		t.Fatalf("transport-driver branch was not collected: %#v", graph.Nodes[2])
	}
	if graph.Nodes[3].RegistryID != 40 || graph.Nodes[3].Class != "IOBlockStorageDevice" ||
		len(graph.Nodes[3].ParentIDs) != 0 {
		t.Fatalf("shared provider node was not represented once: %#v", graph.Nodes[3])
	}
	if reader.releases[2] != 1 || reader.releases[3] != 1 || reader.releases[4] != 2 || reader.releases[1] != 0 {
		t.Fatalf("parent references were not released exactly once: %#v", reader.releases)
	}
}

func TestCollectDarwinIOKitClassGraphCarriesTypedStorageMetadataWithoutLoggingIt(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.characteristics[3] = darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			VendorName:   darwinIOKitStringField{Present: true, Valid: true, Value: "Wrong Node Vendor"},
			ProductName:  darwinIOKitStringField{Present: true, Valid: true, Value: "Wrong Node Model"},
			SerialNumber: darwinIOKitStringField{Present: true, Valid: true, Value: "WRONG-NODE-SERIAL"},
		},
	}
	reader.characteristics[4] = darwinIOKitStorageCharacteristics{
		Device: darwinIOKitDeviceCharacteristics{
			Present: true, IsDictionary: true,
			VendorName:   darwinIOKitStringField{Present: true, Valid: true, Value: "Vendor"},
			ProductName:  darwinIOKitStringField{Present: true, Valid: true, Value: "Model"},
			SerialNumber: darwinIOKitStringField{Present: true, Valid: true, Value: "PRIVATE-SERIAL"},
		},
		Protocol: darwinIOKitProtocolCharacteristics{
			Present: true, IsDictionary: true,
			PhysicalInterconnect: darwinIOKitStringField{Present: true, Valid: true, Value: "SATA"},
		},
	}
	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range graph.Nodes {
		switch node.RegistryID {
		case 30: // IOBlockStorageDriver is not the device-characteristics provider.
			if node.IsBlockStorageDevice || node.StorageCharacteristics.Device.Present {
				t.Fatalf("metadata was incorrectly attributed to IOBlockStorageDriver: %#v", node)
			}
		case 40: // IOBlockStorageDevice is the metadata provider selected by Disk Arbitration.
			if !node.IsBlockStorageDevice ||
				!node.StorageCharacteristics.Device.SerialNumber.Valid ||
				node.StorageCharacteristics.Device.SerialNumber.Value != "PRIVATE-SERIAL" ||
				!node.StorageCharacteristics.Protocol.PhysicalInterconnect.Valid {
				t.Fatalf("typed provider metadata was not preserved on the conforming device node: %#v", node)
			}
		}
	}
	if reader.characteristicsReads[3] != 0 || reader.characteristicsReads[4] != 1 {
		t.Fatalf("metadata reads were not restricted to IOBlockStorageDevice nodes: %#v", reader.characteristicsReads)
	}
}

func TestCollectDarwinIOKitClassGraphReportsCyclesWithoutRecursingForever(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.parents[1] = []uint32{2}
	reader.parents[2] = []uint32{1}
	graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !graph.CycleDetected || len(graph.Nodes) != 2 {
		t.Fatalf("cycle was not surfaced in the class graph: %#v", graph)
	}
	if reader.releases[2] != 1 || reader.releases[1] != 1 {
		t.Fatalf("cycle parent references were not released: %#v", reader.releases)
	}
}

func TestCollectDarwinIOKitClassGraphFailsClosedOnUnavailableOrBoundedBranches(t *testing.T) {
	tests := map[string]func(*fakeDarwinIOKitClassGraphReader){
		"missing registry identity": func(reader *fakeDarwinIOKitClassGraphReader) {
			reader.idErr[3] = errors.New("registry ID unavailable")
		},
		"missing class": func(reader *fakeDarwinIOKitClassGraphReader) {
			reader.classErr[3] = errors.New("class unavailable")
		},
		"unreadable parent branch": func(reader *fakeDarwinIOKitClassGraphReader) {
			reader.parentErr[3] = errors.New("parent iterator failed")
		},
		"excessive depth": func(reader *fakeDarwinIOKitClassGraphReader) {
			reader.parents[1] = []uint32{2}
			for node := uint32(2); node <= uint32(maxDarwinRegistryDepth+2); node++ {
				reader.ids[node] = uint64(node) * 10
				reader.classes[node] = "IOService"
				reader.parents[node] = []uint32{node + 1}
			}
		},
	}
	for name, alter := range tests {
		t.Run(name, func(t *testing.T) {
			reader := validFakeDarwinIOKitClassGraphReader()
			alter(reader)
			if graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1); err == nil || len(graph.Nodes) != 0 {
				t.Fatalf("incomplete IOKit graph was accepted: graph=%#v err=%v", graph, err)
			}
		})
	}
}

func TestCollectDarwinIOKitClassGraphEnforcesGlobalEdgeLimitAfterRecursiveExpansion(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	reader.parents[1] = []uint32{2}
	reader.classes[2] = "IOBlockStorageDriver"
	reader.ids[5] = 50
	reader.classes[5] = "AppleTransportDevice"
	reader.parents[2] = []uint32{5, 1}
	reader.parents[5] = make([]uint32, maxDarwinRegistryEdges-2)
	for index := range reader.parents[5] {
		reader.parents[5][index] = 1
	}

	if graph, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1); !errors.Is(err, errDarwinTopologyIncomplete) || len(graph.Nodes) != 0 {
		t.Fatalf("global edge overflow was accepted: nodes=%d err=%v", len(graph.Nodes), err)
	}
	if reader.releases[2] != 1 || reader.releases[5] != 1 ||
		reader.releases[1] != maxDarwinRegistryEdges-1 {
		t.Fatalf("references from the overflowing parent list were not all released: %#v", reader.releases)
	}
}

func TestCollectDarwinIOKitClassGraphDoesNotLoseReleaseFailureWhenTraversalAlsoFails(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	iteratorErr := errors.New("parent iterator failed")
	releaseErr := errors.New("IOObjectRelease failed")
	reader.parentErr[2] = iteratorErr
	reader.releaseErr[2] = releaseErr

	if _, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1); !errors.Is(err, iteratorErr) || !errors.Is(err, releaseErr) {
		t.Fatalf("traversal/release errors were not both propagated: %v", err)
	}
	if reader.releases[2] != 1 {
		t.Fatalf("failed parent reference release count = %d, want 1", reader.releases[2])
	}
}

func TestCollectDarwinIOKitClassGraphFailsClosedWhenDeviceConformanceLookupFails(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	wantErr := errors.New("IOObjectConformsTo failed")
	reader.conformsErr[3] = wantErr

	if _, err := collectDarwinIOKitClassGraph(context.Background(), reader, 1); !errors.Is(err, wantErr) {
		t.Fatalf("IOBlockStorageDevice conformance error was ignored: %v", err)
	}
	if reader.releases[3] != 1 {
		t.Fatalf("parent reference was not released after conformance failure: %#v", reader.releases)
	}
}

func TestCollectDarwinIOKitClassGraphHonorsCancellation(t *testing.T) {
	reader := validFakeDarwinIOKitClassGraphReader()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := collectDarwinIOKitClassGraph(ctx, reader, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled graph traversal returned %v", err)
	}
	if reader.releases[1] != 0 {
		t.Fatal("cancelled graph traversal released the caller-owned root")
	}
}

func TestDarwinNativeAPFSProviderClassGraphSmoke(t *testing.T) {
	mounts, _, err := (osDarwinInventoryIO{}).ReadMounts()
	if err != nil {
		t.Fatalf("getfsstat could not enumerate mounted filesystems: %v", err)
	}

	var volumeBSDName string
	for _, mount := range mounts {
		if !strings.EqualFold(mount.Filesystem, "apfs") {
			continue
		}
		name, valid := darwinBSDNameFromDevicePath(mount.Source)
		if !valid {
			t.Fatalf("APFS mount has an invalid BSD source: %q", mount.Source)
		}
		volumeBSDName = name
		break
	}
	if volumeBSDName == "" {
		t.Fatal("macOS CI must expose an APFS mount for provider class discovery")
	}

	stores, isAPFS, complete, err := (darwinNativeRegistryInspector{}).PhysicalStoresForBSDName(
		context.Background(), volumeBSDName,
	)
	if err != nil || !isAPFS || !complete || len(stores) == 0 {
		t.Fatalf("could not resolve all APFS Physical Stores: stores=%v isAPFS=%v complete=%v err=%v", stores, isAPFS, complete, err)
	}

	api, err := loadDarwinStorageAPI()
	if err != nil {
		t.Fatalf("could not load public Disk Arbitration/IOKit APIs: %v", err)
	}
	session := api.sessionCreate(0)
	if session == 0 {
		t.Fatal("Disk Arbitration did not create a session for Physical Store inspection")
	}
	defer api.cfRelease(session)

	for storeIndex, storeName := range stores {
		media, mediaErr := api.mediaForBSDName(session, storeName)
		if mediaErr != nil {
			t.Fatalf("could not resolve Physical Store %s to IOMedia: %v", storeName, mediaErr)
		}
		if isMedia, classErr := api.ConformsTo(media, "IOMedia"); classErr != nil || !isMedia {
			_ = api.releaseObject(media)
			t.Fatalf("Physical Store %s does not conform to IOMedia: conforms=%v err=%v", storeName, isMedia, classErr)
		}

		rootID, idErr := api.registryID(media)
		if idErr != nil {
			_ = api.releaseObject(media)
			t.Fatalf("could not obtain local RegistryEntryID for %s: %v", storeName, idErr)
		}
		graph, graphErr := collectDarwinIOKitClassGraph(context.Background(), api, media)
		releaseErr := api.releaseObject(media)
		if graphErr != nil {
			t.Fatalf("could not inspect all IOKit provider classes for %s: %v", storeName, graphErr)
		}
		if releaseErr != nil {
			t.Fatalf("could not release the caller-owned IOMedia for %s: %v", storeName, releaseErr)
		}
		if len(graph.Nodes) == 0 {
			t.Fatalf("empty IOKit provider class graph for %s", storeName)
		}

		classSet := make(map[string]struct{}, len(graph.Nodes))
		classByID := make(map[uint64]string, len(graph.Nodes))
		nodeByID := make(map[uint64]darwinIOKitClassNode, len(graph.Nodes))
		rootFound := false
		for _, node := range graph.Nodes {
			classSet[node.Class] = struct{}{}
			classByID[node.RegistryID] = node.Class
			nodeByID[node.RegistryID] = node
			if node.RegistryID == rootID {
				rootFound = node.Class != ""
			}
		}
		if !rootFound {
			t.Fatalf("root IOMedia class was not retained in provider graph for %s", storeName)
		}
		rootNode, rootExists := nodeByID[rootID]
		if !rootExists || !rootNode.IsMedia {
			t.Fatalf("root Store %s was not retained as IOMedia", storeName)
		}
		for _, node := range graph.Nodes {
			if node.Class == "IOEmbeddedNVMeBlockDevice" {
				namespaceID := observeDarwinNVMeNamespaceID(node)
				t.Logf("Embedded NVMe provider NamespaceID: present=%t valid=%t; numeric value withheld",
					namespaceID.Present, namespaceID.Valid)
			}
		}
		rootMedia := rootNode.MediaProperties
		t.Logf("Physical Store IOMedia properties: bsd_name_present=%t bsd_name_valid=%t content_present=%t content_valid=%t uuid_present=%t uuid_valid=%t whole_present=%t whole_valid=%t size_present=%t size_valid=%t; raw property values redacted",
			rootMedia.BSDName.Present, rootMedia.BSDName.Valid,
			rootMedia.Content.Present, rootMedia.Content.Valid,
			rootMedia.UUID.Present, rootMedia.UUID.Valid,
			rootMedia.Whole.Present, rootMedia.Whole.Valid,
			rootMedia.Size.Present, rootMedia.Size.Valid)

		projected, projectedRootID, projectedEdges, projectionErr := projectDarwinIOKitClassGraph(
			context.Background(), graph, storeName,
		)
		if projectionErr != nil {
			t.Fatalf("could not project the live Physical Store storage ancestry: %v", projectionErr)
		}
		if projectedRootID != rootID || len(projected) == 0 {
			t.Fatalf("live Store projection lost its root: root=%d projected_root=%d nodes=%d",
				rootID, projectedRootID, len(projected))
		}
		for _, projectedNode := range projected {
			if projectedNode.PhysicalLeaf || projectedNode.IdentitySource != "" || projectedNode.IdentityValue != "" {
				t.Fatalf("live structural projection made an unverified physical identity claim: %#v", projectedNode)
			}
		}
		if _, resolveErr := resolveDarwinRegistryGraph(context.Background(), projected, projectedRootID); !errors.Is(resolveErr, errDarwinTopologyIncomplete) {
			t.Fatalf("live projection without verified hardware identity was not blocked: %v", resolveErr)
		}
		t.Logf("APFS Physical Store storage projection: nodes=%d edges=%d; hardware resolution blocked without verified identity",
			len(projected), projectedEdges)
		classes := make([]string, 0, len(classSet))
		for className := range classSet {
			classes = append(classes, className)
		}
		sort.Strings(classes)
		edgeSet := make(map[string]struct{})
		for _, node := range graph.Nodes {
			for _, parentID := range node.ParentIDs {
				parentClass, exists := classByID[parentID]
				if !exists {
					t.Fatalf("provider graph for Store #%d refers to an uncollected parent", storeIndex+1)
				}
				edgeSet[node.Class+" -> "+parentClass] = struct{}{}
			}
		}
		edges := make([]string, 0, len(edgeSet))
		for edge := range edgeSet {
			edges = append(edges, edge)
		}
		sort.Strings(edges)
		t.Logf("APFS Physical Store #%d: %d IORegistry nodes; classes=%v; provider_edges=%v; cycle_detected=%v; no hardware identity was inferred",
			storeIndex+1, len(graph.Nodes), classes, edges, graph.CycleDetected)
		selectedProviderIDs := make(map[uint64]struct{})
		for _, node := range graph.Nodes {
			if node.Class != "IOBlockStorageDriver" {
				continue
			}
			provider, providerErr := nearestDarwinIOKitBlockStorageProvider(graph, node.RegistryID)
			if providerErr != nil {
				t.Fatalf("IOBlockStorageDriver in Store #%d has no unique closest IOBlockStorageDevice ancestor: %v",
					storeIndex+1, providerErr)
			}
			selectedProviderIDs[provider.RegistryID] = struct{}{}
		}
		if len(selectedProviderIDs) == 0 {
			t.Fatalf("Physical Store #%d has no IOBlockStorageDevice ancestor for an IOBlockStorageDriver", storeIndex+1)
		}
		for providerID := range selectedProviderIDs {
			node, exists := nodeByID[providerID]
			if !exists || !node.IsBlockStorageDevice {
				t.Fatalf("selected IOBlockStorageDevice provider in Store #%d is missing", storeIndex+1)
			}
			summary := summarizeDarwinIOKitStorageCharacteristics(node.StorageCharacteristics)
			t.Logf("IOBlockStorageDevice provider %s metadata: device_property_present=%t device_dictionary_valid=%t device_guid_present=%t device_guid_valid=%t eui_fingerprint_available=%t vendor_present=%t vendor_valid=%t product_present=%t product_valid=%t revision_present=%t revision_valid=%t serial_present=%t serial_valid=%t serial_fingerprint_available=%t protocol_property_present=%t protocol_dictionary_valid=%t interconnect_present=%t interconnect_valid=%t location_present=%t location_valid=%t explicit_virtual=%t; raw identifiers redacted",
				node.Class,
				summary.DevicePropertyPresent,
				summary.DeviceDictionaryValid,
				summary.DeviceGUIDPresent,
				summary.DeviceGUIDValid,
				summary.EUIFingerprintAvailable,
				summary.VendorNamePresent,
				summary.VendorNameValid,
				summary.ProductNamePresent,
				summary.ProductNameValid,
				summary.ProductRevisionPresent,
				summary.ProductRevisionValid,
				summary.SerialNumberPresent,
				summary.SerialNumberValid,
				summary.SerialFingerprintAvailable,
				summary.ProtocolPropertyPresent,
				summary.ProtocolDictionaryValid,
				summary.PhysicalInterconnectPresent,
				summary.PhysicalInterconnectValid,
				summary.InterconnectLocationPresent,
				summary.InterconnectLocationValid,
				summary.VirtualInterface,
			)
		}
	}
}

func TestDarwinIOKitClassNameRequiresValidTerminatedOutput(t *testing.T) {
	tests := []struct {
		name   string
		code   int32
		output string
		want   string
	}{
		{name: "valid class", output: "AppleNVMeController", want: "AppleNVMeController"},
		{name: "empty class", output: ""},
		{name: "control character", output: "IOService\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := &darwinStorageAPI{
				objectGetClass: func(_ uint32, buffer *byte) int32 {
					encoded := append([]byte(test.output), 0)
					copy(unsafe.Slice(buffer, darwinIOKitClassNameBytes), encoded)
					return test.code
				},
			}
			got, err := api.ClassName(1)
			if test.want == "" {
				if err == nil {
					t.Fatalf("invalid class name %q was accepted", got)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("ClassName() = %q, %v; want %q", got, err, test.want)
			}
		})
	}
	t.Run("native API error", func(t *testing.T) {
		api := &darwinStorageAPI{objectGetClass: func(uint32, *byte) int32 { return -1 }}
		if _, err := api.ClassName(1); err == nil {
			t.Fatal("IOKit class lookup error was ignored")
		}
	})
	t.Run("unterminated output", func(t *testing.T) {
		api := &darwinStorageAPI{objectGetClass: func(_ uint32, buffer *byte) int32 {
			copy(unsafe.Slice(buffer, darwinIOKitClassNameBytes), strings.Repeat("A", darwinIOKitClassNameBytes))
			return 0
		}}
		if _, err := api.ClassName(1); err == nil {
			t.Fatal("unterminated IOKit class name was accepted")
		}
	})
}

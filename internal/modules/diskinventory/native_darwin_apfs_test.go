//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeDarwinAPFSRegistry struct {
	parents    map[uint32][]uint32
	classes    map[uint32]map[string]bool
	names      map[uint32]string
	releases   map[uint32]int
	parentErr  map[uint32]error
	releaseErr map[uint32]error
}

func (registry *fakeDarwinAPFSRegistry) ConformsTo(entry uint32, class string) (bool, error) {
	if registry.classes[entry] == nil {
		return false, nil
	}
	return registry.classes[entry][class], nil
}

func (registry *fakeDarwinAPFSRegistry) Parents(ctx context.Context, entry uint32) ([]uint32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := registry.parentErr[entry]; err != nil {
		return nil, err
	}
	return append([]uint32(nil), registry.parents[entry]...), nil
}

func (registry *fakeDarwinAPFSRegistry) BSDName(entry uint32) (string, error) {
	name, exists := registry.names[entry]
	if !exists {
		return "", errors.New("BSD Name missing")
	}
	return name, nil
}

func (registry *fakeDarwinAPFSRegistry) Release(entry uint32) error {
	registry.releases[entry]++
	return registry.releaseErr[entry]
}

func validFakeDarwinAPFSRegistry() *fakeDarwinAPFSRegistry {
	return &fakeDarwinAPFSRegistry{
		parents: map[uint32][]uint32{
			1: {2},
			2: {3},
			3: {4},
			4: {5, 6},
		},
		classes: map[uint32]map[string]bool{
			1: {"AppleAPFSVolume": true},
			2: {"AppleAPFSContainer": true},
			3: {"IOMedia": true},
			4: {"AppleAPFSContainerScheme": true},
			5: {"IOMedia": true},
			6: {"IOMedia": true},
		},
		names:      map[uint32]string{5: "disk2s2", 6: "disk3s2"},
		releases:   map[uint32]int{},
		parentErr:  map[uint32]error{},
		releaseErr: map[uint32]error{},
	}
}

func TestEnumerateDarwinAPFSPhysicalStoreBSDNamesEnumeratesEveryStore(t *testing.T) {
	registry := validFakeDarwinAPFSRegistry()
	names, isAPFS, err := enumerateDarwinAPFSPhysicalStoreBSDNames(context.Background(), registry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !isAPFS || !reflect.DeepEqual(names, []string{"disk2s2", "disk3s2"}) {
		t.Fatalf("unexpected APFS physical stores: names=%v isAPFS=%v", names, isAPFS)
	}
	for _, owned := range []uint32{2, 3, 4, 5, 6} {
		if registry.releases[owned] != 1 {
			t.Errorf("owned IOKit object %d release count = %d, want 1", owned, registry.releases[owned])
		}
	}
	if registry.releases[1] != 0 {
		t.Fatal("the root IOMedia owned by the caller was released")
	}
}

func TestEnumerateDarwinAPFSSnapshotNormalizesToItsVolume(t *testing.T) {
	registry := validFakeDarwinAPFSRegistry()
	registry.parents[10] = []uint32{1}
	registry.classes[10] = map[string]bool{"AppleAPFSSnapshot": true}
	names, isAPFS, err := enumerateDarwinAPFSPhysicalStoreBSDNames(context.Background(), registry, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !isAPFS || !reflect.DeepEqual(names, []string{"disk2s2", "disk3s2"}) {
		t.Fatalf("snapshot was not normalized to its APFS volume: names=%v isAPFS=%v", names, isAPFS)
	}
	if registry.releases[1] != 1 {
		t.Fatalf("snapshot parent volume reference was not released: %#v", registry.releases)
	}
	if registry.releases[10] != 0 {
		t.Fatal("the snapshot root owned by the caller was released")
	}
}

func TestEnumerateDarwinAPFSPhysicalStoreBSDNamesRejectsIncompleteOrUnexpectedTrees(t *testing.T) {
	tests := map[string]func(*fakeDarwinAPFSRegistry){
		"missing volume parent": func(registry *fakeDarwinAPFSRegistry) {
			registry.parents[1] = nil
		},
		"unexpected container": func(registry *fakeDarwinAPFSRegistry) {
			registry.classes[2] = map[string]bool{"UnexpectedProvider": true}
		},
		"unexpected store class": func(registry *fakeDarwinAPFSRegistry) {
			registry.classes[5] = map[string]bool{"UnexpectedProvider": true}
		},
		"missing store BSD name": func(registry *fakeDarwinAPFSRegistry) {
			delete(registry.names, 5)
		},
		"duplicate store BSD name": func(registry *fakeDarwinAPFSRegistry) {
			registry.names[6] = registry.names[5]
		},
	}
	for name, alter := range tests {
		t.Run(name, func(t *testing.T) {
			registry := validFakeDarwinAPFSRegistry()
			alter(registry)
			names, isAPFS, err := enumerateDarwinAPFSPhysicalStoreBSDNames(context.Background(), registry, 1)
			if err == nil || !isAPFS || len(names) != 0 {
				t.Fatalf("invalid APFS graph was accepted: names=%v isAPFS=%v err=%v", names, isAPFS, err)
			}
			for _, count := range registry.releases {
				if count != 1 {
					t.Fatalf("owned IOKit references were not released exactly once: %#v", registry.releases)
				}
			}
		})
	}
}

func TestEnumerateDarwinAPFSPhysicalStoreBSDNamesRequiresSingleParentAtEachHierarchyLevel(t *testing.T) {
	registry := validFakeDarwinAPFSRegistry()
	registry.parents[1] = []uint32{2, 7}
	registry.classes[7] = map[string]bool{"AppleAPFSContainer": true}
	_, isAPFS, err := enumerateDarwinAPFSPhysicalStoreBSDNames(context.Background(), registry, 1)
	if err == nil || !isAPFS {
		t.Fatalf("ambiguous APFS container parent was accepted: isAPFS=%v err=%v", isAPFS, err)
	}
	if registry.releases[2] != 1 || registry.releases[7] != 1 {
		t.Fatalf("ambiguous parent references were not released: %#v", registry.releases)
	}
}

func TestEnumerateDarwinAPFSPhysicalStoreBSDNamesHonorsCancellation(t *testing.T) {
	registry := validFakeDarwinAPFSRegistry()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := enumerateDarwinAPFSPhysicalStoreBSDNames(ctx, registry, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled APFS enumeration returned %v", err)
	}
}

func TestDarwinNativeAPFSPhysicalStoreEnumerationSmoke(t *testing.T) {
	mounts, _, err := (osDarwinInventoryIO{}).ReadMounts()
	if err != nil {
		t.Fatalf("getfsstat could not enumerate mounted filesystems: %v", err)
	}
	foundAPFS := false
	for _, mount := range mounts {
		if mount.Filesystem != "apfs" {
			continue
		}
		name, valid := darwinBSDNameFromDevicePath(mount.Source)
		if !valid {
			t.Fatalf("APFS mount has an invalid BSD source: %q", mount.Source)
		}
		stores, isAPFS, complete, inspectErr := (darwinNativeRegistryInspector{}).PhysicalStoresForBSDName(
			context.Background(), name,
		)
		if inspectErr != nil {
			t.Fatalf("could not enumerate APFS Physical Stores for %s: %v", name, inspectErr)
		}
		if !isAPFS || !complete || len(stores) == 0 {
			t.Fatalf("APFS Physical Store enumeration incomplete for %s: stores=%v isAPFS=%v complete=%v", name, stores, isAPFS, complete)
		}
		foundAPFS = true
		t.Logf("enumerated %d APFS Physical Store BSD names; physical backing identities remain unresolved", len(stores))
		break
	}
	if !foundAPFS {
		t.Fatal("macOS CI must expose an APFS mount so the native Physical Store enumerator is exercised")
	}
}

package fieldinventory

import (
	"testing"

	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
)

func TestShouldIncludePartitionSkipsPseudoFilesystems(t *testing.T) {
	for _, filesystem := range []string{"proc", "sysfs", "devtmpfs", "tmpfs", "cgroup2", "debugfs"} {
		t.Run(filesystem, func(t *testing.T) {
			partition := gopsutildisk.PartitionStat{Mountpoint: "/diagnostic", Fstype: filesystem}
			if shouldIncludePartition(partition) {
				t.Fatalf("filesystem %q should be excluded", filesystem)
			}
		})
	}
}

func TestShouldIncludePartitionKeepsPersistentFilesystem(t *testing.T) {
	partition := gopsutildisk.PartitionStat{Mountpoint: "/data", Fstype: "ext4"}
	if !shouldIncludePartition(partition) {
		t.Fatal("persistent filesystem should be included")
	}
}

func TestCompactSortedRemovesDuplicatesAndEmptyValues(t *testing.T) {
	got := compactSorted([]string{"zeta", "alpha", "", "alpha", "  "})
	if len(got) != 2 || got[0] != "alpha" || got[1] != "zeta" {
		t.Fatalf("compactSorted() = %#v", got)
	}
}

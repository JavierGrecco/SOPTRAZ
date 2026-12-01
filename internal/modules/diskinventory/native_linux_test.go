//go:build linux

package diskinventory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

type fixtureLinuxIO struct {
	osLinuxInventoryIO
	stats map[string]linuxStat
}

func (io fixtureLinuxIO) EvalSymlinks(path string) (string, error) {
	if path == "/mnt/backup" {
		return path, nil
	}
	return io.osLinuxInventoryIO.EvalSymlinks(path)
}

func (io fixtureLinuxIO) Stat(path string) (linuxStat, error) {
	if stat, ok := io.stats[path]; ok {
		return stat, nil
	}
	return io.osLinuxInventoryIO.Stat(path)
}

func TestParseLinuxMountInfoHandlesEscapedPathsAndReadOnly(t *testing.T) {
	raw := []byte("36 25 8:17 / /mnt/recovery\\040disk ro,relatime shared:1 - ext4 /dev/sdb1 rw\n")
	mounts, err := parseLinuxMountInfo(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 1 || mounts[0].mountPath != "/mnt/recovery disk" || mounts[0].fsType != "ext4" || !mounts[0].readOnly {
		t.Fatalf("unexpected mountinfo result: %#v", mounts)
	}
}

func TestSelectLinuxMountChoosesLongestMatchingMount(t *testing.T) {
	mounts := []linuxMount{
		{device: linuxDeviceID{major: 8, minor: 17}, mountPath: "/mnt", fsType: "ext4"},
		{device: linuxDeviceID{major: 8, minor: 17}, mountPath: "/mnt/recovery", fsType: "ext4", readOnly: true},
		{device: linuxDeviceID{major: 8, minor: 18}, mountPath: "/mnt/recovery/sub", fsType: "xfs"},
	}
	selected, ok := selectLinuxMount(mounts, "/mnt/recovery/case", linuxDeviceID{major: 8, minor: 17})
	if !ok || selected.mountPath != "/mnt/recovery" || !selected.readOnly {
		t.Fatalf("selected mount = %#v, %v", selected, ok)
	}
}

func TestParseLinuxDeviceIDRejectsMalformedValues(t *testing.T) {
	for _, value := range []string{"", "8", "8:", ":1", "8:1:2", "-1:2", "x:2"} {
		if _, err := parseLinuxDeviceID(value); err == nil {
			t.Errorf("parseLinuxDeviceID(%q) unexpectedly succeeded", value)
		}
	}
}

func TestNormalizeLinuxIdentityRejectsUnknownAndControlValues(t *testing.T) {
	for _, value := range []string{"", "unknown", "Not Available", "0", "serial\x00\n"} {
		if got := normalizeLinuxIdentity(value); got != "" {
			t.Errorf("normalizeLinuxIdentity(%q) = %q, want empty", value, got)
		}
	}
	if got := normalizeLinuxIdentity("  NAA.123ABC\n"); got != "naa.123abc" {
		t.Fatalf("normalized identity = %q", got)
	}
}

func TestResolvePhysicalLeavesFollowsPartitionToWholeDiskAndHashesIdentity(t *testing.T) {
	source, sourceNode, root := makeLinuxFixture(t)
	partitionPath := filepath.Join(root, "devices", "pci0000:00", "block", "sdb", "sdb1")
	parentPath := filepath.Dir(partitionPath)
	if err := os.MkdirAll(filepath.Join(parentPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(parentPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, parentPath, "dev", "8:16\n")
	writeFixtureFile(t, parentPath, "size", "4194304\n")
	writeFixtureFile(t, parentPath, "wwid", "naa.sdb-secret\n")
	if err := os.MkdirAll(partitionPath, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, partitionPath, "dev", "8:17\n")
	writeFixtureFile(t, partitionPath, "partition", "1\n")
	writeFixtureFile(t, partitionPath, "size", "100\n")
	if err := os.MkdirAll(filepath.Join(partitionPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(partitionPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(partitionPath, filepath.Join(root, "dev", "block", "8:17")); err != nil {
		t.Fatal(err)
	}
	partition, err := source.resolveBlockNode(linuxDeviceID{major: 8, minor: 17})
	if err != nil {
		t.Fatal(err)
	}
	leaves, direct, err := source.resolvePhysicalLeaves(context.Background(), partition, map[string]bool{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if direct || len(leaves) != 1 || leaves[0].Name != "sdb" || leaves[0].MajorMinor != "8:16" {
		t.Fatalf("partition was not mapped to its whole physical disk: direct=%v leaves=%#v", direct, leaves)
	}
	if strings.Contains(leaves[0].StableID, "naa.sdb-secret") {
		t.Fatal("raw WWN was exposed in stable ID")
	}
	if sourceNode.name != "sda" {
		t.Fatalf("fixture source name = %q", sourceNode.name)
	}
}

func TestResolvePhysicalLeavesRejectsVirtualLoopWithoutPhysicalSlaves(t *testing.T) {
	source, _, root := makeLinuxFixture(t)
	virtualPath := filepath.Join(root, "devices", "virtual", "block", "loop0")
	if err := os.MkdirAll(filepath.Join(virtualPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(virtualPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, virtualPath, "dev", "7:0\n")
	writeFixtureFile(t, virtualPath, "size", "100\n")
	if err := os.Symlink(virtualPath, filepath.Join(root, "dev", "block", "7:0")); err != nil {
		t.Fatal(err)
	}
	node, err := source.resolveBlockNode(linuxDeviceID{major: 7, minor: 0})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = source.resolvePhysicalLeaves(context.Background(), node, map[string]bool{}, 0)
	if err == nil {
		t.Fatal("virtual loop device was incorrectly accepted as a physical disk")
	}
}

func TestLinuxInventoryConfirmsDifferentDisksButStillRequiresReview(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, false, false)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentReviewRequired || !report.MediaIndependenceConfirmed || report.PhysicalMediaOverlap {
		t.Fatalf("different physical disks were not recognized: %#v", report)
	}
	if report.ExecutionEnabled || report.ToolInvoked || report.MutationsApplied {
		t.Fatalf("Linux inventory enabled execution: %#v", report)
	}
	if report.Source.PhysicalMedia[0].StableID == "" || report.Destination.PhysicalMedia[0].StableID == "" {
		t.Fatal("stable identifiers were not produced")
	}
}

func TestLinuxInventoryBlocksDestinationOnSamePhysicalDisk(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, true, false)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentBlocked || !report.PhysicalMediaOverlap || report.MediaIndependenceConfirmed {
		t.Fatalf("same physical disk was not blocked: %#v", report)
	}
}

func TestLinuxInventoryBlocksMountedSourcePartition(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, false, true)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentBlocked || !report.SourceMounted {
		t.Fatalf("mounted source partition was not blocked: %#v", report)
	}
}

func TestLinuxInventoryFailsClosedOnUnknownFilesystem(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, false, false)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	raw, err := os.ReadFile(source.mountInfo)
	if err != nil {
		t.Fatal(err)
	}
	source.mountInfo = filepath.Join(root, "mountinfo")
	writeFixtureFile(t, root, "mountinfo", strings.Replace(string(raw), "ntfs3", "btrfs", 1))
	source.mountInfo = filepath.Join(root, "mountinfo")
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentBlocked {
		t.Fatalf("unsupported filesystem was not blocked: %#v", report)
	}
}

func TestLinuxPathWithinIsComponentAware(t *testing.T) {
	if linuxPathWithin("/sys/devices", "/sys/devices2/disk") {
		t.Fatal("path prefix collision was accepted")
	}
	if !linuxPathWithin("/sys/devices", "/sys/devices/pci/block/sda") {
		t.Fatal("valid descendant path was rejected")
	}
}

func makeLinuxFixture(t *testing.T) (linuxSource, linuxBlockNode, string) {
	t.Helper()
	root := t.TempDir()
	sysRoot := filepath.Join(root, "sys")
	devicePath := filepath.Join(sysRoot, "devices", "pci0000:00", "block", "sda")
	for _, directory := range []string{
		filepath.Join(sysRoot, "dev", "block"),
		filepath.Join(devicePath, "slaves"),
		filepath.Join(devicePath, "holders"),
	} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFixtureFile(t, devicePath, "dev", "8:0\n")
	writeFixtureFile(t, devicePath, "size", "2097152\n")
	writeFixtureFile(t, devicePath, "wwid", "naa.sda-secret\n")
	if err := os.Symlink(devicePath, filepath.Join(sysRoot, "dev", "block", "8:0")); err != nil {
		t.Fatal(err)
	}
	source := linuxSource{io: osLinuxInventoryIO{}, sysRoot: sysRoot, mountInfo: filepath.Join(root, "mountinfo"), swaps: filepath.Join(root, "swaps")}
	node, err := source.resolveBlockNode(linuxDeviceID{major: 8, minor: 0})
	if err != nil {
		t.Fatal(err)
	}
	return source, node, sysRoot
}

func makeLinuxInventoryFixture(t *testing.T, sameDisk, mounted bool) (linuxSource, linuxBlockNode, string, map[string]linuxStat) {
	t.Helper()
	source, sourceNode, sysRoot := makeLinuxFixture(t)
	root := filepath.Dir(sysRoot)
	deviceRoot := filepath.Join(sysRoot, "devices", "pci0000:00", "block")
	sourceNodePath := filepath.Join(deviceRoot, "sda")
	destinationDisk := "sdb"
	destinationMinor := uint32(16)
	partitionMinor := uint32(17)
	if sameDisk {
		destinationDisk = "sda"
		destinationMinor = 0
		partitionMinor = 1
	}
	destinationDiskPath := filepath.Join(deviceRoot, destinationDisk)
	if err := os.MkdirAll(filepath.Join(destinationDiskPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(destinationDiskPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !sameDisk {
		writeFixtureFile(t, destinationDiskPath, "dev", "8:16\n")
		writeFixtureFile(t, destinationDiskPath, "size", "4194304\n")
		writeFixtureFile(t, destinationDiskPath, "wwid", "naa.sdb-secret\n")
	}
	partitionPath := filepath.Join(destinationDiskPath, destinationDisk+"1")
	if err := os.MkdirAll(filepath.Join(partitionPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(partitionPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, partitionPath, "dev", fmt.Sprintf("8:%d\n", partitionMinor))
	writeFixtureFile(t, partitionPath, "partition", "1\n")
	writeFixtureFile(t, partitionPath, "size", "100\n")
	if err := os.Symlink(partitionPath, filepath.Join(sysRoot, "dev", "block", fmt.Sprintf("8:%d", partitionMinor))); err != nil {
		t.Fatal(err)
	}

	if mounted {
		sourcePartition := filepath.Join(sourceNodePath, "sda1")
		if err := os.MkdirAll(filepath.Join(sourcePartition, "slaves"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(sourcePartition, "holders"), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, sourcePartition, "dev", "8:1\n")
		writeFixtureFile(t, sourcePartition, "partition", "1\n")
		writeFixtureFile(t, sourcePartition, "size", "100\n")
	}

	destinationID := partitionMinor
	destinationMountPath := "/mnt/backup"
	if sameDisk {
		destinationID = partitionMinor
	}
	mountInfo := fmt.Sprintf("36 25 8:%d / %s rw,relatime - ntfs3 /dev/%s1 rw\n", destinationID, destinationMountPath, destinationDisk)
	if mounted {
		mountInfo += "37 25 8:1 / /mnt/source rw,relatime - ext4 /dev/sda1 rw\n"
	}
	writeFixtureFile(t, root, "mountinfo", mountInfo)
	writeFixtureFile(t, root, "swaps", "Filename Type Size Used Priority\n")
	source.mountInfo = filepath.Join(root, "mountinfo")
	source.swaps = filepath.Join(root, "swaps")

	stats := map[string]linuxStat{
		"/dev/source": {Mode: unix.S_IFBLK, Rdev: unix.Mkdev(8, 0)},
		"/mnt/backup": {Mode: unix.S_IFDIR, Dev: unix.Mkdev(8, destinationID)},
	}
	return source, sourceNode, sysRoot, stats
}

func writeFixtureFile(t *testing.T, directory, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, name), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxVirtualizedHostIsDetectedConservatively(t *testing.T) {
	source, _, sysRoot := makeLinuxFixture(t)
	if err := os.MkdirAll(filepath.Join(sysRoot, "hypervisor"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(sysRoot, "hypervisor"), "type", "kvm\n")
	if !source.isKnownVirtualizedHost() {
		t.Fatal("KVM host indicator was not detected")
	}
}

func TestResolvePhysicalLeavesFollowsDeviceMapperSlaves(t *testing.T) {
	source, _, root := makeLinuxFixture(t)
	sysDevices := filepath.Join(root, "devices")
	physicalPath := filepath.Join(sysDevices, "pci0000:00", "block", "sdb")
	for _, directory := range []string{
		filepath.Join(physicalPath, "slaves"),
		filepath.Join(physicalPath, "holders"),
	} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFixtureFile(t, physicalPath, "dev", "8:16\n")
	writeFixtureFile(t, physicalPath, "size", "4194304\n")
	writeFixtureFile(t, physicalPath, "wwid", "naa.sdb-secret\n")
	if err := os.Symlink(physicalPath, filepath.Join(root, "dev", "block", "8:16")); err != nil {
		t.Fatal(err)
	}

	dmPath := filepath.Join(sysDevices, "virtual", "block", "dm-0")
	if err := os.MkdirAll(filepath.Join(dmPath, "slaves"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dmPath, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, dmPath, "dev", "253:0\n")
	writeFixtureFile(t, dmPath, "size", "4194304\n")
	if err := os.Symlink(physicalPath, filepath.Join(dmPath, "slaves", "sdb")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dmPath, filepath.Join(root, "dev", "block", "253:0")); err != nil {
		t.Fatal(err)
	}
	node, err := source.resolveBlockNode(linuxDeviceID{major: 253, minor: 0})
	if err != nil {
		t.Fatal(err)
	}
	leaves, direct, err := source.resolvePhysicalLeaves(context.Background(), node, map[string]bool{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if direct || len(leaves) != 1 || leaves[0].Name != "sdb" || leaves[0].MajorMinor != "8:16" {
		t.Fatalf("device-mapper backing topology = direct:%v leaves:%#v", direct, leaves)
	}
}

func TestLinuxPartitionMarkerMustBePositiveAndNumeric(t *testing.T) {
	source, node, _ := makeLinuxFixture(t)
	partitionPath := filepath.Join(node.path, "partition")
	for _, value := range []string{"0\n", "-1\n", "not-a-number\n"} {
		if err := os.WriteFile(partitionPath, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := source.isPartition(node.path); err == nil {
			t.Errorf("partition marker %q was accepted", value)
		}
	}
}

func TestLinuxStableIdentityReadsBusDeviceAncestorAttributes(t *testing.T) {
	source, node, _ := makeLinuxFixture(t)
	if err := os.Remove(filepath.Join(node.path, "wwid")); err != nil {
		t.Fatal(err)
	}
	busDevice := filepath.Dir(node.path)
	writeFixtureFile(t, busDevice, "wwid", "naa.bus-parent-id\n")
	kind, value, _, _, err := source.readStableIdentity(node.path)
	if err != nil || kind != "wwid" || value != "naa.bus-parent-id" {
		t.Fatalf("ancestor identity = %q %q %v", kind, value, err)
	}
}

func TestLinuxStableIdentityRejectsAllZeroIdentifiers(t *testing.T) {
	for _, value := range []string{"00000000", "0000-0000-0000", "0x00000000"} {
		if got := normalizeLinuxIdentity(value); got != "" {
			t.Errorf("zero placeholder %q normalized to %q", value, got)
		}
	}
}

func TestLinuxVirtualStorageDriverIsNotPresentedAsPhysicalMedia(t *testing.T) {
	source, node, root := makeLinuxFixture(t)
	driverDir := filepath.Join(root, "drivers", "virtio_blk")
	if err := os.MkdirAll(driverDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(driverDir, filepath.Join(filepath.Dir(node.path), "driver")); err != nil {
		t.Fatal(err)
	}
	if !source.isVirtualStorageDevice(node.path) {
		t.Fatal("virtio storage driver was not recognized as virtual storage")
	}
	if _, err := source.readPhysicalDevice(node.path, node.id); err == nil {
		t.Fatal("virtual storage driver was accepted as a physical medium")
	}
}

func TestLinuxMissingSysfsSlavesAndHoldersAreNotTreatedAsEmpty(t *testing.T) {
	source, node, _ := makeLinuxFixture(t)
	if err := os.RemoveAll(filepath.Join(node.path, "slaves")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := source.resolvePhysicalLeaves(context.Background(), node, map[string]bool{}, 0); err == nil {
		t.Fatal("missing slaves directory was interpreted as an empty dependency list")
	}
	if err := os.RemoveAll(filepath.Join(node.path, "holders")); err != nil {
		t.Fatal(err)
	}
	if _, err := source.hasHolders(node.path); err == nil {
		t.Fatal("missing holders directory was interpreted as no holders")
	}
}

func TestSupportedLinuxDestinationFilesystemsAreConservative(t *testing.T) {
	for _, filesystem := range []string{"ext2", "vfat", "exfat", "ntfs3"} {
		if !supportedLinuxDestinationFilesystem(filesystem) {
			t.Errorf("expected %s to be supported", filesystem)
		}
	}
	for _, filesystem := range []string{"ext3", "ext4", "f2fs", "xfs", "btrfs", "zfs", "tmpfs", "overlay", "nfs", "cifs"} {
		if supportedLinuxDestinationFilesystem(filesystem) {
			t.Errorf("filesystem %s must remain blocked until all backing devices can be resolved", filesystem)
		}
	}
}

func TestLinuxInventoryBlocksExt4UntilExternalJournalIsResolved(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, false, false)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	raw, err := os.ReadFile(source.mountInfo)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Dir(source.mountInfo), "ext4-mountinfo", strings.Replace(string(raw), "ntfs3", "ext4", 1))
	source.mountInfo = filepath.Join(filepath.Dir(source.mountInfo), "ext4-mountinfo")
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentBlocked || report.Destination.Filesystem != "ext4" {
		t.Fatalf("ext4 destination with potentially external journal was not blocked: %#v", report)
	}
}

func TestLinuxInventoryBlocksWhenStablePhysicalIdentityIsMissing(t *testing.T) {
	source, _, root, stats := makeLinuxInventoryFixture(t, false, false)
	source.io = fixtureLinuxIO{stats: stats}
	source.sysRoot = root
	sourceDisk := filepath.Join(root, "devices", "pci0000:00", "block", "sda")
	destinationDisk := filepath.Join(root, "devices", "pci0000:00", "block", "sdb")
	if err := os.Remove(filepath.Join(sourceDisk, "wwid")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(destinationDisk, "wwid")); err != nil {
		t.Fatal(err)
	}
	report := Collect(context.Background(), source, "/dev/source", "/mnt/backup")
	if report.Assessment != AssessmentBlocked || report.NativeIdentityVerified {
		t.Fatalf("missing hardware identity was not blocked: %#v", report)
	}
}

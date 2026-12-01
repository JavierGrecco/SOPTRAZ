//go:build linux

package diskinventory

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	linuxSysRoot            = "/sys"
	linuxMountInfoPath      = "/proc/self/mountinfo"
	linuxSwapsPath          = "/proc/swaps"
	linuxSectorBytes        = uint64(512)
	linuxMaxDeviceDepth     = 8
	linuxMaxPhysicalDevices = 32
	linuxMaxPartitions      = 256
	linuxMaxProcEntries     = 8192
)

type linuxStat struct {
	Mode uint32
	Dev  uint64
	Rdev uint64
}

type linuxInventoryIO interface {
	ReadFile(string) ([]byte, error)
	ReadDir(string) ([]os.DirEntry, error)
	EvalSymlinks(string) (string, error)
	Stat(string) (linuxStat, error)
}

type osLinuxInventoryIO struct{}

func (osLinuxInventoryIO) ReadFile(path string) ([]byte, error)       { return os.ReadFile(path) }
func (osLinuxInventoryIO) ReadDir(path string) ([]os.DirEntry, error) { return os.ReadDir(path) }
func (osLinuxInventoryIO) EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func (osLinuxInventoryIO) Stat(path string) (linuxStat, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return linuxStat{}, err
	}
	return linuxStat{Mode: stat.Mode, Dev: stat.Dev, Rdev: stat.Rdev}, nil
}

type linuxSource struct {
	io        linuxInventoryIO
	sysRoot   string
	mountInfo string
	swaps     string
}

type linuxDeviceID struct {
	major uint32
	minor uint32
}

func (id linuxDeviceID) String() string {
	return fmt.Sprintf("%d:%d", id.major, id.minor)
}

type linuxBlockNode struct {
	path        string
	name        string
	id          linuxDeviceID
	isPartition bool
}

type linuxMount struct {
	device    linuxDeviceID
	mountPath string
	fsType    string
	readOnly  bool
}

func NewNativeSource() Source {
	return linuxSource{
		io:        osLinuxInventoryIO{},
		sysRoot:   linuxSysRoot,
		mountInfo: linuxMountInfoPath,
		swaps:     linuxSwapsPath,
	}
}

func (source linuxSource) Inspect(ctx context.Context, sourcePath, destinationPath string) (Snapshot, error) {
	if ctx == nil || !filepath.IsAbs(sourcePath) || !filepath.IsAbs(destinationPath) {
		return Snapshot{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}

	sourceStat, err := source.io.Stat(sourcePath)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, ErrSourceUnavailable
	}
	if sourceStat.Mode&unix.S_IFMT != unix.S_IFBLK {
		return Snapshot{}, ErrNotBlockDevice
	}
	sourceID := linuxDeviceID{major: unix.Major(sourceStat.Rdev), minor: unix.Minor(sourceStat.Rdev)}
	sourceNode, err := source.resolveBlockNode(sourceID)
	if err != nil {
		return Snapshot{}, ErrSourceUnavailable
	}

	snapshot := Snapshot{
		CollectionStatus: CollectionOK,
		Findings:         []Finding{},
		TopologyComplete: true,
	}
	if source.isKnownVirtualizedHost() {
		snapshot.TopologyComplete = false
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "virtualized_host", Severity: "blocker",
			Message: "El sistema parece ejecutarse en una máquina virtual; no se puede demostrar la independencia de los medios físicos subyacentes desde este invitado.",
		})
	}
	sourceCapacity, capacityErr := source.readCapacity(sourceNode.path)
	sourceLeaves, directPhysical, leavesErr := source.resolvePhysicalLeaves(ctx, sourceNode, map[string]bool{}, 0)
	if capacityErr != nil || leavesErr != nil {
		snapshot.TopologyComplete = false
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "source_topology_unresolved", Severity: "blocker",
			Message: "No se pudo resolver la capacidad o la topología física completa del origen.",
		})
	}
	snapshot.Source = SourceDevice{
		Name: sourceNode.name, MajorMinor: sourceNode.id.String(),
		CapacityBytes: sourceCapacity, PhysicalMedia: sourceLeaves,
	}
	snapshot.SourceWholePhysicalDisk = !sourceNode.isPartition && directPhysical &&
		len(sourceLeaves) == 1 && sourceLeaves[0].MajorMinor == sourceNode.id.String()

	destinationStat, err := source.io.Stat(destinationPath)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return Snapshot{}, ErrSourcePermissionDenied
		}
		return Snapshot{}, ErrInvalidInput
	}
	if destinationStat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return Snapshot{}, ErrInvalidInput
	}
	resolvedDestination, err := source.io.EvalSymlinks(destinationPath)
	if err != nil {
		return Snapshot{}, ErrInvalidInput
	}
	mountBytes, err := source.readBounded(source.mountInfo, 4<<20)
	if err != nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	mounts, err := parseLinuxMountInfo(mountBytes)
	if err != nil {
		return Snapshot{}, ErrSourceUnavailable
	}
	targetDevice := linuxDeviceID{major: unix.Major(destinationStat.Dev), minor: unix.Minor(destinationStat.Dev)}
	mount, found := selectLinuxMount(mounts, resolvedDestination, targetDevice)
	if !found {
		snapshot.TopologyComplete = false
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "destination_mount_unresolved", Severity: "blocker",
			Message: "No se pudo vincular el directorio de destino con su montaje efectivo.",
		})
	} else {
		snapshot.Destination.Filesystem = mount.fsType
		snapshot.Destination.MajorMinor = mount.device.String()
		snapshot.Destination.ReadOnly = mount.readOnly
		if !supportedLinuxDestinationFilesystem(mount.fsType) {
			snapshot.TopologyComplete = false
			snapshot.CollectionStatus = CollectionPartial
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code: "destination_filesystem_unsupported", Severity: "blocker",
				Message: "El sistema de archivos de destino no está en la lista de formatos locales de un solo dispositivo revisados.",
			})
		} else {
			destinationNode, resolveErr := source.resolveBlockNode(mount.device)
			if resolveErr != nil {
				snapshot.TopologyComplete = false
				snapshot.CollectionStatus = CollectionPartial
			} else {
				leaves, _, leavesErr := source.resolvePhysicalLeaves(ctx, destinationNode, map[string]bool{}, 0)
				if leavesErr != nil || len(leaves) == 0 {
					snapshot.TopologyComplete = false
					snapshot.CollectionStatus = CollectionPartial
				} else {
					snapshot.Destination.PhysicalMedia = leaves
					snapshot.DestinationLocalBlockFS = true
				}
			}
		}
	}

	mounted, busy, useComplete, useErr := source.inspectSourceUse(sourceNode, mountBytes)
	snapshot.SourceMounted = mounted
	snapshot.SourceBusy = busy
	snapshot.SourceUseCheckComplete = useComplete
	if useErr != nil {
		snapshot.CollectionStatus = CollectionPartial
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code: "source_use_check_incomplete", Severity: "blocker",
			Message: "No se pudo completar la comprobación local de montajes, swap y dispositivos dependientes del origen.",
		})
	}
	if !snapshot.TopologyComplete || !snapshot.SourceUseCheckComplete {
		snapshot.CollectionStatus = CollectionPartial
	}
	return snapshot, nil
}

func (source linuxSource) resolveBlockNode(id linuxDeviceID) (linuxBlockNode, error) {
	resolved, err := source.io.EvalSymlinks(filepath.Join(source.sysRoot, "dev", "block", id.String()))
	if err != nil {
		return linuxBlockNode{}, err
	}
	if !linuxPathWithin(filepath.Join(source.sysRoot, "devices"), resolved) {
		return linuxBlockNode{}, errors.New("sysfs block node resolves outside /sys/devices")
	}
	raw, err := source.io.ReadFile(filepath.Join(resolved, "dev"))
	if err != nil {
		return linuxBlockNode{}, err
	}
	resolvedID, err := parseLinuxDeviceID(string(raw))
	if err != nil || resolvedID != id {
		return linuxBlockNode{}, errors.New("sysfs block node identity did not match stat(2)")
	}
	partition, err := source.isPartition(resolved)
	if err != nil {
		return linuxBlockNode{}, err
	}
	return linuxBlockNode{path: resolved, name: filepath.Base(resolved), id: id, isPartition: partition}, nil
}

func (source linuxSource) isPartition(node string) (bool, error) {
	raw, err := source.io.ReadFile(filepath.Join(node, "partition"))
	if err == nil {
		value, parseErr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
		if parseErr != nil || value == 0 {
			return false, errors.New("invalid sysfs partition number")
		}
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (source linuxSource) resolvePhysicalLeaves(ctx context.Context, node linuxBlockNode, visited map[string]bool, depth int) ([]PhysicalDevice, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if depth > linuxMaxDeviceDepth || len(visited) >= linuxMaxPhysicalDevices {
		return nil, false, errors.New("block topology exceeded safety bounds")
	}
	key := node.id.String()
	if visited[key] {
		return nil, false, errors.New("block topology contains a cycle")
	}
	visited[key] = true
	defer delete(visited, key)

	if node.isPartition {
		parentPath := filepath.Dir(node.path)
		parentID, err := source.readNodeID(parentPath)
		if err != nil {
			return nil, false, err
		}
		parentIsPartition, err := source.isPartition(parentPath)
		if err != nil || parentIsPartition {
			return nil, false, errors.New("partition parent is not a whole block device")
		}
		parent := linuxBlockNode{path: parentPath, name: filepath.Base(parentPath), id: parentID}
		leaves, _, resolveErr := source.resolvePhysicalLeaves(ctx, parent, visited, depth+1)
		return leaves, false, resolveErr
	}

	slavesPath := filepath.Join(node.path, "slaves")
	slaves, err := source.io.ReadDir(slavesPath)
	if err != nil {
		return nil, false, err
	}
	if len(slaves) > 0 {
		sort.Slice(slaves, func(i, j int) bool { return slaves[i].Name() < slaves[j].Name() })
		result := make([]PhysicalDevice, 0, len(slaves))
		for _, slave := range slaves {
			if slave.Name() == "" || filepath.Base(slave.Name()) != slave.Name() {
				return nil, false, errors.New("invalid sysfs slave entry")
			}
			slavePath, resolveErr := source.io.EvalSymlinks(filepath.Join(slavesPath, slave.Name()))
			if resolveErr != nil {
				return nil, false, resolveErr
			}
			slaveID, readErr := source.readNodeID(slavePath)
			if readErr != nil {
				return nil, false, readErr
			}
			slaveNode, resolveErr := source.resolveBlockNode(slaveID)
			if resolveErr != nil {
				return nil, false, resolveErr
			}
			leaves, _, resolveErr := source.resolvePhysicalLeaves(ctx, slaveNode, visited, depth+1)
			if resolveErr != nil {
				return nil, false, resolveErr
			}
			result = append(result, leaves...)
			if len(result) > linuxMaxPhysicalDevices {
				return nil, false, errors.New("too many physical backing devices")
			}
		}
		return deduplicateLinuxPhysicalDevices(result), false, nil
	}
	if strings.Contains(filepath.ToSlash(node.path), "/devices/virtual/block/") {
		return nil, false, errors.New("virtual block device has no resolvable physical slaves")
	}
	device, err := source.readPhysicalDevice(node.path, node.id)
	if err != nil {
		return nil, false, err
	}
	return []PhysicalDevice{device}, true, nil
}

func (source linuxSource) readPhysicalDevice(nodePath string, id linuxDeviceID) (PhysicalDevice, error) {
	if source.isVirtualStorageDevice(nodePath) {
		return PhysicalDevice{}, errors.New("virtual storage device cannot establish host physical identity")
	}
	capacity, err := source.readCapacity(nodePath)
	if err != nil {
		return PhysicalDevice{}, err
	}
	identitySource, identityValue, vendor, model, err := source.readStableIdentity(nodePath)
	if err != nil {
		return PhysicalDevice{}, err
	}
	material := identitySource + "\x00" + identityValue
	if identitySource == "serial" {
		material = identitySource + "\x00" + vendor + "\x00" + model + "\x00" + identityValue
	}
	digest := sha256.Sum256([]byte("soptraz.physical-disk.v1\x00" + material))
	return PhysicalDevice{
		Name: filepath.Base(nodePath), MajorMinor: id.String(),
		StableID:       "sha256:" + hex.EncodeToString(digest[:]),
		IdentitySource: identitySource, CapacityBytes: capacity,
	}, nil
}

func (source linuxSource) readStableIdentity(nodePath string) (kind, value, vendor, model string, err error) {
	for _, attribute := range []string{"wwid", "nguid", "eui", "serial"} {
		normalized, readErr := source.readIdentityAttribute(nodePath, attribute)
		if readErr != nil {
			return "", "", "", "", readErr
		}
		if normalized == "" {
			continue
		}
		if attribute == "serial" {
			vendorValue, vendorErr := source.readIdentityAttribute(nodePath, "vendor")
			if vendorErr != nil {
				return "", "", "", "", vendorErr
			}
			modelValue, modelErr := source.readIdentityAttribute(nodePath, "model")
			if modelErr != nil {
				return "", "", "", "", modelErr
			}
			if vendorValue == "" || modelValue == "" {
				return "", "", "", "", errors.New("serial identity lacks vendor/model context")
			}
			return "serial", normalized, vendorValue, modelValue, nil
		}
		return attribute, normalized, "", "", nil
	}
	return "", "", "", "", errors.New("stable hardware identity unavailable")
}

// readIdentityAttribute checks the block node and its real sysfs ancestors.
// It deliberately does not depend on the historical "device" symlink: the
// kernel documents that this link is not a stable path element.
func (source linuxSource) readIdentityAttribute(nodePath, attribute string) (string, error) {
	devicesRoot := filepath.Join(source.sysRoot, "devices")
	candidates := []string{
		filepath.Join(nodePath, attribute),
	}
	for current := filepath.Dir(nodePath); linuxPathWithin(devicesRoot, current); current = filepath.Dir(current) {
		candidates = append(candidates, filepath.Join(current, attribute))
		if current == devicesRoot {
			break
		}
	}
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		raw, readErr := source.io.ReadFile(candidate)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			return "", readErr
		}
		normalized := normalizeLinuxIdentity(string(raw))
		if normalized != "" {
			return normalized, nil
		}
	}
	return "", nil
}

func (source linuxSource) readCapacity(nodePath string) (uint64, error) {
	raw, err := source.io.ReadFile(filepath.Join(nodePath, "size"))
	if err != nil {
		return 0, err
	}
	sectors, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || sectors == 0 || sectors > ^uint64(0)/linuxSectorBytes {
		return 0, errors.New("invalid block capacity in sysfs")
	}
	return sectors * linuxSectorBytes, nil
}

func (source linuxSource) readNodeID(nodePath string) (linuxDeviceID, error) {
	raw, err := source.io.ReadFile(filepath.Join(nodePath, "dev"))
	if err != nil {
		return linuxDeviceID{}, err
	}
	return parseLinuxDeviceID(string(raw))
}

func (source linuxSource) inspectSourceUse(node linuxBlockNode, mountInfo []byte) (mounted, busy, complete bool, err error) {
	mounts, err := parseLinuxMountInfo(mountInfo)
	if err != nil {
		return false, false, false, err
	}
	usedIDs := map[linuxDeviceID]struct{}{node.id: {}}
	entries, err := source.io.ReadDir(node.path)
	if err != nil {
		return false, false, false, err
	}
	if len(entries) > linuxMaxPartitions+8 {
		return false, false, false, errors.New("source partition enumeration exceeded safety bound")
	}
	for _, entry := range entries {
		if entry.Name() == "" || filepath.Base(entry.Name()) != entry.Name() {
			return false, false, false, errors.New("invalid block sysfs child name")
		}
		childPath := filepath.Join(node.path, entry.Name())
		childStat, statErr := source.io.Stat(childPath)
		if statErr != nil {
			return false, false, false, statErr
		}
		if childStat.Mode&unix.S_IFMT != unix.S_IFDIR {
			continue
		}
		partition, partErr := source.isPartition(childPath)
		if partErr != nil {
			return false, false, false, partErr
		}
		if !partition {
			continue
		}
		childID, idErr := source.readNodeID(childPath)
		if idErr != nil {
			return false, false, false, idErr
		}
		usedIDs[childID] = struct{}{}
		childBusy, holderErr := source.hasHolders(childPath)
		if holderErr != nil {
			return false, false, false, holderErr
		}
		busy = busy || childBusy
	}
	for usedID := range usedIDs {
		for _, mount := range mounts {
			if mount.device == usedID {
				mounted = true
			}
		}
	}
	rootBusy, err := source.hasHolders(node.path)
	if err != nil {
		return false, false, false, err
	}
	busy = busy || rootBusy

	swapBytes, err := source.readBounded(source.swaps, 1<<20)
	if err != nil {
		return mounted, busy, false, err
	}
	swapBusy, err := source.checkSwapUsage(swapBytes, usedIDs)
	if err != nil {
		return mounted, busy, false, err
	}
	busy = busy || swapBusy
	return mounted, busy, true, nil
}

func (source linuxSource) hasHolders(nodePath string) (bool, error) {
	holders, err := source.io.ReadDir(filepath.Join(nodePath, "holders"))
	if err != nil {
		return false, err
	}
	return len(holders) > 0, nil
}

func (source linuxSource) checkSwapUsage(raw []byte, usedIDs map[linuxDeviceID]struct{}) (bool, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		if lineNumber == 1 {
			continue
		}
		if lineNumber > linuxMaxProcEntries {
			return false, errors.New("swap enumeration exceeded safety bound")
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		path := unescapeLinuxMountField(fields[0])
		stat, err := source.io.Stat(path)
		if err != nil {
			return false, err
		}
		id := linuxDeviceID{major: unix.Major(stat.Dev), minor: unix.Minor(stat.Dev)}
		if stat.Mode&unix.S_IFMT == unix.S_IFBLK {
			id = linuxDeviceID{major: unix.Major(stat.Rdev), minor: unix.Minor(stat.Rdev)}
		}
		if _, exists := usedIDs[id]; exists {
			return true, nil
		}
	}
	return false, scanner.Err()
}

func (source linuxSource) readBounded(path string, maximum int) ([]byte, error) {
	raw, err := source.io.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > maximum {
		return nil, errors.New("kernel inventory source exceeded safety bound")
	}
	return raw, nil
}

func parseLinuxMountInfo(raw []byte) ([]linuxMount, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	mounts := make([]linuxMount, 0, 16)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 10 {
			return nil, errors.New("malformed mountinfo entry")
		}
		separator := -1
		for index, field := range fields {
			if field == "-" {
				separator = index
				break
			}
		}
		if separator < 6 || separator+3 >= len(fields) {
			return nil, errors.New("malformed mountinfo separator")
		}
		device, err := parseLinuxDeviceID(fields[2])
		if err != nil {
			return nil, err
		}
		mountPath := filepath.Clean(unescapeLinuxMountField(fields[4]))
		if !filepath.IsAbs(mountPath) {
			return nil, errors.New("mount point is not absolute")
		}
		mounts = append(mounts, linuxMount{
			device: device, mountPath: mountPath, fsType: fields[separator+1],
			readOnly: containsCSVValue(fields[5], "ro"),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(mounts) == 0 {
		return nil, errors.New("mountinfo is empty")
	}
	return mounts, nil
}

func selectLinuxMount(mounts []linuxMount, path string, expectedDevice linuxDeviceID) (linuxMount, bool) {
	var selected linuxMount
	longest := -1
	for _, mount := range mounts {
		if mount.device == expectedDevice && linuxPathWithin(mount.mountPath, path) && len(mount.mountPath) > longest {
			selected = mount
			longest = len(mount.mountPath)
		}
	}
	return selected, longest >= 0
}

func parseLinuxDeviceID(value string) (linuxDeviceID, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return linuxDeviceID{}, errors.New("invalid major:minor device identifier")
	}
	major, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return linuxDeviceID{}, err
	}
	minor, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return linuxDeviceID{}, err
	}
	return linuxDeviceID{major: uint32(major), minor: uint32(minor)}, nil
}

func normalizeLinuxIdentity(value string) string {
	value = strings.TrimSpace(strings.Trim(value, "\x00"))
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	switch lower {
	case "0", "none", "unknown", "not available", "n/a", "null":
		return ""
	}
	for _, character := range value {
		if character < 0x20 || character == 0x7f {
			return ""
		}
	}
	compact := strings.Map(func(character rune) rune {
		if character >= '0' && character <= '9' || character >= 'a' && character <= 'z' {
			return character
		}
		return -1
	}, lower)
	compact = strings.TrimPrefix(compact, "0x")
	if compact != "" && strings.Trim(compact, "0") == "" {
		return ""
	}
	return strings.ToLower(value)
}

func unescapeLinuxMountField(value string) string {
	return strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\").Replace(value)
}

func containsCSVValue(value, expected string) bool {
	for _, entry := range strings.Split(value, ",") {
		if entry == expected {
			return true
		}
	}
	return false
}

func linuxPathWithin(root, candidate string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// XFS (external log/realtime devices), Btrfs, ZFS, FUSE, overlay and network
// filesystems stay unsupported until all backing devices can be enumerated.

func (source linuxSource) isVirtualStorageDevice(nodePath string) bool {
	devicesRoot := filepath.Join(source.sysRoot, "devices")
	markers := []string{"virtio", "xen", "vmw", "vmbus", "hv_storvsc", "vbox"}
	for current := nodePath; linuxPathWithin(devicesRoot, current); current = filepath.Dir(current) {
		name := strings.ToLower(filepath.Base(current))
		for _, marker := range markers {
			if strings.Contains(name, marker) {
				return true
			}
		}
		for _, base := range []string{current} {
			if driverPath, err := source.io.EvalSymlinks(filepath.Join(base, "driver")); err == nil {
				driver := strings.ToLower(filepath.Base(driverPath))
				for _, marker := range markers {
					if strings.Contains(driver, marker) {
						return true
					}
				}
			}
			if modalias, err := source.io.ReadFile(filepath.Join(base, "modalias")); err == nil {
				value := strings.ToLower(string(modalias))
				for _, marker := range markers {
					if strings.Contains(value, marker) {
						return true
					}
				}
			}
		}
		if current == devicesRoot {
			break
		}
	}
	return false
}

func (source linuxSource) isKnownVirtualizedHost() bool {
	for _, path := range []string{
		filepath.Join(source.sysRoot, "hypervisor", "type"),
		filepath.Join(source.sysRoot, "class", "dmi", "id", "sys_vendor"),
		filepath.Join(source.sysRoot, "class", "dmi", "id", "product_name"),
		filepath.Join(source.sysRoot, "class", "dmi", "id", "board_vendor"),
	} {
		raw, err := source.io.ReadFile(path)
		if err != nil {
			continue
		}
		value := strings.ToLower(strings.TrimSpace(string(raw)))
		for _, marker := range []string{
			"qemu", "kvm", "vmware", "virtualbox", "xen", "hyper-v",
			"bhyve", "parallels", "openstack", "amazon ec2",
			"google compute engine", "digitalocean", "oracle cloud",
		} {
			if strings.Contains(value, marker) {
				return true
			}
		}
	}
	return false
}

func supportedLinuxDestinationFilesystem(value string) bool {
	switch value {
	case "ext2", "vfat", "exfat", "ntfs3":
		return true
	default:
		return false
	}
}

func deduplicateLinuxPhysicalDevices(devices []PhysicalDevice) []PhysicalDevice {
	seen := make(map[string]struct{}, len(devices))
	result := make([]PhysicalDevice, 0, len(devices))
	for _, device := range devices {
		key := device.MajorMinor + "\x00" + device.StableID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, device)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].StableID == result[j].StableID {
			return result[i].MajorMinor < result[j].MajorMinor
		}
		return result[i].StableID < result[j].StableID
	})
	return result
}

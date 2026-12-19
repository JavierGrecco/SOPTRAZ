package diskinventory

// PhysicalDiskPartitionInventory is diagnostic evidence for one selected
// physical disk. It never grants permission to change partitions or boot data.
type PhysicalDiskPartitionInventory struct {
	Device                  PhysicalDevice `json:"device"`
	BusType                 uint32         `json:"bus_type"`
	LogicalSectorSizeBytes  uint32         `json:"logical_sector_size_bytes"`
	PhysicalSectorSizeBytes uint32         `json:"physical_sector_size_bytes"`
	DiskSizeBytes           uint64         `json:"disk_size_bytes"`
	PartitionTable          PartitionTable `json:"partition_table"`
	CollectionStatus        string         `json:"collection_status"`
	IdentityVerified        bool           `json:"identity_verified"`
	PhysicalBusSupported    bool           `json:"physical_bus_supported"`
	ReadOnlyHandle          bool           `json:"read_only_handle"`
	ExclusiveAccessProven   bool           `json:"exclusive_access_proven"`
	MutationsApplied        bool           `json:"mutations_applied"`
	Findings                []Finding      `json:"findings"`
}

// WindowsDiskPartitionInventory remains an internal source-compatible alias.
type WindowsDiskPartitionInventory = PhysicalDiskPartitionInventory

package diskinventory

import "testing"

func TestClassifyPartitionTypeGPT(t *testing.T) {
	tests := []struct {
		name, guid, label, role string
	}{
		{"EFI system partition", "c12a7328-f81f-11d2-ba4b-00a0c93ec93b", "EFI System Partition", "efi_system_partition_candidate"},
		{"Microsoft reserved", "e3c9e316-0b5c-4db8-817d-f92df00215ae", "Microsoft Reserved Partition", "microsoft_reserved_candidate"},
		{"Microsoft basic data", "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7", "Microsoft Basic Data", "microsoft_basic_data_candidate"},
		{"Windows recovery", "de94bba4-06d1-4d40-a16a-bfd50179d6ac", "Windows Recovery", "windows_recovery_candidate"},
		{"Linux filesystem", "0fc63daf-8483-4772-8e79-3d69d8477de4", "Linux Filesystem Data", "linux_filesystem_candidate"},
		{"Linux swap", "0657fd6d-a4ab-43c4-84e5-0933c84b4f4f", "Linux Swap", "linux_swap_candidate"},
		{"Linux LVM", "e6d6d379-f507-44c2-a23c-238f2a3df928", "Linux LVM", "linux_lvm_candidate"},
		{"Apple APFS", "7c3457ef-0000-11aa-aa11-00306543ecac", "Apple APFS", "apple_apfs_candidate"},
		{"Apple HFS", "48465300-0000-11aa-aa11-00306543ecac", "Apple HFS/HFS+", "apple_hfs_candidate"},
		{"Apple Boot", "426f6f74-0000-11aa-aa11-00306543ecac", "Apple Boot", "apple_boot_candidate"},
		{"unknown GPT", "11111111-2222-3333-4444-555555555555", "Unknown GPT partition type", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyPartitionType(PartitionTableEntry{TypeGUID: tt.guid})
			if got.Label != tt.label || got.RoleHint != tt.role || got.Evidence != "gpt_type_guid" {
				t.Fatalf("unexpected classification: %#v", got)
			}
		})
	}
}

func TestClassifyPartitionTypeMBR(t *testing.T) {
	tests := []struct {
		name        string
		code        uint8
		label, role string
	}{
		{"FAT32", 0x0C, "FAT32", "fat_data_candidate"},
		{"NTFS or exFAT", 0x07, "HPFS/NTFS/exFAT (MBR 0x07)", "microsoft_basic_data_candidate"},
		{"Windows recovery or OEM", 0x27, "Windows Recovery / OEM (MBR 0x27)", "windows_recovery_or_oem_candidate"},
		{"Linux swap or Solaris", 0x82, "Linux swap / Solaris (MBR 0x82)", "linux_swap_or_solaris_candidate"},
		{"Linux filesystem", 0x83, "Linux filesystem (MBR 0x83)", "linux_filesystem_candidate"},
		{"Linux LVM", 0x8E, "Linux LVM (MBR 0x8E)", "linux_lvm_candidate"},
		{"Apple HFS", 0xAF, "Apple HFS/HFS+ (MBR 0xAF)", "apple_hfs_candidate"},
		{"EFI", 0xEF, "EFI System Partition (MBR 0xEF)", "efi_system_partition_candidate"},
		{"unknown MBR", 0x99, "Unknown MBR partition type", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyPartitionType(PartitionTableEntry{MBRType: tt.code})
			if got.Label != tt.label || got.RoleHint != tt.role || got.Evidence != "mbr_type_code" {
				t.Fatalf("unexpected classification: %#v", got)
			}
		})
	}
}

func TestClassifyPartitionTypePrefersGPTAndRequiresTypeEvidence(t *testing.T) {
	got := ClassifyPartitionType(PartitionTableEntry{
		TypeGUID: "C12A7328-F81F-11D2-BA4B-00A0C93EC93B",
		MBRType:  0x83,
	})
	if got.RoleHint != "efi_system_partition_candidate" || got.Evidence != "gpt_type_guid" {
		t.Fatalf("GPT evidence was not preferred: %#v", got)
	}
	if empty := ClassifyPartitionType(PartitionTableEntry{}); empty != (PartitionTypeClassification{}) {
		t.Fatalf("classification without type evidence should be empty: %#v", empty)
	}
}

package diskinventory

import "strings"

// PartitionTypeClassification is a conservative label derived only from the
// partition type identifier. It does not prove an installed operating system,
// filesystem, active boot role, or dependency.
type PartitionTypeClassification struct {
	Label    string
	RoleHint string
	Evidence string
}

// ClassifyPartitionType maps known GPT type GUIDs and MBR type codes to
// descriptive candidate roles. GPT is preferred when both identifiers exist.
// Unknown identifiers remain unknown instead of being guessed.
func ClassifyPartitionType(entry PartitionTableEntry) PartitionTypeClassification {
	if guid := strings.ToLower(strings.TrimSpace(entry.TypeGUID)); guid != "" {
		classification := classifyGPTType(guid)
		classification.Evidence = "gpt_type_guid"
		return classification
	}
	if entry.MBRType != 0 {
		classification := classifyMBRType(entry.MBRType)
		classification.Evidence = "mbr_type_code"
		return classification
	}
	return PartitionTypeClassification{}
}

func applyPartitionTypeClassification(entry *PartitionTableEntry) {
	classification := ClassifyPartitionType(*entry)
	entry.TypeLabel = classification.Label
	entry.RoleHint = classification.RoleHint
	entry.RoleEvidence = classification.Evidence
}

func classifyGPTType(guid string) PartitionTypeClassification {
	switch guid {
	case "c12a7328-f81f-11d2-ba4b-00a0c93ec93b":
		return PartitionTypeClassification{Label: "EFI System Partition", RoleHint: "efi_system_partition_candidate"}
	case "e3c9e316-0b5c-4db8-817d-f92df00215ae":
		return PartitionTypeClassification{Label: "Microsoft Reserved Partition", RoleHint: "microsoft_reserved_candidate"}
	case "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7":
		return PartitionTypeClassification{Label: "Microsoft Basic Data", RoleHint: "microsoft_basic_data_candidate"}
	case "de94bba4-06d1-4d40-a16a-bfd50179d6ac":
		return PartitionTypeClassification{Label: "Windows Recovery", RoleHint: "windows_recovery_candidate"}
	case "0fc63daf-8483-4772-8e79-3d69d8477de4":
		return PartitionTypeClassification{Label: "Linux Filesystem Data", RoleHint: "linux_filesystem_candidate"}
	case "0657fd6d-a4ab-43c4-84e5-0933c84b4f4f":
		return PartitionTypeClassification{Label: "Linux Swap", RoleHint: "linux_swap_candidate"}
	case "e6d6d379-f507-44c2-a23c-238f2a3df928":
		return PartitionTypeClassification{Label: "Linux LVM", RoleHint: "linux_lvm_candidate"}
	case "7c3457ef-0000-11aa-aa11-00306543ecac":
		return PartitionTypeClassification{Label: "Apple APFS", RoleHint: "apple_apfs_candidate"}
	case "48465300-0000-11aa-aa11-00306543ecac":
		return PartitionTypeClassification{Label: "Apple HFS/HFS+", RoleHint: "apple_hfs_candidate"}
	case "426f6f74-0000-11aa-aa11-00306543ecac":
		return PartitionTypeClassification{Label: "Apple Boot", RoleHint: "apple_boot_candidate"}
	default:
		return PartitionTypeClassification{Label: "Unknown GPT partition type", RoleHint: "unknown"}
	}
}

func classifyMBRType(code uint8) PartitionTypeClassification {
	switch code {
	case 0x01:
		return PartitionTypeClassification{Label: "FAT12", RoleHint: "fat_data_candidate"}
	case 0x04, 0x06, 0x0E:
		return PartitionTypeClassification{Label: "FAT16", RoleHint: "fat_data_candidate"}
	case 0x0B, 0x0C:
		return PartitionTypeClassification{Label: "FAT32", RoleHint: "fat_data_candidate"}
	case 0x07:
		return PartitionTypeClassification{Label: "HPFS/NTFS/exFAT (MBR 0x07)", RoleHint: "microsoft_basic_data_candidate"}
	case 0x27:
		return PartitionTypeClassification{Label: "Windows Recovery / OEM (MBR 0x27)", RoleHint: "windows_recovery_or_oem_candidate"}
	case 0x82:
		return PartitionTypeClassification{Label: "Linux swap / Solaris (MBR 0x82)", RoleHint: "linux_swap_or_solaris_candidate"}
	case 0x83:
		return PartitionTypeClassification{Label: "Linux filesystem (MBR 0x83)", RoleHint: "linux_filesystem_candidate"}
	case 0x85, 0x05, 0x0F:
		return PartitionTypeClassification{Label: "Extended MBR partition container", RoleHint: "extended_partition_container"}
	case 0x8E:
		return PartitionTypeClassification{Label: "Linux LVM (MBR 0x8E)", RoleHint: "linux_lvm_candidate"}
	case 0xAF:
		return PartitionTypeClassification{Label: "Apple HFS/HFS+ (MBR 0xAF)", RoleHint: "apple_hfs_candidate"}
	case 0xEF:
		return PartitionTypeClassification{Label: "EFI System Partition (MBR 0xEF)", RoleHint: "efi_system_partition_candidate"}
	default:
		return PartitionTypeClassification{Label: "Unknown MBR partition type", RoleHint: "unknown"}
	}
}

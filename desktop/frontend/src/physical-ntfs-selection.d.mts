import type {
  PhysicalDiskPartitionInventory,
  PhysicalNTFSJournalSelection,
  PhysicalNTFSScanPreview,
} from "./types";

export function buildPhysicalNTFSJournalSelection(
  report: PhysicalDiskPartitionInventory | null,
  preview: PhysicalNTFSScanPreview | null,
): PhysicalNTFSJournalSelection | null;

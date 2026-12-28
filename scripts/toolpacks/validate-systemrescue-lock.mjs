import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const directory = dirname(fileURLToPath(import.meta.url));
const defaultPath = resolve(directory, "../../toolpacks/rescue-media/systemrescue-13.04.lock.json");
const sha256Pattern = /^[a-f0-9]{64}$/;
const commitPattern = /^[a-f0-9]{8,40}$/;
const requiredPins = {
  partitioning: ["gparted 1.8.1-2", "parted 3.8-1", "gptfdisk 1.0.10-2"],
  imaging: ["clonezilla 5.21.14-1", "partclone 0.3.56-1"],
  recovery: ["ddrescue 1.30-2", "testdisk 7.2-6"],
  storage: ["smartmontools 7.5-2", "nvme-cli 3.3-1"],
  memory: ["memtest86+ 9.10-1"],
  performance: ["stress-ng 0.22.03-1"]
};

export function validateSystemRescueLock(lock) {
  if (!lock || typeof lock !== "object" || Array.isArray(lock)) throw new Error("SystemRescue lock must be a JSON object");
  const errors = [];
  const requireThat = (condition, message) => { if (!condition) errors.push(message); };
  requireThat(lock.schemaVersion === "1.0.0", "schemaVersion must be 1.0.0");
  requireThat(lock.lockId === "soptraz.rescue-media.systemrescue.amd64", "lockId is not recognized");
  requireThat(lock.status === "candidate-pinned-not-yet-integrated", "SystemRescue must remain a candidate until release gates are closed");
  const upstream = lock.upstream || {};
  requireThat(upstream.project === "SystemRescue", "upstream project must be SystemRescue");
  requireThat(upstream.version === "13.04" && upstream.releaseDate === "2026-12-19", "release must be pinned to 13.04 from 2026-12-19");
  requireThat(upstream.architecture === "amd64", "release architecture must be explicit amd64");
  requireThat(upstream.source && upstream.source.sourceTag === "release1304", "source tag must be pinned to release1304");
  requireThat(upstream.source && commitPattern.test(upstream.source.sourceCommit || ""), "source commit must be pinned");
  const iso = upstream.iso || {};
  requireThat(iso.fileName === "systemrescue-13.04-amd64.iso", "ISO filename does not match the pinned release");
  requireThat(iso.url === "https://www.system-rescue.org/releases/13.04/systemrescue-13.04-amd64.iso", "ISO URL must be the exact official release URL");
  requireThat(Number.isSafeInteger(iso.sizeMiB) && iso.sizeMiB >= 1000 && iso.sizeMiB <= 2048, "ISO size must be bounded and pinned in MiB");
  requireThat(sha256Pattern.test(iso.sha256 || ""), "ISO must have a pinned SHA-256 digest");
  requireThat(iso.checksumUrl === "https://www.system-rescue.org/releases/13.04/system-rescue-13.04-amd64.iso.sha256", "checksum URL must be the official release checksum");
  requireThat(iso.signatureUrl === "https://www.system-rescue.org/releases/13.04/system-rescue-13.04-amd64.iso.asc", "signature URL must be the official release signature");
  requireThat(typeof iso.publicKeyUrl === "string" && iso.publicKeyUrl.startsWith("https://www.system-rescue.org/security/signing-keys/"), "public key must be pinned to the official project host");
  requireThat(iso.signatureVerification === "pending-primary-fingerprint-confirmation", "GPG signature must remain unverified until primary fingerprint confirmation");
  requireThat(upstream.source && String(upstream.source.license || "").includes("individual licenses"), "per-package license audit must be explicit");
  const pins = lock.selectedPackagePins || {};
  for (const [category, expected] of Object.entries(requiredPins)) {
    const actual = pins[category];
    requireThat(Array.isArray(actual), "selected package category missing: " + category);
    for (const value of expected) requireThat(Array.isArray(actual) && actual.includes(value), "missing pinned package: " + value);
  }
  requireThat(lock.sourceInventoryStatus === "full-upstream-package-list-and-source-recipe-snapshot-pending", "full upstream package inventory must remain marked pending");
  requireThat(lock.licenseAuditStatus === "per-package-license-notice-and-source-bundle-audit-pending", "per-package license audit must remain marked pending");
  const integration = lock.integration || {};
  requireThat(integration.soptrazRuntimeBundled === false, "SOPTRAZ runtime must not be claimed bundled before image integration");
  requireThat(integration.soptrazMenuBundled === false, "SOPTRAZ menu must not be claimed bundled before image integration");
  requireThat(integration.autoUpdatesEnabled === false, "automatic updates must remain disabled");
  requireThat(integration.packageManagerAtTechnicianRuntime === false, "runtime package manager must remain disabled");
  requireThat(integration.networkDefault === "disabled", "network must default to disabled");
  requireThat(integration.toolExecutionRequiresSoptrazWrapper === true, "external tools must be wrapped by SOPTRAZ");
  for (const field of ["sourceAndLicenseAudit", "sbom", "hardwareLab", "secureBootMatrix"]) requireThat(integration[field] === "pending", field + " must remain pending");
  if (errors.length) throw new Error("Invalid SystemRescue media lock (" + errors.length + " error(s)):\n- " + errors.join("\n- "));
  return { valid: true, lockId: lock.lockId, status: lock.status };
}

export async function validateSystemRescueLockFile(path = defaultPath) {
  const raw = await readFile(path, "utf8");
  let lock;
  try { lock = JSON.parse(raw); } catch (error) { throw new Error("Cannot parse SystemRescue media lock: " + error.message); }
  return { ...validateSystemRescueLock(lock), path };
}

async function main() {
  const path = process.argv[2] ? resolve(process.argv[2]) : defaultPath;
  const result = await validateSystemRescueLockFile(path);
  console.log("SystemRescue media lock valid: " + result.lockId + " [" + result.status + "] (" + result.path + ")");
}
if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}

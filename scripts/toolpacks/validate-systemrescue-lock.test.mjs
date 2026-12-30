import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { validateSystemRescueLock } from "./validate-systemrescue-lock.mjs";

const directory = dirname(fileURLToPath(import.meta.url));
const lockPath = resolve(directory, "../../toolpacks/rescue-media/systemrescue-13.04.lock.json");
const source = JSON.parse(await readFile(lockPath, "utf8"));

test("accepts the pinned SystemRescue 13.04 candidate lock", () => {
  assert.deepEqual(validateSystemRescueLock(source), {
    valid: true,
    lockId: "soptraz.rescue-media.systemrescue.amd64",
    status: "candidate-pinned-not-yet-integrated"
  });
});
test("rejects a floating release or a changed official ISO URL", () => {
  const floating = structuredClone(source); floating.upstream.version = "latest";
  assert.throws(() => validateSystemRescueLock(floating), /release must be pinned/);
  const wrongURL = structuredClone(source); wrongURL.upstream.iso.url = "https://mirror.example/systemrescue.iso";
  assert.throws(() => validateSystemRescueLock(wrongURL), /exact official release URL/);
});
test("rejects changed ISO hashes and unverified signature promotion", () => {
  const badHash = structuredClone(source); badHash.upstream.iso.sha256 = "bad";
  assert.throws(() => validateSystemRescueLock(badHash), /pinned SHA-256/);
  const premature = structuredClone(source); premature.upstream.iso.signatureVerification = "verified";
  assert.throws(() => validateSystemRescueLock(premature), /must remain unverified/);
});
test("rejects missing motor version pins and incomplete package/license audits", () => {
  const missingTool = structuredClone(source); missingTool.selectedPackagePins.imaging = [];
  assert.throws(() => validateSystemRescueLock(missingTool), /clonezilla/);
  const falseInventory = structuredClone(source); falseInventory.sourceInventoryStatus = "complete";
  assert.throws(() => validateSystemRescueLock(falseInventory), /full upstream package inventory/);
  const falseLicense = structuredClone(source); falseLicense.licenseAuditStatus = "complete";
  assert.throws(() => validateSystemRescueLock(falseLicense), /per-package license audit/);
});
test("rejects runtime updates, network defaults and unwrapped execution", () => {
  const updated = structuredClone(source); updated.integration.autoUpdatesEnabled = true;
  assert.throws(() => validateSystemRescueLock(updated), /automatic updates/);
  const online = structuredClone(source); online.integration.networkDefault = "enabled";
  assert.throws(() => validateSystemRescueLock(online), /network must default/);
  const raw = structuredClone(source); raw.integration.toolExecutionRequiresSoptrazWrapper = false;
  assert.throws(() => validateSystemRescueLock(raw), /wrapped by SOPTRAZ/);
});

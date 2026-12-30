import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { validateOfflineRuntimePolicy } from "./validate-offline-runtime-policy.mjs";

const directory = dirname(fileURLToPath(import.meta.url));
const policyPath = resolve(directory, "../../toolpacks/field-v0.1/runtime-policy.json");
const source = JSON.parse(await readFile(policyPath, "utf8"));

test("accepts repository offline-first runtime policy", () => {
  assert.deepEqual(validateOfflineRuntimePolicy(source), { valid: true, policyId: "soptraz.offline-runtime" });
});
test("rejects mandatory network, remote API, downloads and automatic updates", () => {
  for (const field of ["networkRequired", "remoteApiRequired", "runtimeDownloadsEnabled", "automaticUpdatesEnabled"]) {
    const mutated = structuredClone(source); mutated.runtime[field] = true;
    assert.throws(() => validateOfflineRuntimePolicy(mutated), new RegExp(field));
  }
});
test("rejects runtime acquisition, package managers, submodules and floating refs", () => {
  for (const field of ["mayAcquireUpstreamAssets", "mayUseRuntimePackageManager", "mayUseGitSubmodules", "mayFollowFloatingTags", "mayFetchUpstreamMetadataAtRuntime", "mayExecuteUnverifiedExternalTools"]) {
    const mutated = structuredClone(source); mutated.technicianMachine[field] = true;
    assert.throws(() => validateOfflineRuntimePolicy(mutated), new RegExp(field));
  }
});
test("keeps SystemRescue candidate unpromoted until trust and license gates pass", () => {
  const promoted = structuredClone(source); promoted.media.linux.status = "integrated";
  assert.throws(() => validateOfflineRuntimePolicy(promoted), /remain a candidate/);
  const badDigest = structuredClone(source); badDigest.media.linux.upstreamISOSHA256 = "bad";
  assert.throws(() => validateOfflineRuntimePolicy(badDigest), /pinned SHA-256/);
});
test("keeps TUF and WinPE safety gates closed", () => {
  const noTUF = structuredClone(source); noTUF.integration.importedToolPacksRequireTUFLastKnownGood = false;
  assert.throws(() => validateOfflineRuntimePolicy(noTUF), /importedToolPacksRequireTUFLastKnownGood/);
  const stress = structuredClone(source); stress.media.windows.hardwareStressValidationAllowed = true;
  assert.throws(() => validateOfflineRuntimePolicy(stress), /hardware stress validation/);
  const noIssue = structuredClone(source); noIssue.gates.closeIssue121BeforeImportedToolPackExecution = false;
  assert.throws(() => validateOfflineRuntimePolicy(noIssue), /Issue #121/);
});

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { validateUpstreamLock } from "./validate-upstream-lock.mjs";

const directory = dirname(fileURLToPath(import.meta.url));
const lockPath = resolve(directory, "../../toolpacks/field-v0.1/upstream-lock.json");
const originalLock = JSON.parse(await readFile(lockPath, "utf8"));
const copyLock = () => {
  const lock = structuredClone(originalLock);
  lock.policy.allowedRedirectHosts = ["release-assets.githubusercontent.com"];
  lock.policy.maxRedirects = 5;
  lock.policy.maxDownloadBytes = 268435456;
  lock.policy.maxTotalDownloadBytes = 1073741824;
  lock.policy.downloadTimeoutMs = 120000;
  return lock;
};

test("accepts the pinned osquery and smartmontools upstream lock", () => {
  assert.deepEqual(validateUpstreamLock(originalLock), { valid: true, toolCount: 2 });
});

test("rejects malformed SHA-256 values", () => {
  const lock = copyLock();
  lock.tools[0].assets[0].sha256 = "not-a-digest";
  assert.throws(() => validateUpstreamLock(lock), /sha256 has an invalid format/);
});

test("rejects HTTP and unapproved upstream hosts", () => {
  const httpLock = copyLock();
  httpLock.tools[0].assets[0].url = httpLock.tools[0].assets[0].url.replace("https://", "http://");
  assert.throws(() => validateUpstreamLock(httpLock), /must be HTTPS/);

  const hostLock = copyLock();
  hostLock.tools[0].assets[0].url = hostLock.tools[0].assets[0].url.replace("github.com", "downloads.example.invalid");
  assert.throws(() => validateUpstreamLock(hostLock), /allowlisted origin/);
});

test("rejects credential-bearing, query-bearing and fragment-bearing URLs", () => {
  for (const suffix of ["?token=secret", "#fragment"]) {
    const lock = copyLock();
    lock.tools[0].assets[0].url += suffix;
    assert.throws(() => validateUpstreamLock(lock), /query-free, fragment-free/);
  }
  const credentialLock = copyLock();
  credentialLock.tools[0].assets[0].url = credentialLock.tools[0].assets[0].url.replace(
    "https://github.com/",
    "https://user:password@github.com/"
  );
  assert.throws(() => validateUpstreamLock(credentialLock), /credential-free/);
});

test("rejects asset names that do not match the locked URL", () => {
  const lock = copyLock();
  lock.tools[0].assets[0].fileName = "different.zip";
  assert.throws(() => validateUpstreamLock(lock), /must match the final URL path component/);
});

test("rejects duplicate tool and asset identifiers", () => {
  const duplicateTool = copyLock();
  duplicateTool.tools[1].toolId = duplicateTool.tools[0].toolId;
  assert.throws(() => validateUpstreamLock(duplicateTool), /toolId is duplicated/);

  const duplicateAsset = copyLock();
  duplicateAsset.tools[0].assets[1].assetId = duplicateAsset.tools[0].assets[0].assetId;
  assert.throws(() => validateUpstreamLock(duplicateAsset), /assetId is duplicated/);
});

test("rejects floating or changed release references", () => {
  const lock = copyLock();
  lock.tools[0].upstreamVersion = "latest";
  lock.tools[0].upstreamTag = "latest";
  lock.tools[0].upstreamReleaseUrl = "https://github.com/osquery/osquery/releases/tag/latest";
  assert.throws(() => validateUpstreamLock(lock), /osquery must be pinned to the audited 5.24.1 release/);
});

test("requires osquery assets for exactly the declared published platform targets", () => {
  const lock = copyLock();
  lock.tools[0].assets = lock.tools[0].assets.filter(asset => asset.os !== "linux");
  assert.throws(() => validateUpstreamLock(lock), /missing its pinned upstream asset for linux\/amd64/);
});

test("requires a signed smartmontools source and its pinned key fingerprint", () => {
  const missingSignature = copyLock();
  missingSignature.tools[1].assets = missingSignature.tools[1].assets.filter(asset => asset.kind !== "openpgp-signature");
  assert.throws(() => validateUpstreamLock(missingSignature), /requires an OpenPGP signature asset/);

  const missingKey = copyLock();
  missingKey.tools[1].assets = missingKey.tools[1].assets.filter(asset => asset.kind !== "openpgp-public-key");
  assert.throws(() => validateUpstreamLock(missingKey), /requires a pinned OpenPGP public key asset/);

  const badKeyDigest = copyLock();
  badKeyDigest.tools[1].sourceVerification.publicKeySha256 = "not-a-digest";
  assert.throws(() => validateUpstreamLock(badKeyDigest), /publicKeySha256 has an invalid format/);

  const mismatchedKey = copyLock();
  mismatchedKey.tools[1].sourceVerification.publicKeySha256 = "0".repeat(64);
  assert.throws(() => validateUpstreamLock(mismatchedKey), /public key digest must match/);

  const badFingerprint = copyLock();
  badFingerprint.tools[1].sourceVerification.publicKeyFingerprint = "1234";
  assert.throws(() => validateUpstreamLock(badFingerprint), /publicKeyFingerprint has an invalid format/);

  const digestMismatch = copyLock();
  digestMismatch.tools[1].sourceVerification.signatureSha256 = "0".repeat(64);
  assert.throws(() => validateUpstreamLock(digestMismatch), /signature digest must match/);
});

test("refuses to bundle smartd or other background components", () => {
  const lock = copyLock();
  lock.tools[1].componentsIncluded.push("smartd");
  assert.throws(() => validateUpstreamLock(lock), /may include only smartctl/);
  const serviceLock = copyLock();
  serviceLock.tools[1].residentService = true;
  assert.throws(() => validateUpstreamLock(serviceLock), /residentService must be false/);
});

test("requires every smartmontools OS/architecture build target to be declared", () => {
  const lock = copyLock();
  lock.tools[1].buildTargets.pop();
  assert.throws(() => validateUpstreamLock(lock), /must declare all six/);
});

test("rejects a published platform being mislabeled as unavailable", () => {
  const lock = copyLock();
  lock.tools[0].supportedTargets.find(target => target.os === "darwin" && target.architecture === "arm64").status = "not-published";
  assert.throws(() => validateUpstreamLock(lock), /darwin\/arm64 must have status upstream-asset-pinned/);
});

test("rejects an unpinned or missing smartmontools build architecture", () => {
  const lock = copyLock();
  lock.tools[1].buildTargets[0].architecture = "386";
  assert.throws(() => validateUpstreamLock(lock), /invalid build target/);
});

test("rejects a signature that points at another source or a different key", () => {
  const lock = copyLock();
  lock.tools[1].sourceVerification.signatureUrl = "https://downloads.sourceforge.net/project/other/file.asc";
  assert.throws(() => validateUpstreamLock(lock), /signature URL and file name must match/);

  const keyLock = copyLock();
  keyLock.tools[1].sourceVerification.publicKeyFingerprint = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF";
  assert.throws(() => validateUpstreamLock(keyLock), /signing key fingerprint/);
});

test("pins the upstream repository identity and smartmontools source path", () => {
  const osqueryLock = copyLock();
  osqueryLock.tools[0].upstreamRepository = "https://github.com/attacker/osquery";
  assert.throws(() => validateUpstreamLock(osqueryLock), /official GitHub project/);

  const sourceLock = copyLock();
  sourceLock.tools[1].assets[0].url = "https://downloads.sourceforge.net/project/other/7.5/smartmontools-7.5.tar.gz";
  assert.throws(() => validateUpstreamLock(sourceLock), /pinned official 7.5 SourceForge path/);
});

test("rejects a syntactically valid but different OpenPGP key fingerprint", () => {
  const lock = copyLock();
  lock.tools[1].sourceVerification.publicKeyFingerprint = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF";
  assert.throws(() => validateUpstreamLock(lock), /signing key fingerprint does not match/);
});


test("requires a narrow redirect host allowlist and bounded acquisition limits", () => {
  const valid = copyLock();
  assert.doesNotThrow(() => validateUpstreamLock(valid));
  const broadRedirect = copyLock();
  broadRedirect.policy.allowedRedirectHosts = ["release-assets.githubusercontent.com", "attacker.example"];
  assert.throws(() => validateUpstreamLock(broadRedirect), /unapproved redirect host/);
  for (const [field, value] of [["maxRedirects", 6], ["maxDownloadBytes", 0], ["maxTotalDownloadBytes", Number.MAX_SAFE_INTEGER], ["downloadTimeoutMs", 999]]) {
    const lock = copyLock();
    lock.policy[field] = value;
    assert.throws(() => validateUpstreamLock(lock), new RegExp(field));
  }
});

import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const scriptDirectory = dirname(fileURLToPath(import.meta.url));
const defaultLockPath = resolve(scriptDirectory, "../../toolpacks/field-v0.1/upstream-lock.json");
const sha256Pattern = /^[a-f0-9]{64}$/;
const fingerprintPattern = /^[A-Fa-f0-9]{40}$/;
const supportedOperatingSystems = new Set(["windows", "darwin", "linux"]);
const supportedArchitectures = new Set(["amd64", "arm64"]);

function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function requireString(value, label, errors, pattern = null) {
  if (typeof value !== "string" || value.trim() === "") {
    errors.push(`${label} must be a non-empty string`);
    return false;
  }
  if (pattern && !pattern.test(value)) {
    errors.push(`${label} has an invalid format`);
    return false;
  }
  return true;
}

function requireHttpsUrl(value, label, allowedHosts, errors) {
  if (!requireString(value, label, errors)) return null;
  let url;
  try {
    url = new URL(value);
  } catch {
    errors.push(`${label} is not a valid URL`);
    return null;
  }
  if (url.protocol !== "https:" || url.username || url.password || url.port ||
      url.search || url.hash || !allowedHosts.has(url.hostname.toLowerCase())) {
    errors.push(`${label} must be HTTPS, credential-free, query-free, fragment-free, and hosted by an allowlisted origin`);
    return null;
  }
  return url;
}

function platformKey(os, architecture) {
  return `${os}/${architecture}`;
}

export function validateUpstreamLock(lock) {
  const errors = [];
  if (!isRecord(lock)) throw new Error("upstream lock must be a JSON object");

  if (lock.schemaVersion !== "1.0.0") errors.push("schemaVersion must be 1.0.0");
  if (lock.lockId !== "soptraz.field.upstream-lock") errors.push("lockId is not recognized");
  if (!Number.isFinite(Date.parse(lock.createdAt || ""))) errors.push("createdAt must be an ISO date-time");

  const policy = lock.policy;
  if (!isRecord(policy)) {
    errors.push("policy must be an object");
  } else {
    if (policy.noLatestAliases !== true) errors.push("noLatestAliases must be true");
    if (policy.requireHttps !== true) errors.push("requireHttps must be true");
    if (policy.redirects !== "manual-https-allowlist-with-rehash") {
      errors.push("redirects must require manual HTTPS allowlisting and final SHA-256 verification");
    }
    if (policy.noRuntimeDownloadOnTechnicianMachine !== true) {
      errors.push("runtime downloads on technician machines must remain disabled");
    }
    if (policy.executionEnabled !== false) errors.push("external execution must remain disabled in this upstream lock");
  }

  const allowedHosts = new Set(Array.isArray(policy?.allowHosts) ? policy.allowHosts : []);
  if (!allowedHosts.has("github.com") || !allowedHosts.has("raw.githubusercontent.com") || !allowedHosts.has("downloads.sourceforge.net")) {
    errors.push("allowHosts must include the official GitHub, raw GitHub and SourceForge download hosts");
  }
  const redirectHosts = new Set(Array.isArray(policy?.allowedRedirectHosts) ? policy.allowedRedirectHosts : []);
  if (!redirectHosts.has("release-assets.githubusercontent.com")) {
    errors.push("allowedRedirectHosts must explicitly include the official GitHub release asset host");
  }
  if ([...redirectHosts].some(host => host !== "release-assets.githubusercontent.com")) {
    errors.push("allowedRedirectHosts contains an unapproved redirect host");
  }
  if (!Number.isSafeInteger(policy?.maxRedirects) || policy.maxRedirects < 0 || policy.maxRedirects > 5) {
    errors.push("maxRedirects must be an integer between 0 and 5");
  }
  if (!Number.isSafeInteger(policy?.maxDownloadBytes) || policy.maxDownloadBytes < 1 || policy.maxDownloadBytes > 536870912) {
    errors.push("maxDownloadBytes must be between 1 byte and 512 MiB");
  }
  if (!Number.isSafeInteger(policy?.maxTotalDownloadBytes) || policy.maxTotalDownloadBytes < 1 || policy.maxTotalDownloadBytes > 2147483648) {
    errors.push("maxTotalDownloadBytes must be between 1 byte and 2 GiB");
  }
  if (!Number.isSafeInteger(policy?.downloadTimeoutMs) || policy.downloadTimeoutMs < 1000 || policy.downloadTimeoutMs > 300000) {
    errors.push("downloadTimeoutMs must be between 1000 and 300000");
  }

  const redirectSuffixes = new Set(Array.isArray(policy?.allowedRedirectHostSuffixes)
    ? policy.allowedRedirectHostSuffixes
    : []);
  if (!redirectSuffixes.has(".dl.sourceforge.net")) {
    errors.push("SourceForge HTTPS mirror suffix must be explicitly allowlisted for controlled redirects");
  }
  if ([...allowedHosts].some(host => !["github.com", "raw.githubusercontent.com", "downloads.sourceforge.net"].includes(host))) {
    errors.push("allowHosts contains an origin outside the initial upstream allowlist");
  }
  if ([...redirectSuffixes].some(suffix => suffix !== ".dl.sourceforge.net")) {
    errors.push("allowedRedirectHostSuffixes contains an unapproved redirect suffix");
  }

  if (!Array.isArray(lock.tools) || lock.tools.length < 2 || lock.tools.length > 16) {
    errors.push("tools must contain between 2 and 16 entries");
  }

  const toolIds = new Set();
  const knownTools = new Map();
  for (const [toolIndex, tool] of (Array.isArray(lock.tools) ? lock.tools : []).entries()) {
    const label = `tools[${toolIndex}]`;
    if (!isRecord(tool)) {
      errors.push(`${label} must be an object`);
      continue;
    }
    requireString(tool.toolId, `${label}.toolId`, errors, /^soptraz\.[a-z0-9]+(?:[.-][a-z0-9]+)*$/);
    if (toolIds.has(tool.toolId)) errors.push(`${label}.toolId is duplicated: ${tool.toolId}`);
    toolIds.add(tool.toolId);
    knownTools.set(tool.toolId, tool);

    for (const field of ["upstreamName", "upstreamVersion", "upstreamTag"]) {
      requireString(tool[field], `${label}.${field}`, errors);
    }
    const repositoryUrl = requireHttpsUrl(tool.upstreamRepository, `${label}.upstreamRepository`, allowedHosts, errors);
    const releaseUrl = requireHttpsUrl(tool.upstreamReleaseUrl, `${label}.upstreamReleaseUrl`, allowedHosts, errors);
    if (!repositoryUrl || !releaseUrl) continue;
    if (tool.toolId === "soptraz.osquery" &&
        (repositoryUrl.pathname !== "/osquery/osquery" || repositoryUrl.hostname !== "github.com")) {
      errors.push("osquery upstream repository must be the official GitHub project");
    }
    if (tool.toolId === "soptraz.smartmontools" &&
        (repositoryUrl.pathname !== "/smartmontools/smartmontools" || repositoryUrl.hostname !== "github.com")) {
      errors.push("smartmontools upstream repository must be the official GitHub project");
    }
    if (tool.networkAccess !== "none") errors.push(`${label}.networkAccess must be none`);
    if (tool.residentService !== false) errors.push(`${label}.residentService must be false`);
    if (!Array.isArray(tool.assets) || tool.assets.length < 1 || tool.assets.length > 64) {
      errors.push(`${label}.assets must contain between 1 and 64 entries`);
      continue;
    }

    const assetIds = new Set();
    const filenames = new Set();
    const assetKinds = new Map();
    const platformAssets = new Set();
    for (const [assetIndex, asset] of tool.assets.entries()) {
      const assetLabel = `${label}.assets[${assetIndex}]`;
      if (!isRecord(asset)) {
        errors.push(`${assetLabel} must be an object`);
        continue;
      }
      requireString(asset.assetId, `${assetLabel}.assetId`, errors, /^[a-z0-9]+(?:[.-][a-z0-9]+)*$/);
      requireString(asset.fileName, `${assetLabel}.fileName`, errors, /^[A-Za-z0-9][A-Za-z0-9._+-]{0,159}$/);
      requireString(asset.sha256, `${assetLabel}.sha256`, errors, sha256Pattern);
      if (assetIds.has(asset.assetId)) errors.push(`${assetLabel}.assetId is duplicated`);
      if (filenames.has(asset.fileName)) errors.push(`${assetLabel}.fileName is duplicated`);
      assetIds.add(asset.assetId);
      filenames.add(asset.fileName);
      assetKinds.set(asset.kind, asset);

      const assetUrl = requireHttpsUrl(asset.url, `${assetLabel}.url`, allowedHosts, errors);
      if (assetUrl && assetUrl.pathname.split("/").at(-1) !== asset.fileName) {
        errors.push(`${assetLabel}.fileName must match the final URL path component`);
      }
      if (!["binary-archive", "signed-source-archive", "openpgp-signature", "openpgp-public-key"].includes(asset.kind)) {
        errors.push(`${assetLabel}.kind is not an approved upstream asset kind`);
      }
      if (asset.os === "source" || asset.architecture === "source") {
        if (asset.os !== "source" || asset.architecture !== "source") {
          errors.push(`${assetLabel} must mark both source OS and architecture together`);
        }
      } else {
        if (!supportedOperatingSystems.has(asset.os) || !supportedArchitectures.has(asset.architecture)) {
          errors.push(`${assetLabel} has an unsupported OS/architecture pair`);
        } else {
          platformAssets.add(platformKey(asset.os, asset.architecture));
        }
      }
      if (asset.kind === "binary-archive" && (!supportedOperatingSystems.has(asset.os) || !supportedArchitectures.has(asset.architecture))) {
        errors.push(`${assetLabel} binary archive requires an explicit supported OS and architecture`);
      }
    }

    if (tool.toolId === "soptraz.osquery") {
      if (tool.upstreamVersion !== "5.24.1" || tool.upstreamTag !== "5.24.1" ||
          !releaseUrl.pathname.endsWith("/releases/tag/5.24.1")) {
        errors.push("osquery must be pinned to the audited 5.24.1 release");
      }
      if (tool.license?.selectedOption !== "Apache-2.0") errors.push("osquery must explicitly select its Apache-2.0 license option");
      if (!/^[0-9a-f]{7,40}$/.test(tool.upstreamCommit || "")) errors.push("osquery must pin its source commit");
      const targetStates = new Map();
      for (const target of Array.isArray(tool.supportedTargets) ? tool.supportedTargets : []) {
        const pair = platformKey(target.os, target.architecture);
        if (targetStates.has(pair)) errors.push(`osquery supported target is duplicated: ${pair}`);
        targetStates.set(pair, target.status);
      }
      const expectedTargetStates = new Map([
        ["windows/amd64", "upstream-asset-pinned"],
        ["windows/arm64", "upstream-asset-pinned"],
        ["linux/amd64", "upstream-asset-pinned"],
        ["linux/arm64", "upstream-asset-pinned"],
        ["darwin/arm64", "upstream-asset-pinned"],
        ["darwin/amd64", "not-published"]
      ]);
      if (targetStates.size !== expectedTargetStates.size) {
        errors.push("osquery must explicitly declare the five pinned assets and the unpublished macOS x64 target");
      }
      for (const [pair, expectedStatus] of expectedTargetStates) {
        if (targetStates.get(pair) !== expectedStatus) {
          errors.push(`osquery target ${pair} must have status ${expectedStatus}`);
        }
        if (expectedStatus === "upstream-asset-pinned" && !platformAssets.has(pair)) {
          errors.push(`osquery is missing its pinned upstream asset for ${pair}`);
        }
        if (expectedStatus === "not-published" && platformAssets.has(pair)) {
          errors.push(`osquery marks ${pair} as unpublished but includes a binary asset`);
        }
      }
      if (tool.residentService !== false || tool.extensionsEnabled !== false || tool.userDefinedQueries !== false) {
        errors.push("osquery must remain standalone with daemon, extensions and user-defined queries disabled");
      }
      const missingAssets = tool.assets.filter(asset => asset.kind === "binary-archive" &&
        (!asset.url?.startsWith("https://github.com/osquery/osquery/releases/download/5.24.1/")));
      if (missingAssets.length > 0) errors.push("osquery binary assets must come from the exact official 5.24.1 GitHub release");
    }

    if (tool.toolId === "soptraz.smartmontools") {
      if (tool.upstreamVersion !== "7.5" || tool.upstreamTag !== "RELEASE_7_5" ||
          !releaseUrl.pathname.endsWith("/releases/tag/RELEASE_7_5")) {
        errors.push("smartmontools must be pinned to the audited RELEASE_7_5 source");
      }
      if (tool.license?.expression !== "GPL-2.0-or-later" ||
          tool.license?.correspondingSourceRequired !== true) {
        errors.push("smartmontools must preserve GPL-2.0-or-later and corresponding source");
      }
      if (tool.sourceCommit !== "f276b24") errors.push("smartmontools must pin the RELEASE_7_5 source commit prefix");
      if (tool.componentsIncluded?.length !== 1 || tool.componentsIncluded[0] !== "smartctl") {
        errors.push("the initial smartmontools package may include only smartctl");
      }
      if (!Array.isArray(tool.componentsExcluded) ||
          !["smartd", "update-smart-drivedb"].every(name => tool.componentsExcluded.includes(name))) {
        errors.push("smartmontools must explicitly exclude smartd and update-smart-drivedb");
      }
      const sourceAsset = assetKinds.get("signed-source-archive");
      const signatureAsset = assetKinds.get("openpgp-signature");
      const publicKeyAsset = assetKinds.get("openpgp-public-key");
      const verification = tool.sourceVerification;
      if (!sourceAsset || sourceAsset.os !== "source" || sourceAsset.architecture !== "source") {
        errors.push("smartmontools requires a source archive asset");
      }
      if (sourceAsset?.url !== "https://downloads.sourceforge.net/project/smartmontools/smartmontools/7.5/smartmontools-7.5.tar.gz") {
        errors.push("smartmontools source must use the pinned official 7.5 SourceForge path");
      }
      if (!signatureAsset || signatureAsset.os !== "source" || signatureAsset.architecture !== "source") {
        errors.push("smartmontools requires an OpenPGP signature asset");
      }
      if (!publicKeyAsset || publicKeyAsset.os !== "source" || publicKeyAsset.architecture !== "source") {
        errors.push("smartmontools requires a pinned OpenPGP public key asset");
      }
      if (signatureAsset?.url !== "https://downloads.sourceforge.net/project/smartmontools/smartmontools/7.5/smartmontools-7.5.tar.gz.asc") {
        errors.push("smartmontools signature must use the pinned official 7.5 SourceForge path");
      }
      if (!isRecord(verification) || verification.signatureFormat !== "OpenPGP") {
        errors.push("smartmontools requires OpenPGP source verification");
      } else {
        requireString(verification.publicKeyFingerprint, `${label}.sourceVerification.publicKeyFingerprint`, errors, fingerprintPattern);
        if (verification.publicKeyFingerprint !== "0C9577FD2C4CFCB4B9A599640A30812EFF3AEFF5") {
          errors.push("smartmontools signing key fingerprint does not match the audited upstream release key");
        }
        if (verification.signatureSha256 !== signatureAsset?.sha256) {
          errors.push("smartmontools signature digest must match the locked signature asset");
        }
        if (verification.signatureUrl !== signatureAsset?.url ||
            verification.signatureFileName !== signatureAsset?.fileName) {
          errors.push("smartmontools signature URL and file name must match the locked signature asset");
        }
        const keyUrl = requireHttpsUrl(verification.publicKeyUrl, `${label}.sourceVerification.publicKeyUrl`, allowedHosts, errors);
        if (keyUrl && (keyUrl.hostname !== "raw.githubusercontent.com" || keyUrl.pathname !== "/smartmontools/smartmontools/main/doc/old/SmartmontoolsSigningKey_2021.txt")) {
          errors.push("smartmontools signing key must come from the pinned upstream key document");
        }
        requireString(verification.publicKeyFileName, `${label}.sourceVerification.publicKeyFileName`, errors);
        requireString(verification.publicKeySha256, `${label}.sourceVerification.publicKeySha256`, errors, sha256Pattern);
        if (publicKeyAsset?.url !== verification.publicKeyUrl ||
            publicKeyAsset?.fileName !== verification.publicKeyFileName) {
          errors.push("smartmontools public key URL and file name must match the pinned public key asset");
        }
        if (publicKeyAsset?.sha256 !== verification.publicKeySha256) {
          errors.push("smartmontools public key digest must match the pinned public key asset");
        }
      }
      const buildTargets = tool.buildTargets;
      if (!Array.isArray(buildTargets) || buildTargets.length !== 6) {
        errors.push("smartmontools must declare all six Windows/macOS/Linux x64/ARM64 build targets");
      } else {
        const targetKeys = new Set();
        const expectedBuildTargets = new Set([
          "windows/amd64", "windows/arm64",
          "linux/amd64", "linux/arm64",
          "darwin/amd64", "darwin/arm64"
        ]);
        for (const target of buildTargets) {
          const key = platformKey(target.os, target.architecture);
          if (!supportedOperatingSystems.has(target.os) || !supportedArchitectures.has(target.architecture)) {
            errors.push(`smartmontools has an invalid build target: ${key}`);
          }
          if (targetKeys.has(key)) errors.push(`smartmontools build target is duplicated: ${key}`);
          targetKeys.add(key);
          if (!["planned", "built", "tested", "verified"].includes(target.status)) {
            errors.push(`smartmontools has an invalid build target status for ${key}`);
          }
        }
        for (const key of expectedBuildTargets) {
          if (!targetKeys.has(key)) errors.push(`smartmontools build target is missing: ${key}`);
        }
      }
    }
  }

  if (!knownTools.has("soptraz.osquery") || !knownTools.has("soptraz.smartmontools")) {
    errors.push("the initial Field upstream lock must include osquery and smartmontools");
  }

  if (errors.length > 0) {
    throw new Error(`Invalid Field upstream lock ( ${errors.length} error(s) ):\n- ${errors.join("\n- ")}`);
  }
  return { valid: true, toolCount: lock.tools.length };
}

export async function validateUpstreamLockFile(lockPath = defaultLockPath) {
  const raw = await readFile(lockPath, "utf8");
  let lock;
  try {
    lock = JSON.parse(raw);
  } catch (error) {
    throw new Error(`Cannot parse upstream lock JSON: ${error.message}`);
  }
  const result = validateUpstreamLock(lock);
  return { ...result, path: lockPath };
}

async function main() {
  const result = await validateUpstreamLockFile(process.argv[2] ? resolve(process.argv[2]) : defaultLockPath);
  console.log(`Field upstream lock valid: ${result.toolCount} tools (${result.path})`);
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}

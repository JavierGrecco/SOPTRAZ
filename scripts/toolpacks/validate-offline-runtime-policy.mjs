import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const directory = dirname(fileURLToPath(import.meta.url));
const defaultPath = resolve(directory, "../../toolpacks/field-v0.1/runtime-policy.json");
const requireThat = (condition, message, errors) => { if (!condition) errors.push(message); };

export function validateOfflineRuntimePolicy(policy) {
  if (!policy || typeof policy !== "object" || Array.isArray(policy)) {
    throw new Error("offline runtime policy must be a JSON object");
  }
  const errors = [];
  requireThat(policy.schemaVersion === "1.0.0", "schemaVersion must be 1.0.0", errors);
  requireThat(policy.policyId === "soptraz.offline-runtime", "policyId is not recognized", errors);
  const runtime = policy.runtime || {};
  for (const field of ["networkRequired", "telemetryEnabled", "automaticUpdatesEnabled", "runtimeDownloadsEnabled", "remoteApiRequired", "remoteLicenseValidationRequired", "backgroundServicesRequired", "cloudAIRequired"]) {
    requireThat(runtime[field] === false, "runtime." + field + " must remain false", errors);
  }
  requireThat(runtime.outboundNetworkDefault === "disabled", "outbound network must default to disabled", errors);
  requireThat(runtime.localReportsEnabled === true, "local reports must remain enabled", errors);
  requireThat(runtime.browserAndNetworkToolsRequireExplicitTechnicianAction === true, "browser and network tools require explicit technician action", errors);
  const technician = policy.technicianMachine || {};
  for (const field of ["mayAcquireUpstreamAssets", "mayUseRuntimePackageManager", "mayUseGitSubmodules", "mayFollowFloatingTags", "mayFetchUpstreamMetadataAtRuntime", "mayExecuteUnverifiedExternalTools"]) {
    requireThat(technician[field] === false, "technicianMachine." + field + " must remain false", errors);
  }
  requireThat(technician.allRequiredAssetsPreloadedOnMediaOrInstalledLocally === true, "all required runtime assets must be local", errors);
  const build = policy.buildStation || {};
  for (const field of ["upstreamAcquisitionAllowed", "requireExactVersionAndCommit", "requireSha256", "requireUpstreamSignatureWherePublished", "requireLicenseAndNoticeReview", "requireSbom", "requireCorrespondingSourceForCopyleft", "publishOwnSignedMediaManifest"]) {
    requireThat(build[field] === true, "buildStation." + field + " must be true", errors);
  }
  requireThat(build.updatePolicy === "explicit-review-and-regression-before-pin-change", "upstream pin changes require review and regression", errors);
  const integration = policy.integration || {};
  for (const field of ["useSubmodules", "useFloatingRefs", "runtimeUpstreamApis", "runtimePackageManagers"]) {
    requireThat(integration[field] === false, "integration." + field + " must remain false", errors);
  }
  for (const field of ["wrappersUseTypedAllowlistedArguments", "deviceIdentityMustBeRevalidatedBeforeMutation", "preflightApprovalAndPostVerificationRequired", "importedToolPacksRequireTUFLastKnownGood"]) {
    requireThat(integration[field] === true, "integration." + field + " must be true", errors);
  }
  requireThat(integration.externalToolExecutionDefault === "blocked-until-trust-and-approval", "external tool execution must default to blocked", errors);
  const media = policy.media || {};
  requireThat(media.windows && media.windows.adkInstallersBundled === false, "Microsoft ADK installers must not be bundled", errors);
  requireThat(media.windows && media.windows.hardwareStressValidationAllowed === false, "WinPE must not be used for hardware stress validation", errors);
  requireThat(media.linux && media.linux.status === "candidate-pinned-not-yet-integrated", "SystemRescue must remain a candidate until release gates pass", errors);
  requireThat(media.linux && typeof media.linux.upstreamISOSHA256 === "string" && /^[a-f0-9]{64}$/.test(media.linux.upstreamISOSHA256), "SystemRescue candidate requires pinned SHA-256", errors);
  requireThat(media.dataPartition && media.dataPartition.noRuntimeDownloads === true, "USB data partition must not require runtime downloads", errors);
  const gates = policy.gates || {};
  requireThat(gates.offlineMediaExecutionAllowed === false, "offline media must remain blocked until release gates pass", errors);
  requireThat(gates.externalToolPacksExecutionAllowed === false, "external tool packs must remain blocked until TUF import gates pass", errors);
  requireThat(gates.closeIssue121BeforeImportedToolPackExecution === true, "Issue #121 remains a gate for imported tool packs", errors);
  if (errors.length) throw new Error("Invalid SOPTRAZ offline runtime policy (" + errors.length + " error(s)):\n- " + errors.join("\n- "));
  return { valid: true, policyId: policy.policyId };
}

export async function validateOfflineRuntimePolicyFile(path = defaultPath) {
  const raw = await readFile(path, "utf8");
  let parsed;
  try { parsed = JSON.parse(raw); } catch (error) { throw new Error("Cannot parse offline runtime policy: " + error.message); }
  return { ...validateOfflineRuntimePolicy(parsed), path };
}

async function main() {
  const result = await validateOfflineRuntimePolicyFile(process.argv[2] ? resolve(process.argv[2]) : defaultPath);
  console.log("SOPTRAZ offline runtime policy valid: " + result.policyId + " (" + result.path + ")");
}
if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch(error => { console.error(error.message); process.exitCode = 1; });
}

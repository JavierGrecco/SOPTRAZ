import { pathToFileURL } from "node:url";
import { resolve } from "node:path";

export const DEFAULT_MACOS_JOB_NAMES = Object.freeze([
  "Go checks (macos-latest)",
  "Go checks (macos-26-intel)",
]);

export const DEFAULT_MAX_ATTEMPTS = 5;

const runnerAcquisitionAnnotation = /was not acquired by runner of type hosted|capacity constraints.{0,120}macos|macos.{0,120}capacity constraints/i;
const allowedOtherJobConclusions = new Set(["success", "skipped"]);

export function hasRunnerAcquisitionAnnotation(annotations) {
  if (!Array.isArray(annotations)) return false;
  return annotations.some((annotation) => {
    const message = typeof annotation?.message === "string" ? annotation.message : "";
    const title = typeof annotation?.title === "string" ? annotation.title : "";
    return runnerAcquisitionAnnotation.test(message) || runnerAcquisitionAnnotation.test(title);
  });
}

export function selectUnstartedMacOSJobs(
  payload,
  {
    runAttempt,
    maxAttempts = DEFAULT_MAX_ATTEMPTS,
    jobNames = DEFAULT_MACOS_JOB_NAMES,
    annotationsByJob = new Map(),
  } = {},
) {
  if (!Number.isSafeInteger(runAttempt) || runAttempt < 1) return [];
  if (!Number.isSafeInteger(maxAttempts) || maxAttempts < 1 || runAttempt >= maxAttempts) return [];
  if (!Array.isArray(payload?.jobs) || !Number.isSafeInteger(payload.total_count) || payload.total_count !== payload.jobs.length) return [];
  if (!Array.isArray(jobNames) || jobNames.length === 0) return [];
  if (!(annotationsByJob instanceof Map)) return [];

  const selected = [];
  const targetNames = new Set(jobNames);
  const otherJobs = payload.jobs.filter((job) => !targetNames.has(job?.name));
  if (otherJobs.some((job) => !allowedOtherJobConclusions.has(job?.conclusion))) return [];

  for (const name of jobNames) {
    const matches = payload.jobs.filter((job) => job?.name === name);
    if (matches.length !== 1) continue;

    const [job] = matches;
    if (job.conclusion !== "cancelled") continue;
    if (!Array.isArray(job.steps) || job.steps.length !== 0) continue;
    if (job.runner_id !== 0) continue;
    if (!Number.isSafeInteger(job.id) || job.id <= 0) continue;
    if (!hasRunnerAcquisitionAnnotation(annotationsByJob.get(job.id))) continue;

    selected.push(job.id);
  }
  return selected;
}

function requiredEnvironment(name) {
  const value = process.env[name];
  if (typeof value !== "string" || value.trim() === "") {
    throw new Error("Falta la variable requerida " + name);
  }
  return value.trim();
}

async function githubRequest(url, token, options = {}) {
  const response = await fetch(url, {
    ...options,
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: "Bearer " + token,
      "X-GitHub-Api-Version": "2022-11-28",
      ...options.headers,
    },
  });
  if (!response.ok) {
    throw new Error("GitHub API respondió HTTP " + response.status + " al procesar el reintento macOS");
  }
  return response.status === 204 ? null : response.json();
}

async function main() {
  const repository = requiredEnvironment("GITHUB_REPOSITORY");
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) {
    throw new Error("GITHUB_REPOSITORY no tiene el formato owner/repository esperado");
  }

  const runId = requiredEnvironment("WORKFLOW_RUN_ID");
  if (!/^[0-9]+$/.test(runId)) throw new Error("WORKFLOW_RUN_ID debe ser numérico");

  const runAttempt = Number(requiredEnvironment("WORKFLOW_RUN_ATTEMPT"));
  if (!Number.isSafeInteger(runAttempt) || runAttempt < 1) {
    throw new Error("WORKFLOW_RUN_ATTEMPT no es válido");
  }

  const token = requiredEnvironment("GITHUB_TOKEN");
  const apiBase = "https://api.github.com/repos/" + repository;
  const jobs = await githubRequest(
    apiBase + "/actions/runs/" + runId + "/attempts/" + runAttempt + "/jobs?per_page=100",
    token,
  );

  const annotationsByJob = new Map();
  for (const job of Array.isArray(jobs?.jobs) ? jobs.jobs : []) {
    if (!DEFAULT_MACOS_JOB_NAMES.includes(job?.name)) continue;
    if (job?.conclusion !== "cancelled" || !Array.isArray(job.steps) || job.steps.length !== 0 || job.runner_id !== 0) continue;
    if (!Number.isSafeInteger(job.id) || job.id <= 0) continue;

    const annotations = await githubRequest(
      apiBase + "/check-runs/" + job.id + "/annotations?per_page=100",
      token,
    );
    annotationsByJob.set(job.id, annotations);
  }

  const jobIds = selectUnstartedMacOSJobs(jobs, { runAttempt, annotationsByJob });
  if (jobIds.length === 0) {
    process.stdout.write("No hay jobs macOS con evidencia explícita de fallo de adquisición que cumplan la política de reintento.\n");
    return;
  }

  for (const jobId of jobIds) {
    await githubRequest(
      apiBase + "/actions/jobs/" + jobId + "/rerun",
      token,
      { method: "POST" },
    );
    process.stdout.write("Reintentado únicamente el job macOS cuyo runner no llegó a adquirirse: " + jobId + ".\n");
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch((error) => {
    process.stderr.write(error.message + "\n");
    process.exitCode = 1;
  });
}

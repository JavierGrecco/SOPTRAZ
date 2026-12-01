import assert from "node:assert/strict";
import { test } from "node:test";
import {
  DEFAULT_MAX_ATTEMPTS,
  hasRunnerAcquisitionAnnotation,
  selectUnstartedMacOSJobs,
} from "./retry-unstarted-macos.mjs";

const acquisitionAnnotation = {
  annotation_level: "warning",
  message: "The job was not acquired by Runner of type hosted even after multiple attempts",
};

const capacityAnnotation = {
  annotation_level: "notice",
  message: "Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.",
};

const macOSArm = {
  id: 101,
  name: "Go checks (macos-latest)",
  conclusion: "cancelled",
  runner_id: 0,
  steps: [],
};

const macOSIntel = {
  id: 102,
  name: "Go checks (macos-26-intel)",
  conclusion: "cancelled",
  runner_id: 0,
  steps: [],
};

const run = (jobs, runAttempt = 1, annotations = new Map()) =>
  selectUnstartedMacOSJobs(
    { jobs, total_count: Array.isArray(jobs) ? jobs.length : undefined },
    { runAttempt, annotationsByJob: annotations },
  );

test("recognizes the explicit hosted-runner acquisition annotation", () => {
  assert.equal(hasRunnerAcquisitionAnnotation([acquisitionAnnotation]), true);
});

test("recognizes a macOS hosted-runner capacity annotation", () => {
  assert.equal(hasRunnerAcquisitionAnnotation([capacityAnnotation]), true);
});

test("does not treat unrelated or missing annotations as acquisition evidence", () => {
  assert.equal(hasRunnerAcquisitionAnnotation([{ message: "The test step failed." }]), false);
  assert.equal(hasRunnerAcquisitionAnnotation(undefined), false);
});

test("retries only macOS jobs cancelled before any step with runner_id zero and acquisition evidence", () => {
  assert.deepEqual(
    run([macOSArm], 1, new Map([[101, [acquisitionAnnotation]]])),
    [101],
  );
});

test("selects ARM and Intel architecture jobs independently", () => {
  assert.deepEqual(
    run(
      [macOSArm, macOSIntel],
      1,
      new Map([
        [101, [acquisitionAnnotation]],
        [102, [capacityAnnotation]],
      ]),
    ),
    [101, 102],
  );
});

test("does not retry an intentional or unexplained cancellation without scheduler evidence", () => {
  assert.deepEqual(run([macOSArm]), []);
});

test("does not retry if a runner ID was assigned", () => {
  assert.deepEqual(
    run(
      [{ ...macOSArm, runner_id: 12345 }],
      1,
      new Map([[101, [acquisitionAnnotation]]]),
    ),
    [],
  );
});

test("does not retry a cancellation after a runner executed a step", () => {
  assert.deepEqual(
    run(
      [{ ...macOSArm, steps: [{ name: "Checkout", conclusion: "cancelled" }] }],
      1,
      new Map([[101, [acquisitionAnnotation]]]),
    ),
    [],
  );
});

test("does not retry when the API response omits steps or runner identity", () => {
  const { steps, ...withoutSteps } = macOSArm;
  const { runner_id, ...withoutRunnerId } = macOSArm;
  assert.deepEqual(run([withoutSteps], 1, new Map([[101, [acquisitionAnnotation]]])), []);
  assert.deepEqual(run([withoutRunnerId], 1, new Map([[101, [acquisitionAnnotation]]])), []);
});

test("does not retry a real failure or successful job", () => {
  assert.deepEqual(run([{ ...macOSArm, conclusion: "failure" }], 1, new Map([[101, [acquisitionAnnotation]]])), []);
  assert.deepEqual(run([{ ...macOSArm, conclusion: "success" }], 1, new Map([[101, [acquisitionAnnotation]]])), []);
});

test("does not retry when any non-macOS job failed or was cancelled", () => {
  assert.deepEqual(
    run(
      [macOSArm, { id: 201, name: "Go checks (ubuntu-latest)", conclusion: "failure", steps: [] }],
      1,
      new Map([[101, [acquisitionAnnotation]]]),
    ),
    [],
  );
});

test("does not guess when duplicate matching job names are returned", () => {
  assert.deepEqual(
    run(
      [macOSArm, { ...macOSArm, id: 103 }],
      1,
      new Map([[101, [acquisitionAnnotation]], [103, [acquisitionAnnotation]]]),
    ),
    [],
  );
});

test("rejects invalid job identifiers or malformed annotation containers", () => {
  assert.deepEqual(
    run([{ ...macOSArm, id: 0 }], 1, new Map([[0, [acquisitionAnnotation]]])),
    [],
  );
  assert.deepEqual(
    selectUnstartedMacOSJobs({ jobs: [macOSArm] }, { runAttempt: 1, annotationsByJob: [] }),
    [],
  );
});

test("allows at most five workflow attempts by default", () => {
  assert.equal(DEFAULT_MAX_ATTEMPTS, 5);
  assert.deepEqual(run([macOSArm], 5, new Map([[101, [acquisitionAnnotation]]])), []);
});

test("does not retry when the jobs API response is incomplete or paginated", () => {
  assert.deepEqual(
    selectUnstartedMacOSJobs(
      { jobs: [macOSArm], total_count: 2 },
      { runAttempt: 1, annotationsByJob: new Map([[101, [acquisitionAnnotation]]]) },
    ),
    [],
  );
  assert.deepEqual(
    selectUnstartedMacOSJobs(
      { jobs: [macOSArm] },
      { runAttempt: 1, annotationsByJob: new Map([[101, [acquisitionAnnotation]]]) },
    ),
    [],
  );
});

test("does not retry malformed attempt numbers or job collections", () => {
  assert.deepEqual(
    selectUnstartedMacOSJobs({ jobs: [macOSArm] }, { runAttempt: 0 }),
    [],
  );
  assert.deepEqual(run(null), []);
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { decideBranch, fetchWithRetry } from "./prune-branches.mjs";

const repository = "JavierGrecco/SOPTRAZ";
const defaultBranch = "main";
const branch = (name = "feat/example", sha = "abc123", protectedBranch = false) => ({
  name,
  protected: protectedBranch,
  commit: { sha },
});
const context = overrides => ({
  repository,
  defaultBranch,
  openRefs: new Set(),
  mergedByRef: new Map(),
  comparison: null,
  ...overrides,
});

test("never deletes the default branch", () => {
  assert.deepEqual(
    decideBranch(branch("main"), context()),
    { delete: false, reason: "default branch" }
  );
});

test("never deletes a protected branch", () => {
  assert.deepEqual(
    decideBranch(branch("release/stable", "abc123", true), context()),
    { delete: false, reason: "protected branch" }
  );
});

test("never deletes a branch with an open pull request", () => {
  const options = context({ openRefs: new Set(["feat/example"]) });
  assert.deepEqual(
    decideBranch(branch(), options),
    { delete: false, reason: "open pull request" }
  );
});

test("deletes a merged PR branch only when its live SHA equals the merged head SHA", () => {
  const pr = {
    number: 31,
    head: { sha: "abc123", repo: { full_name: repository } },
  };
  const options = context({ mergedByRef: new Map([["feat/example", [pr]]]) });
  assert.equal(decideBranch(branch(), options).delete, true);
  assert.match(decideBranch(branch(), options).reason, /PR #31/);
});

test("does not delete a post-merge branch whose SHA changed and remains ahead", () => {
  const pr = {
    number: 31,
    head: { sha: "old123", repo: { full_name: repository } },
  };
  const options = context({
    mergedByRef: new Map([["feat/example", [pr]]]),
    comparison: { ahead_by: 1, status: "ahead" },
  });
  assert.equal(decideBranch(branch(), options).delete, false);
});

test("deletes an orphan branch only when it has no commits ahead of main", () => {
  const options = context({ comparison: { ahead_by: 0, status: "behind" } });
  assert.equal(decideBranch(branch(), options).delete, true);
});

test("keeps an orphan branch with exclusive commits", () => {
  const options = context({ comparison: { ahead_by: 2, status: "ahead" } });
  assert.deepEqual(
    decideBranch(branch(), options),
    { delete: false, reason: "unmerged or exclusive commits remain" }
  );
});

test("keeps a branch when the compare result is diverged", () => {
  const options = context({ comparison: { ahead_by: 0, status: "diverged" } });
  assert.equal(decideBranch(branch(), options).delete, false);
});

test("keeps branches without an available commit SHA", () => {
  assert.deepEqual(
    decideBranch({ name: "feat/unknown", protected: false, commit: {} }, context()),
    { delete: false, reason: "branch SHA unavailable" }
  );
});


test("retries a transient GitHub socket failure with bounded backoff", async () => {
  let calls = 0;
  const delays = [];
  const response = await fetchWithRetry(async () => {
    calls += 1;
    if (calls === 1) {
      const cause = Object.assign(new Error("other side closed"), { code: "UND_ERR_SOCKET" });
      throw new TypeError("fetch failed", { cause });
    }
    return new Response("ok", { status: 200 });
  }, "https://api.github.test/repo", {}, {
    baseDelayMs: 25,
    sleep: async milliseconds => delays.push(milliseconds),
  });

  assert.equal(response.status, 200);
  assert.equal(calls, 2);
  assert.deepEqual(delays, [25]);
});

test("retries transient HTTP responses and honors Retry-After", async () => {
  let calls = 0;
  const delays = [];
  const response = await fetchWithRetry(async () => {
    calls += 1;
    if (calls === 1) {
      return new Response("temporarily unavailable", {
        status: 503,
        headers: { "retry-after": "2" },
      });
    }
    return new Response("ok", { status: 200 });
  }, "https://api.github.test/repo", {}, {
    baseDelayMs: 25,
    maxDelayMs: 50,
    sleep: async milliseconds => delays.push(milliseconds),
  });

  assert.equal(response.status, 200);
  assert.equal(calls, 2);
  assert.deepEqual(delays, [2000]);
});

test("does not retry non-transient client errors", async () => {
  let calls = 0;
  const response = await fetchWithRetry(async () => {
    calls += 1;
    return new Response("forbidden", { status: 403 });
  }, "https://api.github.test/repo", {}, {
    sleep: async () => assert.fail("non-transient response must not sleep"),
  });

  assert.equal(response.status, 403);
  assert.equal(calls, 1);
});

test("stops after the configured number of transient network failures", async () => {
  let calls = 0;
  const delays = [];
  const fetchImpl = async () => {
    calls += 1;
    const cause = Object.assign(new Error("connection reset"), { code: "ECONNRESET" });
    throw new TypeError("fetch failed", { cause });
  };

  await assert.rejects(
    fetchWithRetry(fetchImpl, "https://api.github.test/repo", {}, {
      attempts: 3,
      baseDelayMs: 10,
      sleep: async milliseconds => delays.push(milliseconds),
    }),
    /fetch failed/,
  );

  assert.equal(calls, 3);
  assert.deepEqual(delays, [10, 20]);
});

test("does not retry non-network programming errors", async () => {
  let calls = 0;
  await assert.rejects(
    fetchWithRetry(async () => {
      calls += 1;
      throw new TypeError("invalid URL");
    }, "not a URL", {}, {
      sleep: async () => assert.fail("programming errors must not sleep"),
    }),
    /invalid URL/,
  );
  assert.equal(calls, 1);
});

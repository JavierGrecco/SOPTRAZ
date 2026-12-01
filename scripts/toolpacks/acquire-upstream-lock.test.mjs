import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, readFile, readdir, rm, writeFile, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { acquireUpstreamAssets } from "./acquire-upstream-lock.mjs";
import { readFile as readLockFile } from "node:fs/promises";

const lockUrl = new URL("../../toolpacks/field-v0.1/upstream-lock.json", import.meta.url);
const originalLock = JSON.parse(await readLockFile(lockUrl, "utf8"));
const copyLock = () => {
  const lock = structuredClone(originalLock);
  lock.policy.allowedRedirectHosts = ["release-assets.githubusercontent.com"];
  lock.policy.maxRedirects = 5;
  lock.policy.maxDownloadBytes = 268435456;
  lock.policy.maxTotalDownloadBytes = 1073741824;
  lock.policy.downloadTimeoutMs = 120000;
  return lock;
};
const body = Buffer.from("fixture asset bytes for acquisition");

function fixtureAsset() {
  const lock = copyLock();
  const tool = lock.tools[0];
  const asset = tool.assets.find(item => item.assetId === "osquery-linux-amd64");
  asset.url = "https://github.com/osquery/osquery/releases/download/5.24.1/fixture.tar.gz";
  asset.fileName = "fixture.tar.gz";
  asset.sha256 = createHash("sha256").update(body).digest("hex");
  return { lock, tool, asset };
}

function makeFetch(routes, calls = []) {
  return async (input, options = {}) => {
    const url = new URL(input);
    calls.push({ host: url.hostname, path: url.pathname, redirect: options.redirect });
    const response = routes.get(url.href);
    if (!response) throw new Error("unexpected request to " + url.hostname + url.pathname);
    return response;
  };
}

async function withOutput(run) {
  const root = await mkdtemp(join(tmpdir(), "soptraz-acquire-test-"));
  try {
    await run(root);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

test("downloads an explicitly selected pinned asset and records a redacted receipt", async () => {
  await withOutput(async outputDirectory => {
    const { lock, tool, asset } = fixtureAsset();
    const redirected = new URL("https://release-assets.githubusercontent.com/asset?token=do-not-leak");
    const calls = [];
    const routes = new Map([
      [asset.url, new Response(null, { status: 302, headers: { location: redirected.href } })],
      [redirected.href, new Response(body, { status: 200, headers: { "content-length": String(body.length) } })]
    ]);
    const result = await acquireUpstreamAssets({
      lock,
      outputDirectory,
      assetId: asset.assetId,
      fetchImpl: makeFetch(routes, calls)
    });
    assert.equal(result.assets.length, 1);
    assert.equal(result.totalBytes, body.length);
    assert.equal(calls.length, 2);
    assert.ok(calls.every(call => call.redirect === "manual"));
    assert.deepEqual(await readFile(join(outputDirectory, tool.toolId, asset.fileName)), body);
    const receipt = JSON.parse(await readFile(result.receiptPath, "utf8"));
    assert.equal(receipt.executionEnabled, false);
    assert.match(receipt.lockSha256, /^[a-f0-9]{64}$/);
    assert.equal(receipt.assets[0].verification, "sha256-matched");
    assert.equal(receipt.assets[0].finalHost, "release-assets.githubusercontent.com");
    assert.equal(JSON.stringify(receipt).includes("do-not-leak"), false);
    assert.equal(receipt.assets[0].executed, false);
  });
});

test("rejects redirects to hosts outside the exact redirect allowlist", async () => {
  await withOutput(async outputDirectory => {
    const { lock, asset } = fixtureAsset();
    let calls = 0;
    const fetchImpl = async () => {
      calls++;
      return new Response(null, { status: 302, headers: { location: "https://attacker.invalid/payload" } });
    };
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl }),
      /fuera de la lista permitida/
    );
    assert.equal(calls, 1);
    assert.deepEqual(await readdir(join(outputDirectory, "soptraz.osquery")), []);
  });
});

test("rejects redirect downgrade, credentials, fragments and nonstandard ports", async () => {
  await withOutput(async outputDirectory => {
    const { lock, asset } = fixtureAsset();
    const cases = [
      "http://release-assets.githubusercontent.com/payload",
      "https://user:pass@release-assets.githubusercontent.com/payload",
      "https://release-assets.githubusercontent.com/payload#fragment",
      "https://release-assets.githubusercontent.com:444/payload"
    ];
    for (const location of cases) {
      const fetchImpl = async () => new Response(null, { status: 302, headers: { location } });
      await assert.rejects(
        acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl }),
        /HTTPS|host|puerto/
      );
    }
  });
});

test("bounds redirect count and refuses loops", async () => {
  await withOutput(async outputDirectory => {
    const { lock, asset } = fixtureAsset();
    let calls = 0;
    const fetchImpl = async input => {
      calls++;
      return new Response(null, { status: 302, headers: { location: new URL(input).href } });
    };
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl }),
      /límite de redirecciones/
    );
    assert.equal(calls, lock.policy.maxRedirects + 1);
  });
});

test("rejects SHA-256 mismatch and removes the temporary file", async () => {
  await withOutput(async outputDirectory => {
    const { lock, tool, asset } = fixtureAsset();
    asset.sha256 = "0".repeat(64);
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl: async () => new Response(body) }),
      /SHA-256 no coincide/
    );
    assert.deepEqual(await readdir(join(outputDirectory, tool.toolId)), []);
  });
});

test("enforces per-asset size limit even without Content-Length", async () => {
  await withOutput(async outputDirectory => {
    const { lock, tool, asset } = fixtureAsset();
    lock.policy.maxDownloadBytes = 4;
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl: async () => new Response(body) }),
      /superó el límite/
    );
    assert.deepEqual(await readdir(join(outputDirectory, tool.toolId)), []);
  });
});

test("never overwrites an existing asset", async () => {
  await withOutput(async outputDirectory => {
    const { lock, tool, asset } = fixtureAsset();
    const targetDirectory = join(outputDirectory, tool.toolId);
    await mkdir(targetDirectory, { recursive: true });
    const destination = join(targetDirectory, asset.fileName);
    await writeFile(destination, "keep-existing");
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: asset.assetId, fetchImpl: async () => new Response(body) }),
      /ya existe/
    );
    assert.equal(await readFile(destination, "utf8"), "keep-existing");
  });
});

test("requires one explicit selection", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, fetchImpl: async () => new Response(body) }),
      /exactamente una selección/
    );
  });
});

test("smartmontools selection downloads source, signature and the exact public key, not planned builds", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    const calls = [];
    const result = await acquireUpstreamAssets({
      lock,
      outputDirectory,
      toolId: "soptraz.smartmontools",
      fetchImpl: async input => {
        calls.push(String(input));
        const asset = lock.tools[1].assets.find(item => item.url === String(input));
        const content = Buffer.from(asset.fileName);
        const digest = createHash("sha256").update(content).digest("hex");
        asset.sha256 = digest;
        return new Response(content);
      }
    });
    assert.equal(result.assets.length, 3);
    assert.deepEqual(result.assets.map(item => item.kind).sort(), ["openpgp-public-key", "openpgp-signature", "signed-source-archive"]);
    assert.equal(calls.length, 3);
  });
});

test("validates redirect policy before making any HTTP request", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    lock.policy.allowedRedirectHosts = ["attacker.invalid"];
    let calls = 0;
    await assert.rejects(
      acquireUpstreamAssets({ lock, outputDirectory, assetId: "osquery-linux-amd64", fetchImpl: async () => { calls++; } }),
      /unapproved redirect host/
    );
    assert.equal(calls, 0);
  });
});


test("rolls back already published assets when a later asset fails verification", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    const tool = lock.tools[0];
    tool.assets[0].sha256 = createHash("sha256").update(body).digest("hex");
    tool.assets[1].sha256 = "0".repeat(64);
    await assert.rejects(
      acquireUpstreamAssets({
        lock,
        outputDirectory,
        toolId: tool.toolId,
        fetchImpl: async () => new Response(body)
      }),
      /SHA-256 no coincide/
    );
    assert.deepEqual(await readdir(join(outputDirectory, tool.toolId)), []);
    await assert.rejects(readFile(join(outputDirectory, "acquisition-receipt.json")));
  });
});


test("follows SourceForge mirrors only through the locked HTTPS suffix", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    const tool = lock.tools[1];
    const asset = tool.assets.find(item => item.assetId === "smartmontools-source-7.5");
    asset.sha256 = createHash("sha256").update(body).digest("hex");
    const initial = asset.url;
    const mirror = "https://mirror.dl.sourceforge.net/project/smartmontools/smartmontools/7.5/smartmontools-7.5.tar.gz";
    const routes = new Map([
      [initial, new Response(null, { status: 302, headers: { location: mirror } })],
      [mirror, new Response(body, { status: 200 })]
    ]);
    const result = await acquireUpstreamAssets({
      lock,
      outputDirectory,
      assetId: asset.assetId,
      fetchImpl: makeFetch(routes)
    });
    assert.equal(result.assets[0].finalHost, "mirror.dl.sourceforge.net");
    assert.deepEqual(await readFile(join(outputDirectory, tool.toolId, asset.fileName)), body);
  });
});

test("rolls back earlier assets if a later selected asset fails", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    const tool = lock.tools[0];
    tool.assets[0].sha256 = createHash("sha256").update(body).digest("hex");
    tool.assets[1].sha256 = "0".repeat(64);
    await assert.rejects(
      acquireUpstreamAssets({
        lock,
        outputDirectory,
        toolId: tool.toolId,
        fetchImpl: async () => new Response(body)
      }),
      /SHA-256 no coincide/
    );
    assert.deepEqual(await readdir(join(outputDirectory, tool.toolId)), []);
    await assert.rejects(readFile(join(outputDirectory, "acquisition-receipt.json")));
  });
});

test("rejects an invalid supplied lock digest", async () => {
  await withOutput(async outputDirectory => {
    const lock = copyLock();
    await assert.rejects(
      acquireUpstreamAssets({
        lock,
        outputDirectory,
        assetId: "osquery-linux-amd64",
        lockSha256: "bad-digest",
        fetchImpl: async () => new Response(body)
      }),
      /lockSha256/
    );
  });
});

import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { constants } from "node:fs";
import { spawnSync } from "node:child_process";
import { access, mkdtemp, mkdir, readFile, realpath, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, dirname, join } from "node:path";
import { test } from "node:test";
import { readFile as readLockFile } from "node:fs/promises";
import { verifyDetachedSignatureForBuild, verifySmartmontoolsSource } from "./verify-smartmontools-source.mjs";

const lockUrl = new URL("../../toolpacks/field-v0.1/upstream-lock.json", import.meta.url);
const originalLock = JSON.parse(await readLockFile(lockUrl, "utf8"));
const expectedPrimary = "0C9577FD2C4CFCB4B9A599640A30812EFF3AEFF5";
const signingSubkey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";
const signatureTimestamp = 1796133909;
const sourceBytes = Buffer.from("smartmontools signed source fixture\n");
const signatureBytes = Buffer.from("detached OpenPGP signature fixture\n");
const publicKeyBytes = Buffer.from("OpenPGP public key fixture\n");

function fixture() {
  const lock = structuredClone(originalLock);
  const tool = lock.tools.find(item => item.toolId === "soptraz.smartmontools");
  for (const [asset, bytes] of [
    [tool.assets.find(item => item.kind === "signed-source-archive"), sourceBytes],
    [tool.assets.find(item => item.kind === "openpgp-signature"), signatureBytes],
    [tool.assets.find(item => item.kind === "openpgp-public-key"), publicKeyBytes]
  ]) {
    asset.sha256 = createHash("sha256").update(bytes).digest("hex");
  }
  tool.sourceVerification.signatureSha256 = tool.assets.find(item => item.kind === "openpgp-signature").sha256;
  tool.sourceVerification.publicKeySha256 = tool.assets.find(item => item.kind === "openpgp-public-key").sha256;
  return lock;
}

function publicKeyListing(
  fingerprint = expectedPrimary,
  validity = "-",
  expiresAt = "",
  signingValidity = "-",
  signingExpiresAt = ""
) {
  return [
    "pub:" + validity + ":1:22:C0D8592DBABC5942:1700000000:" + expiresAt + ":::m:::scESC:",
    "fpr:::::::::" + fingerprint + ":",
    "uid:-::::1700000000::ABCD::Fixture signer::::::::::0:",
    "sub:" + signingValidity + ":255:22:AAAAAAAAAAAAAAAA:1700000000:" + signingExpiresAt + "::::s::::ed25519:::",
    "fpr:::::::::" + signingSubkey + ":"
  ].join("\n") + "\n";
}

function validStatus(
  primary = expectedPrimary,
  signer = signingSubkey,
  timestamp = signatureTimestamp,
  statusName = "GOODSIG",
  statusKeyId = signer.slice(-16)
) {
  return [
    "[GNUPG:] NEWSIG",
    "[GNUPG:] " + statusName + " " + statusKeyId + " Fixture signer",
    "[GNUPG:] VALIDSIG " + signer + " 2026-12-01 " + timestamp + " 0 4 0 22 10 00 " + primary,
    "[GNUPG:] TRUST_UNDEFINED 0 pgp"
  ].join("\n") + "\n";
}

async function withFixture(run) {
  const root = await mkdtemp(join(tmpdir(), "soptraz-gpg-test-"));
  const inputDirectory = join(root, "soptraz.smartmontools");
  await mkdir(inputDirectory, { mode: 0o700 });
  const gpgExecutable = join(root, process.platform === "win32" ? "gpg-fixture.exe" : "gpg-fixture");
  await writeFile(gpgExecutable, "fixture executable", { mode: 0o700 });
  try {
    await writeFile(join(inputDirectory, "smartmontools-7.5.tar.gz"), sourceBytes, { mode: 0o600 });
    await writeFile(join(inputDirectory, "smartmontools-7.5.tar.gz.asc"), signatureBytes, { mode: 0o600 });
    await writeFile(join(inputDirectory, "SmartmontoolsSigningKey_2021.txt"), publicKeyBytes, { mode: 0o600 });
    await run({ root, inputDirectory, gpgExecutable, lock: fixture() });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

function mockGpg({ keyListing = publicKeyListing(), verifyStatus = validStatus(), importExit = 0, listExit = 0, verifyExit = 0 } = {}) {
  const calls = [];
  const homeDirectories = [];
  const runner = async (executable, args, options) => {
    calls.push({ executable, args, options });
    homeDirectories.push(options.env.GNUPGHOME);
    if (args.includes("--import")) {
      assert.ok(args.includes("--no-auto-key-retrieve"));
      assert.ok(args.includes("--disable-dirmngr"));
      assert.ok(args.includes("--no-autostart"));
      assert.ok(args.includes("--no-options"));
      assert.ok(args.includes("--batch"));
      assert.ok(args.includes("--no-tty"));
      assert.equal(args[args.indexOf("--homedir") + 1], options.env.GNUPGHOME);
      assert.match(args[args.indexOf("--import") + 1], /SmartmontoolsSigningKey_2021\.txt$/);
      return { exitCode: importExit, signal: null, stdout: "[GNUPG:] IMPORT_RES 1 0 1\n", stderr: "" };
    }
    if (args.includes("--list-keys")) {
      assert.ok(args.includes("--with-colons"));
      assert.ok(args.includes("--fixed-list-mode"));
      return { exitCode: listExit, signal: null, stdout: keyListing, stderr: "" };
    }
    if (args.includes("--verify")) {
      assert.ok(args.includes("--proc-all-sigs"));
      assert.ok(args.includes("--status-fd"));
      assert.equal(args[args.indexOf("--verify") + 1].endsWith(".asc"), true);
      return { exitCode: verifyExit, signal: null, stdout: verifyStatus, stderr: "" };
    }
    throw new Error("Unexpected GnuPG invocation");
  };
  return { calls, homeDirectories, runner };
}

test("verifies the detached signature against the single pinned primary fingerprint", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const mock = mockGpg();
    const result = await verifySmartmontoolsSource({
      lock,
      inputDirectory,
      gpgExecutable,
      lockSha256: "a".repeat(64),
      runCommand: mock.runner
    });
    assert.equal(result.verification, "openpgp-signature-verified");
    assert.equal(result.lockSha256, "a".repeat(64));
    assert.equal(result.publicKey.primaryFingerprint, expectedPrimary);
    assert.equal(result.signingFingerprint, signingSubkey);
    assert.equal(result.executionEnabled, false);
    assert.equal(result.tufImportEnabled, false);
    assert.deepEqual(mock.calls.map(call => call.args.includes("--import") ? "import" :
      call.args.includes("--list-keys") ? "list" : "verify"), ["import", "list", "verify"]);
    assert.equal(new Set(mock.homeDirectories).size, 1);
    await assert.rejects(stat(mock.homeDirectories[0]));
  });
});

test("rejects any input whose bytes do not match the upstream lock before invoking GnuPG", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    await writeFile(join(inputDirectory, "smartmontools-7.5.tar.gz"), "tampered source");
    const mock = mockGpg();
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /SHA-256 no coincide/
    );
    assert.equal(mock.calls.length, 0);
  });
});

test("rejects more than one imported primary key", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const listing = [
      publicKeyListing().trimEnd(),
      "pub:-:1:22:1111111111111111:1700000001::::m:::scESC:",
      "fpr:::::::::1111111111111111111111111111111111111111:"
    ].join("\n") + "\n";
    const mock = mockGpg({ keyListing: listing });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /exactamente una clave primaria/
    );
    assert.equal(mock.calls.length, 2);
  });
});

test("rejects a primary fingerprint that differs from the pinned one", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const mock = mockGpg({ keyListing: publicKeyListing("1111111111111111111111111111111111111111") });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /fingerprint de la clave importada no coincide/
    );
    assert.equal(mock.calls.length, 2);
  });
});

test("rejects revoked, disabled or invalid imported primary keys", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    for (const validity of ["r", "d", "i", "n"]) {
      const mock = mockGpg({ keyListing: publicKeyListing(expectedPrimary, validity) });
      await assert.rejects(
        verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
        /revocada, deshabilitada o inválida/
      );
    }
  });
});

test("ignores a revoked unrelated subkey but rejects a revoked signing subkey", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    const unrelatedFingerprint = "C".repeat(40);
    const unrelatedRevoked = publicKeyListing() + [
      "sub:r:255:22:CCCCCCCCCCCCCCCC:1700000000:::::e:::::ed25519::",
      "fpr:::::::::" + unrelatedFingerprint + ":"
    ].join("\n") + "\n";
    const unrelatedMock = mockGpg({ keyListing: unrelatedRevoked });
    const accepted = await verifySmartmontoolsSource({
      lock, inputDirectory, gpgExecutable, runCommand: unrelatedMock.runner
    });
    assert.equal(accepted.verification, "openpgp-signature-verified");

    const revokedSigner = mockGpg({
      keyListing: publicKeyListing(expectedPrimary, "-", "", "r", "")
    });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: revokedSigner.runner }),
      /clave primaria o la clave firmante está revocada/
    );
  });
});

test("accepts an expired primary key when the detached signature predates its expiry", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    const expiresAt = "1796500000";
    const keyListing = publicKeyListing(expectedPrimary, "e", expiresAt);
    const verifyStatus = validStatus(
      expectedPrimary, signingSubkey, signatureTimestamp, "EXPKEYSIG", expectedPrimary.slice(-16)
    ).replace(
      "[GNUPG:] TRUST_UNDEFINED 0 pgp",
      "[GNUPG:] KEYEXPIRED " + expiresAt + "\n[GNUPG:] TRUST_UNDEFINED 0 pgp"
    );
    const mock = mockGpg({ keyListing, verifyStatus });
    const result = await verifySmartmontoolsSource({
      lock, inputDirectory, gpgExecutable, runCommand: mock.runner
    });
    assert.equal(result.verification, "openpgp-signature-verified");
    assert.equal(result.historicalKeyExpiryAccepted, true);
    assert.deepEqual(result.keyValidity.expiredAfterSigning, [{
      fingerprint: expectedPrimary,
      expiredAt: new Date(Number(expiresAt) * 1000).toISOString()
    }]);
  });
});

test("accepts an expired signing subkey only when the signature predates that subkey expiry", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    const expiresAt = "1796500000";
    const keyListing = publicKeyListing(expectedPrimary, "-", "", "e", expiresAt);
    const verifyStatus = validStatus(
      expectedPrimary, signingSubkey, signatureTimestamp, "EXPKEYSIG", signingSubkey.slice(-16)
    ).replace(
      "[GNUPG:] TRUST_UNDEFINED 0 pgp",
      "[GNUPG:] KEYEXPIRED " + expiresAt + "\n[GNUPG:] TRUST_UNDEFINED 0 pgp"
    );
    const mock = mockGpg({ keyListing, verifyStatus });
    const result = await verifySmartmontoolsSource({
      lock, inputDirectory, gpgExecutable, runCommand: mock.runner
    });
    assert.equal(result.historicalKeyExpiryAccepted, true);
    assert.equal(result.keyValidity.expiredAfterSigning[0].fingerprint, signingSubkey);
  });
});

test("rejects an expired key when the signature timestamp is at or after key expiry", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    const expiresAt = "1796000000";
    const keyListing = publicKeyListing(expectedPrimary, "e", expiresAt);
    const verifyStatus = validStatus(
      expectedPrimary, signingSubkey, signatureTimestamp, "EXPKEYSIG", expectedPrimary.slice(-16)
    ).replace(
      "[GNUPG:] TRUST_UNDEFINED 0 pgp",
      "[GNUPG:] KEYEXPIRED " + expiresAt + "\n[GNUPG:] TRUST_UNDEFINED 0 pgp"
    );
    const mock = mockGpg({ keyListing, verifyStatus });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /ya estaba expirada/
    );
  });
});

test("ignores KEYEXPIRED for an unrelated subkey when the actual signing key is current", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    const unrelatedSubkey = "B".repeat(40);
    const keyListing = publicKeyListing() + [
      "sub:e:255:22:BBBBBBBBBBBBBBBB:1700000000:1796500000:::::e:::::ed25519::",
      "fpr:::::::::" + unrelatedSubkey + ":"
    ].join("\n") + "\n";
    const verifyStatus = validStatus().replace(
      "[GNUPG:] TRUST_UNDEFINED 0 pgp",
      "[GNUPG:] KEYEXPIRED 1796500000\n[GNUPG:] TRUST_UNDEFINED 0 pgp"
    );
    const mock = mockGpg({ keyListing, verifyStatus });
    const result = await verifySmartmontoolsSource({
      lock, inputDirectory, gpgExecutable, runCommand: mock.runner
    });
    assert.equal(result.verification, "openpgp-signature-verified");
    assert.equal(result.historicalKeyExpiryAccepted, false);
  });
});

test("rejects bad, unknown, expired and revoked signature statuses", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    for (const status of ["BADSIG", "ERRSIG", "EXPSIG", "REVKEYSIG", "NO_PUBKEY", "KEYREVOKED"]) {
      const mock = mockGpg({ verifyStatus: "[GNUPG:] " + status + " deadbeef Fixture\n" });
      await assert.rejects(
        verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
        new RegExp("estado " + status)
      );
    }
  });
});

test("rejects missing, multiple, wrong-primary and wrong-class VALIDSIG evidence", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const cases = [
      { name: "missing", output: "[GNUPG:] NEWSIG\n" },
      { name: "multiple", output: validStatus() + validStatus() },
      { name: "wrong primary", output: validStatus("1111111111111111111111111111111111111111") },
      { name: "wrong class", output: validStatus().replace(" 00 " + expectedPrimary, " 01 " + expectedPrimary) }
    ];
    for (const item of cases) {
      const mock = mockGpg({ verifyStatus: item.output });
      await assert.rejects(
        verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner })
      );
    }
  });
});

test("rejects a GOODSIG identifier that does not match VALIDSIG signer fingerprint", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const output = validStatus().replace(signingSubkey.slice(-16), "1111111111111111");
    const mock = mockGpg({ verifyStatus: output });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /identificador GOOD\/EXPKEYSIG no coincide/
    );
  });
});

test("rejects a relative GnuPG executable path", async () => {
  await withFixture(async ({ inputDirectory, gpgExecutable, lock }) => {
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable: "gpg", runCommand: async () => { throw new Error("must not run"); } }),
      /ruta absoluta/
    );
  });
});

test("rejects a nonzero GnuPG exit even if a status line looks valid", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const mock = mockGpg({ verifyExit: 2, verifyStatus: validStatus() });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /falló en GnuPG/
    );
  });
});

test("rejects expiry timestamps that are already in the past", async () => {
  await withFixture(async ({ root, inputDirectory, gpgExecutable, lock }) => {
    const expired = validStatus().replace(" " + signatureTimestamp + " 0 4", " " + signatureTimestamp + " 1 4");
    const mock = mockGpg({ verifyStatus: expired });
    await assert.rejects(
      verifySmartmontoolsSource({ lock, inputDirectory, gpgExecutable, runCommand: mock.runner }),
      /firma OpenPGP está expirada/
    );
  });
});

async function findGpgExecutable() {
  const names = process.platform === "win32" ? ["gpg.exe"] : ["gpg"];
  for (const directory of (process.env.PATH || "").split(delimiter).filter(Boolean)) {
    for (const name of names) {
      const candidate = join(directory, name);
      try {
        const information = await stat(candidate);
        if (!information.isFile()) continue;
        if (process.platform !== "win32") await access(candidate, constants.X_OK);
        return await realpath(candidate);
      } catch {
        // Try the next PATH entry.
      }
    }
  }
  return null;
}

const realGpgExecutable = await findGpgExecutable();

test("verifies a real historical detached signature after the signing key expires", {
  skip: !realGpgExecutable,
  timeout: 60_000
}, async () => {
  const root = await mkdtemp(join(tmpdir(), "soptraz-real-expired-gpg-test-"));
  const signingHome = join(root, "signing-home");
  const verifyingHome = join(root, "verifying-home");
  const sourcePath = join(root, "fixture-source.tar.gz");
  const signaturePath = join(root, "fixture-source.tar.gz.asc");
  const publicKeyPath = join(root, "fixture-public-key.asc");
  const fixtureEnvironment = home => {
    const environment = {
      PATH: dirname(realGpgExecutable),
      HOME: home,
      GNUPGHOME: home,
      LANG: "C",
      LC_ALL: "C",
      TZ: "UTC",
      TMPDIR: root,
      TEMP: root,
      TMP: root
    };
    for (const name of ["SYSTEMROOT", "WINDIR"]) {
      if (process.env[name]) environment[name] = process.env[name];
    }
    return environment;
  };
  const runFixtureGpg = (home, args) => {
    const result = spawnSync(realGpgExecutable, [
      "--batch", "--no-tty", "--no-options", "--disable-dirmngr",
      "--homedir", home, ...args
    ], {
      cwd: root,
      env: fixtureEnvironment(home),
      encoding: "utf8",
      shell: false,
      windowsHide: true,
      timeout: 20_000,
      maxBuffer: 1_048_576
    });
    if (result.error) throw result.error;
    if (result.status !== 0) {
      throw new Error("GnuPG historical fixture command failed: " + String(result.stderr || "").slice(0, 500));
    }
    return result.stdout || "";
  };

  try {
    await mkdir(signingHome, { mode: 0o700 });
    await mkdir(verifyingHome, { mode: 0o700 });
    await writeFile(sourcePath, "real historical OpenPGP fixture bytes\n", { mode: 0o600 });
    runFixtureGpg(signingHome, [
      "--faked-system-time", "1735689600!",
      "--pinentry-mode", "loopback",
      "--passphrase", "",
      "--quick-generate-key",
      "SOPTRAZ expired-key CI fixture <expired-fixture@example.invalid>",
      "ed25519", "sign", "1y"
    ]);
    const publicKey = runFixtureGpg(signingHome, ["--armor", "--export"]);
    await writeFile(publicKeyPath, publicKey, { mode: 0o600 });
    runFixtureGpg(signingHome, [
      "--faked-system-time", "1764547200!",
      "--pinentry-mode", "loopback",
      "--passphrase", "",
      "--armor",
      "--detach-sign",
      "--output", signaturePath,
      sourcePath
    ]);
    const listing = runFixtureGpg(signingHome, [
      "--with-colons", "--fixed-list-mode",
      "--fingerprint", "--fingerprint",
      "--list-keys"
    ]);
    const fingerprintLine = listing.split(/\r?\n/).find(line => line.startsWith("fpr:"));
    const expectedFingerprint = fingerprintLine?.split(":")[9]?.toUpperCase();
    assert.match(expectedFingerprint || "", /^[A-F0-9]{40}$/);

    const result = await verifyDetachedSignatureForBuild({
      gpgExecutable: realGpgExecutable,
      workspace: root,
      gpgHome: verifyingHome,
      publicKeyPath,
      signaturePath,
      sourcePath,
      expectedFingerprint
    });
    assert.equal(result.primaryFingerprint, expectedFingerprint);
    assert.ok(result.signatureTimestamp < 1767225600);
    assert.equal(result.historicalKeyExpiryAccepted, true);
    assert.ok(result.expiredKeysAtVerification.some(key => key.expiresAt === 1767225600));
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("verifies a real detached signature with an isolated ephemeral GnuPG home", {
  skip: !realGpgExecutable,
  timeout: 60_000
}, async () => {
  const root = await mkdtemp(join(tmpdir(), "soptraz-real-gpg-test-"));
  const signingHome = join(root, "signing-home");
  const verifyingHome = join(root, "verifying-home");
  const sourcePath = join(root, "fixture-source.tar.gz");
  const signaturePath = join(root, "fixture-source.tar.gz.asc");
  const publicKeyPath = join(root, "fixture-public-key.asc");
  const fixtureEnvironment = home => {
    const environment = {
      PATH: dirname(realGpgExecutable),
      HOME: home,
      GNUPGHOME: home,
      LANG: "C",
      LC_ALL: "C",
      TZ: "UTC",
      TMPDIR: root,
      TEMP: root,
      TMP: root
    };
    for (const name of ["SYSTEMROOT", "WINDIR"]) {
      if (process.env[name]) environment[name] = process.env[name];
    }
    return environment;
  };
  const runFixtureGpg = (home, args) => {
    const result = spawnSync(realGpgExecutable, [
      "--batch", "--no-tty", "--no-options", "--disable-dirmngr",
      "--homedir", home, ...args
    ], {
      cwd: root,
      env: fixtureEnvironment(home),
      encoding: "utf8",
      shell: false,
      windowsHide: true,
      timeout: 20_000,
      maxBuffer: 1_048_576
    });
    if (result.error) throw result.error;
    if (result.status !== 0) {
      throw new Error("GnuPG fixture command failed: " + String(result.stderr || "").slice(0, 500));
    }
    return result.stdout || "";
  };

  try {
    await mkdir(signingHome, { mode: 0o700 });
    await mkdir(verifyingHome, { mode: 0o700 });
    await writeFile(sourcePath, "real OpenPGP fixture source bytes\n", { mode: 0o600 });
    runFixtureGpg(signingHome, [
      "--pinentry-mode", "loopback",
      "--passphrase", "",
      "--quick-generate-key",
      "SOPTRAZ CI fixture <fixture@example.invalid>",
      "ed25519", "sign", "0"
    ]);
    const publicKey = runFixtureGpg(signingHome, ["--armor", "--export"]);
    await writeFile(publicKeyPath, publicKey, { mode: 0o600 });
    runFixtureGpg(signingHome, [
      "--pinentry-mode", "loopback",
      "--passphrase", "",
      "--armor",
      "--detach-sign",
      "--output", signaturePath,
      sourcePath
    ]);
    const listing = runFixtureGpg(signingHome, [
      "--with-colons", "--fixed-list-mode",
      "--fingerprint", "--fingerprint",
      "--list-keys"
    ]);
    const fingerprintLine = listing.split(/\r?\n/).find(line => line.startsWith("fpr:"));
    const expectedFingerprint = fingerprintLine?.split(":")[9]?.toUpperCase();
    assert.match(expectedFingerprint || "", /^[A-F0-9]{40}$/);

    const result = await verifyDetachedSignatureForBuild({
      gpgExecutable: realGpgExecutable,
      workspace: root,
      gpgHome: verifyingHome,
      publicKeyPath,
      signaturePath,
      sourcePath,
      expectedFingerprint
    });
    assert.equal(result.primaryFingerprint, expectedFingerprint);
    assert.match(result.signingFingerprint, /^[A-F0-9]{40}$/);
    assert.ok(result.signatureTimestamp > 0);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

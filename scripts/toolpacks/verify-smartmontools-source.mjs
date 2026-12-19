import { createHash } from "node:crypto";
import { constants } from "node:fs";
import { spawn } from "node:child_process";
import {
  access,
  chmod,
  lstat,
  mkdir,
  mkdtemp,
  open,
  realpath,
  rm,
  stat
} from "node:fs/promises";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath, pathToFileURL } from "node:url";
import { validateUpstreamLock } from "./validate-upstream-lock.mjs";

const scriptDirectory = dirname(fileURLToPath(import.meta.url));
const defaultLockPath = resolve(scriptDirectory, "../../toolpacks/field-v0.1/upstream-lock.json");
const defaultInputDirectory = ".field-toolpack-artifacts/soptraz.smartmontools";
const processTimeoutMs = 30_000;
const maximumProcessOutputBytes = 1_048_576;
const blockedStatuses = new Set([
  "BADSIG",
  "ERRSIG",
  "EXPSIG",
  "REVKEYSIG",
  "NO_PUBKEY",
  "KEYREVOKED"
]);
const fingerprintPattern = /^[A-F0-9]{40}$/;

function smartmontoolsFromLock(lock) {
  validateUpstreamLock(lock);
  const tool = lock.tools.find(candidate => candidate.toolId === "soptraz.smartmontools");
  if (!tool || tool.sourceVerification?.signatureFormat !== "OpenPGP") {
    throw new Error("El lock no contiene la política OpenPGP de smartmontools");
  }
  const source = tool.assets.find(asset => asset.kind === "signed-source-archive");
  const signature = tool.assets.find(asset => asset.kind === "openpgp-signature");
  const publicKey = tool.assets.find(asset => asset.kind === "openpgp-public-key");
  if (!source || !signature || !publicKey) {
    throw new Error("El lock debe fijar fuente, firma detached y clave pública");
  }
  if (source.os !== "source" || source.architecture !== "source" ||
      signature.os !== "source" || signature.architecture !== "source" ||
      publicKey.os !== "source" || publicKey.architecture !== "source") {
    throw new Error("Los tres inputs OpenPGP deben ser assets de tipo source");
  }
  if (signature.fileName !== tool.sourceVerification.signatureFileName ||
      signature.url !== tool.sourceVerification.signatureUrl ||
      signature.sha256 !== tool.sourceVerification.signatureSha256) {
    throw new Error("El asset de firma no coincide con sourceVerification");
  }
  if (publicKey.fileName !== tool.sourceVerification.publicKeyFileName ||
      publicKey.url !== tool.sourceVerification.publicKeyUrl ||
      publicKey.sha256 !== tool.sourceVerification.publicKeySha256) {
    throw new Error("El asset de clave pública no coincide con sourceVerification");
  }
  const expectedFingerprint = tool.sourceVerification.publicKeyFingerprint.toUpperCase();
  if (!fingerprintPattern.test(expectedFingerprint)) {
    throw new Error("El fingerprint OpenPGP fijado no es válido");
  }
  return { tool, source, signature, publicKey, expectedFingerprint };
}

function sameFileIdentity(left, right) {
  return left.dev === right.dev && left.ino === right.ino;
}

function sameFileSnapshot(left, right) {
  return sameFileIdentity(left, right) &&
    left.size === right.size &&
    left.mtimeNs === right.mtimeNs &&
    left.ctimeNs === right.ctimeNs;
}

async function resolveInputDirectory(directory) {
  if (typeof directory !== "string" || directory.trim() === "") {
    throw new Error("Debe indicar la carpeta de assets adquiridos");
  }
  const requested = resolve(directory);
  const before = await lstat(requested);
  if (before.isSymbolicLink() || !before.isDirectory()) {
    throw new Error("La carpeta de inputs debe ser un directorio real, no un enlace");
  }
  const resolved = await realpath(requested);
  const after = await lstat(resolved);
  if (after.isSymbolicLink() || !after.isDirectory()) {
    throw new Error("La carpeta de inputs cambió durante la inspección");
  }
  return resolved;
}

async function readPinnedAsset(inputDirectory, asset, maximumBytes) {
  const filePath = join(inputDirectory, asset.fileName);
  const before = await lstat(filePath, { bigint: true });
  if (before.isSymbolicLink() || !before.isFile()) {
    throw new Error("El asset " + asset.assetId + " debe ser un archivo regular, no un enlace");
  }
  if (before.size > BigInt(maximumBytes)) {
    throw new Error("El asset " + asset.assetId + " supera el límite de tamaño");
  }

  const noFollow = process.platform !== "win32" && Number.isInteger(constants.O_NOFOLLOW) ? constants.O_NOFOLLOW : 0;
  const nonBlocking = process.platform !== "win32" && Number.isInteger(constants.O_NONBLOCK) ? constants.O_NONBLOCK : 0;
  const handle = await open(filePath, constants.O_RDONLY | noFollow | nonBlocking);
  try {
    const opened = await handle.stat({ bigint: true });
    const currentPath = await lstat(filePath, { bigint: true });
    if (!opened.isFile() || currentPath.isSymbolicLink() || !currentPath.isFile() ||
        !sameFileSnapshot(before, opened) || !sameFileSnapshot(opened, currentPath)) {
      throw new Error("El asset " + asset.assetId + " cambió de identidad durante la apertura");
    }
    if (opened.size > BigInt(maximumBytes)) {
      throw new Error("El asset " + asset.assetId + " supera el límite de tamaño");
    }
    const bytes = await handle.readFile();
    const after = await handle.stat({ bigint: true });
    if (!sameFileSnapshot(opened, after) || BigInt(bytes.byteLength) !== after.size) {
      throw new Error("El asset " + asset.assetId + " cambió durante la lectura");
    }
    const sha256 = createHash("sha256").update(bytes).digest("hex");
    if (sha256 !== asset.sha256) {
      throw new Error("SHA-256 no coincide para " + asset.assetId);
    }
    return { bytes, sha256 };
  } finally {
    await handle.close();
  }
}

async function writePrivateFile(path, bytes) {
  const handle = await open(path, "wx", 0o600);
  try {
    await handle.writeFile(bytes);
    await handle.sync();
  } finally {
    await handle.close();
  }
}

async function resolveGpgExecutable(executable) {
  if (typeof executable !== "string" || !isAbsolute(executable)) {
    throw new Error("--gpg debe indicar una ruta absoluta al ejecutable GnuPG");
  }
  const resolved = await realpath(executable);
  const information = await stat(resolved);
  if (!information.isFile()) throw new Error("La ruta --gpg no apunta a un archivo ejecutable");
  if (process.platform !== "win32") await access(resolved, constants.X_OK);
  return resolved;
}

function minimalEnvironment(gpgHome, executable, workspace) {
  const environment = {
    PATH: dirname(executable),
    HOME: gpgHome,
    GNUPGHOME: gpgHome,
    LANG: "C",
    LC_ALL: "C",
    TZ: "UTC",
    TMPDIR: workspace,
    TEMP: workspace,
    TMP: workspace
  };
  for (const name of ["SYSTEMROOT", "WINDIR"]) {
    if (process.env[name]) environment[name] = process.env[name];
  }
  return environment;
}

function runGpgProcess(executable, args, { cwd, env, timeoutMs = processTimeoutMs, maxOutputBytes = maximumProcessOutputBytes }) {
  return new Promise((resolvePromise, rejectPromise) => {
    const child = spawn(executable, args, {
      cwd,
      env,
      shell: false,
      windowsHide: true,
      stdio: ["ignore", "pipe", "pipe"]
    });
    const stdout = [];
    const stderr = [];
    let stdoutBytes = 0;
    let stderrBytes = 0;
    let timedOut = false;
    let overflow = false;
    let settled = false;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill("SIGKILL");
    }, timeoutMs);

    const failAndStop = message => {
      if (settled) return;
      overflow = true;
      child.kill("SIGKILL");
      settled = true;
      clearTimeout(timer);
      rejectPromise(new Error(message));
    };

    child.stdout.on("data", chunk => {
      stdoutBytes += chunk.byteLength;
      if (stdoutBytes > maxOutputBytes) {
        failAndStop("GnuPG superó el límite de salida estándar");
        return;
      }
      stdout.push(Buffer.from(chunk));
    });
    child.stderr.on("data", chunk => {
      stderrBytes += chunk.byteLength;
      if (stderrBytes > maxOutputBytes) {
        failAndStop("GnuPG superó el límite de diagnóstico");
        return;
      }
      stderr.push(Buffer.from(chunk));
    });
    child.once("error", error => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      rejectPromise(new Error("No se pudo iniciar GnuPG: " + error.message));
    });
    child.once("close", (exitCode, signal) => {
      if (settled || overflow) return;
      settled = true;
      clearTimeout(timer);
      if (timedOut) {
        rejectPromise(new Error("GnuPG superó el timeout de " + timeoutMs + " ms"));
        return;
      }
      resolvePromise({
        exitCode,
        signal,
        stdout: Buffer.concat(stdout).toString("utf8"),
        stderr: Buffer.concat(stderr).toString("utf8")
      });
    });
  });
}

function assertProcessSuccess(result, operation) {
  if (result.exitCode !== 0 || result.signal) {
    const detail = result.stderr.trim().slice(0, 800);
    throw new Error(operation + " falló en GnuPG (exit=" + result.exitCode +
      (result.signal ? ", signal=" + result.signal : "") + ")" +
      (detail ? ": " + detail : ""));
  }
}

function parseOpenPgpTimestamp(value, label, optional = false) {
  if (value === "" || value === undefined || value === null) {
    if (optional) return null;
    throw new Error("GnuPG no informó " + label);
  }
  if (!/^[0-9]+$/.test(value)) {
    throw new Error("GnuPG devolvió " + label + " no interpretable");
  }
  const timestamp = Number(value);
  if (!Number.isSafeInteger(timestamp)) {
    throw new Error("GnuPG devolvió " + label + " fuera del rango admitido");
  }
  return optional && timestamp === 0 ? null : timestamp;
}

function parsePrimaryKeyListing(output) {
  const keys = [];
  let current = null;
  for (const line of output.split(/\r?\n/)) {
    if (!line) continue;
    const fields = line.split(":");
    const type = fields[0];
    if (type === "pub" || type === "sub") {
      current = {
        type,
        validity: fields[1] || "",
        createdAtRaw: fields[5] || "",
        expiresAtRaw: fields[6] || "",
        fingerprint: null
      };
      keys.push(current);
      continue;
    }
    if (type === "fpr" && current && !current.fingerprint) {
      current.fingerprint = (fields[9] || "").toUpperCase();
    }
    current = null;
  }

  const primaryKeys = keys.filter(key => key.type === "pub");
  if (primaryKeys.length !== 1) {
    throw new Error("El keyring temporal debe contener exactamente una clave primaria; contiene " + primaryKeys.length);
  }

  for (const key of keys) {
    if (!fingerprintPattern.test(key.fingerprint || "")) {
      throw new Error("GnuPG no devolvió un fingerprint completo para la clave " + key.type);
    }
    if (["r", "d", "i", "n"].includes(key.validity)) {
      throw new Error("La clave pública importada está revocada, deshabilitada o inválida");
    }
    key.createdAt = parseOpenPgpTimestamp(key.createdAtRaw, "la fecha de creación de la clave");
    key.expiresAt = parseOpenPgpTimestamp(key.expiresAtRaw, "la expiración de la clave", true);
    delete key.createdAtRaw;
    delete key.expiresAtRaw;
    if (key.validity === "e" && key.expiresAt === null) {
      throw new Error("GnuPG marcó una clave como expirada sin informar su fecha de expiración");
    }
    if (key.validity === "e" && key.expiresAt > Math.floor(Date.now() / 1000)) {
      throw new Error("GnuPG marcó una clave como expirada antes de su fecha de expiración");
    }
  }

  return {
    primaryFingerprint: primaryKeys[0].fingerprint,
    keys
  };
}

function parseStatusLines(output) {
  const statuses = [];
  for (const rawLine of output.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    if (!line.startsWith("[GNUPG:] ")) {
      throw new Error("GnuPG devolvió salida inesperada en --status-fd");
    }
    const content = line.slice(9);
    const separator = content.indexOf(" ");
    statuses.push({
      name: separator === -1 ? content : content.slice(0, separator),
      arguments: separator === -1 ? [] : content.slice(separator + 1).split(" ").filter(Boolean)
    });
  }
  return statuses;
}

function requireOneSignature(statuses, expectedFingerprint, keyring) {
  const blocked = statuses.find(status => blockedStatuses.has(status.name));
  if (blocked) throw new Error("GnuPG rechazó la firma por estado " + blocked.name);

  const valid = statuses.filter(status => status.name === "VALIDSIG");
  const good = statuses.filter(status => status.name === "GOODSIG" || status.name === "EXPKEYSIG");
  if (valid.length !== 1 || good.length !== 1) {
    throw new Error("Se requiere exactamente una firma OpenPGP válida; VALIDSIG=" +
      valid.length + ", GOODSIG/EXPKEYSIG=" + good.length);
  }

  const args = valid[0].arguments;
  if (args.length < 9 || args.length > 10) {
    throw new Error("La línea VALIDSIG no tiene el formato OpenPGP esperado");
  }
  const signingFingerprint = (args[0] || "").toUpperCase();
  const primaryFingerprint = (args[9] || args[0] || "").toUpperCase();
  if (!fingerprintPattern.test(signingFingerprint) || !fingerprintPattern.test(primaryFingerprint)) {
    throw new Error("VALIDSIG no contiene fingerprints OpenPGP completos");
  }
  if (primaryFingerprint !== expectedFingerprint) {
    throw new Error("La firma no pertenece al fingerprint primario fijado en el lock");
  }
  const primaryKey = keyring.keys.find(key => key.type === "pub" && key.fingerprint === primaryFingerprint);
  const signingKey = keyring.keys.find(key => key.fingerprint === signingFingerprint);
  if (!primaryKey || !signingKey) {
    throw new Error("El fingerprint de la clave firmante no pertenece al único keyring importado");
  }
  if (keyring.primaryFingerprint !== expectedFingerprint) {
    throw new Error("El fingerprint de la clave primaria importada no coincide con el lock");
  }

  const keyId = (good[0].arguments[0] || "").toUpperCase();
  const acceptedKeyIds = good[0].name === "GOODSIG"
    ? [signingFingerprint]
    : [signingFingerprint, primaryFingerprint];
  if (!keyId || !acceptedKeyIds.some(fingerprint => fingerprint.endsWith(keyId))) {
    throw new Error("El identificador GOOD/EXPKEYSIG no coincide con la clave que produjo VALIDSIG");
  }

  if (args[8] !== "00") {
    throw new Error("La firma OpenPGP no usa la clase de documento binario esperada (00)");
  }
  if (!/^[0-9]+$/.test(args[2] || "")) {
    throw new Error("VALIDSIG no contiene una fecha de firma interpretable");
  }
  const signatureTimestamp = Number(args[2]);
  if (!Number.isSafeInteger(signatureTimestamp)) {
    throw new Error("La fecha de firma supera el rango admitido");
  }
  const expirationTimestamp = args[3] || "0";
  if (!/^[0-9]+$/.test(expirationTimestamp)) {
    throw new Error("VALIDSIG no contiene una expiración de firma interpretable");
  }
  const signatureExpiration = Number(expirationTimestamp);
  const now = Math.floor(Date.now() / 1000);
  if (!Number.isSafeInteger(signatureExpiration) || (signatureExpiration !== 0 &&
      signatureExpiration <= now)) {
    throw new Error("La firma OpenPGP está expirada");
  }

  const relevantKeys = primaryKey.fingerprint === signingKey.fingerprint
    ? [primaryKey]
    : [primaryKey, signingKey];
  for (const key of relevantKeys) {
    if (key.createdAt > signatureTimestamp) {
      throw new Error("La firma fue creada antes de la creación de la clave " + key.type);
    }
    if (key.expiresAt !== null && key.expiresAt <= signatureTimestamp) {
      throw new Error("La firma fue creada cuando la clave " + key.type + " ya estaba expirada");
    }
  }

  const expiredAtVerification = relevantKeys.filter(key =>
    key.expiresAt !== null && key.expiresAt <= now
  );
  const expiryEvents = statuses.filter(status => status.name === "KEYEXPIRED");
  for (const event of expiryEvents) {
    const expiryTimestamp = parseOpenPgpTimestamp(event.arguments[0], "la fecha del estado KEYEXPIRED");
    const matchingKey = relevantKeys.find(key => key.expiresAt === expiryTimestamp);
    if (!matchingKey || expiryTimestamp <= signatureTimestamp || expiryTimestamp > now) {
      throw new Error("GnuPG informó una expiración de clave que no coincide con la clave firmante");
    }
  }

  const expiredKeySignals = statuses.filter(status => status.name === "EXPKEYSIG");
  if (expiredAtVerification.length > 0 && expiredKeySignals.length === 0) {
    throw new Error("GnuPG no informó EXPKEYSIG para una clave que figura expirada");
  }
  if (expiredKeySignals.length > 0 && expiredAtVerification.length === 0) {
    throw new Error("GnuPG informó EXPKEYSIG pero la clave fijada no figura expirada");
  }
  if (expiredKeySignals.length > 0 && expiryEvents.length === 0) {
    throw new Error("GnuPG informó EXPKEYSIG sin evidencia KEYEXPIRED asociada");
  }

  return {
    signingFingerprint,
    primaryFingerprint,
    signatureTimestamp,
    primaryKeyExpiresAt: primaryKey.expiresAt,
    signingKeyExpiresAt: signingKey.expiresAt,
    expiredKeysAtVerification: expiredAtVerification.map(key => ({
      fingerprint: key.fingerprint,
      expiresAt: key.expiresAt
    })),
    historicalKeyExpiryAccepted: expiredAtVerification.length > 0
  };
}

export async function verifyDetachedSignatureForBuild({
  gpgExecutable,
  gpgHome,
  workspace,
  publicKeyPath,
  signaturePath,
  sourcePath,
  expectedFingerprint,
  runCommand = runGpgProcess
}) {
  if (!fingerprintPattern.test((expectedFingerprint || "").toUpperCase())) {
    throw new Error("El fingerprint esperado no tiene un formato válido");
  }
  const gpg = await resolveGpgExecutable(gpgExecutable);
  const workspaceRoot = await realpath(workspace);
  const homePath = await realpath(gpgHome);
  const homeInformation = await lstat(homePath);
  if (homeInformation.isSymbolicLink() || !homeInformation.isDirectory()) {
    throw new Error("GNUPGHOME debe ser un directorio temporal real");
  }

  const privatePaths = [];
  for (const candidate of [publicKeyPath, signaturePath, sourcePath]) {
    const resolved = await realpath(candidate);
    const relativePath = relative(workspaceRoot, resolved);
    if (!relativePath || relativePath === ".." ||
        relativePath.startsWith(".." + sep) || isAbsolute(relativePath)) {
      throw new Error("Los inputs GPG deben estar dentro del directorio temporal privado");
    }
    const information = await lstat(resolved);
    if (information.isSymbolicLink() || !information.isFile()) {
      throw new Error("Los inputs GPG deben ser archivos regulares privados");
    }
    privatePaths.push(resolved);
  }
  const environment = minimalEnvironment(homePath, gpg, workspaceRoot);
  const commonArguments = [
    "--batch",
    "--no-tty",
    "--no-options",
    "--no-auto-key-retrieve",
    "--disable-dirmngr",
    "--no-autostart",
    "--homedir", homePath
  ];
  const importResult = await runCommand(gpg, [
    ...commonArguments,
    "--status-fd", "1",
    "--import", privatePaths[0]
  ], { cwd: workspaceRoot, env: environment, timeoutMs: processTimeoutMs, maxOutputBytes: maximumProcessOutputBytes });
  assertProcessSuccess(importResult, "La importación de la clave pública");

  const listingResult = await runCommand(gpg, [
    ...commonArguments,
    "--with-colons",
    "--fixed-list-mode",
    "--fingerprint",
    "--fingerprint",
    "--list-keys"
  ], { cwd: workspaceRoot, env: environment, timeoutMs: processTimeoutMs, maxOutputBytes: maximumProcessOutputBytes });
  assertProcessSuccess(listingResult, "La inspección del keyring temporal");
  const importedKeyring = parsePrimaryKeyListing(listingResult.stdout);
  if (importedKeyring.primaryFingerprint !== expectedFingerprint.toUpperCase()) {
    throw new Error("El fingerprint de la clave importada no coincide con el lock");
  }

  const verifyResult = await runCommand(gpg, [
    ...commonArguments,
    "--proc-all-sigs",
    "--status-fd", "1",
    "--verify", privatePaths[1], privatePaths[2]
  ], { cwd: workspaceRoot, env: environment, timeoutMs: processTimeoutMs, maxOutputBytes: maximumProcessOutputBytes });
  assertProcessSuccess(verifyResult, "La verificación de la firma detached");
  return requireOneSignature(parseStatusLines(verifyResult.stdout), expectedFingerprint.toUpperCase(), importedKeyring);
}

export async function verifySmartmontoolsSource({
  lock,
  inputDirectory,
  gpgExecutable,
  lockSha256 = null,
  runCommand = runGpgProcess
}) {
  const { tool, source, signature, publicKey, expectedFingerprint } = smartmontoolsFromLock(lock);
  if (lockSha256 !== null && !/^[a-f0-9]{64}$/.test(lockSha256)) {
    throw new Error("lockSha256 debe ser un SHA-256 hexadecimal válido");
  }
  const gpg = await resolveGpgExecutable(gpgExecutable);
  const inputRoot = await resolveInputDirectory(inputDirectory);

  const sourceInput = await readPinnedAsset(inputRoot, source, lock.policy.maxDownloadBytes);
  const signatureInput = await readPinnedAsset(inputRoot, signature, lock.policy.maxDownloadBytes);
  const publicKeyInput = await readPinnedAsset(inputRoot, publicKey, lock.policy.maxDownloadBytes);
  const totalBytes = sourceInput.bytes.byteLength + signatureInput.bytes.byteLength + publicKeyInput.bytes.byteLength;
  if (totalBytes > lock.policy.maxTotalDownloadBytes) {
    throw new Error("El conjunto fuente/firma/clave supera el límite agregado del lock");
  }

  const workspace = await mkdtemp(join(tmpdir(), "soptraz-smartmontools-openpgp-"));
  try {
    await chmod(workspace, 0o700);
    const gpgHome = join(workspace, "gnupg");
    await mkdir(gpgHome, { mode: 0o700 });
    await chmod(gpgHome, 0o700);
    const privateSource = join(workspace, source.fileName);
    const privateSignature = join(workspace, signature.fileName);
    const privatePublicKey = join(workspace, publicKey.fileName);
    await Promise.all([
      writePrivateFile(privateSource, sourceInput.bytes),
      writePrivateFile(privateSignature, signatureInput.bytes),
      writePrivateFile(privatePublicKey, publicKeyInput.bytes)
    ]);

    const verification = await verifyDetachedSignatureForBuild({
      gpgExecutable: gpg,
      gpgHome,
      workspace,
      publicKeyPath: privatePublicKey,
      signaturePath: privateSignature,
      sourcePath: privateSource,
      expectedFingerprint,
      runCommand
    });

    return {
      schemaVersion: "1.0.0",
      toolId: tool.toolId,
      upstreamVersion: tool.upstreamVersion,
      lockSha256,
      verification: "openpgp-signature-verified",
      source: {
        fileName: source.fileName,
        bytes: sourceInput.bytes.byteLength,
        sha256: sourceInput.sha256
      },
      signature: {
        fileName: signature.fileName,
        bytes: signatureInput.bytes.byteLength,
        sha256: signatureInput.sha256
      },
      publicKey: {
        fileName: publicKey.fileName,
        bytes: publicKeyInput.bytes.byteLength,
        sha256: publicKeyInput.sha256,
        primaryFingerprint: verification.primaryFingerprint
      },
      signingFingerprint: verification.signingFingerprint,
      signatureCreatedAt: new Date(verification.signatureTimestamp * 1000).toISOString(),
      keyValidity: {
        checkedAt: new Date().toISOString(),
        validAtSignatureTime: true,
        primaryKeyExpiresAt: verification.primaryKeyExpiresAt === null
          ? null : new Date(verification.primaryKeyExpiresAt * 1000).toISOString(),
        signingKeyExpiresAt: verification.signingKeyExpiresAt === null
          ? null : new Date(verification.signingKeyExpiresAt * 1000).toISOString(),
        expiredAfterSigning: verification.expiredKeysAtVerification.map(key => ({
          fingerprint: key.fingerprint,
          expiredAt: new Date(key.expiresAt * 1000).toISOString()
        }))
      },
      historicalKeyExpiryAccepted: verification.historicalKeyExpiryAccepted,
      acquisitionMode: "developer-build-only",
      executionEnabled: false,
      tufImportEnabled: false
    };
  } finally {
    await rm(workspace, { recursive: true, force: true });
  }
}

function parseArguments(args) {
  const options = {
    lockPath: defaultLockPath,
    inputDirectory: defaultInputDirectory,
    gpgExecutable: null,
    json: false
  };
  const seen = new Set();
  for (let index = 0; index < args.length; index++) {
    const argument = args[index];
    if (argument === "--json") {
      if (seen.has(argument)) throw new Error("Opción repetida: --json");
      seen.add(argument);
      options.json = true;
      continue;
    }
    const mapping = new Map([
      ["--lock", "lockPath"],
      ["--input-dir", "inputDirectory"],
      ["--gpg", "gpgExecutable"]
    ]);
    const key = mapping.get(argument);
    if (!key || seen.has(argument) || index + 1 >= args.length || args[index + 1].startsWith("--")) {
      throw new Error("Argumentos inválidos. Uso: node scripts/toolpacks/verify-smartmontools-source.mjs --gpg /ruta/absoluta/gpg [--input-dir carpeta] [--lock archivo] [--json]");
    }
    seen.add(argument);
    options[key] = args[++index];
  }
  if (!options.gpgExecutable) throw new Error("Debe indicar --gpg con la ruta absoluta al ejecutable GnuPG");
  return options;
}

async function main() {
  const options = parseArguments(process.argv.slice(2));
  const lockBytes = await readFile(options.lockPath);
  const lock = JSON.parse(lockBytes.toString("utf8"));
  validateUpstreamLock(lock);
  const result = await verifySmartmontoolsSource({
    lock,
    lockSha256: createHash("sha256").update(lockBytes).digest("hex"),
    inputDirectory: options.inputDirectory,
    gpgExecutable: options.gpgExecutable
  });
  if (options.json) {
    console.log(JSON.stringify(result, null, 2));
  } else {
    console.log("Firma OpenPGP de " + result.toolId + " " + result.upstreamVersion + " verificada.");
    console.log("Fingerprint primario: " + result.publicKey.primaryFingerprint);
    console.log("SHA-256 de fuente, firma y clave coincide con upstream-lock.json.");
    console.log("Resultado solo para estación de build; no importa TUF ni ejecuta herramientas.");
  }
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}

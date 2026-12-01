import { createHash, randomUUID } from "node:crypto";
import { open, link, lstat, mkdir, realpath, unlink, readFile } from "node:fs/promises";
import { dirname, join, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { validateUpstreamLock, validateUpstreamLockFile } from "./validate-upstream-lock.mjs";

const scriptDirectory = dirname(fileURLToPath(import.meta.url));
const defaultLockPath = resolve(scriptDirectory, "../../toolpacks/field-v0.1/upstream-lock.json");
const redirectStatuses = new Set([301, 302, 303, 307, 308]);

function ensureHttpsAllowlisted(url, policy, allowRedirectHost = false) {
  if (!(url instanceof URL) || url.protocol !== "https:" || url.username || url.password || url.hash) {
    throw new Error("La URL del origen o redirección no cumple la política HTTPS");
  }
  if (url.port && url.port !== "443") throw new Error("El puerto de la URL no está permitido");
  const host = url.hostname.toLowerCase();
  const initialHosts = new Set(policy.allowHosts || []);
  const redirectHosts = new Set(policy.allowedRedirectHosts || []);
  const redirectSuffixes = policy.allowedRedirectHostSuffixes || [];
  const allowed = initialHosts.has(host) ||
    (allowRedirectHost && (redirectHosts.has(host) || redirectSuffixes.some(suffix => host.endsWith(suffix))));
  if (!allowed) throw new Error("La redirección apunta a un host fuera de la lista permitida");
}

function resolveAssetSelection(lock, options) {
  const selectors = Number(Boolean(options.toolId)) + Number(Boolean(options.assetId)) + Number(Boolean(options.all));
  if (selectors !== 1) throw new Error("Debe indicar exactamente una selección: --tool, --asset o --all");
  const selected = [];
  for (const tool of lock.tools) {
    if (options.toolId && tool.toolId !== options.toolId) continue;
    for (const asset of tool.assets) {
      if (options.assetId && asset.assetId !== options.assetId) continue;
      selected.push({ toolId: tool.toolId, asset });
    }
  }
  if (selected.length === 0) throw new Error("La selección no coincide con ningún asset fijado en el lock");
  if (options.assetId && selected.length !== 1) throw new Error("El identificador de asset debe ser único");
  return selected;
}

async function ensureSafeDirectory(directory) {
  const resolved = resolve(directory);
  await mkdir(resolved, { recursive: true, mode: 0o700 });
  const info = await lstat(resolved);
  if (!info.isDirectory() || info.isSymbolicLink()) {
    throw new Error("La carpeta de salida debe ser un directorio real, no un enlace simbólico");
  }
  return realpath(resolved);
}

async function ensureNoSymlinkPath(root, relativePath) {
  const segments = relativePath.split(sep);
  let current = root;
  for (const segment of segments.slice(0, -1)) {
    current = join(current, segment);
    try {
      const info = await lstat(current);
      if (info.isSymbolicLink() || !info.isDirectory()) {
        throw new Error("La ruta de salida contiene un directorio no permitido");
      }
    } catch (error) {
      if (error?.code !== "ENOENT") throw error;
      await mkdir(current, { mode: 0o700 });
    }
  }
  const finalPath = join(root, relativePath);
  try {
    const info = await lstat(finalPath);
    if (info.isSymbolicLink() || !info.isFile()) {
      throw new Error("El destino existe y no es un archivo regular");
    }
    throw new Error("El destino ya existe; la adquisición nunca sobrescribe archivos");
  } catch (error) {
    if (error?.code !== "ENOENT") throw error;
  }
  return finalPath;
}

async function fetchPinnedAsset(urlValue, policy, fetchImpl) {
  let current = new URL(urlValue);
  ensureHttpsAllowlisted(current, policy);
  let redirects = 0;
  while (true) {
    const response = await fetchImpl(current, {
      method: "GET",
      redirect: "manual",
      headers: { "accept-encoding": "identity" },
      signal: AbortSignal.timeout(policy.downloadTimeoutMs)
    });
    if (redirectStatuses.has(response.status)) {
      const location = response.headers.get("location");
      await response.body?.cancel();
      if (!location) throw new Error("La respuesta de redirección no contiene Location");
      if (redirects >= policy.maxRedirects) throw new Error("Se superó el límite de redirecciones");
      const next = new URL(location, current);
      ensureHttpsAllowlisted(next, policy, true);
      current = next;
      redirects++;
      continue;
    }
    if (response.status !== 200) {
      await response.body?.cancel();
      throw new Error("El servidor upstream respondió HTTP " + response.status);
    }
    ensureHttpsAllowlisted(current, policy, redirects > 0);
    return { response, finalHost: current.hostname, redirectCount: redirects };
  }
}

async function writeStreamAndHash(response, temporaryPath, perAssetLimit, remainingTotal) {
  const contentLength = response.headers.get("content-length");
  let declaredLength = null;
  if (contentLength !== null) {
    if (!/^[0-9]+$/.test(contentLength)) {
      await response.body?.cancel();
      throw new Error("Content-Length no válido");
    }
    const declared = Number(contentLength);
    if (!Number.isSafeInteger(declared) || declared > perAssetLimit || declared > remainingTotal) {
      await response.body?.cancel();
      throw new Error("El tamaño declarado supera el límite de descarga");
    }
    declaredLength = declared;
  }
  if (!response.body) throw new Error("El servidor no devolvió un cuerpo descargable");

  const handle = await open(temporaryPath, "wx", 0o600);
  const digest = createHash("sha256");
  let bytes = 0;
  try {
    for await (const chunk of response.body) {
      const buffer = Buffer.from(chunk);
      bytes += buffer.byteLength;
      if (bytes > perAssetLimit || bytes > remainingTotal) {
        throw new Error("El contenido superó el límite de descarga");
      }
      digest.update(buffer);
      let offset = 0;
      while (offset < buffer.length) {
        const result = await handle.write(buffer, offset, buffer.length - offset);
        if (result.bytesWritten <= 0) throw new Error("No se pudo escribir el archivo temporal");
        offset += result.bytesWritten;
      }
    }
    if (declaredLength !== null && bytes !== declaredLength) {
      throw new Error("El tamaño recibido no coincide con Content-Length");
    }
    await handle.sync();
  } catch (error) {
    await response.body.cancel().catch(() => {});
    await handle.close().catch(() => {});
    await unlink(temporaryPath).catch(() => {});
    throw error;
  }
  await handle.close();
  return { bytes, sha256: digest.digest("hex") };
}

async function publishWithoutReplace(temporaryPath, outputPath) {
  // A same-filesystem hard link is atomic and fails with EEXIST. There is
  // deliberately no rename/replace fallback on filesystems without hard links.
  await link(temporaryPath, outputPath);
  try {
    await unlink(temporaryPath);
  } catch (error) {
    await unlink(outputPath).catch(() => {});
    throw error;
  }
}

export async function acquireUpstreamAssets({
  lock,
  outputDirectory,
  toolId = null,
  assetId = null,
  all = false,
  lockSha256 = null,
  fetchImpl = globalThis.fetch
}) {
  validateUpstreamLock(lock);
  const effectiveLockSha256 = lockSha256 ?? createHash("sha256").update(JSON.stringify(lock)).digest("hex");
  if (!/^[a-f0-9]{64}$/.test(effectiveLockSha256)) {
    throw new Error("lockSha256 debe ser un SHA-256 hexadecimal válido");
  }
  if (typeof fetchImpl !== "function") throw new Error("No hay un cliente HTTPS disponible");
  const selected = resolveAssetSelection(lock, { toolId, assetId, all });
  const root = await ensureSafeDirectory(outputDirectory);
  const receiptPath = join(root, "acquisition-receipt.json");
  try {
    await lstat(receiptPath);
    throw new Error("Ya existe un recibo de adquisición; no se sobrescribe");
  } catch (error) {
    if (error?.code !== "ENOENT") throw error;
  }

  const receipt = {
    schemaVersion: "1.0.0",
    lockId: lock.lockId,
    lockSha256: effectiveLockSha256,
    generatedAt: new Date().toISOString(),
    acquisitionMode: "developer-build-only",
    executionEnabled: false,
    assets: []
  };
  const publishedPaths = [];
  let totalBytes = 0;
  let receiptTemporary = null;
  try {
    for (const item of selected) {
      const selectedToolId = item.toolId;
      const asset = item.asset;
      const relativePath = selectedToolId + sep + asset.fileName;
      const outputPath = await ensureNoSymlinkPath(root, relativePath);
      const temporaryPath = outputPath + ".part-" + randomUUID();
      const fetched = await fetchPinnedAsset(asset.url, lock.policy, fetchImpl);
      const downloaded = await writeStreamAndHash(
        fetched.response,
        temporaryPath,
        lock.policy.maxDownloadBytes,
        lock.policy.maxTotalDownloadBytes - totalBytes
      );
      if (downloaded.sha256 !== asset.sha256) {
        await unlink(temporaryPath).catch(() => {});
        throw new Error("SHA-256 no coincide para " + asset.assetId + "; el archivo temporal fue descartado");
      }
      try {
        await publishWithoutReplace(temporaryPath, outputPath);
      } catch (error) {
        await unlink(temporaryPath).catch(() => {});
        if (error?.code === "EEXIST") {
          throw new Error("El asset " + asset.assetId + " ya existe; no se sobrescribió");
        }
        throw error;
      }
      publishedPaths.push(outputPath);
      totalBytes += downloaded.bytes;
      receipt.assets.push({
        toolId: selectedToolId,
        assetId: asset.assetId,
        fileName: asset.fileName,
        kind: asset.kind,
        os: asset.os,
        architecture: asset.architecture,
        bytes: downloaded.bytes,
        sha256: downloaded.sha256,
        initialHost: new URL(asset.url).hostname,
        finalHost: fetched.finalHost,
        redirectCount: fetched.redirectCount,
        verification: "sha256-matched",
        executed: false
      });
    }

    receiptTemporary = receiptPath + ".part-" + randomUUID();
    const receiptHandle = await open(receiptTemporary, "wx", 0o600);
    try {
      await receiptHandle.writeFile(JSON.stringify(receipt, null, 2) + "\n");
      await receiptHandle.sync();
    } finally {
      await receiptHandle.close();
    }
    await publishWithoutReplace(receiptTemporary, receiptPath);
    return { receiptPath, assets: receipt.assets, totalBytes };
  } catch (error) {
    if (receiptTemporary) await unlink(receiptTemporary).catch(() => {});
    for (const outputPath of publishedPaths.reverse()) {
      await unlink(outputPath).catch(() => {});
    }
    throw error;
  }
}

function parseArguments(args) {
  const options = { lockPath: defaultLockPath, outputDirectory: ".field-toolpack-artifacts", toolId: null, assetId: null, all: false };
  const seen = new Set();
  for (let i = 0; i < args.length; i++) {
    const argument = args[i];
    if (argument === "--all") {
      if (seen.has(argument)) throw new Error("Opción repetida: --all");
      seen.add(argument);
      options.all = true;
      continue;
    }
    const keys = new Map([
      ["--lock", "lockPath"],
      ["--output", "outputDirectory"],
      ["--tool", "toolId"],
      ["--asset", "assetId"]
    ]);
    const key = keys.get(argument);
    if (!key || seen.has(argument) || i + 1 >= args.length || args[i + 1].startsWith("--")) {
      throw new Error("Argumentos inválidos. Uso: node scripts/toolpacks/acquire-upstream-lock.mjs (--tool ID | --asset ID | --all) [--lock archivo] [--output carpeta]");
    }
    seen.add(argument);
    options[key] = args[++i];
  }
  if (Number(Boolean(options.toolId)) + Number(Boolean(options.assetId)) + Number(Boolean(options.all)) !== 1) {
    throw new Error("Debe indicar exactamente una selección: --tool, --asset o --all");
  }
  return options;
}

async function main() {
  const options = parseArguments(process.argv.slice(2));
  await validateUpstreamLockFile(options.lockPath);
  const lockBytes = await readFile(options.lockPath);
  const lock = JSON.parse(lockBytes.toString("utf8"));
  const result = await acquireUpstreamAssets({
    lock,
    lockSha256: createHash("sha256").update(lockBytes).digest("hex"),
    outputDirectory: options.outputDirectory,
    toolId: options.toolId,
    assetId: options.assetId,
    all: options.all
  });
  console.log("Descarga verificada: " + result.assets.length + " asset(s), " + result.totalBytes + " byte(s). Recibo: " + result.receiptPath);
  console.log("Los archivos no fueron extraídos ni ejecutados. La importación TUF y el uso offline last-known-good siguen deshabilitados.");
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  main().catch(error => {
    console.error(error.message);
    process.exitCode = 1;
  });
}

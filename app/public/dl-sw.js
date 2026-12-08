const prefix = "/__dl/";
const apiBase = (new URLSearchParams(self.location.search).get("api") || "").trim().replace(/\/+$/, "");
const infoTtl = 10 * 60 * 1000;
const blockSize = 16;
const cache = new Map();
const keyCache = new Map();

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

function decodeBase64Url(text) {
  const normal = text.replace(/=+$/, "").replace(/-/g, "+").replace(/_/g, "/");
  const raw = atob(normal + "=".repeat((4 - (normal.length % 4)) % 4));
  const out = new Uint8Array(raw.length);
  for (let index = 0; index < raw.length; index += 1) out[index] = raw.charCodeAt(index);
  return out;
}

async function loadKeys(info) {
  const cached = keyCache.get(info.key);
  if (cached) return cached;
  const comp = decodeBase64Url(info.key);
  const aesKey = new Uint8Array(16);
  for (let index = 0; index < 16; index += 1) aesKey[index] = comp[index] ^ comp[16 + index];
  const key = await crypto.subtle.importKey("raw", aesKey, "AES-CTR", false, ["encrypt"]);
  const keys = { key, nonce: comp.slice(16, 24) };
  keyCache.set(info.key, keys);
  if (keyCache.size > 32) keyCache.delete(keyCache.keys().next().value);
  return keys;
}

function counterBlock(nonce, position) {
  const block = new Uint8Array(blockSize);
  block.set(nonce, 0);
  const view = new DataView(block.buffer);
  const index = Math.floor(position / blockSize);
  view.setUint32(8, Math.floor(index / 0x100000000));
  view.setUint32(12, index >>> 0);
  return block;
}

function decryptStream(keys, alignedStart, skip) {
  let position = alignedStart;
  let toSkip = skip;
  let carry = new Uint8Array(0);
  const emit = async (data, controller) => {
    const plain = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-CTR", counter: counterBlock(keys.nonce, position), length: 64 }, keys.key, data));
    position += data.length;
    if (toSkip > 0) {
      const drop = Math.min(toSkip, plain.length);
      toSkip -= drop;
      if (drop === plain.length) return;
      controller.enqueue(plain.subarray(drop));
      return;
    }
    controller.enqueue(plain);
  };
  return new TransformStream({
    async transform(chunk, controller) {
      let data = chunk;
      if (carry.length > 0) {
        data = new Uint8Array(carry.length + chunk.length);
        data.set(carry, 0);
        data.set(chunk, carry.length);
      }
      const whole = data.length - (data.length % blockSize);
      carry = data.slice(whole);
      if (whole > 0) await emit(data.subarray(0, whole), controller);
    },
    async flush(controller) {
      if (carry.length > 0) {
        const rest = carry;
        carry = new Uint8Array(0);
        await emit(rest, controller);
      }
    },
  });
}

async function loadInfo(accountId, nodeId, force) {
  const id = accountId + "/" + nodeId;
  const hit = cache.get(id);
  if (!force && hit && Date.now() - hit.at < infoTtl) return hit.info;
  const response = await fetch(apiBase + "/api/files/" + encodeURIComponent(accountId) + "/" + encodeURIComponent(nodeId) + "/direct", { credentials: "include" });
  if (!response.ok) {
    cache.delete(id);
    let message = "Gagal menyiapkan unduhan";
    try {
      const data = await response.json();
      if (data && data.message) message = data.message;
    } catch {
      message = "Gagal menyiapkan unduhan";
    }
    const failure = new Error(message);
    failure.status = response.status;
    throw failure;
  }
  const info = await response.json();
  cache.set(id, { info, at: Date.now() });
  if (cache.size > 64) cache.delete(cache.keys().next().value);
  return info;
}

function parseRange(header, size) {
  if (!header) return null;
  const match = /^bytes=(\d*)-(\d*)$/.exec(header.trim());
  if (!match) return "invalid";
  let start;
  let end;
  if (match[1] === "") {
    if (match[2] === "") return "invalid";
    const length = Math.min(Number(match[2]), size);
    start = size - length;
    end = size - 1;
  } else {
    start = Number(match[1]);
    end = match[2] === "" ? size - 1 : Math.min(Number(match[2]), size - 1);
  }
  if (start >= size || start > end) return "invalid";
  return { start, end };
}

function contentDisposition(name, attachment) {
  const safe = name.replace(/[\r\n"\\]/g, "_").replace(/[^\x20-\x7e]/g, "_");
  return (attachment ? "attachment" : "inline") + "; filename=\"" + safe + "\"; filename*=UTF-8''" + encodeURIComponent(name).replace(/['()*]/g, (char) => "%" + char.charCodeAt(0).toString(16).toUpperCase());
}

async function fetchRange(accountId, nodeId, start, end) {
  let info = await loadInfo(accountId, nodeId, false);
  for (let attempt = 0; attempt < 2; attempt += 1) {
    const upstream = await fetch(info.url.replace(/^http:\/\//i, "https://").replace(/\/+$/, "") + "/" + start + "-" + end);
    if ((upstream.status === 403 || upstream.status === 404 || upstream.status === 509) && attempt === 0) {
      info = await loadInfo(accountId, nodeId, true);
      continue;
    }
    return { upstream, info };
  }
  throw new Error("Gagal mengambil berkas dari MEGA");
}

function textResponse(message, status) {
  return new Response(JSON.stringify({ message }), { status, headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" } });
}

async function serve(request) {
  const url = new URL(request.url);
  const parts = url.pathname.slice(prefix.length).split("/").filter(Boolean).map(decodeURIComponent);
  if (parts.length !== 2) return textResponse("Alamat berkas tidak valid", 400);
  const accountId = parts[0];
  const nodeId = parts[1];
  let info;
  try {
    info = await loadInfo(accountId, nodeId, false);
  } catch (error) {
    return textResponse(error.message || "Gagal menyiapkan unduhan", error.status && error.status >= 400 ? error.status : 502);
  }
  const attachment = url.searchParams.get("dl") === "1" || info.inlineSafe === false;
  const baseHeaders = {
    "Accept-Ranges": "bytes",
    "Content-Type": info.mime || "application/octet-stream",
    "Content-Disposition": contentDisposition(info.name, attachment),
    "Cache-Control": "private, no-store",
    "X-Content-Type-Options": "nosniff",
  };
  const size = info.size;
  if (size === 0) {
    if (request.method === "HEAD") return new Response(null, { status: 200, headers: { ...baseHeaders, "Content-Length": "0" } });
    return new Response(new Uint8Array(0), { status: 200, headers: { ...baseHeaders, "Content-Length": "0" } });
  }
  const range = parseRange(request.headers.get("Range"), size);
  if (range === "invalid") {
    return new Response(null, { status: 416, headers: { ...baseHeaders, "Content-Range": "bytes */" + size } });
  }
  const start = range ? range.start : 0;
  const end = range ? range.end : size - 1;
  const length = end - start + 1;
  const headers = { ...baseHeaders, "Content-Length": String(length) };
  if (range) headers["Content-Range"] = "bytes " + start + "-" + end + "/" + size;
  const status = range ? 206 : 200;
  if (request.method === "HEAD") return new Response(null, { status, headers });
  const alignedStart = start - (start % blockSize);
  let result;
  try {
    result = await fetchRange(accountId, nodeId, alignedStart, end);
  } catch {
    return textResponse("Gagal mengambil berkas dari MEGA", 502);
  }
  if (!result.upstream.ok || !result.upstream.body) return textResponse("MEGA menolak permintaan unduhan (" + result.upstream.status + ")", 502);
  const keys = await loadKeys(result.info);
  const body = result.upstream.body.pipeThrough(decryptStream(keys, alignedStart, start - alignedStart));
  return new Response(body, { status, headers });
}

self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (url.origin !== self.location.origin || !url.pathname.startsWith(prefix)) return;
  if (event.request.method !== "GET" && event.request.method !== "HEAD") return;
  event.respondWith(serve(event.request));
});

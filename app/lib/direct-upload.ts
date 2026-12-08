import { ApiRequestError, apiUrl, requestJson } from "@/lib/api-client";
import { FileMac, b64urlEncode, chunkLayout, ctrApply, importCipherKeys, randomBytes, type Bytes, type ChunkSpan } from "@/lib/mega-crypto";
import type { FileItem } from "@/lib/types";

export type DirectTarget = { account: string; folder: string | null };

export type DirectUploadOptions = {
  onProgress: (loaded: number) => void;
  signal?: AbortSignal;
};

type InitResponse = {
  sessionId: string;
  accountId: string;
  accountLabel: string;
  uploadUrl: string;
  jobId: string;
};

type Prepared = { span: ChunkSpan; body: Bytes };

const maxAttempts = 3;
const retryDelays = [600, 1500, 3500];
const progressInterval = 1000;

export class DirectUnavailableError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "DirectUnavailableError";
  }
}

class ChunkNetworkError extends Error {}

class ChunkRejectedError extends Error {
  status: number;

  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

function secureUrl(url: string): string {
  return url.replace(/^http:\/\//i, "https://").replace(/\/+$/, "");
}

function abortError(): ApiRequestError {
  return new ApiRequestError("Unggahan dibatalkan", -1);
}

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(abortError());
    };
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

function postChunk(url: string, body: Bytes, signal: AbortSignal | undefined, onBytes: (sent: number) => void): Promise<string> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    const request = new XMLHttpRequest();
    const onAbort = () => request.abort();
    const cleanup = () => signal?.removeEventListener("abort", onAbort);
    request.open("POST", url);
    request.responseType = "text";
    request.upload.onprogress = (event) => onBytes(event.loaded);
    request.onload = () => {
      cleanup();
      const text = request.responseText.trim();
      if (request.status < 200 || request.status >= 300) {
        reject(new ChunkRejectedError(`Penyimpanan MEGA menolak potongan berkas (${request.status})`, request.status));
        return;
      }
      if (/^-\d+$/.test(text)) {
        reject(new ChunkRejectedError(`Penyimpanan MEGA menolak potongan berkas (kode ${text})`, 200));
        return;
      }
      resolve(text);
    };
    request.onerror = () => {
      cleanup();
      reject(new ChunkNetworkError("Koneksi ke penyimpanan MEGA gagal"));
    };
    request.ontimeout = request.onerror;
    request.onabort = () => {
      cleanup();
      reject(abortError());
    };
    signal?.addEventListener("abort", onAbort, { once: true });
    request.send(body);
  });
}

async function sendWithRetry(url: string, body: Bytes, signal: AbortSignal | undefined, onBytes: (sent: number) => void): Promise<string> {
  let lastError: unknown = null;
  for (let attempt = 0; attempt < maxAttempts; attempt += 1) {
    try {
      onBytes(0);
      return await postChunk(url, body, signal, onBytes);
    } catch (error) {
      if (error instanceof ApiRequestError) throw error;
      lastError = error;
      if (attempt < maxAttempts - 1) await sleep(retryDelays[attempt], signal);
    }
  }
  throw lastError;
}

function cancelSession(sessionId: string) {
  void fetch(apiUrl(`/api/upload/direct/${encodeURIComponent(sessionId)}`), { method: "DELETE", credentials: "include" }).catch(() => undefined);
}

function shouldFallbackInit(error: unknown): boolean {
  return error instanceof ApiRequestError && (error.status === 404 || error.status === 405 || error.status === 501);
}

export async function uploadDirect(file: File, target: DirectTarget, options: DirectUploadOptions): Promise<FileItem> {
  const { signal, onProgress } = options;
  if (typeof crypto === "undefined" || !crypto.subtle) throw new DirectUnavailableError("Peramban ini tidak mendukung enkripsi langsung");
  if (signal?.aborted) throw abortError();

  let session: InitResponse;
  try {
    session = await requestJson<InitResponse>(
      "/api/upload/direct/init",
      { method: "POST", body: JSON.stringify({ account: target.account, folder: target.folder ?? "root", name: file.name, size: file.size }), signal },
      "Gagal memulai unggahan",
    );
  } catch (error) {
    if (signal?.aborted) throw abortError();
    if (shouldFallbackInit(error)) throw new DirectUnavailableError("Server belum mendukung unggah langsung");
    throw error;
  }

  const uploadUrl = secureUrl(session.uploadUrl);
  const aesKey = randomBytes(16);
  const nonce = randomBytes(8);
  let done = 0;
  let lastReport = 0;
  let reportTimer: ReturnType<typeof setTimeout> | null = null;

  const sendProgress = () => {
    reportTimer = null;
    lastReport = Date.now();
    void fetch(apiUrl(`/api/upload/direct/${encodeURIComponent(session.sessionId)}`), {
      method: "PATCH",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ bytesDone: done }),
    }).catch(() => undefined);
  };

  const scheduleProgress = () => {
    if (reportTimer) return;
    const wait = Math.max(0, progressInterval - (Date.now() - lastReport));
    reportTimer = setTimeout(sendProgress, wait);
  };

  try {
    const keys = await importCipherKeys(aesKey, nonce);
    const mac = new FileMac(keys);
    const ctrKey = keys.ctr;
    const spans = chunkLayout(file.size);

    const prepare = async (span: ChunkSpan): Promise<Prepared> => {
      const plain = new Uint8Array(await file.slice(span.position, span.position + span.size).arrayBuffer());
      await mac.addChunk(plain);
      return { span, body: await ctrApply(ctrKey, nonce, span.position, plain) };
    };

    let completion = "";
    if (spans.length === 0) {
      completion = await sendWithRetry(`${uploadUrl}/0`, new Uint8Array(0), signal, () => undefined);
    } else {
      let next: Promise<Prepared> = prepare(spans[0]);
      for (let index = 0; index < spans.length; index += 1) {
        const current = await next;
        if (signal?.aborted) throw abortError();
        if (index + 1 < spans.length) {
          next = prepare(spans[index + 1]);
          next.catch(() => undefined);
        }
        const base = done;
        const text = await sendWithRetry(`${uploadUrl}/${current.span.position}`, current.body, signal, (sent) => {
          onProgress(Math.min(file.size, base + sent));
        });
        done = base + current.span.size;
        onProgress(done);
        scheduleProgress();
        if (index === spans.length - 1) completion = text;
      }
    }
    if (!completion) throw new ApiRequestError("MEGA tidak mengembalikan token penyelesaian unggahan", 502);

    if (reportTimer) clearTimeout(reportTimer);
    reportTimer = null;
    const data = await requestJson<{ item: FileItem }>(
      `/api/upload/direct/${encodeURIComponent(session.sessionId)}/complete`,
      {
        method: "POST",
        body: JSON.stringify({ completion, key: b64urlEncode(aesKey), nonce: b64urlEncode(nonce), mac: b64urlEncode(mac.finish()) }),
        signal,
      },
      "Gagal menyelesaikan unggahan",
    );
    onProgress(file.size);
    return data.item;
  } catch (error) {
    if (reportTimer) clearTimeout(reportTimer);
    cancelSession(session.sessionId);
    if (signal?.aborted) throw abortError();
    if (error instanceof ChunkNetworkError && done === 0) {
      throw new DirectUnavailableError("Peramban tidak dapat menjangkau penyimpanan MEGA secara langsung");
    }
    if (error instanceof ChunkNetworkError) throw new ApiRequestError("Koneksi ke penyimpanan MEGA terputus. Coba lagi.", 0);
    if (error instanceof ChunkRejectedError) throw new ApiRequestError(error.message, error.status);
    throw error;
  }
}

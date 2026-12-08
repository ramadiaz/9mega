import { ApiRequestError, apiUrl } from "@/lib/api-client";
import { b64urlDecode, createCtrTransform, importCtrKey, unpackFileKey } from "@/lib/mega-crypto";
import type { NodeRef } from "@/lib/types";
import { ZipWriter, type ZipSink } from "@/lib/zip-writer";

const gibibyte = 1024 * 1024 * 1024;

export type ZipPlanEntry = {
  path: string;
  accountId: string;
  nodeId: string;
  size: number;
  url: string;
  key: string;
};

export type ZipPlan = { entries: ZipPlanEntry[]; totalBytes: number };

export type ZipProgress = {
  active: boolean;
  done: number;
  total: number;
  current: string;
  fileIndex: number;
  fileCount: number;
};

export function blobSink(): { sink: ZipSink; result: () => Blob } {
  const parts: Uint8Array<ArrayBuffer>[] = [];
  return {
    sink: {
      write: async (chunk) => {
        parts.push(chunk.slice());
      },
      close: async () => undefined,
      abort: async () => {
        parts.length = 0;
      },
    },
    result: () => new Blob(parts, { type: "application/zip" }),
  };
}

type PickerWindow = {
  showSaveFilePicker?: (options: { suggestedName: string; types: { description: string; accept: Record<string, string[]> }[] }) => Promise<{
    createWritable: () => Promise<WritableStream<Uint8Array> & { close: () => Promise<void>; abort: () => Promise<void> }>;
  }>;
};

export function pickerSupported(): boolean {
  return typeof window !== "undefined" && typeof (window as unknown as PickerWindow).showSaveFilePicker === "function";
}

export async function openFileSink(name: string): Promise<ZipSink> {
  const picker = (window as unknown as PickerWindow).showSaveFilePicker;
  if (!picker) throw new Error("Peramban tidak mendukung penyimpanan langsung ke disk");
  const handle = await picker.call(window, { suggestedName: name, types: [{ description: "Arsip ZIP", accept: { "application/zip": [".zip"] } }] });
  const stream = await handle.createWritable();
  const writer = stream.getWriter();
  return {
    write: (chunk) => writer.write(chunk),
    close: () => writer.close(),
    abort: () => writer.abort().catch(() => undefined),
  };
}

let progress: ZipProgress = { active: false, done: 0, total: 0, current: "", fileIndex: 0, fileCount: 0 };
const listeners = new Set<() => void>();

function publish(next: ZipProgress) {
  progress = next;
  listeners.forEach((listener) => listener());
}

export const zipProgress = {
  subscribe(listener: () => void) {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  getSnapshot: () => progress,
};

export async function fetchZipPlan(items: NodeRef[]): Promise<ZipPlan> {
  let response: Response;
  try {
    response = await fetch(apiUrl("/api/files/zip/plan"), {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ items }),
    });
  } catch {
    throw new ApiRequestError("Tidak dapat terhubung ke server. Periksa koneksi lalu coba lagi.", 0);
  }
  if (!response.ok) {
    let message = "Gagal menyiapkan arsip ZIP";
    try {
      const data = (await response.json()) as { message?: string };
      if (data.message) message = data.message;
    } catch {
      message = "Gagal menyiapkan arsip ZIP";
    }
    throw new ApiRequestError(message, response.status);
  }
  return (await response.json()) as ZipPlan;
}

async function entryStream(entry: ZipPlanEntry): Promise<ReadableStream<Uint8Array> | null> {
  if (entry.size === 0) return null;
  const parts = unpackFileKey(b64urlDecode(entry.key));
  const key = await importCtrKey(parts.aesKey);
  const response = await fetch(`${entry.url.replace(/^http:\/\//i, "https://").replace(/\/+$/, "")}/0-${entry.size - 1}`);
  if (!response.ok || !response.body) throw new ApiRequestError(`MEGA menolak permintaan unduhan ${entry.path} (${response.status})`, response.status);
  return response.body.pipeThrough(createCtrTransform(key, parts.nonce, 0, 0));
}

export type ZipOutcome = "saved" | "fallback" | "cancelled";

export type ZipHooks = {
  onNotice: (message: string) => void;
  proxyToBlob: () => Promise<void>;
};

function isNetworkFailure(error: unknown): boolean {
  return error instanceof TypeError;
}

export async function downloadZipDirect(items: NodeRef[], hooks: ZipHooks): Promise<ZipOutcome> {
  let sink: ZipSink | null = null;
  let blob: ReturnType<typeof blobSink> | null = null;
  if (pickerSupported()) {
    try {
      sink = await openFileSink("arsip.zip");
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") return "cancelled";
      sink = null;
    }
  }
  let plan: ZipPlan;
  try {
    plan = await fetchZipPlan(items);
  } catch (error) {
    await sink?.abort();
    throw error;
  }
  if (!sink) {
    if (plan.totalBytes >= gibibyte) {
      hooks.onNotice("Arsip besar dan peramban tidak bisa menyimpan langsung ke disk, memakai jalur lewat server.");
      await hooks.proxyToBlob();
      return "fallback";
    }
    blob = blobSink();
    sink = blob.sink;
  }

  const total = plan.entries.reduce((sum, entry) => sum + entry.size, 0);
  let done = 0;
  const writer = new ZipWriter(sink);
  try {
    for (let index = 0; index < plan.entries.length; index += 1) {
      const entry = plan.entries[index];
      publish({ active: true, done, total, current: entry.path, fileIndex: index + 1, fileCount: plan.entries.length });
      const source = await entryStream(entry);
      await writer.addFile(entry.path, entry.size, source, (count) => {
        done += count;
        publish({ active: true, done, total, current: entry.path, fileIndex: index + 1, fileCount: plan.entries.length });
      });
    }
    await writer.finish();
  } catch (error) {
    await sink.abort();
    publish({ active: false, done: 0, total: 0, current: "", fileIndex: 0, fileCount: 0 });
    if (isNetworkFailure(error) && done === 0) {
      hooks.onNotice("Peramban tidak dapat menjangkau MEGA secara langsung, memakai jalur lewat server.");
      await hooks.proxyToBlob();
      return "fallback";
    }
    throw error;
  }
  publish({ active: false, done: 0, total: 0, current: "", fileIndex: 0, fileCount: 0 });
  if (blob) {
    const url = URL.createObjectURL(blob.result());
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "arsip.zip";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }
  return "saved";
}

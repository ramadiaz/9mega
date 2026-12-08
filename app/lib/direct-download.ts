import { apiUrl } from "@/lib/api-client";
import { b64urlDecode, createCtrTransform, importCtrKey, unpackFileKey } from "@/lib/mega-crypto";
import type { FileItem } from "@/lib/types";

export type DirectInfo = {
  url: string;
  size: number;
  name: string;
  key: string;
  mime: string;
  inlineSafe: boolean;
};

type NodeId = Pick<FileItem, "accountId" | "id">;

export function downloadWorkerActive(): boolean {
  return typeof navigator !== "undefined" && "serviceWorker" in navigator && navigator.serviceWorker.controller !== null;
}

export async function registerDownloadWorker(): Promise<boolean> {
  if (typeof navigator === "undefined" || !("serviceWorker" in navigator) || !window.isSecureContext) return false;
  try {
    await navigator.serviceWorker.register(`/dl-sw.js?api=${encodeURIComponent(process.env.NEXT_PUBLIC_API_URL ?? "")}`, { scope: "/" });
    return true;
  } catch {
    return false;
  }
}

function proxyUrl(item: NodeId): string {
  return apiUrl(`/api/files/${encodeURIComponent(item.accountId)}/${encodeURIComponent(item.id)}/download`);
}

function workerUrl(item: NodeId): string {
  return `/__dl/${encodeURIComponent(item.accountId)}/${encodeURIComponent(item.id)}`;
}

export function previewSource(item: NodeId): string {
  return downloadWorkerActive() ? workerUrl(item) : `${proxyUrl(item)}?inline=1`;
}

export function downloadSource(item: NodeId): string {
  return downloadWorkerActive() ? `${workerUrl(item)}?dl=1` : proxyUrl(item);
}

export async function fetchDirectInfo(item: NodeId, signal?: AbortSignal): Promise<DirectInfo> {
  const response = await fetch(apiUrl(`/api/files/${encodeURIComponent(item.accountId)}/${encodeURIComponent(item.id)}/direct`), { credentials: "include", signal });
  if (!response.ok) {
    let message = "Failed to prepare download";
    try {
      const data = (await response.json()) as { message?: string };
      if (data.message) message = data.message;
    } catch {
      message = "Failed to prepare download";
    }
    throw new Error(message);
  }
  return (await response.json()) as DirectInfo;
}

export async function openDecryptedStream(url: string, compositeKey: string, size: number, signal?: AbortSignal): Promise<ReadableStream<Uint8Array>> {
  if (size === 0) return new ReadableStream({ start: (controller) => controller.close() });
  const parts = unpackFileKey(b64urlDecode(compositeKey));
  const key = await importCtrKey(parts.aesKey);
  const response = await fetch(`${url.replace(/^http:\/\//i, "https://").replace(/\/+$/, "")}/0-${size - 1}`, { signal });
  if (!response.ok || !response.body) throw new Error(`MEGA menolak permintaan unduhan (${response.status})`);
  return response.body.pipeThrough(createCtrTransform(key, parts.nonce, 0, 0));
}

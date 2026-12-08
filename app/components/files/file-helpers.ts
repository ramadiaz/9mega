import { ApiRequestError, apiUrl } from "@/lib/api-client";
import { downloadZipDirect } from "@/lib/direct-zip";
import { downloadSource, previewSource } from "@/lib/direct-download";
import type { FileItem, NodeRef } from "@/lib/types";

export type SortKey = "name" | "size" | "date";

export type SortState = { key: SortKey; dir: "asc" | "desc" } | null;

export function nodeKey(item: Pick<FileItem, "accountId" | "id">): string {
  return `${item.accountId}/${item.id}`;
}

export function toRef(item: Pick<FileItem, "accountId" | "id">): NodeRef {
  return { accountId: item.accountId, nodeId: item.id };
}

export function nodeUrl(item: Pick<FileItem, "accountId" | "id">): string {
  return `/api/files/${encodeURIComponent(item.accountId)}/${encodeURIComponent(item.id)}`;
}

export function inlineUrl(item: Pick<FileItem, "accountId" | "id">): string {
  return previewSource(item);
}

export function fileDownloadUrl(item: Pick<FileItem, "accountId" | "id">): string {
  return downloadSource(item);
}

export function triggerDownload(url: string, name?: string) {
  const anchor = document.createElement("a");
  anchor.href = url;
  if (name) anchor.download = name;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}

async function downloadZipProxy(items: Pick<FileItem, "accountId" | "id">[]) {
  let response: Response;
  try {
    response = await fetch(apiUrl("/api/files/zip"), {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ items: items.map(toRef) }),
    });
  } catch {
    throw new ApiRequestError("Cannot reach the server. Check your connection and try again.", 0);
  }
  if (!response.ok) {
    let message = "Failed to create ZIP archive";
    try {
      const data = (await response.json()) as { message?: string };
      if (data.message) message = data.message;
    } catch {
      message = "Failed to create ZIP archive";
    }
    throw new ApiRequestError(message, response.status);
  }
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  triggerDownload(url, "archive.zip");
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

export async function downloadZip(items: Pick<FileItem, "accountId" | "id">[], onNotice: (message: string) => void = () => undefined) {
  if (typeof crypto === "undefined" || !crypto.subtle) {
    await downloadZipProxy(items);
    return;
  }
  try {
    await downloadZipDirect(items.map(toRef), { onNotice, proxyToBlob: () => downloadZipProxy(items) });
  } catch (error) {
    if (error instanceof ApiRequestError && (error.status === 404 || error.status === 405 || error.status === 501)) {
      onNotice("Direct archive is not available yet, using the server route.");
      await downloadZipProxy(items);
      return;
    }
    throw error;
  }
}

export function sortItems(items: FileItem[], sort: SortState, keepFoldersFirst: boolean): FileItem[] {
  if (!sort) return items;
  const direction = sort.dir === "asc" ? 1 : -1;
  return [...items].sort((a, b) => {
    if (keepFoldersFirst && a.directory !== b.directory) return a.directory ? -1 : 1;
    let result = 0;
    if (sort.key === "name") result = a.name.localeCompare(b.name, "en", { numeric: true, sensitivity: "base" });
    else if (sort.key === "size") result = (a.size ?? 0) - (b.size ?? 0);
    else result = (a.timestamp ?? 0) - (b.timestamp ?? 0);
    return result * direction;
  });
}

import { errorMessage, requestJson } from "@/lib/api-client";
import type { FileItem, FolderTarget } from "@/lib/types";
import { nodeUrl, toRef } from "@/components/files/file-helpers";

export type BatchResult = { ok: number; failed: number; message: string | null };

export async function runBatch<T>(items: T[], action: (item: T) => Promise<unknown>): Promise<BatchResult> {
  const results = await Promise.allSettled(items.map(action));
  let message: string | null = null;
  let failed = 0;
  for (const result of results) {
    if (result.status === "rejected") {
      failed += 1;
      message ??= errorMessage(result.reason, "Operasi gagal");
    }
  }
  return { ok: results.length - failed, failed, message };
}

export function removeNode(item: FileItem, permanent: boolean) {
  return requestJson<{ ok: boolean }>(`${nodeUrl(item)}${permanent ? "?permanent=1" : ""}`, { method: "DELETE" }, "Gagal menghapus");
}

export function restoreNode(item: FileItem) {
  return requestJson<{ ok: boolean }>(`${nodeUrl(item)}/restore`, { method: "POST" }, "Gagal memulihkan");
}

export function patchNode(item: FileItem, body: { name?: string; favorite?: boolean }) {
  return requestJson<{ item: FileItem }>(nodeUrl(item), { method: "PATCH", body: JSON.stringify(body) }, "Gagal memperbarui berkas");
}

export function shareNode(item: FileItem) {
  return requestJson<{ url: string }>(`${nodeUrl(item)}/share`, { method: "POST" }, "Gagal membuat tautan");
}

export function unshareNode(item: FileItem) {
  return requestJson<{ ok: boolean }>(`${nodeUrl(item)}/share`, { method: "DELETE" }, "Gagal mencabut tautan");
}

export function transferNodes(operation: "move" | "copy", items: FileItem[], target: FolderTarget) {
  return requestJson<{ jobId: string | null; done: boolean }>(
    "/api/files/transfer",
    { method: "POST", body: JSON.stringify({ operation, items: items.map(toRef), target }) },
    operation === "move" ? "Gagal memindahkan" : "Gagal menyalin",
  );
}

export function emptyTrash(accountId?: string) {
  return requestJson<{ ok: boolean }>("/api/trash/empty", { method: "POST", body: JSON.stringify(accountId ? { accountId } : {}) }, "Gagal mengosongkan sampah");
}

export function createFolder(accountId: string, parentId: string | null, name: string) {
  return requestJson<{ item: FileItem }>("/api/files/folder", { method: "POST", body: JSON.stringify({ accountId, parentId, name }) }, "Gagal membuat folder");
}

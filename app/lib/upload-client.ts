import { ApiRequestError, apiUrl, errorMessage, requestJson } from "@/lib/api-client";
import { DirectUnavailableError, uploadDirect } from "@/lib/direct-upload";
import type { AccountSummary, FileItem } from "@/lib/types";

export const uploadConcurrency = 2;

export type UploadTarget = { account: string; folder: string | null };

export type PendingFile = { file: File; dirs: string[] };

export type UploadStatus = "queued" | "uploading" | "done" | "error" | "cancelled";

export type UploadEntry = {
  id: number;
  name: string;
  dirs: string[];
  size: number;
  loaded: number;
  status: UploadStatus;
  message: string | null;
  insufficient: boolean;
};

type InternalEntry = UploadEntry & { file: File; target: UploadTarget; cancel: (() => void) | null };

export type UploadHandle = { promise: Promise<FileItem>; cancel: () => void };

export function uploadFile(file: File, target: UploadTarget, onProgress: (loaded: number) => void): UploadHandle {
  const request = new XMLHttpRequest();
  const query = new URLSearchParams({
    account: target.account,
    folder: target.folder ?? "root",
    name: file.name,
    size: String(file.size),
  });
  const promise = new Promise<FileItem>((resolve, reject) => {
    request.open("POST", apiUrl(`/api/upload?${query.toString()}`));
    request.withCredentials = true;
    request.responseType = "text";
    request.upload.onprogress = (event) => onProgress(event.loaded);
    request.onload = () => {
      let data: { item?: FileItem; message?: string } | null = null;
      try {
        data = JSON.parse(request.responseText) as { item?: FileItem; message?: string };
      } catch {
        data = null;
      }
      if (request.status >= 200 && request.status < 300 && data?.item) {
        onProgress(file.size);
        resolve(data.item);
        return;
      }
      reject(new ApiRequestError(data?.message ?? "Gagal mengunggah berkas", request.status));
    };
    request.onerror = () => reject(new ApiRequestError("Tidak dapat terhubung ke server. Periksa koneksi lalu coba lagi.", 0));
    request.onabort = () => reject(new ApiRequestError("Unggahan dibatalkan", -1));
    request.send(file);
  });
  return { promise, cancel: () => request.abort() };
}

const fallbackNotice = "Unggah langsung ke MEGA tidak tersedia, memakai jalur lewat server.";

export function uploadSmart(file: File, target: UploadTarget, onProgress: (loaded: number) => void, onNotice: (message: string) => void = () => undefined): UploadHandle {
  const controller = new AbortController();
  let proxy: UploadHandle | null = null;
  const promise = (async () => {
    try {
      return await uploadDirect(file, target, { onProgress, signal: controller.signal });
    } catch (error) {
      if (!(error instanceof DirectUnavailableError) || controller.signal.aborted) throw error;
      onNotice(fallbackNotice);
      onProgress(0);
      proxy = uploadFile(file, target, onProgress);
      return proxy.promise;
    }
  })();
  return {
    promise,
    cancel: () => {
      controller.abort();
      proxy?.cancel();
    },
  };
}

export class UploadQueue {
  private entries: InternalEntry[] = [];
  private snapshot: UploadEntry[] = [];
  private listeners = new Set<() => void>();
  private nextId = 1;
  private folders = new Map<string, Promise<string>>();
  private accounts: AccountSummary[] = [];
  private onFinished: () => void = () => undefined;
  private onWarning: (message: string) => void = () => undefined;
  private onNotice: (message: string) => void = () => undefined;
  private noticed = false;

  configure(accounts: AccountSummary[], onFinished: () => void, onWarning: (message: string) => void, onNotice?: (message: string) => void) {
    this.accounts = accounts;
    this.onFinished = onFinished;
    this.onWarning = onWarning;
    if (onNotice) this.onNotice = onNotice;
  }

  private notice = (message: string) => {
    if (this.noticed) return;
    this.noticed = true;
    this.onNotice(message);
  };

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = () => this.snapshot;

  private commit() {
    this.snapshot = this.entries.map((entry) => ({
      id: entry.id,
      name: entry.name,
      dirs: entry.dirs,
      size: entry.size,
      loaded: entry.loaded,
      status: entry.status,
      message: entry.message,
      insufficient: entry.insufficient,
    }));
    this.listeners.forEach((listener) => listener());
  }

  enqueue(files: PendingFile[], target: UploadTarget) {
    if (files.length === 0) return;
    if (!this.entries.some((entry) => entry.status === "uploading")) this.folders.clear();
    for (const pending of files) {
      this.entries.push({
        id: this.nextId++,
        name: pending.file.name,
        dirs: pending.dirs,
        size: pending.file.size,
        loaded: 0,
        status: "queued",
        message: null,
        insufficient: false,
        file: pending.file,
        target,
        cancel: null,
      });
    }
    this.commit();
    this.pump();
  }

  cancel(id: number) {
    const entry = this.entries.find((item) => item.id === id);
    if (!entry) return;
    if (entry.status === "uploading") {
      entry.cancel?.();
      return;
    }
    if (entry.status === "queued") {
      entry.status = "cancelled";
      entry.message = "Dibatalkan";
      this.commit();
    }
  }

  retry(id: number) {
    const entry = this.entries.find((item) => item.id === id);
    if (!entry || (entry.status !== "error" && entry.status !== "cancelled")) return;
    entry.status = "queued";
    entry.loaded = 0;
    entry.message = null;
    entry.insufficient = false;
    this.commit();
    this.pump();
  }

  clearFinished() {
    this.entries = this.entries.filter((entry) => entry.status === "queued" || entry.status === "uploading");
    this.commit();
  }

  private pump() {
    let active = this.entries.filter((entry) => entry.status === "uploading").length;
    for (const entry of this.entries) {
      if (active >= uploadConcurrency) break;
      if (entry.status === "queued") {
        active += 1;
        void this.run(entry);
      }
    }
  }

  private pickAccount(): string | null {
    const ready = this.accounts.filter((account) => account.status === "ready");
    if (ready.length === 0) return null;
    return [...ready].sort((a, b) => (b.spaceTotal ?? 0) - (b.spaceUsed ?? 0) - ((a.spaceTotal ?? 0) - (a.spaceUsed ?? 0)))[0].id;
  }

  private async ensureDirs(account: string, parent: string | null, dirs: string[]): Promise<string | null> {
    let current = parent;
    for (const name of dirs) {
      const key = `${account}/${current ?? "root"}/${name}`;
      let pending = this.folders.get(key);
      if (!pending) {
        pending = requestJson<{ item: FileItem }>(
          "/api/files/folder",
          { method: "POST", body: JSON.stringify({ accountId: account, parentId: current, name }) },
          "Gagal membuat folder",
        ).then((data) => data.item.id);
        this.folders.set(key, pending);
        pending.catch(() => this.folders.delete(key));
      }
      current = await pending;
    }
    return current;
  }

  private async run(entry: InternalEntry) {
    entry.status = "uploading";
    entry.loaded = 0;
    entry.message = null;
    this.commit();
    try {
      let target = entry.target;
      if (entry.dirs.length > 0) {
        const account = target.account === "auto" ? this.pickAccount() : target.account;
        if (!account) throw new ApiRequestError("Tidak ada akun yang siap untuk menerima folder", 0);
        const folder = await this.ensureDirs(account, target.account === "auto" ? null : target.folder, entry.dirs);
        target = { account, folder };
      }
      const handle = uploadSmart(
        entry.file,
        target,
        (loaded) => {
          entry.loaded = loaded;
          this.commit();
        },
        this.notice,
      );
      entry.cancel = handle.cancel;
      await handle.promise;
      entry.status = "done";
      entry.loaded = entry.size;
    } catch (error) {
      if (error instanceof ApiRequestError && error.status === -1) {
        entry.status = "cancelled";
        entry.message = "Dibatalkan";
      } else {
        entry.status = "error";
        entry.message = errorMessage(error, "Gagal mengunggah berkas");
        if (error instanceof ApiRequestError && error.status === 507) {
          entry.insufficient = true;
          this.onWarning(entry.message);
        }
      }
    } finally {
      entry.cancel = null;
      this.commit();
      this.onFinished();
      this.pump();
    }
  }
}

function readFileEntry(entry: FileSystemFileEntry): Promise<File> {
  return new Promise((resolve, reject) => entry.file(resolve, reject));
}

function readBatch(reader: FileSystemDirectoryReader): Promise<FileSystemEntry[]> {
  return new Promise((resolve, reject) => reader.readEntries(resolve, reject));
}

async function walkEntry(entry: FileSystemEntry, dirs: string[], out: PendingFile[]) {
  if (entry.isFile) {
    out.push({ file: await readFileEntry(entry as FileSystemFileEntry), dirs });
    return;
  }
  if (!entry.isDirectory) return;
  const reader = (entry as FileSystemDirectoryEntry).createReader();
  const nested = [...dirs, entry.name];
  for (;;) {
    const batch = await readBatch(reader);
    if (batch.length === 0) break;
    for (const child of batch) await walkEntry(child, nested, out);
  }
}

export async function collectDropped(data: DataTransfer): Promise<PendingFile[]> {
  const items = Array.from(data.items);
  const plain = Array.from(data.files).map((file) => ({ file, dirs: [] as string[] }));
  if (items.length === 0 || typeof items[0].webkitGetAsEntry !== "function") return plain;
  const entries: FileSystemEntry[] = [];
  const direct: PendingFile[] = [];
  for (const item of items) {
    if (item.kind !== "file") continue;
    const entry = item.webkitGetAsEntry();
    if (entry) entries.push(entry);
    else {
      const file = item.getAsFile();
      if (file) direct.push({ file, dirs: [] });
    }
  }
  const out = direct;
  for (const entry of entries) await walkEntry(entry, [], out);
  return out;
}

export function collectInput(files: FileList | null): PendingFile[] {
  if (!files) return [];
  return Array.from(files).map((file) => {
    const parts = file.webkitRelativePath ? file.webkitRelativePath.split("/").slice(0, -1) : [];
    return { file, dirs: parts };
  });
}
export const uploadQueue = new UploadQueue();

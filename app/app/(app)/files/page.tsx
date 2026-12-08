"use client";

import { Suspense, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type DragEvent, type MouseEvent, type KeyboardEvent } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import {
  IconArrowsTransferDown,
  IconChevronRight,
  IconCopy,
  IconDownload,
  IconEye,
  IconFolderPlus,
  IconFolderSymlink,
  IconHome,
  IconLayoutGrid,
  IconLink,
  IconList,
  IconPencil,
  IconRefresh,
  IconShare,
  IconSortAscending,
  IconSortDescending,
  IconStar,
  IconStarFilled,
  IconTrash,
  IconUpload,
  IconX,
} from "@tabler/icons-react";
import { Badge, Button, EmptyState, Menu, PageHeader, Progress, Tabs, type MenuItem } from "@/components/ui";
import { ConfirmDialog } from "@/components/files/confirm-dialog";
import { ContextMenu } from "@/components/files/context-menu";
import { runBatch, removeNode, patchNode } from "@/components/files/file-actions";
import { NewFolderDialog, PreviewDialog, RenameDialog, ShareDialog, TransferDialog } from "@/components/files/file-dialogs";
import { downloadZip, fileDownloadUrl, nodeKey, sortItems, triggerDownload, type SortKey } from "@/components/files/file-helpers";
import { FileIcon } from "@/components/files/file-icon";
import { UploadPanel } from "@/components/files/upload-panel";
import { useFileList } from "@/components/files/use-file-list";
import { errorMessage } from "@/lib/api-client";
import { useApp } from "@/lib/app-context";
import { previewKind } from "@/lib/file-kind";
import { formatBytes, formatDate } from "@/lib/format";
import type { FileItem } from "@/lib/types";
import { zipProgress } from "@/lib/direct-zip";
import { collectDropped, collectInput, uploadQueue } from "@/lib/upload-client";

type Tab = "browse" | "favorites" | "recent";

type Dialog =
  | { kind: "rename"; item: FileItem }
  | { kind: "newFolder" }
  | { kind: "transfer"; operation: "move" | "copy"; items: FileItem[] }
  | { kind: "share"; item: FileItem }
  | { kind: "preview"; item: FileItem }
  | { kind: "delete"; items: FileItem[] };

const tabs: { id: Tab; label: string }[] = [
  { id: "browse", label: "Semua" },
  { id: "favorites", label: "Favorit" },
  { id: "recent", label: "Terbaru" },
];

const sortLabels: Record<SortKey, string> = { name: "Nama", size: "Ukuran", date: "Tanggal" };

const emptyText: Record<Tab, string> = {
  browse: "Folder ini kosong. Unggah berkas atau seret ke sini.",
  favorites: "Belum ada berkas favorit.",
  recent: "Belum ada berkas terbaru.",
};

function FilesView() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const { accounts, toast, search, setSearch } = useApp();

  const account = params.get("account");
  const folder = params.get("folder");
  const tab: Tab = params.get("view") === "favorites" ? "favorites" : params.get("view") === "recent" ? "recent" : "browse";

  const [debounced, setDebounced] = useState(search.trim());
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(search.trim()), 300);
    return () => clearTimeout(timer);
  }, [search]);
  const searching = debounced.length > 0;

  const listUrl = useMemo(() => {
    if (searching) return `/api/files/search?q=${encodeURIComponent(debounced)}`;
    const query = new URLSearchParams({ view: tab });
    if (account) query.set("account", account);
    if (folder && tab === "browse") query.set("folder", folder);
    return `/api/files?${query.toString()}`;
  }, [searching, debounced, tab, account, folder]);

  const { items, path, error, loading, reload } = useFileList(listUrl);

  const [sortKey, setSortKey] = useState<SortKey | null>(null);
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [layout, setLayout] = useState<"list" | "grid">("list");
  const sorted = useMemo(() => sortItems(items, sortKey ? { key: sortKey, dir: sortDir } : null, tab !== "recent"), [items, sortKey, sortDir, tab]);

  const [selection, setSelection] = useState<{ url: string; keys: string[] }>({ url: "", keys: [] });
  const selectedKeys = useMemo(() => new Set(selection.url === listUrl ? selection.keys : []), [selection, listUrl]);
  const anchor = useRef<string | null>(null);
  const setKeys = useCallback((keys: string[]) => setSelection({ url: listUrl, keys }), [listUrl]);
  const selectedItems = useMemo(() => sorted.filter((item) => selectedKeys.has(nodeKey(item))), [sorted, selectedKeys]);

  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; item: FileItem } | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  const closeDialog = useCallback(() => setDialog(null), []);

  const zip = useSyncExternalStore(zipProgress.subscribe, zipProgress.getSnapshot, zipProgress.getSnapshot);
  const entries = useSyncExternalStore(uploadQueue.subscribe, uploadQueue.getSnapshot, uploadQueue.getSnapshot);
  const [panelOpen, setPanelOpen] = useState(false);
  const [targetChoice, setTargetChoice] = useState<string | null>(null);
  const [dragging, setDragging] = useState(false);
  const dragDepth = useRef(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const folderInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    uploadQueue.configure(accounts, reload, (message) => toast(message, "error"), (message) => toast(message, "info"));
  }, [accounts, reload, toast]);

  const inFolder = tab === "browse" && !searching && account !== null;
  const targetValue = targetChoice ?? (inFolder ? "folder" : "auto");
  const uploadOptions = useMemo(() => {
    const options = [{ value: "auto", label: "Otomatis (berdasarkan sisa kuota)" }];
    if (inFolder) options.push({ value: "folder", label: "Folder saat ini" });
    for (const item of accounts) if (item.status === "ready") options.push({ value: `acc:${item.id}`, label: `Akun ${item.label || item.email}` });
    return options;
  }, [accounts, inFolder]);

  const resolveTarget = () => {
    if (targetValue === "folder" && account) return { account, folder: folder ?? null };
    if (targetValue.startsWith("acc:")) return { account: targetValue.slice(4), folder: null };
    return { account: "auto", folder: null };
  };

  const navigate = useCallback(
    (next: { account?: string | null; folder?: string | null; view?: Tab }) => {
      const query = new URLSearchParams();
      if (next.view && next.view !== "browse") query.set("view", next.view);
      if (next.account) query.set("account", next.account);
      if (next.folder) query.set("folder", next.folder);
      const text = query.toString();
      router.push(text ? `${pathname}?${text}` : pathname);
    },
    [router, pathname],
  );

  const openItem = (item: FileItem) => {
    if (item.directory) {
      setSearch("");
      setDebounced("");
      navigate({ account: item.accountId, folder: item.id });
      return;
    }
    if (previewKind(item)) {
      setDialog({ kind: "preview", item });
      return;
    }
    triggerDownload(fileDownloadUrl(item), item.name);
  };

  const toggleFavorite = async (targets: FileItem[]) => {
    const value = !targets.every((item) => item.favorite);
    const result = await runBatch(targets, (item) => patchNode(item, { favorite: value }));
    if (result.failed > 0) toast(result.message ?? "Gagal memperbarui favorit", "error");
    else toast(value ? "Ditandai favorit" : "Favorit dihapus", "ok");
    reload();
  };

  const download = async (targets: FileItem[]) => {
    if (targets.length === 1 && !targets[0].directory) {
      triggerDownload(fileDownloadUrl(targets[0]), targets[0].name);
      return;
    }
    try {
      toast("Menyiapkan arsip ZIP...", "info");
      await downloadZip(targets, (message) => toast(message, "info"));
    } catch (error) {
      toast(errorMessage(error, "Gagal mengunduh"), "error");
    }
  };

  const menuItems = (item: FileItem): MenuItem[] => {
    const list: MenuItem[] = [{ label: item.directory ? "Buka" : previewKind(item) ? "Pratinjau" : "Buka", icon: <IconEye size={14} />, onClick: () => openItem(item) }];
    list.push({ label: item.directory ? "Unduh ZIP" : "Unduh", icon: <IconDownload size={14} />, onClick: () => void download([item]) });
    list.push({ label: "Ubah nama", icon: <IconPencil size={14} />, separated: true, onClick: () => setDialog({ kind: "rename", item }) });
    list.push({ label: "Pindahkan", icon: <IconFolderSymlink size={14} />, onClick: () => setDialog({ kind: "transfer", operation: "move", items: [item] }) });
    list.push({ label: "Salin", icon: <IconCopy size={14} />, onClick: () => setDialog({ kind: "transfer", operation: "copy", items: [item] }) });
    list.push({ label: item.favorite ? "Hapus favorit" : "Tandai favorit", icon: item.favorite ? <IconStarFilled size={14} /> : <IconStar size={14} />, onClick: () => void toggleFavorite([item]) });
    if (!item.directory) list.push({ label: "Bagikan tautan", icon: <IconShare size={14} />, onClick: () => setDialog({ kind: "share", item }) });
    list.push({ label: "Hapus", icon: <IconTrash size={14} />, danger: true, separated: true, onClick: () => setDialog({ kind: "delete", items: [item] }) });
    return list;
  };

  const rowClick = (event: MouseEvent, item: FileItem) => {
    const key = nodeKey(item);
    if (event.shiftKey && anchor.current) {
      const keys = sorted.map(nodeKey);
      const from = keys.indexOf(anchor.current);
      const to = keys.indexOf(key);
      if (from >= 0 && to >= 0) {
        setKeys(keys.slice(Math.min(from, to), Math.max(from, to) + 1));
        return;
      }
    }
    anchor.current = key;
    if (event.metaKey || event.ctrlKey) {
      setKeys(selectedKeys.has(key) ? [...selectedKeys].filter((value) => value !== key) : [...selectedKeys, key]);
      return;
    }
    setKeys([key]);
  };

  const toggleKey = (item: FileItem) => {
    const key = nodeKey(item);
    anchor.current = key;
    setKeys(selectedKeys.has(key) ? [...selectedKeys].filter((value) => value !== key) : [...selectedKeys, key]);
  };

  const allSelected = sorted.length > 0 && selectedKeys.size === sorted.length;

  const rowKey = (event: KeyboardEvent, item: FileItem) => {
    if (event.target !== event.currentTarget) return;
    if (event.key === "Enter") {
      event.preventDefault();
      openItem(item);
    } else if (event.key === " ") {
      event.preventDefault();
      toggleKey(item);
    }
  };

  const containerKey = (event: KeyboardEvent) => {
    const tag = (event.target as HTMLElement).tagName;
    if (tag === "INPUT" || tag === "SELECT" || tag === "TEXTAREA") return;
    if (event.key === "Delete" && selectedItems.length > 0) {
      event.preventDefault();
      setDialog({ kind: "delete", items: selectedItems });
    } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "a") {
      event.preventDefault();
      setKeys(sorted.map(nodeKey));
    } else if (event.key === "Escape" && selectedKeys.size > 0 && !dialog) {
      setKeys([]);
    }
  };

  const hasFiles = (event: DragEvent) => Array.from(event.dataTransfer.types).includes("Files");

  const startUpload = (files: ReturnType<typeof collectInput>) => {
    if (files.length === 0) return;
    setPanelOpen(true);
    uploadQueue.enqueue(files, resolveTarget());
  };

  const lastCrumb = path[path.length - 1];
  const fixedAccount = tab === "browse" && !searching ? (lastCrumb?.accountId ?? account) : null;
  const readyAccounts = accounts.filter((item) => item.status === "ready");
  const crumbs = path.length > 0 ? path : [{ accountId: null, folderId: null, name: "Semua akun" }];

  const rowHandlers = (item: FileItem, selected: boolean) => ({
    tabIndex: 0,
    "aria-selected": selected,
    onClick: (event: MouseEvent) => rowClick(event, item),
    onDoubleClick: () => openItem(item),
    onKeyDown: (event: KeyboardEvent) => rowKey(event, item),
    onContextMenu: (event: MouseEvent) => {
      event.preventDefault();
      if (!selected) setKeys([nodeKey(item)]);
      setMenu({ x: event.clientX, y: event.clientY, item });
    },
  });

  return (
    <div
      className="relative min-h-[60vh]"
      onDragEnter={(event) => {
        if (!hasFiles(event)) return;
        event.preventDefault();
        dragDepth.current += 1;
        setDragging(true);
      }}
      onDragOver={(event) => {
        if (hasFiles(event)) event.preventDefault();
      }}
      onDragLeave={(event) => {
        if (!hasFiles(event)) return;
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragging(false);
      }}
      onDrop={(event) => {
        if (!hasFiles(event)) return;
        event.preventDefault();
        dragDepth.current = 0;
        setDragging(false);
        void collectDropped(event.dataTransfer)
          .then(startUpload)
          .catch((error: unknown) => toast(errorMessage(error, "Gagal membaca berkas yang diseret"), "error"));
      }}
      onKeyDown={containerKey}
    >
      <input
        ref={fileInput}
        type="file"
        multiple
        hidden
        onChange={(event) => {
          startUpload(collectInput(event.target.files));
          event.target.value = "";
        }}
      />
      <input
        ref={folderInput}
        type="file"
        hidden
        {...({ webkitdirectory: "" } as Record<string, string>)}
        onChange={(event) => {
          startUpload(collectInput(event.target.files));
          event.target.value = "";
        }}
      />

      {dragging && (
        <div className="pointer-events-none absolute inset-0 z-20 grid place-items-center rounded-xl border-2 border-dashed border-ring bg-background/80 text-sm font-medium text-ring">
          Lepas untuk mengunggah
        </div>
      )}

      <PageHeader
        subtitle={searching ? `Pencarian: ${debounced}` : tab === "browse" ? undefined : tab === "favorites" ? "Berkas favorit" : "50 berkas terbaru"}
        actions={
          <>
            <Button variant="primary" onClick={() => (panelOpen ? fileInput.current?.click() : setPanelOpen(true))}>
              <IconUpload size={14} />
              Unggah
            </Button>
            <Button onClick={() => setDialog({ kind: "newFolder" })} disabled={readyAccounts.length === 0 || tab !== "browse" || searching}>
              <IconFolderPlus size={14} />
              Folder baru
            </Button>
            <Button aria-label="Segarkan" onClick={reload}>
              <IconRefresh size={14} />
            </Button>
          </>
        }
      />

      {zip.active && (
        <div className="mb-4 rounded-lg border border-border bg-card p-3">
          <div className="mb-2 flex items-center justify-between gap-3 text-xs">
            <span className="min-w-0 truncate font-medium text-foreground">
              Menyusun arsip ZIP · berkas {zip.fileIndex} dari {zip.fileCount} · {zip.current}
            </span>
            <span className="shrink-0 text-muted-foreground">
              {formatBytes(zip.done)} / {formatBytes(zip.total)}
            </span>
          </div>
          <Progress value={zip.done} max={zip.total || 1} tone="ok" />
        </div>
      )}

      {(panelOpen || entries.length > 0) && (
        <div className="mb-4">
          <UploadPanel
            entries={entries}
            options={uploadOptions}
            target={targetValue}
            onTargetChange={setTargetChoice}
            onPickFiles={() => fileInput.current?.click()}
            onPickFolder={() => folderInput.current?.click()}
            onCancel={(id) => uploadQueue.cancel(id)}
            onRetry={(id) => uploadQueue.retry(id)}
            onClear={() => uploadQueue.clearFinished()}
            onClose={() => {
              uploadQueue.clearFinished();
              setPanelOpen(false);
            }}
          />
        </div>
      )}

      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <Tabs
            tabs={tabs}
            value={tab}
            className=""
            onChange={(next) => {
              setSearch("");
              setDebounced("");
              navigate({ view: next });
            }}
          />
          {tab === "browse" && !searching && (
            <nav aria-label="Lokasi" className="flex flex-wrap items-center gap-1 text-xs">
              {crumbs.map((crumb, index) => (
                <span key={`${crumb.accountId}/${crumb.folderId}/${index}`} className="flex items-center gap-1">
                  {index > 0 && <IconChevronRight size={12} className="text-muted-foreground" />}
                  {index === crumbs.length - 1 ? (
                    <span className="flex items-center gap-1 font-medium text-foreground">
                      {index === 0 && <IconHome size={13} />}
                      {crumb.name}
                    </span>
                  ) : (
                    <button
                      type="button"
                      className="flex cursor-pointer items-center gap-1 rounded-sm text-muted-foreground hover:text-foreground"
                      onClick={() => navigate({ account: crumb.accountId, folder: crumb.folderId })}
                    >
                      {index === 0 && <IconHome size={13} />}
                      {crumb.name}
                    </button>
                  )}
                </span>
              ))}
            </nav>
          )}
          {searching && (
            <Button
              small
              variant="ghost"
              onClick={() => {
                setSearch("");
                setDebounced("");
              }}
            >
              <IconX size={12} />
              Hapus pencarian
            </Button>
          )}
        </div>
        <div className="flex items-center gap-2">
          <select
            aria-label="Urutkan"
            className="field h-7 rounded-md px-2 text-xs text-foreground outline-none"
            value={sortKey ?? ""}
            onChange={(event) => setSortKey(event.target.value === "" ? null : (event.target.value as SortKey))}
          >
            <option value="">Urutan bawaan</option>
            {(Object.keys(sortLabels) as SortKey[]).map((key) => (
              <option key={key} value={key}>
                Urut: {sortLabels[key]}
              </option>
            ))}
          </select>
          <Button small variant="ghost" aria-label="Balik urutan" disabled={!sortKey} onClick={() => setSortDir(sortDir === "asc" ? "desc" : "asc")}>
            {sortDir === "asc" ? <IconSortAscending size={14} /> : <IconSortDescending size={14} />}
          </Button>
          <Button small variant="ghost" aria-label={layout === "list" ? "Tampilan grid" : "Tampilan daftar"} onClick={() => setLayout(layout === "list" ? "grid" : "list")}>
            {layout === "list" ? <IconLayoutGrid size={14} /> : <IconList size={14} />}
          </Button>
        </div>
      </div>

      {selectedItems.length > 0 && (
        <div className="mb-3 flex flex-wrap items-center gap-2 rounded-lg bg-secondary px-3 py-2 text-xs" role="toolbar" aria-label="Aksi massal">
          <span className="font-medium">{selectedItems.length} dipilih</span>
          <Button small onClick={() => void download(selectedItems)}>
            <IconDownload size={12} />
            Unduh ZIP
          </Button>
          <Button small onClick={() => setDialog({ kind: "transfer", operation: "move", items: selectedItems })}>
            <IconFolderSymlink size={12} />
            Pindahkan
          </Button>
          <Button small onClick={() => setDialog({ kind: "transfer", operation: "copy", items: selectedItems })}>
            <IconCopy size={12} />
            Salin
          </Button>
          <Button small onClick={() => void toggleFavorite(selectedItems)}>
            <IconStar size={12} />
            Favorit
          </Button>
          <Button small variant="danger" onClick={() => setDialog({ kind: "delete", items: selectedItems })}>
            <IconTrash size={12} />
            Hapus
          </Button>
          <Button small variant="ghost" onClick={() => setKeys([])}>
            Batal pilih
          </Button>
        </div>
      )}

      {error ? (
        <EmptyState>
          <div className="space-y-2">
            <p className="text-destructive">{error}</p>
            <Button small onClick={reload}>
              Coba lagi
            </Button>
          </div>
        </EmptyState>
      ) : loading ? (
        <div className="space-y-1.5" aria-busy="true">
          {Array.from({ length: 6 }, (_, index) => (
            <div key={index} className="h-10 animate-pulse rounded-md bg-muted" />
          ))}
        </div>
      ) : sorted.length === 0 ? (
        <EmptyState>{searching ? `Tidak ada hasil untuk "${debounced}".` : emptyText[tab]}</EmptyState>
      ) : layout === "list" ? (
        <div className="overflow-x-auto rounded-lg border border-border bg-card">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border text-muted-foreground">
              <tr>
                <th className="w-9 px-3 py-2">
                  <input type="checkbox" aria-label="Pilih semua" checked={allSelected} onChange={() => setKeys(allSelected ? [] : sorted.map(nodeKey))} />
                </th>
                <th className="px-2 py-2 font-medium">Nama</th>
                <th className="hidden px-2 py-2 font-medium md:table-cell">Akun</th>
                <th className="hidden px-2 py-2 text-right font-medium sm:table-cell">Ukuran</th>
                <th className="hidden px-2 py-2 font-medium lg:table-cell">Diubah</th>
                <th className="w-10 px-2 py-2" />
              </tr>
            </thead>
            <tbody>
              {sorted.map((item) => {
                const selected = selectedKeys.has(nodeKey(item));
                return (
                  <tr
                    key={nodeKey(item)}
                    {...rowHandlers(item, selected)}
                    className={`cursor-default border-b border-border outline-none last:border-0 focus-visible:ring-2 focus-visible:ring-ring ${selected ? "bg-secondary" : "hover:bg-muted"}`}
                  >
                    <td className="px-3 py-2" onClick={(event) => event.stopPropagation()}>
                      <input type="checkbox" aria-label={`Pilih ${item.name}`} checked={selected} onChange={() => toggleKey(item)} />
                    </td>
                    <td className="max-w-0 px-2 py-2">
                      <div className="flex items-center gap-2">
                        <FileIcon kind={item.kind} />
                        <span className="min-w-0 truncate font-medium text-foreground" title={item.name}>
                          {item.name}
                        </span>
                        {item.favorite && <IconStarFilled size={12} className="shrink-0 text-warn" aria-label="Favorit" />}
                        {item.shared && <IconLink size={12} className="shrink-0 text-ok" aria-label="Dibagikan" />}
                      </div>
                    </td>
                    <td className="hidden px-2 py-2 md:table-cell">
                      <Badge tone="brand">{item.accountLabel}</Badge>
                    </td>
                    <td className="hidden px-2 py-2 text-right text-muted-foreground sm:table-cell">{item.directory ? "-" : formatBytes(item.size)}</td>
                    <td className="hidden whitespace-nowrap px-2 py-2 text-muted-foreground lg:table-cell">{formatDate(item.timestamp)}</td>
                    <td className="px-2 py-1" onClick={(event) => event.stopPropagation()}>
                      <Menu items={menuItems(item)} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
          {sorted.map((item) => {
            const selected = selectedKeys.has(nodeKey(item));
            return (
              <div
                key={nodeKey(item)}
                {...rowHandlers(item, selected)}
                className={`relative flex cursor-default flex-col gap-2 rounded-lg border p-3 outline-none focus-visible:ring-2 focus-visible:ring-ring ${selected ? "border-ring bg-secondary" : "border-border bg-card hover:bg-muted"}`}
              >
                <div className="flex items-start justify-between" onClick={(event) => event.stopPropagation()}>
                  <input type="checkbox" aria-label={`Pilih ${item.name}`} checked={selected} onChange={() => toggleKey(item)} />
                  <Menu items={menuItems(item)} />
                </div>
                <div className="grid place-items-center py-2">
                  <FileIcon kind={item.kind} size={36} />
                </div>
                <div className="min-w-0">
                  <div className="flex items-center gap-1">
                    <span className="truncate text-xs font-medium text-foreground" title={item.name}>
                      {item.name}
                    </span>
                    {item.favorite && <IconStarFilled size={11} className="shrink-0 text-warn" aria-label="Favorit" />}
                    {item.shared && <IconLink size={11} className="shrink-0 text-ok" aria-label="Dibagikan" />}
                  </div>
                  <div className="mt-1 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                    <Badge tone="brand">{item.accountLabel}</Badge>
                    <span>{item.directory ? "" : formatBytes(item.size)}</span>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {entries.some((entry) => entry.status === "uploading") && (
        <p className="mt-3 flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <IconArrowsTransferDown size={12} />
          Unggahan berjalan. Pantau semua transfer di halaman Transfer.
        </p>
      )}

      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.item)} onClose={closeMenu} />}

      {dialog?.kind === "rename" && <RenameDialog item={dialog.item} onClose={closeDialog} onDone={reload} />}
      {dialog?.kind === "newFolder" && (
        <NewFolderDialog
          accountOptions={readyAccounts.map((item) => ({ id: item.id, label: item.label || item.email }))}
          fixedAccountId={fixedAccount}
          parentId={folder}
          onClose={closeDialog}
          onDone={reload}
        />
      )}
      {dialog?.kind === "transfer" && <TransferDialog operation={dialog.operation} items={dialog.items} onClose={closeDialog} onDone={reload} />}
      {dialog?.kind === "share" && <ShareDialog item={dialog.item} onClose={closeDialog} onDone={reload} />}
      {dialog?.kind === "preview" && <PreviewDialog item={dialog.item} onClose={closeDialog} />}
      {dialog?.kind === "delete" && (
        <ConfirmDialog
          title="Pindahkan ke sampah"
          confirmLabel="Hapus"
          message={
            dialog.items.length === 1
              ? `"${dialog.items[0].name}" akan dipindahkan ke sampah. Anda bisa memulihkannya dari halaman Sampah.`
              : `${dialog.items.length} item akan dipindahkan ke sampah. Anda bisa memulihkannya dari halaman Sampah.`
          }
          onClose={closeDialog}
          onConfirm={async () => {
            const result = await runBatch(dialog.items, (item) => removeNode(item, false));
            reload();
            if (result.failed > 0) {
              toast(result.message ?? "Gagal menghapus", "error");
              return false;
            }
            setKeys([]);
            toast("Dipindahkan ke sampah", "ok");
            return true;
          }}
        />
      )}
    </div>
  );
}

export default function FilesPage() {
  return (
    <Suspense fallback={null}>
      <FilesView />
    </Suspense>
  );
}

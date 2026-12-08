"use client";

import { useMemo, useState, useCallback, type KeyboardEvent } from "react";
import { IconArrowBackUp, IconRefresh, IconTrashX } from "@tabler/icons-react";
import { Badge, Button, ConfirmButton, EmptyState, PageHeader } from "@/components/ui";
import { ConfirmDialog } from "@/components/files/confirm-dialog";
import { emptyTrash, removeNode, restoreNode, runBatch } from "@/components/files/file-actions";
import { nodeKey } from "@/components/files/file-helpers";
import { FileIcon } from "@/components/files/file-icon";
import { useFileList } from "@/components/files/use-file-list";
import { useApp } from "@/lib/app-context";
import { formatBytes, formatDate } from "@/lib/format";
import type { FileItem } from "@/lib/types";

const trashUrl = "/api/files?view=trash";

export default function TrashPage() {
  const { toast, accounts } = useApp();
  const { items, error, loading, reload } = useFileList(trashUrl);
  const [selection, setSelection] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [purge, setPurge] = useState<FileItem[] | null>(null);
  const [emptyAccount, setEmptyAccount] = useState("");

  const selected = useMemo(() => items.filter((item) => selection.includes(nodeKey(item))), [items, selection]);
  const allSelected = items.length > 0 && selected.length === items.length;
  const accountsInTrash = useMemo(() => {
    const map = new Map<string, string>();
    for (const item of items) map.set(item.accountId, item.accountLabel);
    for (const account of accounts) if (map.has(account.id)) map.set(account.id, account.label || account.email);
    return [...map.entries()];
  }, [items, accounts]);

  const toggle = (item: FileItem) => {
    const key = nodeKey(item);
    setSelection((current) => (current.includes(key) ? current.filter((value) => value !== key) : [...current, key]));
  };

  const restore = async (targets: FileItem[]) => {
    setBusy(true);
    const result = await runBatch(targets, restoreNode);
    setBusy(false);
    reload();
    if (result.failed > 0) toast(result.message ?? "Failed to restore", "error");
    else toast(targets.length === 1 ? "File restored" : `${targets.length} items restored`, "ok");
    setSelection([]);
  };

  const closePurge = useCallback(() => setPurge(null), []);

  const onKey = (event: KeyboardEvent) => {
    const tag = (event.target as HTMLElement).tagName;
    if (tag === "INPUT" || tag === "SELECT") return;
    if (event.key === "Delete" && selected.length > 0) {
      event.preventDefault();
      setPurge(selected);
    }
  };

  const scopeLabel = emptyAccount ? (accountsInTrash.find(([id]) => id === emptyAccount)?.[1] ?? "this account") : "all accounts";

  return (
    <div onKeyDown={onKey}>
      <PageHeader
        subtitle={items.length > 0 ? `${items.length} items in trash` : undefined}
        actions={
          <>
            <Button aria-label="Refresh" onClick={reload}>
              <IconRefresh size={14} />
            </Button>
            <select
              aria-label="Empty trash scope"
              className="field h-8 rounded-md px-2 text-xs text-foreground outline-none"
              value={emptyAccount}
              onChange={(event) => setEmptyAccount(event.target.value)}
            >
              <option value="">All accounts</option>
              {accountsInTrash.map(([id, label]) => (
                <option key={id} value={id}>
                  {label}
                </option>
              ))}
            </select>
            <ConfirmButton
              label={
                <>
                  <IconTrashX size={14} />
                  Empty trash
                </>
              }
              title="Empty trash"
              message={`Everything in the trash for ${scopeLabel} will be permanently deleted and cannot be restored. Continue?`}
              confirmLabel="Empty permanently"
              disabled={items.length === 0}
              onConfirm={async () => {
                try {
                  await emptyTrash(emptyAccount || undefined);
                  toast("Trash emptied", "ok");
                  setSelection([]);
                } catch (error) {
                  toast(error instanceof Error ? error.message : "Failed to empty trash", "error");
                }
                reload();
              }}
            />
          </>
        }
      />

      {selected.length > 0 && (
        <div className="mb-3 flex flex-wrap items-center gap-2 rounded-lg bg-secondary px-3 py-2 text-xs" role="toolbar" aria-label="Bulk actions">
          <span className="font-medium">{selected.length} selected</span>
          <Button small busy={busy} onClick={() => void restore(selected)}>
            <IconArrowBackUp size={12} />
            Restore
          </Button>
          <Button small variant="danger" onClick={() => setPurge(selected)}>
            <IconTrashX size={12} />
            Delete permanently
          </Button>
          <Button small variant="ghost" onClick={() => setSelection([])}>
            Clear selection
          </Button>
        </div>
      )}

      {error ? (
        <EmptyState>
          <div className="space-y-2">
            <p className="text-destructive">{error}</p>
            <Button small onClick={reload}>
              Try again
            </Button>
          </div>
        </EmptyState>
      ) : loading ? (
        <div className="space-y-1.5" aria-busy="true">
          {Array.from({ length: 5 }, (_, index) => (
            <div key={index} className="h-10 animate-pulse rounded-md bg-muted" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <EmptyState>Trash is empty.</EmptyState>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-card">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border text-muted-foreground">
              <tr>
                <th className="w-9 px-3 py-2">
                  <input
                    type="checkbox"
                    aria-label="Select all"
                    checked={allSelected}
                    onChange={() => setSelection(allSelected ? [] : items.map(nodeKey))}
                  />
                </th>
                <th className="px-2 py-2 font-medium">Name</th>
                <th className="hidden px-2 py-2 font-medium md:table-cell">Account</th>
                <th className="hidden px-2 py-2 text-right font-medium sm:table-cell">Size</th>
                <th className="hidden px-2 py-2 font-medium lg:table-cell">Modified</th>
                <th className="px-2 py-2 text-right font-medium">Actions</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => {
                const checked = selection.includes(nodeKey(item));
                return (
                  <tr key={nodeKey(item)} className={`border-b border-border last:border-0 ${checked ? "bg-secondary" : "hover:bg-muted"}`}>
                    <td className="px-3 py-2">
                      <input type="checkbox" aria-label={`Select ${item.name}`} checked={checked} onChange={() => toggle(item)} />
                    </td>
                    <td className="max-w-0 px-2 py-2">
                      <div className="flex items-center gap-2">
                        <FileIcon kind={item.kind} />
                        <span className="min-w-0 truncate font-medium text-foreground" title={item.name}>
                          {item.name}
                        </span>
                      </div>
                    </td>
                    <td className="hidden px-2 py-2 md:table-cell">
                      <Badge tone="brand">{item.accountLabel}</Badge>
                    </td>
                    <td className="hidden px-2 py-2 text-right text-muted-foreground sm:table-cell">{item.directory ? "-" : formatBytes(item.size)}</td>
                    <td className="hidden whitespace-nowrap px-2 py-2 text-muted-foreground lg:table-cell">{formatDate(item.timestamp)}</td>
                    <td className="px-2 py-1">
                      <div className="flex justify-end gap-1">
                        <Button small variant="ghost" onClick={() => void restore([item])}>
                          <IconArrowBackUp size={12} />
                          Restore
                        </Button>
                        <Button small variant="ghost" className="text-destructive" aria-label={`Delete permanently ${item.name}`} onClick={() => setPurge([item])}>
                          <IconTrashX size={12} />
                          Delete
                        </Button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {purge && (
        <ConfirmDialog
          title="Delete permanently"
          confirmLabel="Delete permanently"
          message={
            purge.length === 1
              ? `"${purge[0].name}" will be deleted forever and cannot be restored.`
              : `${purge.length} items will be deleted forever and cannot be restored.`
          }
          onClose={closePurge}
          onConfirm={async () => {
            const result = await runBatch(purge, (item) => removeNode(item, true));
            reload();
            if (result.failed > 0) {
              toast(result.message ?? "Failed to delete permanently", "error");
              return false;
            }
            setSelection([]);
            toast("Deleted permanently", "ok");
            return true;
          }}
        />
      )}
    </div>
  );
}

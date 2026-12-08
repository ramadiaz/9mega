"use client";

import { useEffect, useState } from "react";
import Image from "next/image";
import { IconCheck, IconCopy, IconLink } from "@tabler/icons-react";
import { Badge, Button, Field, Modal, Notice, Spinner, inputClass } from "@/components/ui";
import { errorMessage } from "@/lib/api-client";
import { useApp } from "@/lib/app-context";
import { formatBytes, formatDate } from "@/lib/format";
import { previewKind } from "@/lib/file-kind";
import type { FileItem, FolderTarget } from "@/lib/types";
import { createFolder, patchNode, shareNode, transferNodes, unshareNode } from "@/components/files/file-actions";
import { fileDownloadUrl, inlineUrl, nodeKey, triggerDownload } from "@/components/files/file-helpers";
import { FolderPicker } from "@/components/files/folder-picker";
import { FileIcon } from "@/components/files/file-icon";

export function RenameDialog({ item, onClose, onDone }: { item: FileItem; onClose: () => void; onDone: () => void }) {
  const { toast } = useApp();
  const [name, setName] = useState(item.name);
  const [busy, setBusy] = useState(false);
  const trimmed = name.trim();
  return (
    <Modal title="Rename" onClose={onClose}>
      <form
        className="space-y-3"
        onSubmit={async (event) => {
          event.preventDefault();
          if (!trimmed || trimmed === item.name) return;
          setBusy(true);
          try {
            await patchNode(item, { name: trimmed });
            toast("Renamed successfully", "ok");
            onDone();
            onClose();
          } catch (error) {
            toast(errorMessage(error, "Failed to rename"), "error");
          } finally {
            setBusy(false);
          }
        }}
      >
        <Field label="New name">
          <input
            className={inputClass}
            value={name}
            autoFocus
            onFocus={(event) => {
              const dot = item.directory ? -1 : item.name.lastIndexOf(".");
              event.currentTarget.setSelectionRange(0, dot > 0 ? dot : item.name.length);
            }}
            onChange={(event) => setName(event.target.value)}
          />
        </Field>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!trimmed || trimmed === item.name}>
            Save
          </Button>
        </div>
      </form>
    </Modal>
  );
}

export function NewFolderDialog({
  accountOptions,
  fixedAccountId,
  parentId,
  onClose,
  onDone,
}: {
  accountOptions: { id: string; label: string }[];
  fixedAccountId: string | null;
  parentId: string | null;
  onClose: () => void;
  onDone: () => void;
}) {
  const { toast } = useApp();
  const [name, setName] = useState("");
  const [accountId, setAccountId] = useState(fixedAccountId ?? accountOptions[0]?.id ?? "");
  const [busy, setBusy] = useState(false);
  const trimmed = name.trim();
  return (
    <Modal title="New folder" onClose={onClose}>
      <form
        className="space-y-3"
        onSubmit={async (event) => {
          event.preventDefault();
          if (!trimmed || !accountId) return;
          setBusy(true);
          try {
            await createFolder(accountId, fixedAccountId ? parentId : null, trimmed);
            toast("Folder created", "ok");
            onDone();
            onClose();
          } catch (error) {
            toast(errorMessage(error, "Failed to create folder"), "error");
          } finally {
            setBusy(false);
          }
        }}
      >
        <Field label="Folder name">
          <input className={inputClass} value={name} autoFocus onChange={(event) => setName(event.target.value)} />
        </Field>
        {!fixedAccountId && (
          <Field label="Destination account" hint="The folder is created in the root of the selected account.">
            <select className={inputClass} value={accountId} onChange={(event) => setAccountId(event.target.value)}>
              {accountOptions.map((option) => (
                <option key={option.id} value={option.id}>
                  {option.label}
                </option>
              ))}
            </select>
          </Field>
        )}
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!trimmed || !accountId}>
            Create
          </Button>
        </div>
      </form>
    </Modal>
  );
}

export function TransferDialog({
  operation,
  items,
  onClose,
  onDone,
}: {
  operation: "move" | "copy";
  items: FileItem[];
  onClose: () => void;
  onDone: () => void;
}) {
  const { accounts, toast } = useApp();
  const [target, setTarget] = useState<FolderTarget | null>(null);
  const [busy, setBusy] = useState(false);
  const verb = operation === "move" ? "Move" : "Copy";
  const blocked = items.filter((item) => item.directory).map(nodeKey);
  const crossAccount = target !== null && items.some((item) => item.accountId !== target.accountId);
  const title = items.length === 1 ? `${verb} "${items[0].name}"` : `${verb} ${items.length} items`;
  return (
    <Modal title={title} onClose={onClose}>
      <div className="space-y-3">
        <FolderPicker accounts={accounts} value={target} onChange={setTarget} blocked={blocked} />
        {crossAccount && <Notice tone="info">Cross-account files are processed as a background transfer and can be tracked on the Transfers page.</Notice>}
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            busy={busy}
            disabled={!target}
            onClick={async () => {
              if (!target) return;
              setBusy(true);
              try {
                const result = await transferNodes(operation, items, target);
                if (result.jobId && !result.done) toast("Transfer is running in the background. See the Transfers page.", "info");
                else toast(operation === "move" ? "Moved successfully" : "Copied successfully", "ok");
                onDone();
                onClose();
              } catch (error) {
                toast(errorMessage(error, operation === "move" ? "Failed to move" : "Failed to copy"), "error");
              } finally {
                setBusy(false);
              }
            }}
          >
            {verb} here
          </Button>
        </div>
      </div>
    </Modal>
  );
}

export function ShareDialog({ item, onClose, onDone }: { item: FileItem; onClose: () => void; onDone: () => void }) {
  const { toast } = useApp();
  const [url, setUrl] = useState<string | null>(null);
  const [loading, setLoading] = useState(item.shared);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!item.shared) return;
    let cancelled = false;
    shareNode(item)
      .then((data) => {
        if (!cancelled) setUrl(data.url);
      })
      .catch((error: unknown) => toast(errorMessage(error, "Failed to load link"), "error"))
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [item, toast]);

  const copy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast("Could not copy automatically. Copy the link manually.", "error");
    }
  };

  return (
    <Modal title={`Share "${item.name}"`} onClose={onClose}>
      <div className="space-y-3">
        {loading ? (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Spinner size={14} /> Loading link...
          </div>
        ) : url ? (
          <>
            <Field label="Public link" hint="Anyone with this link can download.">
              <div className="flex gap-2">
                <input className={inputClass} readOnly value={url} onFocus={(event) => event.currentTarget.select()} />
                <Button onClick={() => void copy(url)}>
                  {copied ? <IconCheck size={14} /> : <IconCopy size={14} />}
                  {copied ? "Copied" : "Copy"}
                </Button>
              </div>
            </Field>
            <div className="flex justify-between gap-2">
              <Button
                variant="danger"
                busy={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    await unshareNode(item);
                    toast("Link revoked", "ok");
                    onDone();
                    onClose();
                  } catch (error) {
                    toast(errorMessage(error, "Failed to revoke link"), "error");
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                Revoke link
              </Button>
              <Button onClick={onClose}>Done</Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-xs text-secondary-foreground">This file is not shared yet. Create a public link so others can open it.</p>
            <div className="flex justify-end gap-2">
              <Button onClick={onClose}>Cancel</Button>
              <Button
                variant="primary"
                busy={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    const data = await shareNode(item);
                    setUrl(data.url);
                    onDone();
                  } catch (error) {
                    toast(errorMessage(error, "Failed to create link"), "error");
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                <IconLink size={14} />
                Create link
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}

export function PreviewDialog({ item, onClose }: { item: FileItem; onClose: () => void }) {
  const kind = previewKind(item);
  const src = inlineUrl(item);
  return (
    <Modal title={item.name} onClose={onClose} wide>
      <div className="space-y-3">
        <div className="flex max-h-[70vh] min-h-48 items-center justify-center overflow-auto rounded-md bg-background">
          {kind === "image" && <Image src={src} alt={item.name} width={1600} height={1200} unoptimized className="h-auto max-h-[70vh] w-auto max-w-full object-contain" />}
          {kind === "video" && <video src={src} controls autoPlay className="max-h-[70vh] w-full" preload="metadata" />}
          {kind === "audio" && (
            <div className="flex w-full flex-col items-center gap-4 p-8">
              <FileIcon kind="audio" size={40} />
              <audio src={src} controls autoPlay className="w-full" preload="metadata" />
            </div>
          )}
          {kind === "pdf" && <iframe src={src} title={item.name} className="h-[70vh] w-full" />}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
          <span className="flex items-center gap-2">
            <Badge tone="brand">{item.accountLabel}</Badge>
            {formatBytes(item.size)} · {formatDate(item.timestamp)}
          </span>
          <Button small onClick={() => triggerDownload(fileDownloadUrl(item), item.name)}>
            Download
          </Button>
        </div>
      </div>
    </Modal>
  );
}

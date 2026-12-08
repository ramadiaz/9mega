"use client";

import { useState } from "react";
import { IconChevronRight, IconCloud, IconFolder } from "@tabler/icons-react";
import { Spinner } from "@/components/ui";
import { errorMessage, requestJson } from "@/lib/api-client";
import type { AccountSummary, FileItem, FolderTarget } from "@/lib/types";

type Branch = { state: "loading" } | { state: "error"; message: string } | { state: "ready"; folders: FileItem[] };

function branchKey(accountId: string, folderId: string | null) {
  return `${accountId}/${folderId ?? "root"}`;
}

export function FolderPicker({
  accounts,
  value,
  onChange,
  blocked = [],
}: {
  accounts: AccountSummary[];
  value: FolderTarget | null;
  onChange: (target: FolderTarget) => void;
  blocked?: string[];
}) {
  const [branches, setBranches] = useState<Record<string, Branch>>({});
  const [open, setOpen] = useState<Record<string, boolean>>({});

  const load = (accountId: string, folderId: string | null) => {
    const key = branchKey(accountId, folderId);
    setBranches((current) => ({ ...current, [key]: { state: "loading" } }));
    const query = new URLSearchParams({ view: "browse", account: accountId });
    if (folderId) query.set("folder", folderId);
    requestJson<{ items: FileItem[] }>(`/api/files?${query.toString()}`, undefined, "Failed to load folders")
      .then((data) => {
        const folders = data.items.filter((item) => item.directory);
        setBranches((current) => ({ ...current, [key]: { state: "ready", folders } }));
      })
      .catch((error: unknown) => {
        setBranches((current) => ({ ...current, [key]: { state: "error", message: errorMessage(error, "Failed to load folders") } }));
      });
  };

  const toggle = (accountId: string, folderId: string | null) => {
    const key = branchKey(accountId, folderId);
    const next = !open[key];
    setOpen((current) => ({ ...current, [key]: next }));
    if (next && !branches[key]) load(accountId, folderId);
  };

  const renderBranch = (accountId: string, folderId: string | null, depth: number) => {
    const branch = branches[branchKey(accountId, folderId)];
    if (!branch || branch.state === "loading") {
      return (
        <div className="py-1.5" style={{ paddingLeft: `${depth * 16 + 28}px` }}>
          <Spinner size={12} />
        </div>
      );
    }
    if (branch.state === "error") {
      return (
        <div className="py-1 text-[11px] text-destructive" style={{ paddingLeft: `${depth * 16 + 28}px` }}>
          {branch.message}
        </div>
      );
    }
    if (branch.folders.length === 0) {
      return (
        <div className="py-1 text-[11px] text-muted-foreground" style={{ paddingLeft: `${depth * 16 + 28}px` }}>
          No subfolders
        </div>
      );
    }
    return branch.folders.map((folder) => renderNode(folder.accountId, folder.id, folder.name, depth));
  };

  const renderNode = (accountId: string, folderId: string | null, name: string, depth: number) => {
    const key = branchKey(accountId, folderId);
    const nodeId = folderId ?? "";
    const disabled = folderId !== null && blocked.includes(`${accountId}/${nodeId}`);
    const selected = value?.accountId === accountId && value.folderId === folderId;
    const expanded = open[key] === true;
    return (
      <div key={key}>
        <div
          className={`flex items-center gap-1 rounded-md pr-2 ${selected ? "bg-secondary" : "hover:bg-muted"} ${disabled ? "opacity-40" : ""}`}
          style={{ paddingLeft: `${depth * 16 + 4}px` }}
        >
          <button
            type="button"
            aria-label={expanded ? "Collapse" : "Expand"}
            aria-expanded={expanded}
            onClick={() => toggle(accountId, folderId)}
            className="flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-sm text-muted-foreground hover:text-foreground"
          >
            <IconChevronRight size={12} className={`transition-transform ${expanded ? "rotate-90" : ""}`} />
          </button>
          <button
            type="button"
            disabled={disabled}
            aria-pressed={selected}
            onClick={() => onChange({ accountId, folderId })}
            className="flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 py-1 text-left text-xs disabled:cursor-not-allowed"
          >
            {folderId === null ? <IconCloud size={14} className="shrink-0 text-ok" /> : <IconFolder size={14} className="shrink-0 text-warn" />}
            <span className="truncate">{name}</span>
          </button>
        </div>
        {expanded && renderBranch(accountId, folderId, depth + 1)}
      </div>
    );
  };

  const ready = accounts.filter((account) => account.status === "ready");

  return (
    <div className="max-h-64 overflow-y-auto rounded-md border border-border bg-background p-1" role="tree" aria-label="Choose destination folder">
      {ready.length === 0 && <div className="px-2 py-3 text-center text-xs text-muted-foreground">No accounts ready yet</div>}
      {ready.map((account) => renderNode(account.id, null, account.label || account.email, 0))}
    </div>
  );
}

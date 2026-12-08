"use client";

import { IconAlertTriangle, IconCheck, IconFileUpload, IconFolderUp, IconPlayerStop, IconRefresh, IconX } from "@tabler/icons-react";
import { Button, Card, Progress, Spinner } from "@/components/ui";
import { formatBytes } from "@/lib/format";
import type { UploadEntry } from "@/lib/upload-client";

export type UploadOption = { value: string; label: string };

export function UploadPanel({
  entries,
  options,
  target,
  onTargetChange,
  onPickFiles,
  onPickFolder,
  onCancel,
  onRetry,
  onClear,
  onClose,
}: {
  entries: UploadEntry[];
  options: UploadOption[];
  target: string;
  onTargetChange: (value: string) => void;
  onPickFiles: () => void;
  onPickFolder: () => void;
  onCancel: (id: number) => void;
  onRetry: (id: number) => void;
  onClear: () => void;
  onClose: () => void;
}) {
  const finished = entries.filter((entry) => entry.status === "done" || entry.status === "error" || entry.status === "cancelled").length;
  const insufficient = entries.find((entry) => entry.insufficient);

  return (
    <Card
      title="Unggah"
      className="rounded-lg border border-border bg-card p-3"
      actions={
        <>
          {finished > 0 && (
            <Button small variant="ghost" onClick={onClear}>
              Bersihkan selesai
            </Button>
          )}
          <Button small variant="ghost" aria-label="Tutup panel unggah" onClick={onClose}>
            <IconX size={14} />
          </Button>
        </>
      }
    >
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-2 text-xs text-secondary-foreground">
          Tujuan
          <select
            value={target}
            onChange={(event) => onTargetChange(event.target.value)}
            className="field h-8 rounded-md px-2 text-xs text-foreground outline-none"
          >
            {options.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
        </label>
        <Button small variant="primary" onClick={onPickFiles}>
          <IconFileUpload size={14} />
          Pilih berkas
        </Button>
        <Button small onClick={onPickFolder}>
          <IconFolderUp size={14} />
          Pilih folder
        </Button>
        <span className="text-[11px] text-muted-foreground">atau seret berkas dan folder ke halaman ini</span>
      </div>
      {insufficient && (
        <div className="mb-3 flex items-start gap-2 rounded-lg bg-warn/12 px-3 py-2 text-xs text-warn">
          <IconAlertTriangle size={14} className="mt-0.5 shrink-0" />
          <span>{insufficient.message}</span>
        </div>
      )}
      {entries.length === 0 ? (
        <div className="py-4 text-center text-xs text-muted-foreground">Antrean kosong</div>
      ) : (
        <ul className="divide-y divide-border">
          {entries.map((entry) => (
            <li key={entry.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-2">
              <div className="min-w-0">
                <div className="flex items-center gap-2 text-xs">
                  <span className="truncate font-medium text-foreground" title={[...entry.dirs, entry.name].join("/")}>
                    {entry.dirs.length > 0 ? `${entry.dirs.join("/")}/` : ""}
                    {entry.name}
                  </span>
                  <span className="shrink-0 text-muted-foreground">{formatBytes(entry.size)}</span>
                </div>
                {entry.status === "uploading" || entry.status === "queued" ? (
                  <div className="mt-1.5 flex items-center gap-2">
                    <div className="flex-1">
                      <Progress value={entry.loaded} max={entry.size || 1} tone="ok" />
                    </div>
                    <span className="w-24 shrink-0 text-right text-[11px] text-muted-foreground">
                      {entry.status === "queued" ? "Menunggu" : `${formatBytes(entry.loaded)} / ${formatBytes(entry.size)}`}
                    </span>
                  </div>
                ) : (
                  <div className={`mt-1 flex items-center gap-1 text-[11px] ${entry.status === "done" ? "text-ok" : entry.status === "error" ? "text-destructive" : "text-muted-foreground"}`}>
                    {entry.status === "done" && <IconCheck size={12} />}
                    {entry.status === "done" ? "Selesai" : (entry.message ?? "Dibatalkan")}
                  </div>
                )}
              </div>
              <div className="flex items-center gap-1">
                {entry.status === "uploading" && <Spinner size={12} />}
                {(entry.status === "uploading" || entry.status === "queued") && (
                  <Button small variant="ghost" aria-label={`Batalkan ${entry.name}`} onClick={() => onCancel(entry.id)}>
                    <IconPlayerStop size={14} />
                  </Button>
                )}
                {(entry.status === "error" || entry.status === "cancelled") && (
                  <Button small variant="ghost" aria-label={`Coba lagi ${entry.name}`} onClick={() => onRetry(entry.id)}>
                    <IconRefresh size={14} />
                    Coba lagi
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

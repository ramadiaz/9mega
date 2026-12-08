"use client";

import { useRef, useState } from "react";
import { IconCheck, IconUpload, IconX } from "@tabler/icons-react";
import { Button, Field, inputClass, Modal, Progress } from "@/components/ui";
import { useApp } from "@/lib/app-context";
import { formatBytes } from "@/lib/format";
import { errorMessage } from "@/lib/api-client";
import { uploadSmart } from "@/lib/upload-client";

type Entry = { id: number; file: File; sent: number; state: "waiting" | "sending" | "done" | "error"; message?: string };

export function UploadDrawer() {
  const { uploadOpen, closeUpload, accounts, toast, refreshAccounts } = useApp();
  const [account, setAccount] = useState("auto");
  const [entries, setEntries] = useState<Entry[]>([]);
  const [running, setRunning] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  if (!uploadOpen) return null;

  const patch = (id: number, change: Partial<Entry>) => setEntries((current) => current.map((entry) => (entry.id === id ? { ...entry, ...change } : entry)));

  const add = (files: FileList | null) => {
    if (!files) return;
    const base = Date.now();
    setEntries((current) => [...current, ...Array.from(files).map((file, index) => ({ id: base + index, file, sent: 0, state: "waiting" as const }))]);
  };

  const start = async () => {
    setRunning(true);
    for (const entry of entries.filter((item) => item.state === "waiting" || item.state === "error")) {
      patch(entry.id, { state: "sending", sent: 0, message: undefined });
      try {
        await uploadSmart(entry.file, { account, folder: null }, (sent) => patch(entry.id, { sent }), (message) => toast(message, "info")).promise;
        patch(entry.id, { state: "done", sent: entry.file.size });
      } catch (error) {
        patch(entry.id, { state: "error", message: errorMessage(error, "Upload failed") });
      }
    }
    setRunning(false);
    toast("Uploads processed", "ok");
    void refreshAccounts();
  };

  const pending = entries.some((entry) => entry.state === "waiting" || entry.state === "error");

  return (
    <Modal title="Upload files" onClose={closeUpload}>
      <div className="space-y-3">
        <Field label="Destination account" hint="Automatically picks an account with enough space based on the routing strategy in Settings. Files go to the account root.">
          <select className={`${inputClass}`} value={account} onChange={(event) => setAccount(event.target.value)}>
            <option value="auto">Automatic</option>
            {accounts
              .filter((item) => item.status === "ready")
              .map((item) => (
                <option key={item.id} value={item.id}>
                  {item.label}
                </option>
              ))}
          </select>
        </Field>
        <input
          ref={input}
          type="file"
          multiple
          className="hidden"
          onChange={(event) => {
            add(event.target.files);
            event.target.value = "";
          }}
        />
        <button
          type="button"
          onClick={() => input.current?.click()}
          className="flex w-full cursor-pointer flex-col items-center gap-1 rounded-lg border border-dashed border-border py-6 text-xs text-muted-foreground hover:border-ring hover:text-foreground"
        >
          <IconUpload size={18} />
          Choose files from your computer
        </button>
        {entries.length > 0 && (
          <ul className="max-h-64 space-y-2 overflow-auto">
            {entries.map((entry) => (
              <li key={entry.id} className="text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="min-w-0 truncate text-foreground">{entry.file.name}</span>
                  <span className="flex shrink-0 items-center gap-1 text-muted-foreground">
                    {entry.state === "done" ? <IconCheck size={12} className="text-ok" /> : null}
                    {formatBytes(entry.file.size)}
                    {entry.state === "waiting" && (
                      <button type="button" aria-label="Remove from list" className="cursor-pointer" onClick={() => setEntries((current) => current.filter((item) => item.id !== entry.id))}>
                        <IconX size={12} />
                      </button>
                    )}
                  </span>
                </div>
                {entry.state !== "waiting" && (
                  <div className="mt-1">
                    <Progress value={entry.sent} max={entry.file.size || 1} tone={entry.state === "error" ? "error" : "ok"} />
                  </div>
                )}
                {entry.message && <div className="mt-1 text-destructive">{entry.message}</div>}
              </li>
            ))}
          </ul>
        )}
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={closeUpload}>Close</Button>
          <Button variant="primary" busy={running} disabled={!pending} onClick={() => void start()}>
            Start upload
          </Button>
        </div>
      </div>
    </Modal>
  );
}

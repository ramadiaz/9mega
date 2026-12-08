"use client";

import { IconX } from "@tabler/icons-react";
import { useApp } from "@/lib/app-context";

export function Toasts() {
  const { toasts, dismissToast } = useApp();
  return (
    <div className="fixed bottom-10 right-4 z-50 space-y-2" aria-live="polite">
      {toasts.map((item) => (
        <div
          key={item.id}
          className={`flex max-w-sm items-start gap-2 rounded-lg border px-3 py-2 text-xs shadow-md ${
            item.kind === "error" ? "border-destructive/30 bg-popover text-destructive" : item.kind === "ok" ? "border-ok/30 bg-popover text-ok" : "border-border bg-popover text-foreground"
          }`}
        >
          <span className="flex-1 whitespace-pre-wrap break-words">{item.message}</span>
          <button type="button" aria-label="Tutup" className="cursor-pointer" onClick={() => dismissToast(item.id)}>
            <IconX size={13} />
          </button>
        </div>
      ))}
    </div>
  );
}

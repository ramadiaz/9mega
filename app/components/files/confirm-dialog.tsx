"use client";

import { useState, type ReactNode } from "react";
import { Button, Modal } from "@/components/ui";

export function ConfirmDialog({
  title,
  message,
  confirmLabel,
  danger = true,
  onConfirm,
  onClose,
}: {
  title: string;
  message: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  onConfirm: () => Promise<boolean>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  return (
    <Modal title={title} onClose={busy ? () => undefined : onClose}>
      <form
        className="space-y-3"
        onSubmit={async (event) => {
          event.preventDefault();
          setBusy(true);
          const done = await onConfirm();
          setBusy(false);
          if (done) onClose();
        }}
      >
        <div className="text-xs leading-5 text-secondary-foreground">{message}</div>
        <div className="flex justify-end gap-2 pt-2">
          <Button onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" variant={danger ? "danger" : "primary"} busy={busy} autoFocus>
            {confirmLabel}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

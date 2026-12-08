"use client";

import { useEffect, useRef, useState, type ButtonHTMLAttributes, type CSSProperties, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { IconDots, IconLoader2, IconX } from "@tabler/icons-react";

const buttonVariants = {
  default: "bg-transparent text-foreground shadow-[inset_0_0_0_1px_var(--color-border)] hover:bg-secondary",
  primary: "bg-primary text-primary-foreground hover:bg-primary/85",
  danger: "bg-transparent text-destructive shadow-[inset_0_0_0_1px_var(--color-border)] hover:bg-destructive/10",
  ghost: "text-secondary-foreground hover:bg-secondary hover:text-foreground",
};

export const inputBase = "field block h-8 rounded-md px-2.5 text-foreground placeholder:text-dim outline-none disabled:opacity-50";

export const inputClass = `w-full ${inputBase}`;

export const textareaClass = `w-full ${inputBase.replace("h-8 ", "")} py-1.5`;

export function Button({
  variant = "default",
  small,
  busy,
  className = "",
  children,
  disabled,
  type = "button",
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: keyof typeof buttonVariants; small?: boolean; busy?: boolean }) {
  return (
    <button
      {...props}
      type={type}
      disabled={disabled || busy}
      className={`inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-sm text-xs font-medium leading-4 transition-all duration-100 disabled:pointer-events-none disabled:opacity-50 ${
        small ? "px-2 py-0.5 text-[0.6875rem]" : "px-3 py-1.5"
      } ${buttonVariants[variant]} ${className}`}
    >
      {busy && <IconLoader2 size={12} className="animate-spin" />}
      {children}
    </button>
  );
}

export function Badge({ tone = "neutral", children }: { tone?: "ok" | "warn" | "error" | "neutral" | "brand"; children: ReactNode }) {
  const tones = {
    ok: "bg-ok/15 text-ok",
    warn: "bg-warn/15 text-warn",
    error: "bg-destructive/12 text-destructive",
    neutral: "bg-muted text-secondary-foreground",
    brand: "bg-secondary text-foreground",
  };
  return <span className={`inline-flex items-center gap-1 rounded-sm px-1.5 py-0.5 text-[0.6875rem] font-medium ${tones[tone]}`}>{children}</span>;
}

export type BannerArt = "statue" | "stag" | "eye" | "book" | "deer" | "collage";

export function Banner({ art, title, description, tint = "#3f6b4c" }: { art: BannerArt; title: string; description: string; tint?: string }) {
  return (
    <section className="tile relative mb-6 flex min-h-28 flex-col justify-center overflow-hidden px-5 py-4" style={{ "--tile-tint": tint } as CSSProperties}>
      <div className={`banner-art art-banner-${art}`} />
      <div className="relative max-w-lg">
        <h1 className="text-xl font-semibold tracking-tight text-foreground">{title}</h1>
        <p className="mt-1 text-[0.8125rem] text-secondary-foreground">{description}</p>
      </div>
    </section>
  );
}

export function PageHeader({ subtitle, actions }: { subtitle?: string; actions?: ReactNode }) {
  if (!subtitle && !actions) return null;
  return (
    <div className="mb-6 flex min-h-7 items-center justify-between gap-4">
      <p className="min-w-0 break-all font-mono text-[0.6875rem] leading-4 text-muted-foreground">{subtitle}</p>
      <div className="flex shrink-0 items-center gap-2">{actions}</div>
    </div>
  );
}

export function Card({ title, actions, children, className = "" }: { title?: string; actions?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={`mb-6 ${className}`}>
      {(title || actions) && (
        <header className="mb-2 flex items-center justify-between gap-2 pt-2">
          <h2 className="text-[0.8125rem] font-medium text-foreground">{title}</h2>
          <div className="flex items-center gap-2">{actions}</div>
        </header>
      )}
      {children}
    </section>
  );
}

export function ListRow({ title, description, action, below, wide }: { title: ReactNode; description?: ReactNode; action?: ReactNode; below?: ReactNode; wide?: boolean }) {
  return (
    <div className="@container">
      <div className={`grid gap-3 py-3 ${wide ? "" : "@2xl:grid-cols-[minmax(0,1fr)_minmax(15rem,22rem)] @2xl:items-center"}`}>
        <div className="min-w-0">
          <div className="text-[0.8125rem] font-medium text-foreground">{title}</div>
          {description && <div className="mt-1 text-xs leading-4 text-muted-foreground">{description}</div>}
          {below}
        </div>
        {!wide && action && <div className="flex min-w-0 flex-wrap items-center gap-2 @2xl:justify-end">{action}</div>}
      </div>
    </div>
  );
}

export type MenuItem = { label: string; icon?: ReactNode; danger?: boolean; separated?: boolean; onClick: () => void };

export function Menu({ items }: { items: MenuItem[] }) {
  const [position, setPosition] = useState<{ right: number; top?: number; bottom?: number } | null>(null);
  const buttonRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const open = position !== null;
  useEffect(() => {
    if (!open) return;
    const close = () => setPosition(null);
    const down = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!buttonRef.current?.contains(target) && !panelRef.current?.contains(target)) close();
    };
    const key = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    document.addEventListener("mousedown", down);
    document.addEventListener("keydown", key);
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", down);
      document.removeEventListener("keydown", key);
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open]);
  const toggle = () => {
    if (open) {
      setPosition(null);
      return;
    }
    const rect = buttonRef.current?.getBoundingClientRect();
    if (!rect) return;
    const right = Math.max(8, window.innerWidth - rect.right);
    const height = items.length * 28 + 12;
    const below = window.innerHeight - rect.bottom;
    setPosition(below >= height + 8 ? { right, top: rect.bottom + 4 } : { right, bottom: window.innerHeight - rect.top + 4 });
  };
  return (
    <div ref={buttonRef} className="relative">
      <Button small variant="ghost" aria-label="More actions" aria-expanded={open} onClick={toggle}>
        <IconDots size={14} />
      </Button>
      {position &&
        createPortal(
          <div
            ref={panelRef}
            className="fixed z-50 min-w-48 whitespace-nowrap rounded-lg border border-border bg-popover p-1 text-xs shadow-md"
            style={position}
          >
            {items.map((item) => (
              <div key={item.label}>
                {item.separated && <div className="mx-1 my-1 h-px bg-border" />}
                <button
                  type="button"
                  className={`flex h-7 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left hover:bg-secondary ${item.danger ? "text-destructive" : "text-foreground"}`}
                  onClick={() => {
                    setPosition(null);
                    item.onClick();
                  }}
                >
                  {item.icon}
                  {item.label}
                </button>
              </div>
            ))}
          </div>,
          document.body,
        )}
    </div>
  );
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 block text-xs font-medium text-secondary-foreground">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-[11px] text-muted-foreground">{hint}</span>}
    </label>
  );
}

export function Tabs<T extends string>({
  tabs,
  value,
  onChange,
  className = "mb-5",
}: {
  tabs: { id: T; label: string }[];
  value: T;
  onChange: (id: T) => void;
  className?: string;
}) {
  return (
    <div className={`inline-grid w-fit auto-cols-max grid-flow-col gap-0.5 rounded-md bg-muted p-0.5 ${className}`}>
      {tabs.map((tab) => (
        <button
          type="button"
          key={tab.id}
          onClick={() => onChange(tab.id)}
          aria-pressed={value === tab.id}
          className={`flex cursor-pointer items-center justify-center rounded-sm px-2.5 py-0.5 text-[0.6875rem] font-medium transition-colors ${
            value === tab.id ? "bg-background text-foreground shadow-[inset_0_0_0_1px_var(--color-border)]" : "text-muted-foreground hover:text-foreground"
          }`}
        >
          {tab.label}
        </button>
      ))}
    </div>
  );
}

export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [onClose]);

  return (
    <div className="fixed inset-0 z-40 flex items-start justify-center overflow-y-auto bg-foreground/25 p-8 backdrop-blur-xs" onMouseDown={onClose}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`w-full ${wide ? "max-w-4xl" : "max-w-lg"} rounded-xl border border-border bg-popover text-foreground shadow-xl`}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <header className="flex items-center justify-between px-4 pt-3">
          <h2 className="min-w-0 truncate text-sm font-semibold text-foreground" title={title}>
            {title}
          </h2>
          <button type="button" aria-label="Close" onClick={onClose} className="-mr-2 flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted-foreground hover:bg-secondary hover:text-foreground">
            <IconX size={14} />
          </button>
        </header>
        <div className="p-4 pt-3">{children}</div>
      </div>
    </div>
  );
}

export function ConfirmButton({
  label,
  title,
  message,
  confirmLabel = "Continue",
  onConfirm,
  variant = "danger",
  small,
  disabled,
  children,
}: {
  label: ReactNode;
  title: string;
  message: ReactNode;
  confirmLabel?: string;
  onConfirm: () => void | Promise<void>;
  variant?: "default" | "danger" | "primary";
  small?: boolean;
  disabled?: boolean;
  children?: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  return (
    <>
      <Button variant={variant} small={small} disabled={disabled} onClick={() => setOpen(true)}>
        {label}
      </Button>
      {open && (
        <Modal title={title} onClose={() => setOpen(false)}>
          <div className="space-y-3 text-secondary-foreground">
            <div>{message}</div>
            {children}
            <div className="flex justify-end gap-2 pt-2">
              <Button onClick={() => setOpen(false)}>Cancel</Button>
              <Button
                variant={variant}
                busy={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    await onConfirm();
                  } finally {
                    setBusy(false);
                    setOpen(false);
                  }
                }}
              >
                {confirmLabel}
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </>
  );
}

export function Notice({ tone = "warn", children }: { tone?: "warn" | "error" | "info" | "ok"; children: ReactNode }) {
  const tones = {
    warn: "bg-warn/12 text-warn",
    error: "bg-destructive/10 text-destructive",
    ok: "bg-ok/12 text-ok",
    info: "bg-muted text-secondary-foreground",
  };
  return <div className={`rounded-lg px-3 py-2 text-xs ${tones[tone]}`}>{children}</div>;
}

export function EmptyState({ children }: { children: ReactNode }) {
  return <div className="grid min-h-24 place-items-center px-4 py-6 text-center text-xs text-muted-foreground">{children}</div>;
}

export function Progress({ value, max, tone }: { value: number; max: number; tone?: "ok" | "warn" | "error" }) {
  const ratio = max > 0 ? Math.min(1, Math.max(0, value / max)) : 0;
  const auto = tone ?? (ratio >= 0.95 ? "error" : ratio >= 0.8 ? "warn" : "ok");
  const colors = { ok: "bg-ok", warn: "bg-warn", error: "bg-destructive" };
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuemin={0} aria-valuemax={max} aria-valuenow={value}>
      <div className={`h-full rounded-full transition-[width] duration-300 ${colors[auto]}`} style={{ width: `${ratio * 100}%` }} />
    </div>
  );
}

export function Spinner({ size = 16 }: { size?: number }) {
  return <IconLoader2 size={size} className="animate-spin text-muted-foreground" aria-label="Loading" />;
}

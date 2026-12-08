"use client";

import Link from "next/link";
import type { ReactNode } from "react";
import { IconArrowsTransferDown, IconCloud, IconDatabase, IconUsers } from "@tabler/icons-react";
import { useApp } from "@/lib/app-context";
import { formatBytes } from "@/lib/format";

function Item({ href, icon, label, value, tone, title }: { href?: string; icon: ReactNode; label?: string; value: ReactNode; tone?: "ok" | "warn" | "error"; title?: string }) {
  const color = tone === "ok" ? "text-ok" : tone === "warn" ? "text-warn" : tone === "error" ? "text-destructive" : "text-foreground";
  const content = (
    <>
      <span className="text-muted-foreground [&_svg]:size-3">{icon}</span>
      {label && <span className="text-secondary-foreground">{label}</span>}
      <span className={`tabular-nums ${color}`}>{value}</span>
    </>
  );
  const className = "flex h-full shrink-0 items-center gap-1.5 rounded-sm px-1.5";
  return href ? (
    <Link href={href} title={title} className={`${className} hover:bg-muted`}>
      {content}
    </Link>
  ) : (
    <div title={title} className={className}>
      {content}
    </div>
  );
}

export function StatusBar() {
  const { accounts, jobs, connected } = useApp();
  const ready = accounts.filter((account) => account.status === "ready").length;
  const broken = accounts.length - ready;
  const used = accounts.reduce((sum, account) => sum + (account.spaceUsed ?? 0), 0);
  const total = accounts.reduce((sum, account) => sum + (account.spaceTotal ?? 0), 0);
  const active = jobs.filter((job) => job.status === "running" || job.status === "queued").length;

  return (
    <footer className="flex h-6 shrink-0 items-center justify-between gap-4 border-t border-border bg-surface px-2 text-[0.6875rem]">
      <div className="flex h-full min-w-0 items-center gap-3">
        <Item href="/accounts" icon={<IconUsers />} label="Accounts" value={`${ready}/${accounts.length}`} tone={broken > 0 ? "warn" : ready > 0 ? "ok" : undefined} title="Accounts ready / total" />
        <Item href="/accounts" icon={<IconDatabase />} label="Used" value={`${formatBytes(used)} / ${formatBytes(total)}`} title="Combined quota" />
        <Item href="/transfers" icon={<IconArrowsTransferDown />} label="Transfers" value={active} tone={active > 0 ? "ok" : undefined} title="Active transfers" />
      </div>
      <div className="flex h-full items-center gap-3">
        <Item icon={<IconCloud />} value={connected ? "Connected" : "Disconnected"} tone={connected ? "ok" : "warn"} title="Live event connection" />
      </div>
    </footer>
  );
}

"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { IconRefresh, IconUpload } from "@tabler/icons-react";
import { Badge, Button, Card, EmptyState, ListRow, Notice, Progress, Spinner } from "@/components/ui";
import { useApp } from "@/lib/app-context";
import { errorMessage, requestJson } from "@/lib/api-client";
import { formatBytes, formatDate, formatPercent } from "@/lib/format";
import type { FileKind, OverviewResponse } from "@/lib/types";

const kindLabels: Record<FileKind, string> = {
  folder: "Folder",
  image: "Images",
  video: "Video",
  audio: "Audio",
  document: "Documents",
  archive: "Archives",
  code: "Code",
  other: "Other",
};

export default function HomePage() {
  const { openUpload, treeVersion, jobs, refreshAccounts } = useApp();
  const [overview, setOverview] = useState<OverviewResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    let cancelled = false;
    requestJson<OverviewResponse>("/api/overview", undefined, "Failed to load overview")
      .then((data) => {
        if (cancelled) return;
        setOverview(data);
        setError("");
      })
      .catch((failure) => {
        if (!cancelled) setError(errorMessage(failure, "Failed to load overview"));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [treeVersion, reload]);

  const totals = overview?.totals;
  const activeJobs = jobs.filter((job) => job.status === "running" || job.status === "queued").length;
  const breakdown = [...(overview?.kindBreakdown ?? [])].sort((a, b) => b.bytes - a.bytes);
  const maxKind = breakdown.reduce((max, item) => Math.max(max, item.bytes), 0);

  const tiles = [
    { label: "Accounts", value: totals ? `${totals.readyCount}/${totals.accountCount}` : "-", sub: "ready to use", tone: "tile-ok", href: "/accounts" },
    { label: "Used", value: totals ? formatBytes(totals.used) : "-", sub: totals ? `${formatPercent(totals.used, totals.total)} of total` : "", tone: "tile-cool", href: "/accounts" },
    { label: "Free", value: totals ? formatBytes(totals.free) : "-", sub: totals ? `of ${formatBytes(totals.total)}` : "", tone: "tile-ok", href: "/accounts" },
    { label: "Active transfers", value: activeJobs, sub: activeJobs ? "in progress" : "none", tone: "tile-warm", href: "/transfers" },
  ];

  return (
    <div>
      <div className="mb-4 flex justify-end gap-2">
        <Button
          busy={loading}
          onClick={() => {
            setLoading(true);
            setReload((value) => value + 1);
            void refreshAccounts();
          }}
        >
          <IconRefresh size={13} /> Refresh
        </Button>
        <Button variant="primary" onClick={openUpload}>
          <IconUpload size={13} /> Upload files
        </Button>
      </div>

      {error && (
        <div className="mb-4">
          <Notice tone="error">{error}</Notice>
        </div>
      )}

      <section className="tile tile-hero relative flex min-h-44 flex-col justify-between overflow-hidden p-5">
        <div className="art-hero absolute inset-y-0 right-0 w-72 opacity-70" />
        <div className="relative">
          <div className="text-xs text-secondary-foreground">Combined quota</div>
          <div className="mt-3 text-3xl font-semibold tracking-tight text-foreground">{totals ? `${formatBytes(totals.free)} free` : loading ? "Loading..." : "No data yet"}</div>
          <p className="mt-2 max-w-xl text-[0.8125rem] text-secondary-foreground">
            {totals && totals.accountCount > 0
              ? `${formatBytes(totals.used)} used of ${formatBytes(totals.total)} across ${totals.accountCount} MEGA accounts.`
              : "Add a MEGA account to combine all quotas into one space."}
          </p>
        </div>
        <div className="relative mt-6 max-w-xl">
          <Progress value={totals?.used ?? 0} max={totals?.total ?? 0} />
        </div>
      </section>

      <div className="mt-5 grid grid-cols-2 gap-5 lg:grid-cols-4">
        {tiles.map((item) => (
          <Link key={item.label} href={item.href} className={`tile ${item.tone} block p-4 text-left`}>
            <div className="text-xs text-muted-foreground">{item.label}</div>
            <div className="mt-3 text-2xl font-semibold tracking-tight text-foreground">{item.value}</div>
            <div className="mt-0.5 text-xs text-muted-foreground">{item.sub}</div>
          </Link>
        ))}
      </div>

      <Card title="Accounts" className="mt-10" actions={<Link href="/accounts" className="text-xs text-secondary-foreground hover:text-foreground">Manage accounts</Link>}>
        {loading && !overview ? (
          <EmptyState>
            <Spinner />
          </EmptyState>
        ) : overview && overview.accounts.length > 0 ? (
          <div className="grid grid-cols-1 gap-5 md:grid-cols-2 xl:grid-cols-3">
            {overview.accounts.map((account) => (
              <div key={account.id} className={`tile ${account.status === "ready" ? "tile-ok" : "tile-warm"} flex min-h-36 flex-col p-4`}>
                <div className="flex items-center justify-between gap-2">
                  <div className="min-w-0 truncate text-base font-semibold text-foreground">{account.label}</div>
                  <Badge tone={account.status === "ready" ? "ok" : "error"}>{account.status === "ready" ? "Ready" : "Error"}</Badge>
                </div>
                <div className="mt-1 truncate font-mono text-[0.6875rem] text-muted-foreground">{account.email}</div>
                <div className="mt-auto pt-4">
                  {account.status === "ready" && account.spaceTotal ? (
                    <>
                      <Progress value={account.spaceUsed ?? 0} max={account.spaceTotal} />
                      <div className="mt-1.5 flex justify-between text-[0.6875rem] text-muted-foreground">
                        <span>{formatBytes(account.spaceUsed ?? 0)} used</span>
                        <span>{formatBytes(account.spaceTotal)}</span>
                      </div>
                    </>
                  ) : (
                    <div className="text-xs text-destructive">{account.message ?? "Quota unavailable"}</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <EmptyState>
            No accounts yet. <Link href="/accounts" className="ml-1 underline">Add a MEGA account</Link>
          </EmptyState>
        )}
      </Card>

      <div className="grid gap-8 lg:grid-cols-2">
        <Card title="File types">
          {breakdown.length === 0 ? (
            <EmptyState>No files yet</EmptyState>
          ) : (
            <div className="space-y-3">
              {breakdown.map((item) => (
                <div key={item.kind}>
                  <div className="mb-1 flex justify-between text-xs">
                    <span className="text-foreground">{kindLabels[item.kind] ?? item.kind}</span>
                    <span className="text-muted-foreground">
                      {item.count.toLocaleString("en-US")} files · {formatBytes(item.bytes)}
                    </span>
                  </div>
                  <Progress value={item.bytes} max={maxKind} tone="ok" />
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card title="Recent" actions={<Link href="/files" className="text-xs text-secondary-foreground hover:text-foreground">View files</Link>}>
          {!overview || overview.recent.length === 0 ? (
            <EmptyState>No recent files</EmptyState>
          ) : (
            <div className="divide-y divide-border/60">
              {overview.recent.slice(0, 8).map((item) => (
                <ListRow
                  key={`${item.accountId}-${item.id}`}
                  wide
                  title={<span className="block truncate">{item.name}</span>}
                  description={`${item.accountLabel} · ${item.directory ? "Folder" : formatBytes(item.size)} · ${formatDate(item.timestamp)}`}
                />
              ))}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}

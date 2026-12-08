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
  image: "Gambar",
  video: "Video",
  audio: "Audio",
  document: "Dokumen",
  archive: "Arsip",
  code: "Kode",
  other: "Lainnya",
};

export default function HomePage() {
  const { openUpload, treeVersion, jobs, refreshAccounts } = useApp();
  const [overview, setOverview] = useState<OverviewResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    let cancelled = false;
    requestJson<OverviewResponse>("/api/overview", undefined, "Gagal memuat ringkasan")
      .then((data) => {
        if (cancelled) return;
        setOverview(data);
        setError("");
      })
      .catch((failure) => {
        if (!cancelled) setError(errorMessage(failure, "Gagal memuat ringkasan"));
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
    { label: "Akun", value: totals ? `${totals.readyCount}/${totals.accountCount}` : "-", sub: "siap dipakai", tone: "tile-ok", href: "/accounts" },
    { label: "Terpakai", value: totals ? formatBytes(totals.used) : "-", sub: totals ? `${formatPercent(totals.used, totals.total)} dari total` : "", tone: "tile-cool", href: "/accounts" },
    { label: "Bebas", value: totals ? formatBytes(totals.free) : "-", sub: totals ? `dari ${formatBytes(totals.total)}` : "", tone: "tile-ok", href: "/accounts" },
    { label: "Transfer aktif", value: activeJobs, sub: activeJobs ? "sedang berjalan" : "tidak ada", tone: "tile-warm", href: "/transfers" },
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
          <IconRefresh size={13} /> Segarkan
        </Button>
        <Button variant="primary" onClick={openUpload}>
          <IconUpload size={13} /> Unggah berkas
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
          <div className="text-xs text-secondary-foreground">Kuota gabungan</div>
          <div className="mt-3 text-3xl font-semibold tracking-tight text-foreground">{totals ? `${formatBytes(totals.free)} masih bebas` : loading ? "Memuat..." : "Belum ada data"}</div>
          <p className="mt-2 max-w-xl text-[0.8125rem] text-secondary-foreground">
            {totals && totals.accountCount > 0
              ? `${formatBytes(totals.used)} terpakai dari ${formatBytes(totals.total)} di ${totals.accountCount} akun MEGA.`
              : "Tambahkan akun MEGA untuk menggabungkan seluruh kuota menjadi satu ruang."}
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

      <Card title="Akun" className="mt-10" actions={<Link href="/accounts" className="text-xs text-secondary-foreground hover:text-foreground">Kelola akun</Link>}>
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
                  <Badge tone={account.status === "ready" ? "ok" : "error"}>{account.status === "ready" ? "Siap" : "Bermasalah"}</Badge>
                </div>
                <div className="mt-1 truncate font-mono text-[0.6875rem] text-muted-foreground">{account.email}</div>
                <div className="mt-auto pt-4">
                  {account.status === "ready" && account.spaceTotal ? (
                    <>
                      <Progress value={account.spaceUsed ?? 0} max={account.spaceTotal} />
                      <div className="mt-1.5 flex justify-between text-[0.6875rem] text-muted-foreground">
                        <span>{formatBytes(account.spaceUsed ?? 0)} terpakai</span>
                        <span>{formatBytes(account.spaceTotal)}</span>
                      </div>
                    </>
                  ) : (
                    <div className="text-xs text-destructive">{account.message ?? "Kuota tidak tersedia"}</div>
                  )}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <EmptyState>
            Belum ada akun. <Link href="/accounts" className="ml-1 underline">Tambah akun MEGA</Link>
          </EmptyState>
        )}
      </Card>

      <div className="grid gap-8 lg:grid-cols-2">
        <Card title="Jenis berkas">
          {breakdown.length === 0 ? (
            <EmptyState>Belum ada berkas</EmptyState>
          ) : (
            <div className="space-y-3">
              {breakdown.map((item) => (
                <div key={item.kind}>
                  <div className="mb-1 flex justify-between text-xs">
                    <span className="text-foreground">{kindLabels[item.kind] ?? item.kind}</span>
                    <span className="text-muted-foreground">
                      {item.count.toLocaleString("id-ID")} berkas · {formatBytes(item.bytes)}
                    </span>
                  </div>
                  <Progress value={item.bytes} max={maxKind} tone="ok" />
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card title="Terbaru" actions={<Link href="/files" className="text-xs text-secondary-foreground hover:text-foreground">Lihat berkas</Link>}>
          {!overview || overview.recent.length === 0 ? (
            <EmptyState>Belum ada berkas terbaru</EmptyState>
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

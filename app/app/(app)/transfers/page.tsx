"use client";

import { useEffect, useState } from "react";
import { IconAlertTriangle, IconArrowsTransferDown, IconCheck, IconPlayerStop } from "@tabler/icons-react";
import { Badge, Button, Card, EmptyState, PageHeader, Progress } from "@/components/ui";
import { errorMessage, requestJson } from "@/lib/api-client";
import { useApp } from "@/lib/app-context";
import { formatBytes, formatDate } from "@/lib/format";
import type { Job, JobStatus, TransferOperation } from "@/lib/types";

const operationLabel: Record<TransferOperation, string> = {
  upload: "Unggah",
  download: "Unduh",
  copy: "Salin",
  move: "Pindah",
};

const statusLabel: Record<JobStatus, string> = {
  queued: "Mengantre",
  running: "Berjalan",
  done: "Selesai",
  error: "Gagal",
  cancelled: "Dibatalkan",
};

const statusTone: Record<JobStatus, "ok" | "warn" | "error" | "neutral" | "brand"> = {
  queued: "neutral",
  running: "brand",
  done: "ok",
  error: "error",
  cancelled: "warn",
};

function formatSpeed(job: Job, now: number): string | null {
  if (job.status !== "running" || job.bytesDone <= 0) return null;
  const seconds = now - job.startedAt;
  if (seconds < 1) return null;
  return `${formatBytes(job.bytesDone / seconds)}/dtk`;
}

export default function TransfersPage() {
  const { jobs, toast } = useApp();
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000));
  const [clearing, setClearing] = useState(false);
  const [cancelling, setCancelling] = useState<string | null>(null);

  const active = jobs.filter((job) => job.status === "queued" || job.status === "running");
  const failed = jobs.filter((job) => job.status === "error" || job.status === "cancelled");
  const finished = jobs.filter((job) => job.status === "done");
  const hasActive = active.length > 0;

  useEffect(() => {
    if (!hasActive) return;
    const timer = setInterval(() => setNow(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(timer);
  }, [hasActive]);

  const cancel = async (job: Job) => {
    setCancelling(job.id);
    try {
      await requestJson(`/api/jobs/${encodeURIComponent(job.id)}`, { method: "DELETE" }, "Gagal membatalkan transfer");
      toast("Transfer dibatalkan", "ok");
    } catch (error) {
      toast(errorMessage(error, "Gagal membatalkan transfer"), "error");
    } finally {
      setCancelling(null);
    }
  };

  const clear = async () => {
    setClearing(true);
    try {
      await requestJson("/api/jobs/clear", { method: "POST" }, "Gagal membersihkan riwayat");
      toast("Riwayat dibersihkan", "ok");
    } catch (error) {
      toast(errorMessage(error, "Gagal membersihkan riwayat"), "error");
    } finally {
      setClearing(false);
    }
  };

  const renderJob = (job: Job) => {
    const running = job.status === "queued" || job.status === "running";
    const speed = formatSpeed(job, now);
    const route = job.sourceAccountLabel || job.targetAccountLabel ? `${job.sourceAccountLabel ?? "Perangkat"} → ${job.targetAccountLabel ?? "-"}` : null;
    return (
      <li key={job.id} className="grid gap-2 border-b border-border px-4 py-3 last:border-0 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-[0.8125rem] font-medium text-foreground" title={job.title}>
              {job.title}
            </span>
            <Badge tone={statusTone[job.status]}>{statusLabel[job.status]}</Badge>
            <Badge>{operationLabel[job.operation]}</Badge>
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted-foreground">
            {route && <span>{route}</span>}
            {job.itemsTotal > 0 && (
              <span>
                {job.itemsDone}/{job.itemsTotal} item
              </span>
            )}
            {job.bytesTotal > 0 && (
              <span>
                {formatBytes(job.bytesDone)} / {formatBytes(job.bytesTotal)}
              </span>
            )}
            {speed && <span>≈ {speed}</span>}
            <span>{formatDate(job.finishedAt ?? job.startedAt)}</span>
          </div>
          {job.status === "running" && job.bytesTotal > 0 && (
            <div className="mt-2">
              <Progress value={job.bytesDone} max={job.bytesTotal} tone="ok" />
            </div>
          )}
          {job.message && <p className={`mt-1.5 text-[11px] ${job.status === "error" ? "text-destructive" : "text-muted-foreground"}`}>{job.message}</p>}
        </div>
        {running && (
          <Button small variant="danger" busy={cancelling === job.id} onClick={() => void cancel(job)}>
            <IconPlayerStop size={12} />
            Batalkan
          </Button>
        )}
      </li>
    );
  };

  const section = (title: string, icon: React.ReactNode, list: Job[]) =>
    list.length > 0 && (
      <Card title={`${title} (${list.length})`}>
        <div className="mb-1 flex items-center gap-1.5 text-muted-foreground">{icon}</div>
        <ul className="overflow-hidden rounded-lg border border-border bg-card">{list.map(renderJob)}</ul>
      </Card>
    );

  return (
    <div>
      <PageHeader
        subtitle={hasActive ? `${active.length} transfer aktif` : undefined}
        actions={
          <Button onClick={() => void clear()} busy={clearing} disabled={finished.length + failed.length === 0}>
            Bersihkan
          </Button>
        }
      />
      {jobs.length === 0 ? (
        <EmptyState>Belum ada transfer. Unggah, salin, atau pindahkan berkas lintas akun untuk melihat prosesnya di sini.</EmptyState>
      ) : (
        <>
          {section("Aktif", <IconArrowsTransferDown size={14} />, active)}
          {section("Gagal", <IconAlertTriangle size={14} />, failed)}
          {section("Selesai", <IconCheck size={14} />, finished)}
        </>
      )}
    </div>
  );
}

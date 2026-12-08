"use client";

import { useState } from "react";
import { IconKey, IconPencil, IconPlus, IconRefresh } from "@tabler/icons-react";
import { Badge, Banner, Button, Card, ConfirmButton, EmptyState, Field, inputClass, ListRow, Modal, Notice, PageHeader, Progress, Spinner } from "@/components/ui";
import { useApp } from "@/lib/app-context";
import { errorMessage, requestJson } from "@/lib/api-client";
import { formatBytes, formatPercent } from "@/lib/format";
import type { AccountSummary } from "@/lib/types";

function AddAccountModal({ onClose }: { onClose: () => void }) {
  const { toast, refreshAccounts } = useApp();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [label, setLabel] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await requestJson(
        "/api/accounts",
        {
          method: "POST",
          body: JSON.stringify({ email: email.trim(), password, label: label.trim() || email.trim(), secondFactorCode: code.trim() || undefined }),
        },
        "Gagal menambah akun",
      );
      toast("Akun berhasil ditambahkan", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      setError(errorMessage(failure, "Gagal menambah akun"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="Tambah akun MEGA" onClose={onClose}>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <Field label="Email">
          <input className={inputClass} type="email" autoComplete="off" value={email} onChange={(event) => setEmail(event.target.value)} required />
        </Field>
        <Field label="Password MEGA" hint="Hanya dipakai untuk masuk sekali, tidak disimpan.">
          <input className={inputClass} type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} required />
        </Field>
        <Field label="Label" hint="Nama pendek untuk mengenali akun ini.">
          <input className={inputClass} value={label} onChange={(event) => setLabel(event.target.value)} placeholder="Contoh: MEGA 1" />
        </Field>
        <Field label="Kode 2FA" hint="Isi bila akun memakai verifikasi dua langkah.">
          <input className={`${inputClass} font-mono`} inputMode="numeric" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
        </Field>
        {error && <Notice tone="error">{error}</Notice>}
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Batal</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!email || !password}>
            Tambah akun
          </Button>
        </div>
      </form>
    </Modal>
  );
}

function RenameModal({ account, onClose }: { account: AccountSummary; onClose: () => void }) {
  const { toast, refreshAccounts } = useApp();
  const [label, setLabel] = useState(account.label);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setBusy(true);
    try {
      await requestJson(`/api/accounts/${encodeURIComponent(account.id)}`, { method: "PATCH", body: JSON.stringify({ label: label.trim() }) }, "Gagal mengganti label");
      toast("Label diperbarui", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      toast(errorMessage(failure, "Gagal mengganti label"), "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="Ganti label" onClose={onClose}>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <Field label="Label">
          <input className={inputClass} value={label} onChange={(event) => setLabel(event.target.value)} autoFocus />
        </Field>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Batal</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!label.trim()}>
            Simpan
          </Button>
        </div>
      </form>
    </Modal>
  );
}

function ReloginModal({ account, onClose }: { account: AccountSummary; onClose: () => void }) {
  const { toast, refreshAccounts } = useApp();
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await requestJson(
        `/api/accounts/${encodeURIComponent(account.id)}/relogin`,
        { method: "POST", body: JSON.stringify({ password, secondFactorCode: code.trim() || undefined }) },
        "Gagal masuk ulang",
      );
      toast("Akun tersambung kembali", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      setError(errorMessage(failure, "Gagal masuk ulang"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title={`Masuk ulang: ${account.label}`} onClose={onClose}>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <div className="font-mono text-xs text-muted-foreground">{account.email}</div>
        <Field label="Password MEGA">
          <input className={inputClass} type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} autoFocus required />
        </Field>
        <Field label="Kode 2FA" hint="Isi bila akun memakai verifikasi dua langkah.">
          <input className={`${inputClass} font-mono`} inputMode="numeric" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
        </Field>
        {error && <Notice tone="error">{error}</Notice>}
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Batal</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!password}>
            Masuk ulang
          </Button>
        </div>
      </form>
    </Modal>
  );
}

export default function AccountsPage() {
  const { accounts, accountsLoaded, refreshAccounts, toast } = useApp();
  const [adding, setAdding] = useState(false);
  const [renaming, setRenaming] = useState<AccountSummary | null>(null);
  const [relogin, setRelogin] = useState<AccountSummary | null>(null);
  const [refreshing, setRefreshing] = useState(false);

  const remove = async (account: AccountSummary) => {
    try {
      await requestJson(`/api/accounts/${encodeURIComponent(account.id)}`, { method: "DELETE" }, "Gagal menghapus akun");
      toast(`Akun ${account.label} dihapus`, "ok");
      await refreshAccounts();
    } catch (failure) {
      toast(errorMessage(failure, "Gagal menghapus akun"), "error");
    }
  };

  return (
    <div>
      <Banner art="deer" title="Akun MEGA" description="Hubungkan beberapa akun MEGA. Kuota semuanya digabung menjadi satu ruang penyimpanan." />
      <PageHeader
        subtitle={`${accounts.length} akun`}
        actions={
          <>
            <Button
              busy={refreshing}
              onClick={async () => {
                setRefreshing(true);
                await refreshAccounts();
                setRefreshing(false);
              }}
            >
              <IconRefresh size={13} /> Segarkan
            </Button>
            <Button variant="primary" onClick={() => setAdding(true)}>
              <IconPlus size={13} /> Tambah akun
            </Button>
          </>
        }
      />
      <Card>
        {!accountsLoaded ? (
          <EmptyState>
            <Spinner />
          </EmptyState>
        ) : accounts.length === 0 ? (
          <EmptyState>Belum ada akun MEGA. Tambahkan akun pertama untuk mulai.</EmptyState>
        ) : (
          <div className="divide-y divide-border/60">
            {accounts.map((account) => (
              <ListRow
                key={account.id}
                wide
                title={
                  <span className="flex items-center gap-2">
                    {account.label}
                    <Badge tone={account.status === "ready" ? "ok" : "error"}>{account.status === "ready" ? "Siap" : "Bermasalah"}</Badge>
                    {account.planName && <Badge>{account.planName}</Badge>}
                  </span>
                }
                description={<span className="font-mono">{account.email}</span>}
                below={
                  <div className="mt-3 max-w-xl">
                    {account.status === "error" ? (
                      <Notice tone="error">{account.message ?? "Akun tidak dapat dihubungi"}</Notice>
                    ) : account.spaceTotal ? (
                      <>
                        <Progress value={account.spaceUsed ?? 0} max={account.spaceTotal} />
                        <div className="mt-1.5 flex justify-between text-[0.6875rem] text-muted-foreground">
                          <span>
                            {formatBytes(account.spaceUsed ?? 0)} dari {formatBytes(account.spaceTotal)} ({formatPercent(account.spaceUsed ?? 0, account.spaceTotal)})
                          </span>
                          {account.bandwidthTotal ? (
                            <span>
                              Bandwidth {formatBytes(account.bandwidthUsed ?? 0)} / {formatBytes(account.bandwidthTotal)}
                            </span>
                          ) : null}
                        </div>
                      </>
                    ) : null}
                    <div className="mt-3 flex flex-wrap gap-2">
                      <Button small onClick={() => setRenaming(account)}>
                        <IconPencil size={12} /> Ganti label
                      </Button>
                      {account.status === "error" && (
                        <Button small variant="primary" onClick={() => setRelogin(account)}>
                          <IconKey size={12} /> Masuk ulang
                        </Button>
                      )}
                      <ConfirmButton
                        small
                        label="Hapus"
                        title="Hapus akun"
                        message={`Akun ${account.label} akan dilepas dari 9mega. Berkas di MEGA tidak ikut terhapus.`}
                        confirmLabel="Hapus akun"
                        onConfirm={() => remove(account)}
                      />
                    </div>
                  </div>
                }
              />
            ))}
          </div>
        )}
      </Card>
      {adding && <AddAccountModal onClose={() => setAdding(false)} />}
      {renaming && <RenameModal account={renaming} onClose={() => setRenaming(null)} />}
      {relogin && <ReloginModal account={relogin} onClose={() => setRelogin(null)} />}
    </div>
  );
}

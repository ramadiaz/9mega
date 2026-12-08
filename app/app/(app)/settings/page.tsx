"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { IconLogout } from "@tabler/icons-react";
import { Banner, Button, Card, ConfirmButton, EmptyState, Field, inputClass, ListRow, Notice, Spinner } from "@/components/ui";
import { useApp } from "@/lib/app-context";
import { errorMessage, requestJson } from "@/lib/api-client";
import { formatBytes } from "@/lib/format";
import type { RoutingStrategy, Settings } from "@/lib/types";

const strategies: { id: RoutingStrategy; label: string; hint: string }[] = [
  { id: "most-free", label: "Ruang bebas terbanyak", hint: "Unggahan masuk ke akun dengan sisa ruang paling besar." },
  { id: "fill-first", label: "Isi satu per satu", hint: "Memenuhi akun pertama dulu sebelum pindah ke akun berikutnya." },
  { id: "round-robin", label: "Bergiliran", hint: "Unggahan dibagi bergantian ke setiap akun." },
];

const megabyte = 1024 * 1024;

export default function SettingsPage() {
  const router = useRouter();
  const { accounts, toast } = useApp();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [reserveMb, setReserveMb] = useState("0");
  const [loadError, setLoadError] = useState("");
  const [saving, setSaving] = useState(false);
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [changing, setChanging] = useState(false);
  const [passwordError, setPasswordError] = useState("");

  useEffect(() => {
    let cancelled = false;
    requestJson<Settings>("/api/settings", undefined, "Gagal memuat pengaturan")
      .then((data) => {
        if (cancelled) return;
        setSettings(data);
        setReserveMb(String(Math.round(data.reserveBytes / megabyte)));
      })
      .catch((failure) => {
        if (!cancelled) setLoadError(errorMessage(failure, "Gagal memuat pengaturan"));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const save = async () => {
    if (!settings) return;
    const reserveBytes = Math.max(0, Math.round(Number(reserveMb) || 0)) * megabyte;
    setSaving(true);
    try {
      const saved = await requestJson<Settings>("/api/settings", { method: "PUT", body: JSON.stringify({ ...settings, reserveBytes }) }, "Gagal menyimpan pengaturan");
      setSettings(saved);
      setReserveMb(String(Math.round(saved.reserveBytes / megabyte)));
      toast("Pengaturan disimpan", "ok");
    } catch (failure) {
      toast(errorMessage(failure, "Gagal menyimpan pengaturan"), "error");
    } finally {
      setSaving(false);
    }
  };

  const toggleExcluded = (id: string, excluded: boolean) => {
    if (!settings) return;
    const set = new Set(settings.excludedAccountIds);
    if (excluded) set.add(id);
    else set.delete(id);
    setSettings({ ...settings, excludedAccountIds: [...set] });
  };

  const changePassword = async () => {
    setPasswordError("");
    if (next.length < 12) {
      setPasswordError("Password baru minimal 12 karakter.");
      return;
    }
    if (next !== confirm) {
      setPasswordError("Konfirmasi password tidak cocok.");
      return;
    }
    setChanging(true);
    try {
      await requestJson("/api/auth/password", { method: "POST", body: JSON.stringify({ current, next }) }, "Gagal mengganti password");
      setCurrent("");
      setNext("");
      setConfirm("");
      toast("Password admin diganti. Sesi di perangkat lain dicabut.", "ok");
    } catch (failure) {
      setPasswordError(errorMessage(failure, "Gagal mengganti password"));
    } finally {
      setChanging(false);
    }
  };

  const logout = async () => {
    try {
      await requestJson("/api/auth/logout", { method: "POST" }, "Gagal keluar");
    } finally {
      router.replace("/login");
    }
  };

  return (
    <div>
      <Banner art="book" title="Pengaturan" description="Atur cara unggahan dibagi ke akun, keamanan admin, dan info aplikasi." />

      <Card
        title="Routing unggahan"
        actions={
          <Button variant="primary" busy={saving} disabled={!settings} onClick={() => void save()}>
            Simpan
          </Button>
        }
      >
        {loadError && <Notice tone="error">{loadError}</Notice>}
        {!settings && !loadError && (
          <EmptyState>
            <Spinner />
          </EmptyState>
        )}
        {settings && (
          <div className="divide-y divide-border/60">
            <ListRow
              title="Strategi"
              description={strategies.find((item) => item.id === settings.routingStrategy)?.hint}
              action={
                <select className={inputClass} value={settings.routingStrategy} onChange={(event) => setSettings({ ...settings, routingStrategy: event.target.value as RoutingStrategy })}>
                  {strategies.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.label}
                    </option>
                  ))}
                </select>
              }
            />
            <ListRow
              title="Ruang cadangan per akun (MB)"
              description={`Akun dilewati bila sisa ruangnya kurang dari ukuran berkas ditambah cadangan ini (${formatBytes(Math.max(0, Number(reserveMb) || 0) * megabyte)}).`}
              action={<input className={inputClass} type="number" min={0} value={reserveMb} onChange={(event) => setReserveMb(event.target.value)} />}
            />
            <ListRow
              wide
              title="Akun yang dikecualikan"
              description="Akun yang dicentang tidak dipilih saat unggahan otomatis."
              below={
                <div className="mt-2 space-y-1">
                  {accounts.length === 0 && <div className="text-xs text-muted-foreground">Belum ada akun.</div>}
                  {accounts.map((account) => (
                    <label key={account.id} className="flex cursor-pointer items-center justify-between gap-4 py-1.5">
                      <span className="min-w-0 truncate text-[0.8125rem] text-foreground">
                        {account.label} <span className="font-mono text-[0.6875rem] text-muted-foreground">{account.email}</span>
                      </span>
                      <input type="checkbox" checked={settings.excludedAccountIds.includes(account.id)} onChange={(event) => toggleExcluded(account.id, event.target.checked)} />
                    </label>
                  ))}
                </div>
              }
            />
          </div>
        )}
      </Card>

      <Card title="Ganti password admin">
        <form
          className="max-w-md space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            void changePassword();
          }}
        >
          <Field label="Password saat ini">
            <input className={inputClass} type="password" autoComplete="current-password" value={current} onChange={(event) => setCurrent(event.target.value)} />
          </Field>
          <Field label="Password baru" hint="Minimal 12 karakter.">
            <input className={inputClass} type="password" autoComplete="new-password" value={next} onChange={(event) => setNext(event.target.value)} />
          </Field>
          <Field label="Ulangi password baru">
            <input className={inputClass} type="password" autoComplete="new-password" value={confirm} onChange={(event) => setConfirm(event.target.value)} />
          </Field>
          {passwordError && <Notice tone="error">{passwordError}</Notice>}
          <Button type="submit" variant="primary" busy={changing} disabled={!current || !next || !confirm}>
            Ganti password
          </Button>
        </form>
      </Card>

      <Card title="Sesi">
        <ConfirmButton label={<><IconLogout size={13} /> Keluar</>} title="Keluar dari 9mega" message="Anda perlu memasukkan password dan kode 2FA lagi untuk masuk." confirmLabel="Keluar" variant="default" onConfirm={logout} />
      </Card>

      <Card title="Tentang">
        <div className="divide-y divide-border/60">
          <ListRow wide title="9mega" description="Router multi akun MEGA. Antarmuka Next.js, server Laravel Go." />
          <ListRow wide title="Versi" description={<span className="font-mono">0.1.0</span>} />
        </div>
      </Card>
    </div>
  );
}

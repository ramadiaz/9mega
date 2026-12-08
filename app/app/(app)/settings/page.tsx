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
  { id: "most-free", label: "Most free space", hint: "Uploads go to the account with the most free space." },
  { id: "fill-first", label: "Fill one at a time", hint: "Fills the first account before moving to the next one." },
  { id: "round-robin", label: "Round robin", hint: "Uploads are distributed to each account in turn." },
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
    requestJson<Settings>("/api/settings", undefined, "Failed to load settings")
      .then((data) => {
        if (cancelled) return;
        setSettings(data);
        setReserveMb(String(Math.round(data.reserveBytes / megabyte)));
      })
      .catch((failure) => {
        if (!cancelled) setLoadError(errorMessage(failure, "Failed to load settings"));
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
      const saved = await requestJson<Settings>("/api/settings", { method: "PUT", body: JSON.stringify({ ...settings, reserveBytes }) }, "Failed to save settings");
      setSettings(saved);
      setReserveMb(String(Math.round(saved.reserveBytes / megabyte)));
      toast("Settings saved", "ok");
    } catch (failure) {
      toast(errorMessage(failure, "Failed to save settings"), "error");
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
      setPasswordError("New password must be at least 12 characters.");
      return;
    }
    if (next !== confirm) {
      setPasswordError("Passwords do not match.");
      return;
    }
    setChanging(true);
    try {
      await requestJson("/api/auth/password", { method: "POST", body: JSON.stringify({ current, next }) }, "Failed to change password");
      setCurrent("");
      setNext("");
      setConfirm("");
      toast("Admin password changed. Sessions on other devices were revoked.", "ok");
    } catch (failure) {
      setPasswordError(errorMessage(failure, "Failed to change password"));
    } finally {
      setChanging(false);
    }
  };

  const logout = async () => {
    try {
      await requestJson("/api/auth/logout", { method: "POST" }, "Failed to sign out");
    } finally {
      router.replace("/login");
    }
  };

  return (
    <div>
      <Banner art="book" title="Settings" description="Configure how uploads are distributed across accounts, admin security, and app info." />

      <Card
        title="Upload routing"
        actions={
          <Button variant="primary" busy={saving} disabled={!settings} onClick={() => void save()}>
            Save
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
              title="Strategy"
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
              title="Reserved space per account (MB)"
              description={`An account is skipped if its free space is less than the file size plus this reserve (${formatBytes(Math.max(0, Number(reserveMb) || 0) * megabyte)}).`}
              action={<input className={inputClass} type="number" min={0} value={reserveMb} onChange={(event) => setReserveMb(event.target.value)} />}
            />
            <ListRow
              wide
              title="Excluded accounts"
              description="Checked accounts are not selected during automatic uploads."
              below={
                <div className="mt-2 space-y-1">
                  {accounts.length === 0 && <div className="text-xs text-muted-foreground">No accounts yet.</div>}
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

      <Card title="Change admin password">
        <form
          className="max-w-md space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            void changePassword();
          }}
        >
          <Field label="Current password">
            <input className={inputClass} type="password" autoComplete="current-password" value={current} onChange={(event) => setCurrent(event.target.value)} />
          </Field>
          <Field label="New password" hint="At least 12 characters.">
            <input className={inputClass} type="password" autoComplete="new-password" value={next} onChange={(event) => setNext(event.target.value)} />
          </Field>
          <Field label="Confirm new password">
            <input className={inputClass} type="password" autoComplete="new-password" value={confirm} onChange={(event) => setConfirm(event.target.value)} />
          </Field>
          {passwordError && <Notice tone="error">{passwordError}</Notice>}
          <Button type="submit" variant="primary" busy={changing} disabled={!current || !next || !confirm}>
            Change password
          </Button>
        </form>
      </Card>

      <Card title="Session">
        <ConfirmButton label={<><IconLogout size={13} /> Sign out</>} title="Sign out of 9mega" message="You will need to enter your password and 2FA code again to sign in." confirmLabel="Sign out" variant="default" onConfirm={logout} />
      </Card>

      <Card title="About">
        <div className="divide-y divide-border/60">
          <ListRow wide title="9mega" description="Multi-account MEGA router. Next.js interface, Laravel Go server." />
          <ListRow wide title="Version" description={<span className="font-mono">0.1.0</span>} />
        </div>
      </Card>
    </div>
  );
}

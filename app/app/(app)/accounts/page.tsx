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
        "Failed to add account",
      );
      toast("Account added", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      setError(errorMessage(failure, "Failed to add account"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="Add MEGA account" onClose={onClose}>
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
        <Field label="Password MEGA" hint="Only used to sign in once, not stored.">
          <input className={inputClass} type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} required />
        </Field>
        <Field label="Label" hint="A short name to identify this account.">
          <input className={inputClass} value={label} onChange={(event) => setLabel(event.target.value)} placeholder="e.g. MEGA 1" />
        </Field>
        <Field label="2FA code" hint="Fill in if the account uses two-step verification.">
          <input className={`${inputClass} font-mono`} inputMode="numeric" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
        </Field>
        {error && <Notice tone="error">{error}</Notice>}
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!email || !password}>
            Add account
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
      await requestJson(`/api/accounts/${encodeURIComponent(account.id)}`, { method: "PATCH", body: JSON.stringify({ label: label.trim() }) }, "Failed to rename label");
      toast("Label updated", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      toast(errorMessage(failure, "Failed to rename label"), "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="Rename label" onClose={onClose}>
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
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!label.trim()}>
            Save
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
        "Failed to sign in again",
      );
      toast("Account reconnected", "ok");
      await refreshAccounts();
      onClose();
    } catch (failure) {
      setError(errorMessage(failure, "Failed to sign in again"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title={`Sign in again: ${account.label}`} onClose={onClose}>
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
        <Field label="2FA code" hint="Fill in if the account uses two-step verification.">
          <input className={`${inputClass} font-mono`} inputMode="numeric" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
        </Field>
        {error && <Notice tone="error">{error}</Notice>}
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" busy={busy} disabled={!password}>
            Sign in again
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
      await requestJson(`/api/accounts/${encodeURIComponent(account.id)}`, { method: "DELETE" }, "Failed to remove account");
      toast(`Account ${account.label} removed`, "ok");
      await refreshAccounts();
    } catch (failure) {
      toast(errorMessage(failure, "Failed to remove account"), "error");
    }
  };

  return (
    <div>
      <Banner art="deer" title="MEGA accounts" description="Connect multiple MEGA accounts. Their quotas are combined into a single storage space." />
      <PageHeader
        subtitle={`${accounts.length} accounts`}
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
              <IconRefresh size={13} /> Refresh
            </Button>
            <Button variant="primary" onClick={() => setAdding(true)}>
              <IconPlus size={13} /> Add account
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
          <EmptyState>No MEGA accounts yet. Add your first account to get started.</EmptyState>
        ) : (
          <div className="divide-y divide-border/60">
            {accounts.map((account) => (
              <ListRow
                key={account.id}
                wide
                title={
                  <span className="flex items-center gap-2">
                    {account.label}
                    <Badge tone={account.status === "ready" ? "ok" : "error"}>{account.status === "ready" ? "Ready" : "Error"}</Badge>
                    {account.planName && <Badge>{account.planName}</Badge>}
                  </span>
                }
                description={<span className="font-mono">{account.email}</span>}
                below={
                  <div className="mt-3 max-w-xl">
                    {account.status === "error" ? (
                      <Notice tone="error">{account.message ?? "Account could not be reached"}</Notice>
                    ) : account.spaceTotal ? (
                      <>
                        <Progress value={account.spaceUsed ?? 0} max={account.spaceTotal} />
                        <div className="mt-1.5 flex justify-between text-[0.6875rem] text-muted-foreground">
                          <span>
                            {formatBytes(account.spaceUsed ?? 0)} of {formatBytes(account.spaceTotal)} ({formatPercent(account.spaceUsed ?? 0, account.spaceTotal)})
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
                        <IconPencil size={12} /> Rename label
                      </Button>
                      {account.status === "error" && (
                        <Button small variant="primary" onClick={() => setRelogin(account)}>
                          <IconKey size={12} /> Sign in again
                        </Button>
                      )}
                      <ConfirmButton
                        small
                        label="Remove"
                        title="Remove account"
                        message={`Account ${account.label} will be disconnected from 9mega. Files on MEGA will not be deleted.`}
                        confirmLabel="Remove account"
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

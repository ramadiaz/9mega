"use client";

import { useCallback, useEffect, useState } from "react";
import { IconBook, IconCopy, IconPlus, IconRefresh } from "@tabler/icons-react";
import { Badge, Banner, Button, Card, ConfirmButton, EmptyState, Field, inputClass, ListRow, Modal, Notice, PageHeader, Spinner } from "@/components/ui";
import { useApp } from "@/lib/app-context";
import { apiUrl, errorMessage, requestJson } from "@/lib/api-client";
import type { IntegrationClient } from "@/lib/types";

const basePath = "/api/integrations/v1";

const endpoints = [
  { method: "GET", path: "/ping", note: "Check the token" },
  { method: "POST", path: "/files/check", note: "Which external ids are already stored" },
  { method: "POST", path: "/files/{id}/init", note: "Start a direct upload, returns the MEGA upload URL" },
  { method: "PATCH", path: "/uploads/{session}", note: "Report upload progress" },
  { method: "POST", path: "/uploads/{session}/complete", note: "Finish the upload" },
  { method: "DELETE", path: "/uploads/{session}", note: "Cancel an upload" },
  { method: "PUT", path: "/files/{id}", note: "Fallback upload through the server" },
  { method: "GET", path: "/files", note: "List stored files" },
  { method: "GET", path: "/files/{id}/direct", note: "Direct download URL and file key" },
  { method: "GET", path: "/files/{id}/content", note: "Download through the server" },
  { method: "DELETE", path: "/files/{id}", note: "Move to MEGA trash" },
];

const methodTone: Record<string, "ok" | "warn" | "error" | "brand" | "neutral"> = { GET: "ok", POST: "brand", PUT: "warn", PATCH: "neutral", DELETE: "error" };

function origin() {
  const configured = apiUrl("/");
  return (configured.startsWith("http") ? configured : window.location.origin).replace(/\/+$/, "");
}

function CreateModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const { toast } = useApp();
  const [name, setName] = useState("");
  const [rootPath, setRootPath] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [token, setToken] = useState("");

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      const created = await requestJson<{ token: string }>("/api/integrations/clients", { method: "POST", body: JSON.stringify({ name: name.trim(), rootPath: rootPath.trim() }) }, "Failed to create client");
      setToken(created.token);
      onCreated();
    } catch (failure) {
      setError(errorMessage(failure, "Failed to create client"));
    } finally {
      setBusy(false);
    }
  };

  const copy = async () => {
    await navigator.clipboard.writeText(token);
    toast("Token copied", "ok");
  };

  return (
    <Modal title={token ? "Token created" : "New integration client"} onClose={onClose}>
      {token ? (
        <div className="space-y-3">
          <Notice tone="warn">This token is shown only once. Copy it now and store it in your password manager.</Notice>
          <div className="break-all rounded-md bg-muted p-2.5 font-mono text-xs text-foreground">{token}</div>
          <div className="flex justify-end gap-2">
            <Button onClick={() => void copy()}>
              <IconCopy size={13} /> Copy token
            </Button>
            <Button variant="primary" onClick={onClose}>
              Done
            </Button>
          </div>
        </div>
      ) : (
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <Field label="Name" hint="One client per app install, for example Photos Pixel.">
            <input className={inputClass} value={name} onChange={(event) => setName(event.target.value)} maxLength={80} autoFocus required />
          </Field>
          <Field label="Root folder" hint="Where this client stores files in MEGA. It cannot write outside it. Optional.">
            <input className={`${inputClass} font-mono`} value={rootPath} onChange={(event) => setRootPath(event.target.value)} placeholder="Photos/Pixel" />
          </Field>
          {error && <Notice tone="error">{error}</Notice>}
          <div className="flex justify-end gap-2 pt-1">
            <Button onClick={onClose}>Cancel</Button>
            <Button type="submit" variant="primary" busy={busy} disabled={!name.trim()}>
              Create token
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}

export default function IntegrationsPage() {
  const { toast } = useApp();
  const [clients, setClients] = useState<IntegrationClient[] | null>(null);
  const [loadError, setLoadError] = useState("");
  const [creating, setCreating] = useState(false);
  const [base, setBase] = useState("");

  const load = useCallback(async () => {
    try {
      const data = await requestJson<{ clients: IntegrationClient[] }>("/api/integrations/clients", undefined, "Failed to load clients");
      setClients(data.clients);
      setLoadError("");
    } catch (failure) {
      setLoadError(errorMessage(failure, "Failed to load clients"));
    }
  }, []);

  useEffect(() => {
    setBase(origin());
    void load();
  }, [load]);

  const revoke = async (client: IntegrationClient) => {
    try {
      await requestJson(`/api/integrations/clients/${encodeURIComponent(client.id)}`, { method: "DELETE" }, "Failed to revoke client");
      toast(`${client.name} revoked`, "ok");
      await load();
    } catch (failure) {
      toast(errorMessage(failure, "Failed to revoke client"), "error");
    }
  };

  const baseUrl = `${base}${basePath}`;

  return (
    <div>
      <Banner art="book" title="Integrations" description="Let other apps store files in your MEGA pool with a revocable token. No MEGA credentials leave the server." />
      <PageHeader
        subtitle={clients ? `${clients.length} active clients` : undefined}
        actions={
          <>
            <a href={apiUrl("/api/docs")} target="_blank" rel="noreferrer">
              <Button>
                <IconBook size={13} /> API docs
              </Button>
            </a>
            <Button onClick={() => void load()}>
              <IconRefresh size={13} /> Refresh
            </Button>
            <Button variant="primary" onClick={() => setCreating(true)}>
              <IconPlus size={13} /> New client
            </Button>
          </>
        }
      />

      <Card title="Clients">
        {loadError && <Notice tone="error">{loadError}</Notice>}
        {!clients && !loadError && (
          <EmptyState>
            <Spinner />
          </EmptyState>
        )}
        {clients && clients.length === 0 && <EmptyState>No clients yet. Create one to get a token for your app.</EmptyState>}
        {clients && clients.length > 0 && (
          <div className="divide-y divide-border/60">
            {clients.map((client) => (
              <ListRow
                key={client.id}
                title={
                  <span className="flex items-center gap-2">
                    {client.name}
                    <Badge>{client.rootPath || "Whole pool"}</Badge>
                  </span>
                }
                description={`Created ${new Date(client.createdAt).toLocaleDateString("en-US")}. ${client.lastUsedAt ? `Last used ${new Date(client.lastUsedAt).toLocaleString("en-US")}` : "Never used"}`}
                action={<ConfirmButton small label="Revoke" title={`Revoke ${client.name}`} message="The token stops working immediately. Files already uploaded stay in MEGA." confirmLabel="Revoke" onConfirm={() => revoke(client)} />}
              />
            ))}
          </div>
        )}
      </Card>

      <Card
        title="Endpoints"
        actions={
          <Button
            small
            onClick={async () => {
              await navigator.clipboard.writeText(baseUrl);
              toast("Base URL copied", "ok");
            }}
          >
            <IconCopy size={12} /> Copy base URL
          </Button>
        }
      >
        <div className="mb-3 space-y-1 text-xs text-secondary-foreground">
          <div>
            Base URL <span className="font-mono text-foreground">{baseUrl}</span>
          </div>
          <div>
            Header <span className="font-mono text-foreground">Authorization: Bearer 9mt_...</span>
          </div>
        </div>
        <div className="divide-y divide-border/60">
          {endpoints.map((endpoint) => (
            <ListRow
              key={`${endpoint.method}${endpoint.path}`}
              title={
                <span className="flex items-center gap-2">
                  <Badge tone={methodTone[endpoint.method]}>{endpoint.method}</Badge>
                  <span className="font-mono text-xs">{endpoint.path}</span>
                </span>
              }
              description={endpoint.note}
            />
          ))}
        </div>
      </Card>

      <Card title="How it is guarded">
        <div className="divide-y divide-border/60">
          <ListRow wide title="Bearer token per client" description="Only the SHA-256 of the token is stored. Revoking takes effect immediately." />
          <ListRow wide title="Brute force limit" description="20 invalid tokens per 15 minutes per IP, then 429 with Retry-After. Valid tokens are never blocked by it." />
          <ListRow wide title="Isolation" description="A client only sees files it uploaded and can only write below its root folder." />
          <ListRow wide title="No MEGA secrets on devices" description="Devices only hold a random per-file key. Master key and session stay on the server." />
          <ListRow wide title="Separate from the dashboard" description="Device tokens do not work on dashboard endpoints and the dashboard cookie does not work on device endpoints." />
        </div>
      </Card>

      {creating && <CreateModal onClose={() => setCreating(false)} onCreated={() => void load()} />}
    </div>
  );
}

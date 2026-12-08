"use client";

import { useEffect, useState } from "react";
import Image from "next/image";
import { useRouter } from "next/navigation";
import { Button, Field, inputClass, Notice, Spinner } from "@/components/ui";
import { errorMessage, requestJson } from "@/lib/api-client";
import type { AuthStatus } from "@/lib/types";

type Mode = "loading" | "setup" | "scan" | "login";

export default function LoginPage() {
  const router = useRouter();
  const [mode, setMode] = useState<Mode>("loading");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [code, setCode] = useState("");
  const [qr, setQr] = useState("");
  const [secret, setSecret] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    requestJson<AuthStatus>("/api/auth/status", undefined, "Failed to check status")
      .then((status) => {
        if (cancelled) return;
        if (status.authenticated) {
          router.replace("/");
          return;
        }
        setMode(status.configured ? "login" : "setup");
      })
      .catch((failure) => {
        if (cancelled) return;
        setError(errorMessage(failure, "Failed to check status"));
        setMode("login");
      });
    return () => {
      cancelled = true;
    };
  }, [router]);

  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      setBusy(false);
    }
  };

  const setup = () =>
    run(async () => {
      if (password.length < 12) throw new Error("Password must be at least 12 characters.");
      if (password !== confirm) throw new Error("Passwords do not match.");
      const data = await requestJson<{ qr: string; secret: string }>("/api/auth/setup", { method: "POST", body: JSON.stringify({ password }) }, "Failed to set up admin account");
      setQr(data.qr);
      setSecret(data.secret);
      setCode("");
      setMode("scan");
    });

  const confirmSetup = () =>
    run(async () => {
      await requestJson("/api/auth/setup/confirm", { method: "POST", body: JSON.stringify({ code }) }, "Invalid code");
      router.replace("/");
    });

  const login = () =>
    run(async () => {
      await requestJson("/api/auth/login", { method: "POST", body: JSON.stringify({ password, code }) }, "Failed to sign in");
      router.replace("/");
    });

  const codeField = (
    <Field label="6-digit code" hint="From your authenticator app.">
      <input className={`${inputClass} text-center font-mono tracking-[0.4em]`} inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))} />
    </Field>
  );

  return (
    <main className="relative grid min-h-full place-items-center overflow-hidden p-6">
      <div className="relative w-full max-w-sm">
        <div className="mb-6 text-center">
          <div className="wordmark text-4xl leading-none">9mega</div>
          <div className="mt-2 text-xs text-foreground/70">MEGA account router</div>
        </div>
        <Image src="/art/artemis-collage.png" alt="" width={450} height={170} unoptimized priority className="mx-auto mb-6 h-auto w-full max-w-72 opacity-80 [image-rendering:pixelated]" />
        <div className="tile tile-hero p-5">
          {mode === "loading" && (
            <div className="grid place-items-center py-8">
              <Spinner size={20} />
            </div>
          )}

          {mode === "setup" && (
            <form
              className="space-y-3"
              onSubmit={(event) => {
                event.preventDefault();
                void setup();
              }}
            >
              <h1 className="text-base font-semibold text-foreground">Create admin account</h1>
              <p className="text-xs text-secondary-foreground">First launch. Set a password, then set up a 2FA code.</p>
              <Field label="Password" hint="At least 12 characters.">
                <input className={inputClass} type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} autoFocus />
              </Field>
              <Field label="Confirm password">
                <input className={inputClass} type="password" autoComplete="new-password" value={confirm} onChange={(event) => setConfirm(event.target.value)} />
              </Field>
              {error && <Notice tone="error">{error}</Notice>}
              <Button type="submit" variant="primary" busy={busy} disabled={!password || !confirm} className="w-full">
                Continue
              </Button>
            </form>
          )}

          {mode === "scan" && (
            <form
              className="space-y-3"
              onSubmit={(event) => {
                event.preventDefault();
                void confirmSetup();
              }}
            >
              <h1 className="text-base font-semibold text-foreground">Set up 2FA code</h1>
              <p className="text-xs text-secondary-foreground">Scan the QR code with your authenticator app, then enter the 6-digit code it shows.</p>
              <div className="mx-auto w-fit rounded-md bg-white p-2">
                {qr && <Image src={qr} alt="QR code for authenticator app" width={176} height={176} unoptimized className="size-44" />}
              </div>
              <div className="break-all rounded-md bg-muted px-2 py-1.5 text-center font-mono text-[0.6875rem] text-secondary-foreground">{secret}</div>
              {codeField}
              {error && <Notice tone="error">{error}</Notice>}
              <Button type="submit" variant="primary" busy={busy} disabled={code.length !== 6} className="w-full">
                Activate and sign in
              </Button>
            </form>
          )}

          {mode === "login" && (
            <form
              className="space-y-3"
              onSubmit={(event) => {
                event.preventDefault();
                void login();
              }}
            >
              <h1 className="text-base font-semibold text-foreground">Sign in</h1>
              <Field label="Password">
                <input className={inputClass} type="password" autoComplete="current-password" value={password} onChange={(event) => setPassword(event.target.value)} autoFocus />
              </Field>
              {codeField}
              {error && <Notice tone="error">{error}</Notice>}
              <Button type="submit" variant="primary" busy={busy} disabled={!password || code.length !== 6} className="w-full">
                Sign in
              </Button>
            </form>
          )}
        </div>
      </div>
    </main>
  );
}

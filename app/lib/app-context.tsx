"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import { ApiRequestError, requestJson } from "@/lib/api-client";
import type { AccountSummary, Job } from "@/lib/types";

export type ToastKind = "ok" | "error" | "info";

export type ToastItem = { id: number; message: string; kind: ToastKind };

type AppContextValue = {
  accounts: AccountSummary[];
  accountsLoaded: boolean;
  refreshAccounts: () => Promise<void>;
  toast: (message: string, kind?: ToastKind) => void;
  toasts: ToastItem[];
  dismissToast: (id: number) => void;
  jobs: Job[];
  openUpload: () => void;
  uploadOpen: boolean;
  closeUpload: () => void;
  search: string;
  setSearch: (value: string) => void;
  treeVersion: number;
  connected: boolean;
};

const AppContext = createContext<AppContextValue | null>(null);

export function useApp(): AppContextValue {
  const value = useContext(AppContext);
  if (!value) throw new Error("useApp harus dipakai di dalam AppProvider");
  return value;
}

export function AppProvider({ children }: { children: ReactNode }) {
  const router = useRouter();
  const [accounts, setAccounts] = useState<AccountSummary[]>([]);
  const [accountsLoaded, setAccountsLoaded] = useState(false);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [search, setSearch] = useState("");
  const [treeVersion, setTreeVersion] = useState(0);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [connected, setConnected] = useState(false);
  const toastId = useRef(0);

  const dismissToast = useCallback((id: number) => {
    setToasts((current) => current.filter((item) => item.id !== id));
  }, []);

  const toast = useCallback(
    (message: string, kind: ToastKind = "info") => {
      toastId.current += 1;
      const id = toastId.current;
      setToasts((current) => [...current.slice(-4), { id, message, kind }]);
      setTimeout(() => dismissToast(id), kind === "error" ? 7000 : 4000);
    },
    [dismissToast],
  );

  const handleUnauthorized = useCallback(
    (error: unknown) => {
      if (error instanceof ApiRequestError && error.status === 401) {
        router.replace("/login");
        return true;
      }
      return false;
    },
    [router],
  );

  const refreshAccounts = useCallback(async () => {
    try {
      const data = await requestJson<{ accounts: AccountSummary[] }>("/api/accounts", undefined, "Gagal memuat akun");
      setAccounts(data.accounts);
      setAccountsLoaded(true);
    } catch (error) {
      if (!handleUnauthorized(error)) {
        setAccountsLoaded(true);
      }
    }
  }, [handleUnauthorized]);

  const loadJobs = useCallback(async () => {
    try {
      const data = await requestJson<{ jobs: Job[] }>("/api/jobs", undefined, "Gagal memuat transfer");
      setJobs(data.jobs);
    } catch (error) {
      handleUnauthorized(error);
    }
  }, [handleUnauthorized]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void refreshAccounts();
      void loadJobs();
    }, 0);
    return () => clearTimeout(timer);
  }, [refreshAccounts, loadJobs]);

  useEffect(() => {
    let source: EventSource | null = null;
    let retry: ReturnType<typeof setTimeout> | null = null;
    let closed = false;
    let delay = 1000;

    const connect = () => {
      if (closed) return;
      source = new EventSource("/api/events");
      source.onopen = () => {
        delay = 1000;
        setConnected(true);
        void loadJobs();
      };
      source.addEventListener("job", (event) => {
        try {
          const job = JSON.parse((event as MessageEvent<string>).data) as Job;
          setJobs((current) => {
            const index = current.findIndex((item) => item.id === job.id);
            if (index === -1) return [job, ...current].slice(0, 100);
            const next = current.slice();
            next[index] = job;
            return next;
          });
        } catch {
          return;
        }
      });
      source.addEventListener("tree", () => {
        setTreeVersion((value) => value + 1);
        void refreshAccounts();
      });
      source.onerror = () => {
        setConnected(false);
        source?.close();
        source = null;
        if (closed) return;
        fetch("/api/auth/status", { credentials: "same-origin" })
          .then((response) => response.json())
          .then((status: { authenticated?: boolean }) => {
            if (status.authenticated === false) {
              router.replace("/login");
              return;
            }
            retry = setTimeout(connect, delay);
            delay = Math.min(delay * 2, 15000);
          })
          .catch(() => {
            retry = setTimeout(connect, delay);
            delay = Math.min(delay * 2, 15000);
          });
      };
    };

    connect();
    return () => {
      closed = true;
      if (retry) clearTimeout(retry);
      source?.close();
    };
  }, [loadJobs, refreshAccounts, router]);

  const value = useMemo<AppContextValue>(
    () => ({
      accounts,
      accountsLoaded,
      refreshAccounts,
      toast,
      toasts,
      dismissToast,
      jobs,
      openUpload: () => setUploadOpen(true),
      uploadOpen,
      closeUpload: () => setUploadOpen(false),
      search,
      setSearch,
      treeVersion,
      connected,
    }),
    [accounts, accountsLoaded, refreshAccounts, toast, toasts, dismissToast, jobs, uploadOpen, search, treeVersion, connected],
  );

  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
}

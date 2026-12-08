"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { ApiRequestError, errorMessage, requestJson } from "@/lib/api-client";
import { useApp } from "@/lib/app-context";
import type { Crumb, FileItem } from "@/lib/types";

type ListState = { url: string | null; items: FileItem[]; path: Crumb[]; error: string | null };

const emptyState: ListState = { url: null, items: [], path: [], error: null };

export function useFileList(url: string | null) {
  const { treeVersion } = useApp();
  const router = useRouter();
  const [state, setState] = useState<ListState>(emptyState);
  const [tick, setTick] = useState(0);

  useEffect(() => {
    if (!url) return;
    let cancelled = false;
    requestJson<{ items: FileItem[]; path?: Crumb[] }>(url, undefined, "Failed to load files")
      .then((data) => {
        if (!cancelled) setState({ url, items: data.items ?? [], path: data.path ?? [], error: null });
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        if (error instanceof ApiRequestError && error.status === 401) {
          router.replace("/login");
          return;
        }
        setState({ url, items: [], path: [], error: errorMessage(error, "Failed to load files") });
      });
    return () => {
      cancelled = true;
    };
  }, [url, treeVersion, tick, router]);

  const current = url !== null && state.url === url;
  return {
    items: current ? state.items : emptyState.items,
    path: current ? state.path : emptyState.path,
    error: current ? state.error : null,
    loading: url !== null && !current,
    reload: () => setTick((value) => value + 1),
  };
}

"use client";

import { useEffect } from "react";
import { registerDownloadWorker } from "@/lib/direct-download";

export function DownloadWorker() {
  useEffect(() => {
    void registerDownloadWorker();
  }, []);
  return null;
}

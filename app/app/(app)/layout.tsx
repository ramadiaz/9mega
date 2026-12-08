import type { ReactNode } from "react";
import { AppProvider } from "@/lib/app-context";
import { Sidebar } from "@/components/shell/Sidebar";
import { Topbar } from "@/components/shell/Topbar";
import { StatusBar } from "@/components/shell/StatusBar";
import { Toasts } from "@/components/shell/Toasts";
import { DownloadWorker } from "@/components/shell/DownloadWorker";
import { UploadDrawer } from "@/components/shell/UploadDrawer";

export default function AppLayout({ children }: { children: ReactNode }) {
  return (
    <AppProvider>
      <div className="flex h-full flex-col">
        <div className="flex min-h-0 flex-1">
          <Sidebar />
          <main className="flex min-w-0 flex-1 flex-col">
            <Topbar />
            <div className="min-h-0 flex-1 overflow-auto px-[clamp(1.25rem,4vw,4rem)] pb-24 pt-4">
              <div className="mx-auto max-w-300">{children}</div>
            </div>
          </main>
        </div>
        <StatusBar />
        <Toasts />
        <UploadDrawer />
        <DownloadWorker />
      </div>
    </AppProvider>
  );
}

"use client";

import { usePathname, useRouter } from "next/navigation";
import { IconChevronRight, IconSearch, IconUpload, IconX } from "@tabler/icons-react";
import { useApp } from "@/lib/app-context";
import { Button } from "@/components/ui";
import { navGroups, isActive } from "./Sidebar";

export function Topbar() {
  const pathname = usePathname();
  const router = useRouter();
  const { search, setSearch, openUpload } = useApp();
  const current = navGroups.flat().find((item) => isActive(pathname, item.href));

  return (
    <div className="flex h-12 shrink-0 items-center gap-3 px-[clamp(1.25rem,4vw,4rem)] text-xs">
      <div className="flex min-w-0 items-center gap-2">
        <span className="text-muted-foreground">9mega</span>
        <IconChevronRight size={12} className="text-dim" />
        <span className="truncate text-foreground">{current?.label ?? "Halaman"}</span>
      </div>
      <div className="ml-auto flex items-center gap-2">
        <div className="field flex h-7 w-64 items-center gap-1.5 rounded-md px-2">
          <IconSearch size={13} className="text-muted-foreground" />
          <input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && search.trim() && pathname !== "/files") router.push("/files");
            }}
            placeholder="Cari berkas..."
            aria-label="Cari berkas"
            className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-dim"
          />
          {search && (
            <button type="button" aria-label="Hapus pencarian" className="cursor-pointer text-muted-foreground hover:text-foreground" onClick={() => setSearch("")}>
              <IconX size={12} />
            </button>
          )}
        </div>
        <Button variant="primary" onClick={openUpload}>
          <IconUpload size={13} /> Unggah
        </Button>
      </div>
    </div>
  );
}

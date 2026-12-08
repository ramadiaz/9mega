"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ComponentType } from "react";
import { IconArrowsTransferDown, IconFolders, IconLayoutDashboard, IconPlugConnected, IconSettings, IconTrash, IconUsers } from "@tabler/icons-react";
import { useApp } from "@/lib/app-context";

export type NavItem = { href: string; label: string; icon: ComponentType<{ size?: number }> };

export const navGroups: NavItem[][] = [
  [
    { href: "/", label: "Home", icon: IconLayoutDashboard },
    { href: "/files", label: "Files", icon: IconFolders },
    { href: "/transfers", label: "Transfers", icon: IconArrowsTransferDown },
    { href: "/trash", label: "Trash", icon: IconTrash },
  ],
  [
    { href: "/accounts", label: "Accounts", icon: IconUsers },
    { href: "/integrations", label: "Integrations", icon: IconPlugConnected },
    { href: "/settings", label: "Settings", icon: IconSettings },
  ],
];

export function isActive(pathname: string, href: string) {
  return href === "/" ? pathname === "/" : pathname === href || pathname.startsWith(`${href}/`);
}

export function Sidebar() {
  const pathname = usePathname();
  const { jobs } = useApp();
  const active = jobs.filter((job) => job.status === "running" || job.status === "queued").length;

  return (
    <aside className="flex w-60 shrink-0 flex-col bg-surface pt-8">
      <div className="px-5 pb-1 pt-1">
        <div className="wordmark text-2xl leading-none">9mega</div>
        <div className="mt-2 text-xs text-muted-foreground">MEGA account router</div>
      </div>
      <div className="art-top mb-3 shrink-0" />
      <div className="relative min-h-0 flex-1">
        <div className="art-bottom" />
        <nav className="relative z-10 flex h-full flex-col gap-0.5 overflow-auto px-2.5 pb-3">
          {navGroups.map((group, index) => (
            <div key={group[0].href} className={`flex flex-col gap-0.5 ${index > 0 ? "mt-2.5" : ""}`}>
              {group.map(({ href, label, icon: Icon }) => (
                <Link
                  key={href}
                  href={href}
                  className={`flex h-7 w-full items-center gap-2 rounded-md px-2 text-left text-[0.8125rem] transition-colors ${
                    isActive(pathname, href) ? "bg-secondary text-foreground" : "text-secondary-foreground hover:bg-muted hover:text-foreground"
                  }`}
                >
                  <Icon size={16} />
                  <span className="flex-1 truncate">{label}</span>
                  {href === "/transfers" && active > 0 && <span className="rounded-sm bg-ok/15 px-1 text-[0.625rem] text-ok">{active}</span>}
                </Link>
              ))}
            </div>
          ))}
        </nav>
      </div>
    </aside>
  );
}

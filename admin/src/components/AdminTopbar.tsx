"use client";

import { usePathname } from "next/navigation";
import { pageHelp } from "@/lib/page-help";
import { HelpIcon } from "@/components/DesignSystem";
import { CommandPalette } from "@/components/CommandPalette";
import { navigationItemForPath } from "@/lib/navigation";
import { translate, useLanguage } from "@/components/LanguageContext";

export function AdminTopbar() {
  const pathname = usePathname() || "/dashboard";
  const current = navigationItemForPath(pathname);
  const title = current?.label || "Admin";
  const detail = current && pathname !== current.href ? pathname.slice(current.href.length + 1) : "";
  const help = pageHelp(pathname);
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  return (
    <header className="eye-shell-topbar sticky top-0 z-20 flex min-h-16 items-center justify-between gap-3 border-b px-4 sm:px-6 lg:px-8 print:hidden">
      <div className="flex min-w-0 items-center gap-2 text-sm">
        <span className="truncate font-medium text-fg">{t(title)}</span>
        {detail && (
          <>
            <span aria-hidden="true" className="text-fg-muted">
              /
            </span>
            <bdi className="truncate text-fg-muted">{detail}</bdi>
          </>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <CommandPalette />
        <HelpIcon title={t(title)}>{t(help)}</HelpIcon>
      </div>
    </header>
  );
}

import { Suspense } from "react";
import { Sidebar } from "@/components/Sidebar";
import { ToastProvider } from "@/components/Toast";
import { AdminTopbar } from "@/components/AdminTopbar";
import { TenantProvider } from "@/components/TenantContext";
import { TimeRangeProvider } from "@/components/TimeRangeContext";
import { LanguageProvider } from "@/components/LanguageContext";
import { CommandPalette } from "@/components/CommandPalette";

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  return (
    <ToastProvider><LanguageProvider><TenantProvider><TimeRangeProvider>
      <div className="flex min-h-screen flex-col md:flex-row">
        {/* Sidebar reads usePathname(), which needs a Suspense boundary for
            routes (like /tenants/[id]) that can't be prerendered statically
            under cacheComponents. */}
        <Suspense>
          <Sidebar />
        </Suspense>
        <main className="min-w-0 flex-1">
          <Suspense fallback={<header className="min-h-14 border-b border-border" />}><AdminTopbar /><CommandPalette /></Suspense>
          <div className="admin-content mx-auto max-w-screen-2xl px-4 py-5 sm:px-6 lg:px-8 lg:py-6">{children}</div>
        </main>
      </div>
    </TimeRangeProvider></TenantProvider></LanguageProvider></ToastProvider>
  );
}

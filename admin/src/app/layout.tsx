import type { Metadata } from "next";
import { Geist, Geist_Mono, Vazirmatn } from "next/font/google";
import "./globals.css";

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

const vazirmatn = Vazirmatn({
  variable: "--font-vazirmatn",
  subsets: ["arabic"],
  display: "swap",
});

export const metadata: Metadata = {
  title: "eye admin",
  description: "Admin panel for the eye analytics platform",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html suppressHydrationWarning
      lang="en"
      className={`${geistSans.variable} ${geistMono.variable} ${vazirmatn.variable} h-full antialiased`}
    >
      <head>
        {/* Hide the English static snapshot before paint for persisted Persian.
            The provider removes the marker after hydration; the timeout avoids
            hiding an otherwise readable page if hydration fails. */}
        <script dangerouslySetInnerHTML={{ __html: `try { if (localStorage.getItem("eye.admin.language") === "fa") { document.documentElement.setAttribute("data-eye-language-pending", "true"); setTimeout(function(){document.documentElement.removeAttribute("data-eye-language-pending")}, 5000); } } catch (_) {}` }} />
      </head>
      <body className="min-h-full">{children}</body>
    </html>
  );
}

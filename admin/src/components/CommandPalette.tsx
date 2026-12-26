"use client";

import { ControlInput } from "@/components/DesignSystem";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useRouter } from "next/navigation";
import { NAVIGATION_ITEMS } from "@/lib/navigation";
import { translate, useLanguage } from "./LanguageContext";

export function CommandPalette() {
  const router = useRouter();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const search = query.trim().toLocaleLowerCase();
  const filtered = NAVIGATION_ITEMS.filter((item) =>
    [item.label, t(item.label), item.href].some((value) => value.toLocaleLowerCase().includes(search)),
  );

  function show() {
    previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setQuery("");
    setOpen(true);
  }

  function close() {
    setOpen(false);
  }

  useEffect(() => {
    function onKey(event: globalThis.KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        if (!open) show();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    inputRef.current?.focus();
    return () => {
      if (previousFocus.current?.isConnected) previousFocus.current.focus();
    };
  }, [open]);

  function navigate(href: string) {
    close();
    router.push(href);
  }

  function handleKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if (event.key !== "Tab") return;
    const elements = panelRef.current?.querySelectorAll<HTMLElement>("input, button:not(:disabled)");
    if (!elements?.length) return;
    const first = elements[0],
      last = elements[elements.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }

  return (
    <>
      <button
        type="button"
        onClick={show}
        aria-label={t("Search pages")}
        aria-haspopup="dialog"
        aria-expanded={open}
        className="inline-flex items-center gap-2 rounded-md border bg-surface px-3 py-1.5 text-xs font-medium text-fg-muted hover:border-accent hover:text-fg"
      >
        {t("Search pages")}
        <kbd
          aria-hidden="true"
          dir="ltr"
          className="hidden rounded bg-surface-2 px-1.5 py-0.5 font-mono sm:inline"
        >
          Ctrl K
        </kbd>
      </button>
      {open && (
        <div
          className="fixed inset-0 z-[60] flex items-start justify-center bg-black/40 px-4 pt-[12dvh]"
          onMouseDown={close}
        >
          <div
            ref={panelRef}
            role="dialog"
            aria-modal="true"
            aria-label={t("Search pages")}
            onKeyDown={handleKey}
            onMouseDown={(event) => event.stopPropagation()}
            className="w-full max-w-lg overflow-hidden rounded-xl border bg-surface shadow-xl"
          >
            <div className="flex items-center gap-2 border-b px-4">
              <ControlInput
                ref={inputRef}
                type="search"
                aria-label={t("Search pages")}
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder={t("Search pages")}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && filtered.length) {
                    event.preventDefault();
                    navigate(filtered[0].href);
                  }
                }}
                className="min-w-0 flex-1 bg-transparent py-3 text-sm text-fg outline-none placeholder:text-fg-muted"
              />
              <button
                type="button"
                aria-label={t("Close")}
                onClick={close}
                className="rounded px-2 py-1 text-xs text-fg-muted hover:bg-surface-2"
              >
                Esc
              </button>
            </div>
            <div className="max-h-[55dvh] overflow-y-auto p-2">
              {filtered.map((item) => (
                <button
                  key={item.href}
                  type="button"
                  onClick={() => navigate(item.href)}
                  className="flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-start text-sm text-fg hover:bg-surface-2"
                >
                  <span>{t(item.label)}</span>
                  <bdi className="hidden text-xs text-fg-muted sm:inline">{item.href}</bdi>
                </button>
              ))}
              {!filtered.length && (
                <p role="status" className="p-3 text-sm text-fg-muted">
                  {t("No matching page.")}
                </p>
              )}
            </div>
          </div>
        </div>
      )}
    </>
  );
}

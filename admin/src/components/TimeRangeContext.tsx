"use client";

import { ControlInput } from "@/components/DesignSystem";
import { createContext, useContext, useEffect, useId, useMemo, useRef, useState } from "react";

import { translate, useLanguage, type Language } from "@/components/LanguageContext";

export const TIME_RANGES = [
  { value: "0.0166667", label: "Last minute" },
  { value: "0.0666667", label: "Last 4 minutes" },
  { value: "1", label: "Last hour" },
  { value: "24", label: "Last 24 hours" },
  { value: "168", label: "Last 7 days" },
  { value: "720", label: "Last 30 days" },
];
const UNIT_HOURS: Record<string, number> = {
  m: 1 / 60,
  min: 1 / 60,
  mins: 1 / 60,
  minute: 1 / 60,
  minutes: 1 / 60,
  h: 1,
  hr: 1,
  hrs: 1,
  hour: 1,
  hours: 1,
  d: 24,
  day: 24,
  days: 24,
  w: 168,
  wk: 168,
  week: 168,
  weeks: 168,
  mo: 720,
  mon: 720,
  month: 720,
  months: 720,
};

/** Converts Kibana-style relative expressions into a duration in hours. */
export function parseTimeRange(input: string): number | null {
  const value = input.trim().toLowerCase().replace(/\s+/g, " ");
  if (!value) return null;
  const compact =
    value.match(/^last\s*([0-9]+(?:\.[0-9]+)?)\s*([a-z]+)$/) ||
    value.match(/^([0-9]+(?:\.[0-9]+)?)\s*([a-z]+)$/);
  if (compact) {
    const amount = Number(compact[1]);
    const unit = UNIT_HOURS[compact[2]];
    return Number.isFinite(amount) && unit ? amount * unit : null;
  }
  const nowMinus = value.match(/^now\s*-\s*([0-9]+(?:\.[0-9]+)?)\s*([a-z]+)$/);
  if (nowMinus) {
    const unit = UNIT_HOURS[nowMinus[2]];
    return unit ? Number(nowMinus[1]) * unit : null;
  }
  const named = value.match(/^last\s+(minute|hour|day|week|month)$/);
  return named ? UNIT_HOURS[named[1]] : null;
}

export function formatTimeRange(hours: string, language: Language = "en"): string {
  const numeric = Number(hours);
  const preset = TIME_RANGES.find((item) => Math.abs(Number(item.value) - numeric) < 0.00001);
  if (preset) return translate(preset.label, language);

  const formatCount = (template: string, count: number) =>
    translate(template, language).replace(
      "{count}",
      language === "en" ? String(count) : count.toLocaleString(language),
    );
  if (numeric < 1) return formatCount("Last {count} minutes", Math.round(numeric * 60));
  if (numeric % 720 === 0) return formatCount("Last {count} months", numeric / 720);
  if (numeric % 168 === 0) return formatCount("Last {count} weeks", numeric / 168);
  if (numeric % 24 === 0) return formatCount("Last {count} days", numeric / 24);
  return formatCount("Last {count} hours", numeric);
}
function isValidHours(value: string | null): value is string {
  const numeric = Number(value);
  return Boolean(value && Number.isFinite(numeric) && numeric >= 1 / 60 && numeric <= 2160 * 24);
}
type TimeRangeValue = { hours: string; from: number; to: number };
type TimeRangeContextValue = TimeRangeValue & { setHours: (hours: string) => void };
const TimeRangeContext = createContext<TimeRangeContextValue | null>(null);
const STORAGE_KEY = "eye.admin.time-hours";

export function TimeRangeProvider({ children }: { children: React.ReactNode }) {
  const [hours, setHoursState] = useState("24");
  const [now, setNow] = useState(0);
  useEffect(() => {
    setNow(Date.now());
    const query = new URLSearchParams(window.location.search).get("time_hours");
    const stored = window.localStorage.getItem(STORAGE_KEY);
    const initial = isValidHours(query) ? query : stored;
    if (isValidHours(initial)) setHoursState(initial);
    const timer = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(timer);
  }, []);
  function setHours(value: string) {
    setNow(Date.now());
    setHoursState(value);
    window.localStorage.setItem(STORAGE_KEY, value);
    const url = new URL(window.location.href);
    url.searchParams.set("time_hours", value);
    window.history.replaceState(null, "", url);
    window.dispatchEvent(new CustomEvent("eye-time-range-change", { detail: value }));
  }
  const value = useMemo(
    () => ({ hours, from: now ? now - Math.round(Number(hours) * 3600000) : 0, to: now, setHours }),
    [hours, now],
  );
  return <TimeRangeContext.Provider value={value}>{children}</TimeRangeContext.Provider>;
}

export function useTimeRange() {
  return useContext(TimeRangeContext) || { hours: "24", from: 0, to: 0, setHours: () => undefined };
}

export function TimeRangeSelector() {
  const { hours, setHours } = useTimeRange();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const panelId = useId();
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [input, setInput] = useState("");
  const [error, setError] = useState(false);

  function close(restoreFocus = false) {
    setOpen(false);
    if (restoreFocus) trigger.current?.focus();
  }

  useEffect(() => {
    if (!open) return;
    field.current?.focus();
    function outside(event: MouseEvent) {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", outside);
    return () => document.removeEventListener("mousedown", outside);
  }, [open]);

  function apply(value: string) {
    const parsed = /^\d+(?:\.\d+)?$/.test(value.trim()) ? Number(value) : parseTimeRange(value);
    if (!parsed || !Number.isFinite(parsed) || parsed < 1 / 60 || parsed > 2160 * 24) {
      setError(true);
      return;
    }
    setError(false);
    setInput("");
    setHours(String(parsed));
    close(true);
  }

  return (
    <div
      ref={root}
      className="relative"
      onKeyDown={(event) => {
        if (open && event.key === "Escape") {
          event.preventDefault();
          event.stopPropagation();
          close(true);
        }
      }}
    >
      <button
        ref={trigger}
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => {
          setOpen((value) => !value);
          setError(false);
        }}
        className="flex w-full items-center justify-between gap-2 rounded-lg border bg-surface px-3 py-2 text-start text-sm text-fg hover:border-accent"
      >
        <span className="truncate">{formatTimeRange(hours, language)}</span>
        <span aria-hidden="true" className="text-xs text-fg-muted">
          ▾
        </span>
      </button>
      {open && (
        <div
          id={panelId}
          className="absolute end-0 top-full z-40 mt-2 w-[min(20rem,calc(100vw-2rem))] rounded-xl border bg-surface p-3 shadow-xl md:start-0 md:end-auto"
        >
          <div className="mb-3 flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-fg">{t("Global time range")}</span>
            <button
              type="button"
              aria-label={t("Close")}
              onClick={() => close(true)}
              className="rounded px-2 py-1 text-xs text-fg-muted hover:bg-surface-2"
            >
              Esc
            </button>
          </div>
          <ControlInput
            ref={field}
            dir="ltr"
            aria-label={t("Time range expression")}
            aria-invalid={error}
            value={input}
            onChange={(event) => {
              setInput(event.target.value);
              setError(false);
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                apply(input);
              }
            }}
            placeholder="last 4 minutes"
            className="w-full rounded-lg border bg-surface px-3 py-2 text-sm text-fg outline-none focus:border-accent focus:ring-2 focus:ring-accent/20"
          />
          <p className="mt-2 text-xs text-fg-muted">
            {t("Examples:")} <bdi dir="ltr">last 1m · last 2h · last month · now-30m</bdi>
          </p>
          {error && (
            <p role="alert" className="mt-2 text-xs text-danger">
              {t("Enter a valid range, for example last 4 minutes or last 7 days.")}
            </p>
          )}
          <div className="mt-3 grid grid-cols-2 gap-1">
            {TIME_RANGES.map((range) => (
              <button
                key={range.value}
                type="button"
                aria-pressed={Math.abs(Number(hours) - Number(range.value)) < 0.00001}
                onClick={() => apply(range.value)}
                className="rounded-md px-2 py-2 text-start text-xs text-fg-muted hover:bg-surface-2 aria-pressed:bg-accent/10 aria-pressed:text-accent"
              >
                {t(range.label)}
              </button>
            ))}
          </div>
          <button
            type="button"
            onClick={() => apply(input)}
            disabled={!input.trim()}
            className="mt-3 w-full rounded-lg bg-accent px-3 py-2 text-xs font-medium text-accent-fg disabled:opacity-50"
          >
            {t("Apply range")}
          </button>
        </div>
      )}
    </div>
  );
}

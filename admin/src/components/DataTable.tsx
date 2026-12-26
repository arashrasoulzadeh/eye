"use client";
import { ControlInput, EmptyState, FilterToolbar } from "@/components/DesignSystem";
import { ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { translate, useLanguage } from "./LanguageContext";
import { createPortal } from "react-dom";
import { useClipboardFeedback } from "./useClipboardFeedback";

export type Column<T> = {
  key: string;
  header: string;
  render: (row: T) => ReactNode;
  sortValue?: (row: T) => string | number;
  filterValue?: (row: T) => string | number;
};

export type TableQuery = { filter: string; sortKey: string | null; sortDir: "asc" | "desc"; page: number };

export function DataTable<T>({
  columns,
  rows,
  rowKey,
  rowClassName,
  emptyMessage = "No data yet.",
  pageSize = 10,
  defaultSortKey,
  serverSide = false,
  onQueryChange,
  totalRows,
  showActions = true,
  showFilter = true,
  loading = false,
}: {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  rowClassName?: (row: T) => string | undefined;
  emptyMessage?: string;
  pageSize?: number;
  defaultSortKey?: string;
  serverSide?: boolean;
  onQueryChange?: (query: TableQuery) => void;
  totalRows?: number;
  showActions?: boolean;
  showFilter?: boolean;
  loading?: boolean;
}) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [filter, setFilter] = useState("");
  const [sortKey, setSortKey] = useState<string | null>(
    () =>
      defaultSortKey ??
      columns.find((column) =>
        ["last_seen", "last_fired", "fired", "time", "created", "started", "version"].includes(column.key),
      )?.key ??
      null,
  );
  const [sortDir, setSortDir] = useState<"asc" | "desc">(() =>
    defaultSortKey ||
    columns.some((column) =>
      ["last_seen", "last_fired", "fired", "time", "created", "started", "version"].includes(column.key),
    )
      ? "desc"
      : "asc",
  );
  const [page, setPage] = useState(0);
  const [inspectRow, setInspectRow] = useState<T | null>(null);
  const { status: copyStatus, copy, reset: resetCopy } = useClipboardFeedback();
  const filterInput = useRef<HTMLInputElement>(null);
  const detailsPanel = useRef<HTMLDivElement>(null);
  const detailClose = useRef<HTMLButtonElement>(null);
  const detailsOpen = inspectRow !== null;

  useEffect(() => {
    if (!detailsOpen) return;
    const previous = document.activeElement;
    detailClose.current?.focus();
    return () => {
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, [detailsOpen]);

  function notify(next: Partial<TableQuery>) {
    const query = { filter, sortKey, sortDir, page, ...next };
    setPage(query.page);
    onQueryChange?.(query);
  }

  const filtered = useMemo(() => {
    const query = filter.trim().toLowerCase();
    if (serverSide || !query) return rows;
    return rows.filter((row) => {
      const values = columns.map((column) => column.filterValue?.(row) ?? column.sortValue?.(row));
      return (
        values.some((value) => value !== undefined && String(value).toLowerCase().includes(query)) ||
        JSON.stringify(row).toLowerCase().includes(query)
      );
    });
  }, [rows, columns, filter, serverSide]);

  const sorted = useMemo(() => {
    if (serverSide || !sortKey) return filtered;
    const col = columns.find((c) => c.key === sortKey);
    const copy = [...filtered];
    if (!col) return copy;
    copy.sort((a, b) => {
      const av = col.sortValue?.(a) ?? JSON.stringify(a);
      const bv = col.sortValue?.(b) ?? JSON.stringify(b);
      const cmp = av < bv ? -1 : av > bv ? 1 : 0;
      return sortDir === "asc" ? cmp : -cmp;
    });
    return copy;
  }, [filtered, sortKey, sortDir, columns, serverSide]);

  const pageCount = Math.max(
    1,
    Math.ceil((serverSide ? (totalRows ?? rows.length) : sorted.length) / pageSize),
  );
  const clampedPage = Math.min(page, pageCount - 1);
  const pageRows = serverSide
    ? rows
    : sorted.slice(clampedPage * pageSize, clampedPage * pageSize + pageSize);

  function toggleSort(col: Column<T>) {
    if (sortKey === col.key) {
      const nextDir = sortDir === "asc" ? "desc" : "asc";
      setSortDir(nextDir);
      notify({ sortKey: col.key, sortDir: nextDir, page: 0 });
    } else {
      setSortKey(col.key);
      setSortDir("asc");
      notify({ sortKey: col.key, sortDir: "asc", page: 0 });
    }
  }

  return (
    <div>
      {showFilter && (
        <FilterToolbar className="sticky top-0 z-10">
          <ControlInput
            ref={filterInput}
            value={filter}
            onChange={(event) => {
              setFilter(event.target.value);
              setPage(0);
              notify({ filter: event.target.value, page: 0 });
            }}
            placeholder={t("Filter all fields…")}
            aria-label={t("Filter table")}
            className="w-full max-w-xs rounded-md border border-border bg-surface px-3 py-1.5 text-sm text-fg outline-none placeholder:text-fg-muted focus:border-accent"
          />
          {filter && (
            <button type="button" className="rounded-md px-2 py-1 text-xs text-fg-muted hover:bg-surface-2"
              onClick={() => {
                setFilter("");
                notify({ filter: "", page: 0 });
                filterInput.current?.focus();
              }}>
              {t("Clear filter")}
            </button>
          )}
          <span className="text-xs text-fg-muted">
            {t("{count} rows").replace(
              "{count}",
              (serverSide ? (totalRows ?? rows.length) : filtered.length).toLocaleString(language),
            )}
          </span>
        </FilterToolbar>
      )}
      {loading && pageRows.length > 0 && (
        <div className="h-1 animate-pulse bg-accent" role="status" aria-label={t("Refreshing table")} />
      )}
      {loading && pageRows.length === 0 ? (
        <div className="space-y-3 px-5 py-10" role="status" aria-label={t("Loading table")}>
          <div className="h-4 animate-pulse rounded bg-surface-2" />
          <div className="h-4 animate-pulse rounded bg-surface-2" />
          <div className="h-4 animate-pulse rounded bg-surface-2" />
        </div>
      ) : pageRows.length === 0 ? (
        <EmptyState title={t(filter.trim() ? "No matching rows." : emptyMessage)} />
      ) : (
        <div className="overflow-x-auto">
          <table className="eye-data-table w-full text-sm">
            <thead>
              <tr className="sticky top-0 border-b border-border bg-surface-2 text-start text-xs font-medium uppercase tracking-wide text-fg-muted">
                {columns.map((col) => (
                  <th
                    key={col.key}
                    aria-sort={
                      sortKey === col.key ? (sortDir === "asc" ? "ascending" : "descending") : "none"
                    }
                    className="select-none px-5 py-2.5"
                  >
                    <button
                      type="button"
                      onClick={() => toggleSort(col)}
                      className="flex w-full items-center gap-1 text-start hover:text-fg"
                      title={`${t("Sort by")} ${t(col.header)}`}
                    >
                      {t(col.header)}
                      <span aria-hidden="true" className="text-[10px]">
                        {sortKey === col.key ? (sortDir === "asc" ? "▲" : "▼") : "↕"}
                      </span>
                    </button>
                  </th>
                ))}
                {showActions && <th className="px-5 py-2.5 text-end">{t("Actions")}</th>}
              </tr>
            </thead>
            <tbody>
              {pageRows.map((row) => (
                <tr key={rowKey(row)} className={`border-b border-border last:border-0 hover:bg-surface-2/60 ${rowClassName?.(row) ?? ""}`}>
                  {columns.map((col) => (
                    <td key={col.key} className="px-5 py-3 align-middle">
                      {col.render(row)}
                    </td>
                  ))}
                  {showActions && (
                    <td className="px-5 py-3 text-end">
                      <button
                        type="button"
                        aria-label={`${t("Inspect row")} ${rowKey(row)}`}
                        title={t("Inspect row")}
                        onClick={() => {
                          resetCopy();
                          setInspectRow(row);
                        }}
                        className="rounded-md p-1.5 text-fg-muted hover:bg-surface-2 hover:text-fg"
                      >
                        ◉
                      </button>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {pageCount > 1 && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border px-5 py-3 text-xs text-fg-muted">
          <span>
            {t("Page {page} of {pages}")
              .replace("{page}", (clampedPage + 1).toLocaleString(language))
              .replace("{pages}", pageCount.toLocaleString(language))}{" "}
            ·{" "}
            {t("{count} rows").replace(
              "{count}",
              (serverSide ? (totalRows ?? rows.length) : filtered.length).toLocaleString(language),
            )}
          </span>
          <div className="flex gap-1">
            <button
              onClick={() => notify({ page: Math.max(0, clampedPage - 1) })}
              disabled={clampedPage === 0}
              className="rounded-md px-2 py-1 hover:bg-surface-2 disabled:opacity-40"
            >
              {t("Prev")}
            </button>
            <button
              onClick={() => notify({ page: Math.min(pageCount - 1, clampedPage + 1) })}
              disabled={clampedPage >= pageCount - 1}
              className="rounded-md px-2 py-1 hover:bg-surface-2 disabled:opacity-40"
            >
              {t("Next")}
            </button>
          </div>
        </div>
      )}
      {inspectRow !== null && typeof document !== "undefined" && createPortal(
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
          onMouseDown={() => setInspectRow(null)}
        >
          <div
            ref={detailsPanel}
            role="dialog"
            aria-modal="true"
            aria-label={t("Row details")}
            onMouseDown={(event) => event.stopPropagation()}
            onKeyDown={(event) => {
              if (event.key === "Escape") {
                event.preventDefault();
                setInspectRow(null);
              } else if (event.key === "Tab") {
                const controls = detailsPanel.current?.querySelectorAll<HTMLElement>(
                  "button:not(:disabled), pre[tabindex]",
                );
                if (!controls?.length) return;
                const first = controls[0],
                  last = controls[controls.length - 1];
                if (event.shiftKey && document.activeElement === first) {
                  event.preventDefault();
                  last.focus();
                } else if (!event.shiftKey && document.activeElement === last) {
                  event.preventDefault();
                  first.focus();
                }
              }
            }}
            className="max-h-[85dvh] w-full max-w-2xl overflow-hidden rounded-xl border bg-surface shadow-xl"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3">
              <h2 className="font-semibold text-fg">{t("Row details")}</h2>
              <div className="flex gap-2">
                <button
                  type="button"
                  onClick={() => void copy(JSON.stringify(inspectRow, null, 2))}
                  className="rounded-md border px-3 py-1.5 text-xs text-fg-muted hover:bg-surface-2"
                >
                  {t(copyStatus === "copied" ? "Copied" : "Copy values")}
                </button>
                <button
                  ref={detailClose}
                  type="button"
                  aria-label={t("Close row details")}
                  onClick={() => setInspectRow(null)}
                  className="rounded-md px-2 py-1 text-fg-muted hover:bg-surface-2"
                >
                  ×
                </button>
              </div>
            </div>
            {copyStatus === "error" && (
              <p role="alert" className="px-4 pt-3 text-xs text-danger">
                {t("Could not copy values.")}
              </p>
            )}
            <pre dir="ltr" tabIndex={0} className="max-h-[65dvh] overflow-auto p-4 text-xs text-fg-muted">
              {JSON.stringify(inspectRow, null, 2)}
            </pre>
          </div>
        </div>,
        document.body,
      )}
    </div>
  );
}

"use client";
import { useEffect, useId, useRef, useState } from "react";

export type ComboOption = { value: string; label?: string; disabled?: boolean };

/**
 * Searchable combobox with optional API-backed searching.
 */
export function Combobox({
  value,
  onChange,
  options,
  placeholder,
  maxVisible = 5,
  onSearch,
  selectionOnly = false,
  disabled = false,
  emptyMessage,
  ariaLabel,
  id,
  describedBy,
  invalid,
  required,
  className,
}: {
  value: string;
  onChange: (v: string) => void;
  options: ComboOption[];
  placeholder?: string;
  maxVisible?: number;
  onSearch?: (query: string) => void;
  selectionOnly?: boolean;
  disabled?: boolean;
  emptyMessage?: string;
  ariaLabel?: string;
  id?: string;
  describedBy?: string;
  invalid?: boolean | "true" | "false" | "grammar" | "spelling";
  required?: boolean;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [highlight, setHighlight] = useState(0);
  const [search, setSearch] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);
  const listId = useId();

  useEffect(() => {
    function onClick(e: MouseEvent) {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", onClick);
    return () => document.removeEventListener("mousedown", onClick);
  }, []);

  const query = selectionOnly ? search.trim().toLowerCase() : search.toLowerCase();
  const matches = search.trim()
    ? options.filter(
        (o) => o.value.toLowerCase().includes(query) || (o.label || "").toLowerCase().includes(query),
      )
    : options;
  const filtered = selectionOnly ? matches : matches.slice(0, maxVisible);
  const firstEnabled = filtered.findIndex((option) => !option.disabled);
  const candidate = Math.max(0, Math.min(highlight, filtered.length - 1));
  const active = filtered[candidate]?.disabled ? Math.max(0, firstEnabled) : candidate;

  useEffect(() => {
    if (selectionOnly && open && filtered.length) {
      document.getElementById(listId + "-" + active)?.scrollIntoView?.({ block: "nearest" });
    }
  }, [selectionOnly, open, filtered.length, active, listId]);

  function openSelection() {
    if (open || disabled) return;
    setSearch("");
    setHighlight(0);
    setOpen(true);
    onSearch?.("");
  }

  function select(v: string) {
    if (options.find((option) => option.value === v)?.disabled) return;
    onChange(v);
    setSearch("");
    setOpen(false);
  }

  const selectedLabel = options.find((o) => o.value === value)?.label || value;

  return (
    <div ref={rootRef} className={`relative ${className ?? ""}`}>
      <input
        id={id}
        aria-describedby={describedBy}
        aria-invalid={invalid}
        aria-required={required || undefined}
        value={open && !disabled ? search : selectedLabel}
        disabled={disabled}
        aria-label={ariaLabel}
        role={selectionOnly ? "combobox" : undefined}
        aria-expanded={selectionOnly ? open && !disabled : undefined}
        aria-autocomplete={selectionOnly ? "list" : undefined}
        aria-controls={selectionOnly && open && !disabled && filtered.length ? listId : undefined}
        aria-activedescendant={
          selectionOnly && open && !disabled && filtered.length ? listId + "-" + active : undefined
        }
        onChange={(e) => {
          setSearch(e.target.value);
          if (!selectionOnly) onChange(e.target.value);
          onSearch?.(e.target.value);
          setOpen(true);
          setHighlight(0);
        }}
        onFocus={() => {
          if (selectionOnly) {
            openSelection();
            return;
          }
          setSearch(options.some((o) => o.value === value) ? "" : value);
          setOpen(true);
          onSearch?.(value);
        }}
        onClick={() => {
          if (selectionOnly) {
            openSelection();
            return;
          }
          setSearch(options.some((o) => o.value === value) ? "" : search);
          setOpen(true);
          onSearch?.("");
        }}
        onBlur={() => {
          if (selectionOnly) setOpen(false);
        }}
        onKeyDown={(e) => {
          if (!open) {
            if (selectionOnly && e.key === "ArrowDown") {
              e.preventDefault();
              openSelection();
            }
            return;
          }
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setHighlight((h) => {
              const next = filtered.findIndex((option, i) => i > h && !option.disabled);
              return next < 0 ? h : next;
            });
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setHighlight((h) => {
              for (let i = h - 1; i >= 0; i--) if (!filtered[i].disabled) return i;
              return h;
            });
          } else if (e.key === "Enter") {
            if (selectionOnly) e.preventDefault();
            if (filtered[active]) {
              e.preventDefault();
              select(filtered[active].value);
            }
          } else if (e.key === "Escape") {
            e.stopPropagation();
            setOpen(false);
          }
        }}
        placeholder={placeholder}
        className="w-full rounded-lg border border-border bg-surface px-3 py-2 text-sm text-fg placeholder:text-fg-muted outline-none focus:border-accent focus:ring-2 focus:ring-accent/20"
      />
      {open && !disabled && filtered.length > 0 && (
        <ul
          id={selectionOnly ? listId : undefined}
          role={selectionOnly ? "listbox" : undefined}
          className="absolute z-20 mt-1 w-full max-h-56 overflow-auto rounded-lg border border-border bg-surface shadow-lg"
        >
          {filtered.map((o, i) => (
            <li key={o.value} role={selectionOnly ? "presentation" : undefined}>
              <button
                type="button"
                role={selectionOnly ? "option" : undefined}
                disabled={o.disabled}
                tabIndex={selectionOnly ? -1 : undefined}
                id={selectionOnly ? listId + "-" + i : undefined}
                aria-selected={selectionOnly ? o.value === value : undefined}
                aria-label={selectionOnly ? o.label || o.value : undefined}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => select(o.value)}
                className={`flex w-full items-center justify-between px-3 py-1.5 text-left text-sm ${
                  i === active ? "bg-accent/10 text-accent" : "text-fg hover:bg-surface-2"
                }`}
              >
                {selectionOnly ? (
                  <span className="min-w-0 text-start">
                    <span className="block truncate">{o.label || o.value}</span>
                    {o.value && o.label && o.label !== o.value && (
                      <span className="block truncate text-xs text-fg-muted">{o.value}</span>
                    )}
                  </span>
                ) : (
                  <>
                    <span className="truncate">{o.value}</span>
                    {o.label && o.label !== o.value && (
                      <span className="ml-2 shrink-0 text-xs text-fg-muted">{o.label}</span>
                    )}
                  </>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
      {open && !disabled && !filtered.length && emptyMessage && (
        <p
          role="status"
          className="absolute z-20 mt-1 w-full rounded-lg border border-border bg-surface px-3 py-2 text-sm text-fg-muted shadow-lg"
        >
          {emptyMessage}
        </p>
      )}
    </div>
  );
}

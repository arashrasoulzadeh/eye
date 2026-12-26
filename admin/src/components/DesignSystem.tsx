"use client";

import {
  Children, cloneElement, forwardRef, isValidElement, useEffect, useId, useImperativeHandle,
  useRef, useState, type ButtonHTMLAttributes, type ComponentPropsWithRef,
  type HTMLAttributes, type InputHTMLAttributes, type TextareaHTMLAttributes,
  type KeyboardEvent, type ReactElement, type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { translate, useLanguage } from "./LanguageContext";
import { useClipboardFeedback } from "./useClipboardFeedback";

// Page layout and feedback
export function PageTitle({ children }: { children: ReactNode }) {
  return <h1 className="eye-page-title">{children}</h1>;
}

export function PageHeader({
  title,
  description,
  actions,
  breadcrumb,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  breadcrumb?: ReactNode;
}) {
  return (
    <header className="eye-page-header">
      <div className="min-w-0">
        {breadcrumb && <div className="eye-breadcrumb">{breadcrumb}</div>}
        <PageTitle>{title}</PageTitle>
        {description && <p className="eye-page-description">{description}</p>}
      </div>
      {actions && <div className="eye-page-actions">{actions}</div>}
    </header>
  );
}

export function Section({
  title,
  description,
  action,
  children,
  className = "",
  ...props
}: Omit<HTMLAttributes<HTMLElement>, "title"> & {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section {...props} className={`eye-section ${className}`}>
      <div className="eye-section-header">
        <div className="min-w-0">
          <h2 className="eye-section-title">{title}</h2>
          {description && <p className="eye-section-description">{description}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

export function Notice({
  tone = "neutral",
  children,
  action,
}: {
  tone?: "neutral" | "success" | "warning" | "danger";
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className={`eye-notice eye-notice-${tone}`} role={tone === "danger" ? "alert" : "status"}>
      <div className="min-w-0">{children}</div>
      {action}
    </div>
  );
}

export function EmptyState({
  title,
  description,
  action,
}: {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="eye-empty-state" role="status">
      <span aria-hidden="true" className="eye-empty-icon">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" className="size-5">
          <path d="M4 7h6l2 3h8v9H4z M4 7V5h7l2 2h7v3" />
        </svg>
      </span>
      <p className="font-semibold text-fg">{title}</p>
      {description && <p className="max-w-md text-sm text-fg-muted">{description}</p>}
      {action}
    </div>
  );
}

export function ControlInput({ className = "", ...props }: ComponentPropsWithRef<"input">) {
  return <input {...props} className={`eye-control ${className}`} />;
}
export function ControlSelect({ className = "", ...props }: ComponentPropsWithRef<"select">) {
  return <SmartSelect {...props} className={className} />;
}
export function ControlTextarea({ className = "", ...props }: ComponentPropsWithRef<"textarea">) {
  return <textarea {...props} className={`eye-control ${className}`} />;
}

export function FilterToolbar({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`eye-filter-bar ${className}`}>{children}</div>;
}

// Buttons and surfaces
type Variant = "primary" | "secondary" | "danger" | "ghost";

const variants: Record<Variant, string> = {
  primary: "bg-accent text-accent-fg hover:opacity-90",
  secondary: "bg-surface-2 text-fg hover:bg-border",
  danger: "bg-danger text-danger-fg hover:opacity-90",
  ghost: "bg-transparent text-fg-muted hover:text-fg hover:bg-surface-2",
};

export function Button({
  variant = "primary",
  className = "",
  disabled,
  loading,
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; loading?: boolean }) {
  return (
    <button
      {...rest}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={`eye-button inline-flex items-center justify-center gap-2 rounded-xl px-4 py-2 text-sm font-semibold transition-colors disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer ${variants[variant]} ${className}`}
    >
      {loading && (
        <span
          aria-hidden="true"
          className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"
        />
      )}
      {children}
    </button>
  );
}

type Tone = "neutral" | "success" | "danger" | "warning" | "accent";

const tones: Record<Tone, string> = {
  neutral: "bg-surface-2 text-fg-muted",
  success: "bg-success/10 text-success",
  danger: "bg-danger/10 text-danger",
  warning: "bg-warning/10 text-warning",
  accent: "bg-accent/10 text-accent",
};

export function Badge({ tone = "neutral", children }: { tone?: Tone; children: React.ReactNode }) {
  return (
    <span className={`inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium ${tones[tone]}`}>
      {children}
    </span>
  );
}

type SurfaceVariant = "panel" | "inset" | "interactive";

export function Card({
  children,
  className = "",
  variant = "panel",
  ...rest
}: HTMLAttributes<HTMLDivElement> & { variant?: SurfaceVariant }) {
  return (
    <div {...rest} className={`eye-surface eye-surface-${variant} ${className}`}>
      {children}
    </div>
  );
}

export function CardHeader({ title, action }: { title: ReactNode; action?: ReactNode }) {
  return (
    <div className="eye-surface-header">
      <h2 className="eye-surface-title">{title}</h2>
      {action}
    </div>
  );
}

export function StatCard({ label, value, hint }: { label: string; value: ReactNode; hint?: string }) {
  return (
    <Card className="px-4 py-3">
      <p className="text-xs font-medium text-fg-muted">{label}</p>
      <p className="mt-1 eye-metric-value text-fg">{value}</p>
      {hint && <p className="mt-1 text-xs text-fg-muted">{hint}</p>}
    </Card>
  );
}

// Form fields and dialogs
type FieldControlProps = {
  id?: string;
  "aria-describedby"?: string;
  "aria-invalid"?: boolean | "true" | "false" | "grammar" | "spelling";
};

export function FormField({
  label,
  hint,
  error,
  children,
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  children: ReactElement<FieldControlProps>;
}) {
  const generated = useId();
  const id = children.props.id ?? generated;
  const descriptionId = `${generated}-description`;
  const describedBy = [children.props["aria-describedby"], hint || error ? descriptionId : undefined]
    .filter(Boolean)
    .join(" ");
  return (
    <div className="eye-field">
      <label htmlFor={id} className="eye-field-label">
        {label}
      </label>
      {cloneElement(children, {
        id,
        "aria-describedby": describedBy || undefined,
        "aria-invalid": error ? true : children.props["aria-invalid"],
      })}
      {(error || hint) && (
        <p id={descriptionId} className={error ? "text-xs text-danger" : "text-xs text-fg-muted"}>
          {error || hint}
        </p>
      )}
    </div>
  );
}

export function Dialog({
  title,
  children,
  onClose,
  compact = false,
  showClose = true,
  dismissOnBackdrop = true,
  initialFocus,
  description,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  compact?: boolean;
  showClose?: boolean;
  dismissOnBackdrop?: boolean;
  initialFocus?: string;
  description?: ReactNode;
}) {
  const { language } = useLanguage();
  const id = useId();
  const panel = useRef<HTMLDivElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const previous = document.activeElement;
    if (initialFocus) panel.current?.querySelector<HTMLElement>(initialFocus)?.focus();
    else close.current?.focus();
    return () => {
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, [initialFocus]);
  function handleKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    } else if (event.key === "Tab") {
      const controls = panel.current?.querySelectorAll<HTMLElement>(
        'button:not(:disabled):not([tabindex="-1"]), input:not(:disabled):not([hidden]):not([tabindex="-1"]), select:not(:disabled):not([hidden]):not([tabindex="-1"]), textarea:not(:disabled), a[href], [tabindex="0"]',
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
  }
  return createPortal(
    <div className="eye-command-overlay" onMouseDown={dismissOnBackdrop ? onClose : undefined}>
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={id}
        aria-describedby={description ? `${id}-description` : undefined}
        className={`eye-command-panel ${compact ? "eye-dialog-compact" : ""}`}
        onKeyDown={handleKey}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3 border-b px-4 py-3">
          <h2 id={id} className="font-semibold text-fg">
            {title}
          </h2>
          {showClose && <button
            ref={close}
            type="button"
            onClick={onClose}
            className="rounded px-2 py-1 text-sm text-fg-muted hover:bg-surface-2"
          >
            {translate("Close", language)}
          </button>}
        </div>
        <div className="min-h-0 overflow-y-auto p-4">
          {description && <p id={`${id}-description`} className="whitespace-pre-wrap break-all text-sm text-fg-muted">{description}</p>}
          {children}
        </div>
      </div>
    </div>,
    document.body,
  );
}

export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel = "Confirm",
  danger,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  title: string;
  description?: string;
  confirmLabel?: string;
  danger?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { language } = useLanguage();
  if (!open) return null;
  return (
    <Dialog title={translate(title, language)} onClose={onCancel} compact showClose={false}
      dismissOnBackdrop={false} initialFocus="[data-cancel]"
      description={description ? translate(description, language) : undefined}>
      <div className="mt-4 flex flex-wrap justify-end gap-2">
        <Button type="button" data-cancel variant="ghost" onClick={onCancel}>
          {translate("Cancel", language)}
        </Button>
        <Button type="button" variant={danger ? "danger" : "primary"} onClick={onConfirm}>
          {translate(confirmLabel, language)}
        </Button>
      </div>
    </Dialog>
  );
}

// Navigation and filters
export function Tabs({
  label,
  value,
  items,
  onChange,
  panelId,
}: {
  label: string;
  value: string;
  items: { value: string; label: ReactNode; description?: string }[];
  onChange: (value: string) => void;
  panelId?: string;
}) {
  const id = useId();
  const buttons = useRef<(HTMLButtonElement | null)[]>([]);
  function navigate(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const rtl = document.documentElement.dir === "rtl";
    const step = event.key === "ArrowRight" ? (rtl ? -1 : 1) : event.key === "ArrowLeft" ? (rtl ? 1 : -1) : 0;
    const next =
      event.key === "Home"
        ? 0
        : event.key === "End"
          ? items.length - 1
          : step
            ? (index + step + items.length) % items.length
            : -1;
    if (next < 0) return;
    event.preventDefault();
    buttons.current[next]?.focus();
    onChange(items[next].value);
  }
  return (
    <div role="tablist" aria-label={label} className="eye-tabs">
      {items.map((item, index) => (
        <button
          key={item.value}
          type="button"
          role="tab"
          ref={(element) => {
            buttons.current[index] = element;
          }}
          id={panelId ? `${panelId}-tab-${index}` : `${id}-${index}`}
          aria-controls={panelId}
          aria-selected={value === item.value}
          tabIndex={value === item.value ? 0 : -1}
          title={item.description}
          onKeyDown={(event) => navigate(event, index)}
          onClick={() => onChange(item.value)}
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}

export type ActiveFilter = { key: string; label: string; value: string; onRemove?: () => void };

export function FilterBar({ children, advanced, filters, onClear }: {
  children: ReactNode;
  advanced?: ReactNode;
  filters: ActiveFilter[];
  onClear: () => void;
}) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [expanded, setExpanded] = useState(false);
  return (
    <section aria-label={t("Filters")} className="eye-section mt-4">
      <div className="flex flex-wrap items-end gap-3 p-4">{children}</div>
      {advanced && <div className="border-t border-border px-4 py-2">
        <button type="button" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}
          className="text-sm font-medium text-accent">{t("Advanced filters")}</button>
        {expanded && <div className="flex flex-wrap items-end gap-3 py-3">{advanced}</div>}
      </div>}
      {filters.length > 0 && <div className="flex flex-wrap items-center gap-2 border-t border-border px-4 py-2">
        {filters.map(filter => <span key={filter.key} className="inline-flex items-center gap-2 rounded-full bg-surface-2 px-3 py-1 text-xs text-fg">
          <bdi>{t(filter.label)}: {filter.value}</bdi>
          {filter.onRemove && <button type="button" onClick={filter.onRemove}
            aria-label={t("Remove filter") + " " + t(filter.label)}>×</button>}
        </span>)}
        <button type="button" onClick={onClear} className="px-2 py-1 text-xs font-medium text-accent">{t("Clear all filters")}</button>
      </div>}
    </section>
  );
}

export type ComboOption = { value: string; label?: string; disabled?: boolean };

/**
 * Searchable combobox with optional API-backed searching.
 */
// Searchable selection controls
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
  const popupRef = useRef<HTMLUListElement>(null);
  const [popupStyle, setPopupStyle] = useState<React.CSSProperties>();
  const listId = useId();

  useEffect(() => {
    function onClick(e: MouseEvent) {
      if (rootRef.current && !rootRef.current.contains(e.target as Node) && !popupRef.current?.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", onClick);
    return () => document.removeEventListener("mousedown", onClick);
  }, []);

  useEffect(() => {
    if (!open) return;
    const position = () => {
      const rect = rootRef.current?.getBoundingClientRect();
      if (!rect) return;
      const below = window.innerHeight - rect.bottom - 8;
      const above = rect.top - 8;
      const up = below < 160 && above > below;
      setPopupStyle({ position: "fixed", left: rect.left, width: rect.width, zIndex: 120,
        ...(up ? { bottom: window.innerHeight - rect.top + 4 } : { top: rect.bottom + 4 }),
        maxHeight: Math.max(60, Math.min(224, up ? above : below)) });
    };
    position();
    window.addEventListener("resize", position);
    window.addEventListener("scroll", position, true);
    return () => { window.removeEventListener("resize", position); window.removeEventListener("scroll", position, true); };
  }, [open]);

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
        onBlur={() => setOpen(false)}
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
      {open && !disabled && filtered.length > 0 && popupStyle && createPortal(
        <ul
          ref={popupRef}
          style={popupStyle}
          id={selectionOnly ? listId : undefined}
          role={selectionOnly ? "listbox" : undefined}
          className="overflow-auto rounded-lg border border-border bg-surface shadow-lg"
        >
          {filtered.map((o, i) => (
            <li key={o.value} role={selectionOnly ? "presentation" : undefined}>
              <button
                type="button"
                role={selectionOnly ? "option" : undefined}
                disabled={o.disabled}
                tabIndex={-1}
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
        </ul>, document.body
      )}
      {open && !disabled && !filtered.length && emptyMessage && popupStyle && createPortal(
        <p
          role="status"
          style={popupStyle}
          className="rounded-lg border border-border bg-surface px-3 py-2 text-sm text-fg-muted shadow-lg"
        >
          {emptyMessage}
        </p>, document.body
      )}
    </div>
  );
}

type Props = ComponentPropsWithRef<"select"> & { searchable?: boolean };

function optionText(node: ReactNode): string {
  return Children.toArray(node)
    .map((child) =>
      typeof child === "string" || typeof child === "number"
        ? String(child)
        : isValidElement<{ children?: ReactNode }>(child)
          ? optionText(child.props.children)
          : "",
    )
    .join("");
}

export function SmartSelect({ searchable, children, ...props }: Props) {
  const { language } = useLanguage();
  const native = useRef<HTMLSelectElement>(null);
  useImperativeHandle(props.ref, () => native.current!, []);
  const [local, setLocal] = useState(String(props.defaultValue ?? ""));
  const options: ComboOption[] = [];
  let supported = true;
  Children.forEach(children, (child) => {
    if (child == null || typeof child === "boolean") return;
    if (
      !isValidElement<{ value?: string | number; children?: ReactNode; disabled?: boolean }>(child) ||
      child.type !== "option"
    ) {
      supported = false;
      return;
    }
    const label = optionText(child.props.children);
    options.push({ value: String(child.props.value ?? label), label, disabled: child.props.disabled });
  });
  if (props.multiple || !supported || searchable === false) {
    return <select {...props} ref={native} className={`eye-control ${props.className ?? ""}`}>{children}</select>;
  }
  const value = props.value === undefined ? local || options[0]?.value || "" : String(props.value);
  function select(next: string) {
    if (!native.current) return;
    setLocal(next);
    native.current.value = next;
    native.current.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const nativeProps = { ...props, id: undefined, ref: undefined };
  return (
    <>
      <Combobox
        selectionOnly
        className={props.className}
        value={value}
        onChange={select}
        options={options}
        id={props.id}
        ariaLabel={props["aria-label"]}
        describedBy={props["aria-describedby"]}
        invalid={props["aria-invalid"]}
        required={props.required}
        disabled={props.disabled}
        placeholder={translate("Search options", language)}
        emptyMessage={translate("No results", language)}
      />
      <select
        {...nativeProps}
        ref={native}
        hidden
        aria-hidden="true"
        tabIndex={-1}
      >
        {children}
      </select>
    </>
  );
}

// Form control conveniences
export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(function Input(
  { className = "", ...rest },
  ref,
) {
  return <ControlInput ref={ref} {...rest} className={`w-full ${className}`} />;
});

export function Textarea({ className = "", ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <ControlTextarea {...rest} className={`w-full font-mono ${className}`} />;
}

export function Label({ children }: { children: React.ReactNode }) {
  return <label className="mb-1.5 block text-xs font-medium text-fg-muted">{children}</label>;
}

export function Select({ className = "", ...rest }: React.SelectHTMLAttributes<HTMLSelectElement> & { searchable?: boolean }) {
  return <SmartSelect {...rest} className={`w-full ${className}`} />;
}

// Help and data display
export function CopyButton({ value, label }: { value: string; label?: string }) {
  const { language } = useLanguage();
  const t = (text: string) => translate(text, language);
  const { status, copy } = useClipboardFeedback(1200);
  return (
    <span className="inline-flex max-w-full flex-wrap items-baseline gap-1"><button type="button" onClick={() => void copy(value)}
      className="font-mono text-xs text-fg-muted hover:text-accent"
      title={t("Copy to clipboard")}>
      {status === "copied" ? t("Copied") : label || value}
    </button>{status === "error" && <span role="alert" className="text-xs text-danger">{t("Could not copy values.")}</span>}</span>
  );
}

export function HelpIcon({ title, children }: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const id = useId();
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    function outside(event: MouseEvent) {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", outside);
    return () => document.removeEventListener("mousedown", outside);
  }, [open]);

  function close() {
    setOpen(false);
    trigger.current?.focus();
  }

  return (
    <div ref={root} className="relative" onKeyDown={event => {
      if (open && event.key === "Escape") { event.preventDefault(); close(); }
    }}>
      <button ref={trigger} type="button" aria-label={`${t("Help")}: ${title}`} aria-expanded={open} aria-controls={id}
        title={t("Help")} onClick={() => setOpen(value => !value)}
        className="inline-flex size-8 items-center justify-center rounded-full border bg-surface text-sm font-semibold text-fg-muted hover:border-accent hover:text-accent">?</button>
      {open && <div id={id} role="region" aria-label={`${t("Help")}: ${title}`}
        className="absolute end-0 top-full z-50 mt-2 w-[min(20rem,calc(100vw-2rem))] rounded-xl border bg-surface p-4 text-sm shadow-lg">
        <div className="mb-2 flex items-center justify-between gap-3 font-medium text-fg">
          <span>{title}</span>
          <button type="button" aria-label={t("Close help")} onClick={close} className="rounded px-2 py-1 text-fg-muted hover:bg-surface-2">×</button>
        </div>
        <p className="leading-6 text-fg-muted">{children}</p>
      </div>}
    </div>
  );
}

export function JsonView({ value }: { value: string }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const { language } = useLanguage();
  const t = (text: string) => translate(text, language);
  let pretty = value;
  try {
    pretty = JSON.stringify(JSON.parse(value), null, 2);
  } catch {
    // Preserve non-JSON payloads exactly.
  }
  if (!value || value === "null" || value === "{}") {
    return (
      <span dir="ltr" className="font-mono text-xs text-fg-muted">
        {value || "{}"}
      </span>
    );
  }

  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="rounded px-1 py-0.5 font-mono text-xs text-accent hover:underline"
      >
        {t(open ? "Hide JSON" : "View JSON")}
      </button>
      {open && (
        <div id={id} className="mt-1 max-w-lg rounded-lg border border-border bg-surface-2 p-2">
          <div className="flex justify-end">
            <CopyButton value={value} label={t("Copy")} />
          </div>
          <pre dir="ltr" tabIndex={0} className="max-h-80 overflow-auto text-start text-xs text-fg">
            {pretty}
          </pre>
        </div>
      )}
    </div>
  );
}

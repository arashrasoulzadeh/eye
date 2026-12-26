import type { ComponentPropsWithRef, HTMLAttributes, ReactNode } from "react";
import { SmartSelect } from "./SmartSelect";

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

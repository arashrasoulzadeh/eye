import { HTMLAttributes, ReactNode } from "react";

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

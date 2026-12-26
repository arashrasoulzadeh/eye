"use client";

import { cloneElement, useId, type ReactElement, type ReactNode } from "react";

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

"use client";

import { useId, useRef, type KeyboardEvent, type ReactNode } from "react";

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

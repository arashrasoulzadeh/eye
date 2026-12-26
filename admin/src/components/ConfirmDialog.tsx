"use client";
import { useEffect, useId, useRef, type KeyboardEvent } from "react";
import { Button } from "./Button";
import { createPortal } from "react-dom";
import { translate, useLanguage } from "./LanguageContext";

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
  const titleId = useId();
  const descriptionId = useId();
  const panel = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement;
    const dialog = panel.current;
    dialog?.querySelector<HTMLButtonElement>("[data-cancel]")?.focus();
    return () => {
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, [open]);

  function handleKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      onCancel();
    } else if (event.key === "Tab") {
      const buttons = panel.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)");
      if (!buttons?.length) return;
      const first = buttons[0];
      const last = buttons[buttons.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    }
  }

  if (!open || typeof document === "undefined") return null;
  return createPortal(
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
      <div ref={panel} role="dialog" aria-modal="true" aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined} onKeyDown={handleKey}
        className="max-h-[calc(100dvh-2rem)] w-full max-w-sm overflow-y-auto rounded-xl border border-border bg-surface p-5 shadow-xl">
        <h3 id={titleId} className="break-words text-sm font-semibold text-fg">{translate(title, language)}</h3>
        {description && <p id={descriptionId} className="mt-2 whitespace-pre-wrap break-all text-sm text-fg-muted">{translate(description, language)}</p>}
        <div className="mt-5 flex flex-wrap justify-end gap-2">
          <Button type="button" data-cancel variant="ghost" onClick={onCancel}>
            {translate("Cancel", language)}
          </Button>
          <Button type="button" variant={danger ? "danger" : "primary"} onClick={onConfirm}>
            {translate(confirmLabel, language)}
          </Button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

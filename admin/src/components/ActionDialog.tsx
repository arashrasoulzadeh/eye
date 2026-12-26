"use client";

import { ReactNode } from "react";
import { Button, Dialog } from "./DesignSystem";
import { translate, useLanguage } from "./LanguageContext";

export function ActionDialog({ title, open, onOpenChange, children, disabled }: {
  title: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
  disabled?: boolean;
}) {
  const { language } = useLanguage();
  const label = translate(title, language);
  return <>
    <Button type="button" disabled={disabled} onClick={() => onOpenChange(true)}>{label}</Button>
    {open && <Dialog title={label} onClose={() => onOpenChange(false)}>{children}</Dialog>}
  </>;
}

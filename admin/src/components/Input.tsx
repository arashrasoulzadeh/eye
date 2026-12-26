"use client";
import { InputHTMLAttributes, TextareaHTMLAttributes, forwardRef } from "react";
import { ControlInput, ControlSelect, ControlTextarea } from "./DesignSystem";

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

export function Select({ className = "", ...rest }: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <ControlSelect {...rest} className={`w-full ${className}`} />;
}

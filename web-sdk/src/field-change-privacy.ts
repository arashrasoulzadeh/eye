type FieldChangeMetadata = { name?: string; id?: string; type: string };

function ordinaryAutocomplete(value: string | null | undefined): boolean {
  const purpose = (value || "").trim().toLowerCase();
  return purpose === "" || purpose === "on" || purpose === "off";
}

/** Collect identifiers only for ordinary fields, never their values or files. */
export function fieldChangeMetadata(target: HTMLElement | null): FieldChangeMetadata | undefined {
  if (!target || !/^(INPUT|SELECT|TEXTAREA)$/.test(target.tagName)) return undefined;
  const field = target as HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;
  const type = field.type;
  if (target.tagName === "INPUT" && ["password", "hidden", "email", "tel", "file"].includes(type)) return undefined;
  if (!ordinaryAutocomplete(field.getAttribute("autocomplete")) || !ordinaryAutocomplete(field.form?.getAttribute("autocomplete"))) return undefined;
  return { name: field.name || undefined, id: field.id || undefined, type };
}

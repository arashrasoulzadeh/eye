import { hasOrdinaryAutocomplete } from "./autocomplete-privacy";

type FieldChangeMetadata = { name?: string; id?: string; type: string };

/** Collect identifiers only for ordinary fields, never their values or files. */
export function fieldChangeMetadata(target: HTMLElement | null, includeIdentifiers = true): FieldChangeMetadata | undefined {
  if (!target || !/^(INPUT|SELECT|TEXTAREA)$/.test(target.tagName)) return undefined;
  const field = target as HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;
  const type = field.type;
  if (target.tagName === "INPUT" && ["password", "hidden", "email", "tel", "file"].includes(type)) return undefined;
  if (!hasOrdinaryAutocomplete(field)) return undefined;
  return includeIdentifiers ? { name: field.name || undefined, id: field.id || undefined, type } : { type };
}

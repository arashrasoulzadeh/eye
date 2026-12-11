import { hasOrdinaryAutocomplete } from "./autocomplete-privacy";

/** Only explicitly typed search fields with no sensitive autocomplete purpose. */
export function searchQuery(input: HTMLInputElement | null): string | undefined {
  if (!input || input.type !== "search") return undefined;
  if (!hasOrdinaryAutocomplete(input)) return undefined;
  return input.value.slice(0,200);
}

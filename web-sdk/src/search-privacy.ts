/** Only explicitly typed search fields with no sensitive autocomplete purpose. */
export function searchQuery(input: HTMLInputElement | null): string | undefined {
  if (!input || input.type !== "search") return undefined;
  const autocomplete = (input.autocomplete || "").trim().toLowerCase();
  if (autocomplete && autocomplete !== "on" && autocomplete !== "off") return undefined;
  return input.value.slice(0,200);
}

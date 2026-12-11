function ordinaryAutocomplete(value: string | null | undefined): boolean {
  const purpose = (value || "").trim().toLowerCase();
  return purpose === "" || purpose === "on" || purpose === "off";
}

/** Inspect raw attributes, not browser-normalized autocomplete properties. */
export function hasOrdinaryAutocomplete(field: HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement): boolean {
  return ordinaryAutocomplete(field.getAttribute("autocomplete")) &&
    ordinaryAutocomplete(field.form?.getAttribute("autocomplete"));
}

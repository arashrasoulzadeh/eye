/** Automatic telemetry must not copy credentials, query values, fragments,
 * or opaque non-HTTP URLs. Path segments may still contain private data. */
export function automaticURL(raw: string | undefined, base?: string): string | undefined {
  if (!raw?.trim()) return undefined;
  try {
    const url = new URL(raw, base);
    if (url.protocol !== "https:" && url.protocol !== "http:") return undefined;
    return url.origin + url.pathname;
  } catch {
    return undefined;
  }
}

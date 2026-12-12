/** Automatic telemetry must not copy credentials, query values, fragments,
 * or opaque non-HTTP URLs. Path segments may still contain private data. */
export function automaticURL(raw: string | undefined, base?: string, includePath = true): string | undefined {
  if (!raw?.trim()) return undefined;
  try {
    const url = new URL(raw, base);
    if (url.protocol !== "https:" && url.protocol !== "http:") return undefined;
    return includePath ? url.origin + url.pathname : url.origin;
  } catch {
    return undefined;
  }
}

export const TENANT_DIRECTORY_CHANGED = "eye-tenant-directory-change";

type TenantEntry = { ID: string; Name: string };
type DirectoryQuery = { sort: "name"; dir: "asc"; limit: number; offset: number };
type DirectoryPage<T extends TenantEntry> = {
  items: T[] | null; total: number; limit: number; offset: number;
};

const PAGE_SIZE = 100;

// Fetch the complete directory before replacing the current selection options.
// The API orders equal names by ID. Detect inconsistent or partial responses
// instead of silently treating them as the complete tenant directory.
export async function loadAllTenants<T extends TenantEntry>(
  fetchPage: (query: DirectoryQuery) => Promise<DirectoryPage<T>>,
): Promise<T[]> {
  const entries: T[] = [];
  const seen = new Set<string>();
  let total: number | undefined;
  do {
    const offset = entries.length;
    const page = await fetchPage({ sort: "name", dir: "asc", limit: PAGE_SIZE, offset });
    if (!page || !Number.isSafeInteger(page.total) || page.total < 0 ||
        page.offset !== offset || page.limit !== PAGE_SIZE ||
        (total !== undefined && page.total !== total)) {
      throw new Error("Inconsistent tenant directory");
    }
    total = page.total;
    const items = page.items === null && total === 0 ? [] : page.items;
    if (!Array.isArray(items) || items.length !== Math.min(PAGE_SIZE, total - offset)) {
      throw new Error("Incomplete tenant directory");
    }
    for (const item of items) {
      if (!item || typeof item.ID !== "string" || !item.ID ||
          typeof item.Name !== "string" || seen.has(item.ID)) {
        throw new Error("Invalid tenant directory entry");
      }
      seen.add(item.ID);
      entries.push(item);
    }
  } while (entries.length < total);
  return entries;
}

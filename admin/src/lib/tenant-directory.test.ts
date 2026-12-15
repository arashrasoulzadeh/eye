import { describe, expect, it, vi } from "vitest";
import { loadAllTenants } from "./tenant-directory";

const rows = Array.from({ length: 235 }, (_, i) => ({ ID: "t" + i, Name: "Tenant " + i }));
function page({ offset, limit }: { offset: number; limit: number }) {
  return { items: rows.slice(offset, offset + limit), total: rows.length, offset, limit };
}

describe("loadAllTenants", () => {
  it("loads every page including tenants beyond the first 100", async () => {
    const fetchPage = vi.fn(async (query: Parameters<typeof page>[0]) => page(query));
    expect(await loadAllTenants(fetchPage)).toEqual(rows);
    expect(fetchPage.mock.calls.map(([query]) => query)).toEqual([
      { sort: "name", dir: "asc", offset: 0, limit: 100 },
      { sort: "name", dir: "asc", offset: 100, limit: 100 },
      { sort: "name", dir: "asc", offset: 200, limit: 100 },
    ]);
  });

  it("accepts a genuinely empty directory (Go may serialize an empty list as null)", async () => {
    expect(await loadAllTenants(async () => ({ items: null, total: 0, offset: 0, limit: 100 }))).toEqual([]);
  });

  it("rejects partial, inconsistent or duplicated pages instead of publishing a partial directory", async () => {
    for (const corrupt of [
      { items: [] }, { total: 236 }, { offset: 0 }, { limit: 10 },
      { items: rows.slice(0, 100) }, { items: [...rows.slice(100, 199), { ID: "", Name: "bad" }] },
    ]) {
      const fetchPage = vi.fn(async (query: Parameters<typeof page>[0]) =>
        query.offset === 0 ? page(query) : { ...page(query), ...corrupt });
      await expect(loadAllTenants(fetchPage)).rejects.toThrow();
    }
  });

  it("propagates a later request failure", async () => {
    const fetchPage = vi.fn(async (query: Parameters<typeof page>[0]) => {
      if (query.offset) throw new Error("offline");
      return page(query);
    });
    await expect(loadAllTenants(fetchPage)).rejects.toThrow("offline");
  });
});

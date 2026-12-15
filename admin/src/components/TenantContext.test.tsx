import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { TenantProvider, useTenant } from "./TenantContext";

const { listPage } = vi.hoisted(() => ({ listPage: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: { tenants: { listPage } } }));

function Probe() {
  const { tenants, tenantId, loading, error, refreshTenants } = useTenant();
  return <div>
    <output data-testid="scope">{tenantId || "all"}</output>
    <output data-testid="directory">{tenants.length}</output>
    <output data-testid="loading">{String(loading)}</output>
    <output data-testid="error">{String(error)}</output>
    <button onClick={refreshTenants}>Retry</button>
  </div>;
}

const rows = Array.from({ length: 125 }, (_, i) => ({ ID: "t" + i, Name: "Tenant " + i }));
function page({ offset, limit }: { offset: number; limit: number }) {
  return { items: rows.slice(offset, offset + limit), total: rows.length, offset, limit };
}

describe("TenantProvider directory", () => {
  afterEach(() => {
    listPage.mockReset();
    window.localStorage.removeItem("eye.admin.tenant");
  });

  it("preserves a stored selection on a later page", async () => {
    window.localStorage.setItem("eye.admin.tenant", "t124");
    listPage.mockImplementation(async query => page(query));
    render(<TenantProvider><Probe /></TenantProvider>);
    await waitFor(() => expect(screen.getByTestId("loading")).toHaveTextContent("false"));
    expect(screen.getByTestId("directory")).toHaveTextContent("125");
    expect(screen.getByTestId("scope")).toHaveTextContent("t124");
    expect(screen.getByTestId("error")).toHaveTextContent("false");
  });

  it("does not replace a failed directory with a partial list or clear the selected scope", async () => {
    window.localStorage.setItem("eye.admin.tenant", "t124");
    listPage.mockImplementation(async query => {
      if (query.offset) throw new Error("offline");
      return page(query);
    });
    render(<TenantProvider><Probe /></TenantProvider>);
    await waitFor(() => expect(screen.getByTestId("error")).toHaveTextContent("true"));
    expect(screen.getByTestId("directory")).toHaveTextContent("0");
    expect(screen.getByTestId("scope")).toHaveTextContent("t124");
    listPage.mockImplementation(async query => page(query));
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByTestId("directory")).toHaveTextContent("125"));
    expect(screen.getByTestId("scope")).toHaveTextContent("t124");
    expect(screen.getByTestId("error")).toHaveTextContent("false");
  });

  it("refreshes the directory after a successful tenant mutation", async () => {
    listPage.mockImplementation(async query => page(query));
    render(<TenantProvider><Probe /></TenantProvider>);
    await waitFor(() => expect(screen.getByTestId("directory")).toHaveTextContent("125"));
    listPage.mockResolvedValue({ items: [{ ID: "new", Name: "New tenant" }], total: 1, offset: 0, limit: 100 });
    window.dispatchEvent(new Event("eye-tenant-directory-change"));
    await waitFor(() => expect(screen.getByTestId("directory").textContent).toBe("1"));
  });
});

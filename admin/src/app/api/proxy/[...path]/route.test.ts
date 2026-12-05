// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import * as proxy from "./route";

const auth = vi.hoisted(() => ({ session: "test-session", key: "", email: "" }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: (name: string) => name === "admin_session" && auth.session ? { value: auth.session } : name === "admin_key" && auth.key ? { value: auth.key } : name === "admin_email" && auth.email ? { value: auth.email } : undefined }),
}));

const params = { params: Promise.resolve({ path: ["analytics", "views", "view-1"] }) };
const url = "http://localhost/api/proxy/analytics/views/view-1?tenant_id=team-1";
afterEach(() => { vi.unstubAllGlobals(); auth.session = "test-session"; auth.key = ""; auth.email = ""; });

describe("saved view proxy", () => {
  it("forwards PUT with body, tenant scope and session", async () => {
    const body = JSON.stringify({ name: "Renamed", query: "{}" });
    const fetchMock = vi.fn().mockResolvedValue(new Response(body, { headers: { "content-type": "application/json" } }));
    vi.stubGlobal("fetch", fetchMock);
    const res = await proxy.PUT(new NextRequest(url, { method: "PUT", body }), params);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(JSON.parse(body));
    expect(fetchMock).toHaveBeenCalledWith(expect.stringMatching(/\/analytics\/views\/view-1\?tenant_id=team-1$/), expect.objectContaining({ method: "PUT", body, headers: expect.objectContaining({ "x-admin-session": "test-session" }) }));
  });

  it("forwards DELETE and preserves an empty 204 response", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const res = await proxy.DELETE(new NextRequest(url, { method: "DELETE" }), params);
    expect(res.status).toBe(204);
    expect(await res.text()).toBe("");
    expect(fetchMock).toHaveBeenCalledWith(expect.stringMatching(/\/analytics\/views\/view-1\?tenant_id=team-1$/), expect.objectContaining({ method: "DELETE" }));
  });

  it("rejects a stale named identity without a session even if a key cookie remains", async () => {
    auth.session = "";
    auth.key = "legacy-key";
    auth.email = "named@example.test";
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const res = await proxy.GET(new NextRequest(url), params);
    expect(res.status).toBe(401);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("rejects unauthenticated updates without contacting the backend", async () => {
    auth.session = "";
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const res = await proxy.PUT(new NextRequest(url, { method: "PUT", body: "{}" }), params);
    expect(res.status).toBe(401);
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

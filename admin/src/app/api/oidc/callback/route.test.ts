// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { GET } from "./route";

const fixture = vi.hoisted(() => ({ payload: { email: "named@example.test", email_verified: true, nonce: "nonce" } }));
vi.mock("next/headers", () => ({
  cookies: async () => ({ get: (name: string) => ({ value: name === "oidc_state" ? "state" : "nonce" }) }),
}));
vi.mock("jose", () => ({
  createRemoteJWKSet: vi.fn(),
  jwtVerify: vi.fn(async () => ({ payload: fixture.payload })),
}));

const request = () => new Request("https://eye.example.test/api/oidc/callback?state=state&code=code");
const replies = () => vi.fn()
  .mockResolvedValueOnce(Response.json({ issuer: "https://id.example.test", token_endpoint: "https://id.example.test/token", jwks_uri: "https://id.example.test/keys" }))
  .mockResolvedValueOnce(Response.json({ id_token: "fixture" }));

beforeEach(() => {
  vi.stubEnv("OIDC_ISSUER", "https://id.example.test");
  vi.stubEnv("OIDC_CLIENT_ID", "client");
  vi.stubEnv("OIDC_CLIENT_SECRET", "fixture");
  vi.stubEnv("ADMIN_API_KEY", "never-send-to-browser");
  vi.stubEnv("OIDC_ALLOWED_EMAILS", "");
  vi.stubEnv("OIDC_ALLOWED_GROUPS", "");
  fixture.payload = { email: "named@example.test", email_verified: true, nonce: "nonce" };
});
afterEach(() => { vi.unstubAllEnvs(); vi.unstubAllGlobals(); });

describe("named OIDC session", () => {
  it("fails closed if the backend rejects or cannot create a named session", async () => {
    for (const fetch of [
      replies().mockResolvedValueOnce(new Response(null, { status: 403 })),
      replies().mockRejectedValueOnce(new Error("offline")),
      replies().mockResolvedValueOnce(Response.json({})),
    ]) {
      vi.stubGlobal("fetch", fetch);
      const response = await GET(request());
      expect(response.headers.get("location")).toContain("/login?error=");
      expect(response.headers.get("set-cookie") || "").not.toContain("never-send-to-browser");
      expect(response.cookies.get("admin_session")).toBeUndefined();
    }
  });

  it("rejects unverified email before requesting a session", async () => {
    fixture.payload.email_verified = false;
    const fetch = replies();
    vi.stubGlobal("fetch", fetch);
    const response = await GET(request());
    expect(response.headers.get("location")).toContain("/login?error=forbidden");
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("sets only the expiring session credential and clears legacy key", async () => {
    const fetch = replies().mockResolvedValueOnce(Response.json({ token: "named-token", expires_at: Math.floor(Date.now()/1000)+3600 }));
    vi.stubGlobal("fetch", fetch);
    const response = await GET(request());
    expect(response.headers.get("location")).toContain("/dashboard");
    expect(response.cookies.get("admin_session")?.value).toBe("named-token");
    expect(response.cookies.get("admin_key")?.value).toBe("");
    expect(response.headers.get("set-cookie") || "").not.toContain("never-send-to-browser");
  });
});

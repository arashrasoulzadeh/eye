import { afterEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import { GET } from "@/app/api/proxy-stream/live-events/route";

vi.mock("next/headers", () => ({
  cookies: async () => ({ get: (name: string) => name === "admin_key" ? {value:"test-admin"} : undefined }),
}));

const request = () => new NextRequest("http://localhost/api/proxy-stream/live-events?mode=durable&tenant_id=t&session_id=s", {headers: {"Last-Event-ID":"checkpoint"}});
const headers = {"x-eye-live-mode":"durable-events-v1", "x-eye-live-checkpoint-version":"2"};
afterEach(() => vi.unstubAllGlobals());

describe("durable events proxy", () => {
  it("translates only acknowledged missing sessions into terminal reset frames", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("session not found", {status:404,headers})));
    const res = await GET(request());
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toContain("text/event-stream");
    expect(await res.text()).toContain('event: reset-required\ndata: {"reason":"session_unavailable","events":[]}');
  });

  it("fails closed against old replicas and preserves unverified errors", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response("old", {status:200,headers: {"x-eye-live-mode":"durable-events-v1"}}))
      .mockResolvedValueOnce(new Response("missing", {status:404}));
    vi.stubGlobal("fetch",fetch);
    expect((await GET(request())).status).toBe(503);
    expect((await GET(request())).status).toBe(404);
  });

  it("forwards the cursor and authenticated stream on verified replicas", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response("id: next\ndata: {\"events\":[]}\n\n",{headers}));
    vi.stubGlobal("fetch",fetch);
    const res = await GET(request());
    expect(res.headers.get("x-eye-live-checkpoint-version")).toBe("2");
    expect(await res.text()).toContain("id: next");
    const [, options] = fetch.mock.calls[0];
    expect(options.headers.get("Last-Event-ID")).toBe("checkpoint");
    expect(options.headers.get("x-admin-key")).toBe("test-admin");
  });
});

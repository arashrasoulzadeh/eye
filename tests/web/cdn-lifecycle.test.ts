import { afterEach, expect, it, vi } from "vitest";
import Eye from "../../web-sdk/src/cdn";
afterEach(() => { Eye.destroy(); vi.unstubAllGlobals(); });
it("does not install stale automatic tracking after reinitialization", async () => {
  let finish!: (response: Response) => void;
  const setItem = vi.fn();
  const addEventListener = vi.fn();
  vi.stubGlobal("localStorage", { getItem: () => null, setItem, removeItem: () => {} });
  vi.stubGlobal("window", { location: { href: "https://page.test/", pathname: "/" }, addEventListener });
  vi.stubGlobal("document", { referrer: "", title: "page", addEventListener });
  const send = vi.fn()
    .mockImplementationOnce(() => new Promise<Response>(resolve => { finish = resolve; }))
    .mockResolvedValueOnce(Response.json({ ID: "new" }));
  vi.stubGlobal("fetch", send);
  const old = Eye.init({ tenant: "old", endpoint: "https://eye.test", apiKey: "k", flushIntervalMs: 0, autoTrack: { pageView: true } });
  // Observe the existing request before reinitialization invalidates it.
  const pending = old.ensureSession("https://eye.test", "k");
  const rejected = expect(pending).rejects.toThrow(/session creation superseded/);
  const current = Eye.init({ tenant: "new", endpoint: "https://eye.test", apiKey: "k", flushIntervalMs: 0, autoTrack: false });
  await current.ensureSession("https://eye.test", "k");
  finish(Response.json({ ID: "old" }));
  await rejected;
  await Promise.resolve();
  expect(send).toHaveBeenCalledTimes(2);
  expect(old.getSessionId()).toBeNull();
  expect(Eye.getSessionId()).toBe("new");
  expect(setItem.mock.calls).toEqual([['eye_session_id:v2:["new","https://eye.test"]', "new"]]);
  expect(addEventListener).not.toHaveBeenCalled();
  expect((old as any).buffer).toHaveLength(0);
  expect((current as any).buffer).toHaveLength(0);
});

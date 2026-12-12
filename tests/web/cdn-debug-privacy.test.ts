import { afterEach, expect, it, vi } from "vitest";
import Eye, { resolveAutoTrack } from "../../web-sdk/src/cdn";

afterEach(() => {
  Eye.destroy();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const opts = {
  tenant: "fixture",
  endpoint: "https://eye.test",
  apiKey: "fixture-key",
  flushIntervalMs: 0,
  persistSession: false,
  collectDeviceInfo: false,
};

it.each([true, false])("does not log raw session errors (debug=%s)", async (debug) => {
  const error = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("private diagnostic fixture")));
  const client = Eye.init({ ...opts, autoTrack: false, debug });
  await expect(client.ensureSession(opts.endpoint, opts.apiKey)).rejects.toThrow("private diagnostic fixture");
  // Allow the wrapper's rejection handler to run.
  await new Promise(resolve => setTimeout(resolve, 0));
  expect(error.mock.calls).toEqual(debug ? [["[eye] ensureSession failed"]] : []);
});

it.each([true, false])("does not log automatic event names or raw tracking exceptions (debug=%s)", async (debug) => {
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  const privateError = new Error("private tracking diagnostic fixture");
  vi.stubGlobal("window", { location: { href: "https://page.test/", pathname: "/" } });
  vi.stubGlobal("document", { referrer: "", title: "fixture" });
  let finish!: (response: Response) => void;
  vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(resolve => { finish = resolve; })));
  const client = Eye.init({
    ...opts,
    debug,
    autoTrack: { ...resolveAutoTrack(false), pageView: true },
  });
  const track = vi.spyOn(client, "track").mockImplementation(() => { throw privateError; });
  const pending = client.ensureSession(opts.endpoint, opts.apiKey);
  finish(Response.json({ ID: "fixture-session" }));
  await pending;
  await vi.waitFor(() => expect(track).toHaveBeenCalledTimes(1));
  expect(warn.mock.calls).toEqual(debug ? [["[eye] auto-track failed"]] : []);
});

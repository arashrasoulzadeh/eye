import { expect, it, vi } from "vitest";
import { EyeReactNativeClient } from "./index";

it("starts replay immediately and cancels it on teardown", () => {
  const client = new EyeReactNativeClient({
    endpoint:"https://example.test", apiKey:"key", tenantId:"tenant",
    storage:{getItem:async()=>null,setItem:async()=>{}}, receiptAwareFlush:true
  });
  const flush = vi.spyOn(client,"flush").mockResolvedValue(0);
  const stop = client.startAutoReplay(1000);
  expect(flush).toHaveBeenCalledTimes(1);
  const signal = flush.mock.calls[0][0];
  expect(signal?.aborted).toBe(false);
  stop();
  expect(signal?.aborted).toBe(true);
});

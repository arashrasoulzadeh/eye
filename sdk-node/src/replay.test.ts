import { test } from "node:test";
import assert from "node:assert/strict";
import { EyeNodeClient } from "./index.js";

test("auto replay starts immediately and stops after teardown", async () => {
  const client = new EyeNodeClient({endpoint:"https://example.test",apiKey:"key",tenantId:"tenant"});
  let calls = 0;
  client.flush = async () => { calls++; return 0; };
  const stop = client.startAutoReplay(1000);
  assert.equal(calls,1);
  stop();
  assert.throws(()=>client.startAutoReplay(0));
});

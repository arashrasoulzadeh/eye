import { afterEach, expect, it, vi } from "vitest";
import { GET } from "./route";

vi.mock("next/server", () => ({ connection: vi.fn().mockResolvedValue(undefined) }));
afterEach(() => vi.unstubAllEnvs());

it("returns the runtime release without caching", async () => {
  vi.stubEnv("EYE_RELEASE", "sha-1234567890abcdef");
  const response = await GET();
  expect(response.headers.get("cache-control")).toBe("no-store");
  expect(await response.json()).toEqual({ release: "sha-1234567890abcdef" });
});

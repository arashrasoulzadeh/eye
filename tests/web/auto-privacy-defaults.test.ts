import { expect, it } from "vitest";
import { resolveAutoTrack } from "../../web-sdk/src/cdn";

it("requires explicit opt-in for clipboard and search text", () => {
  for (const options of [undefined, true, {pageView:true}]) {
    const resolved = resolveAutoTrack(options);
    expect(resolved.copyText).toBe(false);
    expect(resolved.search).toBe(false);
    expect(resolved.pageView).toBe(true);
  }
  expect(resolveAutoTrack({copyText:true,search:true}).copyText).toBe(true);
  expect(resolveAutoTrack({copyText:true,search:true}).search).toBe(true);
  expect(Object.values(resolveAutoTrack(false)).every(value => !value)).toBe(true);
});

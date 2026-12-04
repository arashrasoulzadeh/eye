import { expect, it } from "vitest";
import { searchQuery } from "../../web-sdk/src/search-privacy";
it("collects only explicit search inputs and excludes sensitive autocomplete", () => {
  const field = (type:string, autocomplete:string, value:string) => ({type,autocomplete,value}) as HTMLInputElement;
  expect(searchQuery(field("password","","secret"))).toBeUndefined();
  expect(searchQuery(field("text","","unrelated"))).toBeUndefined();
  expect(searchQuery(field("search","one-time-code","123456"))).toBeUndefined();
  expect(searchQuery(field("search","off","books"))).toBe("books");
});

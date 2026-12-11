import { expect, it } from "vitest";
import { searchQuery } from "../../web-sdk/src/search-privacy";

function field(type: string, raw: string | null, formRaw: string | null, value: () => string, normalized = ""): HTMLInputElement {
  return {
    type, autocomplete: normalized,
    getAttribute: (name: string) => name === "autocomplete" ? raw : null,
    form: { getAttribute: (name: string) => name === "autocomplete" ? formRaw : null },
    get value() { return value(); },
  } as unknown as HTMLInputElement;
}

it("reads only explicit search inputs with ordinary autocomplete purposes", () => {
  const forbidden = () => { throw new Error("sensitive field value must not be read"); };
  expect(searchQuery(null)).toBeUndefined();
  expect(searchQuery(field("password", null, null, forbidden))).toBeUndefined();
  expect(searchQuery(field("text", null, null, forbidden))).toBeUndefined();
  for (const purpose of ["one-time-code", "current-password", "cc-number", "section-payment billing cc-csc", " EMAIL ", "unknown-purpose"]) {
    expect(searchQuery(field("search", purpose, null, forbidden))).toBeUndefined();
    expect(searchQuery(field("search", null, purpose, forbidden))).toBeUndefined();
    expect(searchQuery(field("search", "off", purpose, forbidden, "off"))).toBeUndefined();
  }
  for (const toggle of [null, "", "on", " OFF "]) {
    expect(searchQuery(field("search", toggle, "off", () => "books"))).toBe("books");
  }
  expect(searchQuery(field("search", "off", null, () => "x".repeat(250)))).toBe("x".repeat(200));
});

it("allows detached ordinary search controls without relying on normalized DOM properties", () => {
  const input = field("search", null, null, () => "books");
  Object.defineProperty(input, "form", { value: null });
  expect(searchQuery(input)).toBe("books");
});

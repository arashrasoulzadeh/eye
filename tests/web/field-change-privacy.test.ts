import { describe, expect, it } from "vitest";
import { fieldChangeMetadata } from "../../web-sdk/src/field-change-privacy";

function field(tagName: string, type: string, autocomplete = "", formAutocomplete = "") {
  return {
    tagName, type, autocomplete, name: "fixture-name", id: "fixture-id",
    getAttribute: (name: string) => name === "autocomplete" ? autocomplete : null,
    form: { autocomplete: formAutocomplete, getAttribute: (name: string) => name === "autocomplete" ? formAutocomplete : null },
    get value(): never { throw new Error("field values must never be read"); },
    get files(): never { throw new Error("files must never be read"); },
  } as unknown as HTMLElement;
}

describe("automatic field change metadata", () => {
  it("preserves ordinary input, textarea and select identifiers without reading values", () => {
    for (const [tag, type] of [["INPUT", "text"], ["INPUT", "checkbox"], ["TEXTAREA", "textarea"], ["SELECT", "select-one"]]) {
      expect(fieldChangeMetadata(field(tag, type, "off"))).toEqual({ name: "fixture-name", id: "fixture-id", type });
    }
  });

  it("excludes sensitive input types even without autocomplete", () => {
    for (const type of ["password", "hidden", "email", "tel", "file"]) {
      expect(fieldChangeMetadata(field("INPUT", type))).toBeUndefined();
    }
  });

  it("excludes explicit autocomplete purposes on fields or their forms", () => {
    for (const purpose of ["current-password", "new-password", "one-time-code", "username", "cc-number", "section-checkout billing cc-csc", " street-address ", "EMAIL", "unknown-purpose"]) {
      expect(fieldChangeMetadata(field("INPUT", "text", purpose))).toBeUndefined();
      expect(fieldChangeMetadata(field("TEXTAREA", "textarea", "", purpose))).toBeUndefined();
      expect(fieldChangeMetadata(field("SELECT", "select-one", purpose))).toBeUndefined();
    }
  });

  it("does not rely on normalized autocomplete DOM properties", () => {
    const input = field("INPUT", "text", "unknown-purpose") as HTMLInputElement;
    input.autocomplete = "";
    expect(fieldChangeMetadata(input)).toBeUndefined();
    const child = field("TEXTAREA", "textarea", "", "unknown-purpose") as HTMLTextAreaElement;
    child.form!.autocomplete = "on";
    expect(fieldChangeMetadata(child)).toBeUndefined();
  });

  it("ignores non-fields and null targets and permits ordinary autocomplete toggles", () => {
    expect(fieldChangeMetadata(null)).toBeUndefined();
    expect(fieldChangeMetadata(field("BUTTON", "submit"))).toBeUndefined();
    expect(fieldChangeMetadata(field("INPUT", "text", " ON ", "off"))).toEqual({ name: "fixture-name", id: "fixture-id", type: "text" });
  });
});

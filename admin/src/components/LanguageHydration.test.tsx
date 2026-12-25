import { act } from "@testing-library/react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { LanguageProvider, translate, useLanguage } from "./LanguageContext";

function Label() {
  const { language } = useLanguage();
  return <button aria-label={translate("Search pages", language)}>{translate("Search pages", language)}</button>;
}

it("hydrates server output without mismatches and updates accessible labels to persisted Persian", async () => {
  const fixture = <LanguageProvider><Label /></LanguageProvider>;
  window.localStorage.clear();
  const container = document.createElement("div");
  container.innerHTML = renderToString(fixture);
  document.body.append(container);
  window.localStorage.setItem("eye.admin.language", "fa");
  const recover = vi.fn();
  let root: ReturnType<typeof hydrateRoot> | undefined;
  try {
    await act(async () => { root = hydrateRoot(container, fixture, { onRecoverableError: recover }); });
    expect(recover).not.toHaveBeenCalled();
    expect(container.querySelector("button")).toHaveAttribute("aria-label", "جست‌وجوی صفحات");
    expect(document.documentElement.dir).toBe("rtl");
  } finally {
    await act(async () => root?.unmount());
    container.remove();
    window.localStorage.clear();
  }
});

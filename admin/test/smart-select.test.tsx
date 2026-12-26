import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { SmartSelect } from "@/components/DesignSystem";

afterEach(cleanup);

it("searches options and preserves the native change contract", async () => {
  const change = vi.fn();
  let selected = "";
  const user = userEvent.setup();
  render(
    <SmartSelect
      searchable
      aria-label="Event"
      value=""
      onChange={(event) => {
        selected = event.target.value;
        change();
      }}
    >
      <option value="">All events</option>
      <option value="purchase">Purchase</option>
      <option value="login">Login</option>
    </SmartSelect>,
  );
  await user.type(screen.getByRole("combobox", { name: "Event" }), "purch");
  await user.keyboard("{Enter}");
  expect(change).toHaveBeenCalledOnce();
  expect(selected).toBe("purchase");
});

it("makes even short fixed choices searchable", async () => {
  render(
    <SmartSelect aria-label="Sort" defaultValue="asc">
      <option value="asc">Ascending</option>
      <option value="desc">Descending</option>
    </SmartSelect>,
  );
  const combo = screen.getByRole("combobox", { name: "Sort" });
  expect(combo).toHaveValue("Ascending");
  await userEvent.click(combo);
  expect(screen.getByRole("option", { name: "Descending" })).toBeInTheDocument();
});

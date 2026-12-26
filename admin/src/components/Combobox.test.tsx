import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Combobox } from "./DesignSystem";

const OPTIONS = [
  { value: "click", label: "click" },
  { value: "page_view", label: "page_view" },
  { value: "purchase", label: "purchase" },
];

function setup(value = "") {
  const onChange = vi.fn();
  render(<Combobox value={value} onChange={onChange} options={OPTIONS} placeholder="event name" />);
  return { onChange, input: screen.getByPlaceholderText("event name") as HTMLInputElement };
}

describe("Combobox", () => {
  it("shows all preloaded top options on focus when empty", async () => {
    const { input } = setup();
    await userEvent.click(input);
    for (const o of OPTIONS) {
      expect(screen.getByText(o.value)).toBeInTheDocument();
    }
  });

  it("filters the option list as the user types", async () => {
    const { input } = setup("pur");
    await userEvent.click(input);
    expect(screen.getByText("purchase")).toBeInTheDocument();
    expect(screen.queryByText("click")).not.toBeInTheDocument();
    expect(screen.queryByText("page_view")).not.toBeInTheDocument();
  });

  it("calls onChange with the typed value on every keystroke", async () => {
    const { input, onChange } = setup();
    await userEvent.type(input, "a");
    expect(onChange).toHaveBeenCalledWith("a");
  });

  it("selects an option on click and closes the dropdown", async () => {
    const onChange = vi.fn();
    const { rerender } = render(
      <Combobox value="" onChange={onChange} options={OPTIONS} placeholder="event name" />
    );
    const input = screen.getByPlaceholderText("event name");
    await userEvent.click(input);
    await userEvent.click(screen.getByText("purchase"));
    expect(onChange).toHaveBeenCalledWith("purchase");

    rerender(<Combobox value="purchase" onChange={onChange} options={OPTIONS} placeholder="event name" />);
    expect(screen.queryByText("click")).not.toBeInTheDocument();
  });

  it("navigates and selects with arrow keys + Enter", async () => {
    const onChange = vi.fn();
    render(<Combobox value="" onChange={onChange} options={OPTIONS} placeholder="event name" />);
    const input = screen.getByPlaceholderText("event name");
    fireEvent.focus(input);
    fireEvent.keyDown(input, { key: "ArrowDown" }); // highlight moves from "click" to "page_view"
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onChange).toHaveBeenCalledWith("page_view");
  });

  it("closes the dropdown on Escape", async () => {
    const { input } = setup();
    await userEvent.click(input);
    expect(screen.getByText("click")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByText("click")).not.toBeInTheDocument();
  });

  it("allows freeform typed values that don't match any option, without blocking input", async () => {
    const { input, onChange } = setup();
    await userEvent.type(input, "zzz");
    expect(onChange).toHaveBeenCalledTimes(3);
    expect(input).not.toBeDisabled();
  });
});

describe("Combobox selection-only mode", () => {
  const tenants = [{ value: "", label: "All tenants" }, ...Array.from({ length: 125 }, (_, i) => ({
    value: "tenant-" + i, label: "Company " + i,
  }))];

  it("filters by name or ID without committing until an option is selected", async () => {
    const onChange = vi.fn();
    render(<Combobox selectionOnly value="tenant-0" onChange={onChange} options={tenants} placeholder="Search tenants" />);
    const input = screen.getByPlaceholderText("Search tenants");
    await userEvent.click(input);
    await userEvent.type(input, "  COMPANY 124  ");
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByText("Company 124")).toBeInTheDocument();
    expect(screen.queryByText("Company 0")).not.toBeInTheDocument();
    await userEvent.click(screen.getByText("Company 124"));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("tenant-124");
  });

  it("renders all loaded options in a scrollable list and permits all-tenant selection", async () => {
    const onChange = vi.fn();
    render(<Combobox selectionOnly value="tenant-124" onChange={onChange} options={tenants} placeholder="Search tenants" />);
    const input = screen.getByPlaceholderText("Search tenants");
    await userEvent.click(input);
    expect(screen.getAllByRole("option")).toHaveLength(126);
    expect(screen.getByText("Company 124")).toBeInTheDocument();
    await userEvent.click(screen.getByText("All tenants"));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("");
  });

  it("preserves selection on no match, repeated input clicks and Escape", async () => {
    const onChange = vi.fn();
    render(<Combobox selectionOnly value="tenant-0" onChange={onChange} options={tenants}
      placeholder="Search tenants" emptyMessage="No results" />);
    const input = screen.getByPlaceholderText("Search tenants");
    await userEvent.click(input);
    await userEvent.type(input, "not-a-tenant");
    await userEvent.click(input);
    expect(input).toHaveValue("not-a-tenant");
    expect(screen.getByText("No results")).toBeInTheDocument();
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.keyDown(input, { key: "Escape" });
    expect(onChange).not.toHaveBeenCalled();
    expect(input).toHaveValue("Company 0");
  });

  it("commits keyboard selection and respects disabled state", async () => {
    const onChange = vi.fn();
    const { rerender } = render(<Combobox selectionOnly value="" onChange={onChange} options={tenants} placeholder="Search tenants" />);
    const input = screen.getByPlaceholderText("Search tenants");
    fireEvent.focus(input);
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("tenant-0");
    rerender(<Combobox selectionOnly disabled value="" onChange={onChange} options={tenants} placeholder="Search tenants" />);
    expect(input).toBeDisabled();
  });
});

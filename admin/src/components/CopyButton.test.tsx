import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { CopyButton } from "./DesignSystem";

it("reports clipboard rejection instead of pretending it succeeded, and does not submit its form", async () => {
  const user = userEvent.setup();
  const write = vi.spyOn(navigator.clipboard, "writeText").mockRejectedValueOnce(new Error("denied"));
  const submit = vi.fn(event => event.preventDefault());
  render(<form onSubmit={submit}><CopyButton label="Copy key" value="example"/></form>);
  await user.click(screen.getByRole("button", { name: "Copy key" }));
  expect(await screen.findByText("Could not copy values.")).toBeInTheDocument();
  expect(screen.queryByText("copied!")).not.toBeInTheDocument();
  expect(write).toHaveBeenCalledWith("example");
  expect(submit).not.toHaveBeenCalled();
  write.mockRestore();
});

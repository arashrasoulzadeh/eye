import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import Login from "./page";

const { push } = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push }) }));

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  vi.unstubAllGlobals();
  push.mockClear();
});

it("associates the key label with the password field and gives useful feedback on server failure", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 503 })));
  const user = userEvent.setup();
  render(<Login />);
  await user.type(screen.getByLabelText("Admin API key"), "example");
  await user.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not sign in. Try again.");
  expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled();
  expect(push).not.toHaveBeenCalled();
});

it("handles an unavailable network without leaving the form busy", async () => {
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
  const user = userEvent.setup();
  render(<Login />);
  await user.type(screen.getByLabelText("Admin API key"), "example");
  await user.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not sign in. Try again.");
  expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled();
});

it("reads persisted Persian before rendering the form", () => {
  window.localStorage.setItem("eye.admin.language", "fa");
  render(<Login />);
  expect(screen.getByLabelText("کلید API مدیر")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "ورود" })).toBeInTheDocument();
});

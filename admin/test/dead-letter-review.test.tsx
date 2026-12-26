import { cleanup, render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import DeadLettersPage from "@/app/(dashboard)/dead-letters/page";

const mocks = vi.hoisted(() => ({ replay: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: { operations: {
  deadLetters: async () => ({ total: 1, items: [{ ID: "d1", URL: "https://example.test/hook",
    Payload: '{"event":"purchase"}', LastError: "timeout", Attempts: 3, FailedAt: 1000 }] }),
  replayDeadLetter: mocks.replay,
} } }));
afterEach(cleanup);

it("shows destination and payload before replay and reports copy status", async () => {
  const user = userEvent.setup();
  render(<DeadLettersPage />);
  await user.click(await screen.findByRole("button", { name: "Copy payload" }));
  expect(await screen.findByText("Copied")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Replay" }));
  const dialog = screen.getByRole("dialog");
  expect(dialog).toHaveTextContent("https://example.test/hook");
  expect(dialog).toHaveTextContent("purchase");
  expect(mocks.replay).not.toHaveBeenCalled();
  await user.click(within(dialog).getByRole("button", { name: "Replay" }));
  await waitFor(() => expect(mocks.replay).toHaveBeenCalledWith("d1"));
});

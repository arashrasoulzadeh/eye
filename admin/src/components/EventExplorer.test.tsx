import { render, screen, fireEvent } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { EventExplorer } from "./EventExplorer";
import type { Event } from "@/lib/api";

it("opens an accessible event dialog and closes on Escape", () => {
  const close = vi.fn();
  const event = { EventID: "e1", EventName: "purchase", TenantID: "t1", SessionID: "s1", ClientTS: 1000, Payload: "{}", Dims: "{}" } as Event;
  render(<EventExplorer event={event} onClose={close} />);
  const dialog = screen.getByRole("dialog", { name: "purchase" });
  fireEvent.keyDown(dialog, { key: "Escape" });
  expect(close).toHaveBeenCalledOnce();
});

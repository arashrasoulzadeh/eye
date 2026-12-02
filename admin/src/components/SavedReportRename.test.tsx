import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { SavedReportRename } from "./SavedReportRename";

describe("SavedReportRename", () => {
  it("submits a trimmed name with the original tenant, ID and query", () => {
    const onRename = vi.fn();
    render(<SavedReportRename tenantId="team-1" report={{ id: "v1", name: "Original", query: '{"kind":"guided-report-v1"}' }} disabled={false} onRename={onRename} />);
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    const input = screen.getByRole("textbox", { name: "Name" });
    fireEvent.change(input, { target: { value: "   Updated   " } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onRename).toHaveBeenCalledWith("team-1", "v1", "Updated", '{"kind":"guided-report-v1"}');
  });

  it("does not submit an empty name or a disabled report", () => {
    const onRename = vi.fn();
    const report = { id: "v2", name: "Original", query: "{}" };
    const { rerender } = render(<SavedReportRename tenantId="team-1" report={report} disabled={false} onRename={onRename} />);
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: " " } });
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    rerender(<SavedReportRename tenantId="team-1" report={report} disabled onRename={onRename} />);
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(onRename).not.toHaveBeenCalled();
  });
});

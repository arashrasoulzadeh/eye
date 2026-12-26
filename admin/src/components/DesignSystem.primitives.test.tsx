import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Badge, Button, Card, CardHeader, FormField, Tabs } from "./DesignSystem";

describe("shared design primitives", () => {
  it("composes surfaces, controls and status with configurable variants", () => {
    render(<Card variant="inset"><CardHeader title="Report" />
      <Badge tone="success">Ready</Badge>
      <FormField label="Name" hint="Report name"><input /></FormField>
      <Button variant="secondary" loading>Save</Button>
    </Card>);
    expect(screen.getByRole("heading", { name: "Report" })).toBeVisible();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveAccessibleDescription("Report name");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("exposes shared keyboard tabs", () => {
    render(<Tabs label="Views" value="one" onChange={() => {}} items={[
      { value: "one", label: "One" }, { value: "two", label: "Two" },
    ]} />);
    expect(screen.getByRole("tab", { name: "One" })).toHaveAttribute("aria-selected", "true");
  });
});

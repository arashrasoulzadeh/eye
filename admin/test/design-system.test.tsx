import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { PageHeader, PageTitle, Section, Notice, EmptyState } from "@/components/DesignSystem";

afterEach(cleanup);

it("composes page headings, actions and supporting text", () => {
  render(<PageHeader title="Events" description="Inspect activity" actions={<button>Refresh</button>} />);
  expect(screen.getByRole("heading", { level: 1, name: "Events" })).toBeInTheDocument();
  expect(screen.getByText("Inspect activity")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Refresh" })).toBeInTheDocument();
});

it("provides semantic sections and distinct feedback states", () => {
  render(
    <>
      <PageTitle>Overview</PageTitle>
      <Section title="Results">
        <EmptyState title="No results" />
      </Section>
      <Notice tone="danger">Request failed</Notice>
    </>,
  );
  expect(screen.getByRole("heading", { level: 2, name: "Results" })).toBeInTheDocument();
  expect(screen.getByText("No results")).toBeInTheDocument();
  expect(screen.getByRole("alert")).toHaveTextContent("Request failed");
});

it("associates form labels and errors with their controls", async () => {
  const { FormField } = await import("@/components/DesignSystem");
  render(
    <FormField label="Name" error="Name is required">
      <input />
    </FormField>,
  );
  const input = screen.getByRole("textbox", { name: "Name" });
  expect(input).toHaveAttribute("aria-invalid", "true");
  expect(input).toHaveAccessibleDescription("Name is required");
});

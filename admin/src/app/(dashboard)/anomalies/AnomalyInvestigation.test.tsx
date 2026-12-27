import { afterEach, describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { LanguageProvider } from "@/components/LanguageContext";
import { AnomalyInvestigation } from "./AnomalyInvestigation";

const evidence = {
  latest: { bucket: 900, count: 90 },
  baseline: [{ bucket: 300, count: 10 }, { bucket: 600, count: 12 }],
  threshold: 3,
  direction: "increase",
};

describe("AnomalyInvestigation", () => {
  afterEach(() => window.localStorage.removeItem("eye.admin.language"));
  it("shows exact observed and baseline snapshots with non-causal guidance", () => {
    render(<AnomalyInvestigation count={90} evidence={evidence} />);
    expect(screen.getByText("Investigation evidence")).toBeInTheDocument();
    expect(screen.getByText("1970-01-01T00:15:00Z")).toBeInTheDocument();
    expect(screen.getByText("1970-01-01T00:05:00Z")).toBeInTheDocument();
    expect(screen.getByText("1970-01-01T00:10:00Z")).toBeInTheDocument();
    expect(screen.getByText("90")).toBeInTheDocument();
    expect(screen.getByText("12")).toBeInTheDocument();
    expect(screen.getByText("Check traffic changes and recently added or duplicated instrumentation.")).toBeInTheDocument();
    expect(screen.getByText("Suggested checks are hypotheses, not confirmed causes or confidence probabilities.")).toBeInTheDocument();
  });
  it("explains the existing flat-baseline decrease exception", () => {
    render(<AnomalyInvestigation count={0} evidence={{...evidence, latest:{bucket:900,count:0}, baseline:[{bucket:300,count:10},{bucket:600,count:10}],direction:"decrease"}} />);
    expect(screen.getByText("Flat baseline: any change is flagged by the current detector.")).toBeInTheDocument();
    expect(screen.getByText("Check SDK delivery, collector health and disabled instrumentation.")).toBeInTheDocument();
  });
  it.each([undefined, null, {...evidence, direction:"decrease"}, {...evidence, latest:{bucket:900,count:91}}, {...evidence,baseline:[evidence.baseline[1],evidence.baseline[0]]}])("does not display inconsistent or unavailable evidence", value => {
    render(<AnomalyInvestigation count={90} evidence={value} />);
    expect(screen.getByText("Investigation evidence unavailable.")).toBeInTheDocument();
    expect(screen.queryByText("Investigation evidence")).not.toBeInTheDocument();
  });
  it("supports Persian investigation labels", () => {
    window.localStorage.setItem("eye.admin.language", "fa");
    render(<LanguageProvider><AnomalyInvestigation count={90} evidence={evidence} /></LanguageProvider>);
    expect(screen.getByText("شواهد بررسی")).toBeInTheDocument();
    expect(screen.getByText("تغییرات ترافیک و ابزارگذاری تازه یا تکراری را بررسی کنید.")).toBeInTheDocument();
  });
});

it("links evidence to the matching tenant and event over the snapshot interval", () => {
  render(<AnomalyInvestigation count={90} evidence={evidence} tenant="tenant a" event="checkout / paid" />);
  const link = screen.getByRole("link", { name: "Browse matching events", hidden: true });
  const url = new URL(link.getAttribute("href")!, "https://example.test");
  expect(url.pathname).toBe("/events");
  expect(Object.fromEntries(url.searchParams)).toEqual({
    tenant_id: "tenant a", event_name: "checkout / paid", from_ts: "300000", to_ts: "900000",
  });
});

it("links contemporaneous peers within the selected tenant", () => {
  render(<AnomalyInvestigation count={90} tenant="a" event="click" evidence={{
    ...evidence, peers: [{ event_name: "checkout", z_score: 4, direction: "increase" }],
  }} />);
  const link = screen.getByRole("link", { name: "checkout", hidden: true });
  const url = new URL(link.getAttribute("href")!, "https://example.test");
  expect(url.searchParams.get("tenant_id")).toBe("a");
  expect(url.searchParams.get("event_name")).toBe("checkout");
});

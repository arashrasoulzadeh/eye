import { describe, it, expect, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { DataTable, Column } from "./DataTable";
import { LanguageProvider } from "./LanguageContext";
import { useState } from "react";

type Row = { id: string; name: string; count: number };

const columns: Column<Row>[] = [
  { key: "name", header: "Name", render: (r) => r.name, sortValue: (r) => r.name },
  { key: "count", header: "Count", render: (r) => String(r.count), sortValue: (r) => r.count },
];

function rows(n: number): Row[] {
  return Array.from({ length: n }, (_, i) => ({ id: `r${i}`, name: `name-${i}`, count: n - i }));
}

describe("DataTable", () => {
  it("shows the empty message when there are no rows", () => {
    render(<DataTable columns={columns} rows={[]} rowKey={(r) => r.id} emptyMessage="Nothing here." />);
    expect(screen.getByText("Nothing here.")).toBeInTheDocument();
  });

  it("renders one row per item with the configured columns", () => {
    render(<DataTable columns={columns} rows={rows(3)} rowKey={(r) => r.id} />);
    expect(screen.getAllByRole("row")).toHaveLength(4); // header + 3 rows
    expect(screen.getByText("name-0")).toBeInTheDocument();
  });

  it("sorts ascending then descending when a sortable header is clicked", async () => {
    render(<DataTable columns={columns} rows={rows(3)} rowKey={(r) => r.id} pageSize={10} />);
    const header = screen.getByText("Name");

    await userEvent.click(header);
    let dataRows = screen.getAllByRole("row").slice(1);
    expect(within(dataRows[0]).getByText("name-0")).toBeInTheDocument();

    await userEvent.click(header);
    dataRows = screen.getAllByRole("row").slice(1);
    expect(within(dataRows[0]).getByText("name-2")).toBeInTheDocument();
  });

  it("paginates and navigates with Prev/Next", async () => {
    render(<DataTable columns={columns} rows={rows(25)} rowKey={(r) => r.id} pageSize={10} />);
    expect(screen.getByText(/Page 1 of 3/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Prev" })).toBeDisabled();

    await userEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(screen.getByText(/Page 2 of 3/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Prev" })).not.toBeDisabled();

    await userEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(screen.getByText(/Page 3 of 3/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
  });

  it("notifies the API when server-side pagination changes page", async () => {
    const onQueryChange = vi.fn();
    render(<DataTable columns={columns} rows={rows(10)} rowKey={(r) => r.id} pageSize={10} serverSide totalRows={25} onQueryChange={onQueryChange} />);

    await userEvent.click(screen.getByRole("button", { name: "Next" }));

    expect(onQueryChange).toHaveBeenCalledWith(expect.objectContaining({ page: 1 }));
  });

  it("uses the server-reported total for server-side page counts", () => {
    render(<DataTable columns={columns} rows={rows(10)} rowKey={(r) => r.id} pageSize={10} serverSide totalRows={25} />);
    expect(screen.getByText(/Page 1 of 3/)).toBeInTheDocument();
  });

  it("filters across all row fields", async () => {
    render(<DataTable columns={columns} rows={rows(3)} rowKey={(r) => r.id} />);
    await userEvent.type(screen.getByRole("textbox", { name: "Filter table" }), "r1");
    expect(screen.getByText("name-1")).toBeInTheDocument();
    expect(screen.queryByText("name-0")).not.toBeInTheDocument();
  });

  it("starts with the configured latest-first sort", () => {
    render(<DataTable columns={columns} rows={rows(3)} rowKey={(r) => r.id} defaultSortKey="count" />);
    const dataRows = screen.getAllByRole("row").slice(1);
    expect(within(dataRows[0]).getByText("name-0")).toBeInTheDocument();
  });

  it("opens row details from the actions column", async () => {
    render(<DataTable columns={columns} rows={rows(1)} rowKey={(r) => r.id} />);
    await userEvent.click(screen.getByRole("button", { name: "Inspect row r0" }));
    expect(screen.getByRole("dialog", { name: "Row details" })).toBeInTheDocument();
    expect(screen.getByText(/"name": "name-0"/)).toBeInTheDocument();
  });
});

describe("recoverable empty table filters", () => {
  it("keeps the focused server-side filter editable after a zero-row response", async () => {
    const query = vi.fn();
    function Fixture() {
      const [items,setItems] = useState(rows(3));
      return <DataTable columns={columns} rows={items} rowKey={r=>r.id} serverSide totalRows={items.length}
        onQueryChange={next=>{query(next);setItems(next.filter ? [] : rows(3));}} />;
    }
    const user = userEvent.setup();
    render(<Fixture />);
    const filter = screen.getByRole("textbox",{name:"Filter table"});
    await user.type(filter,"nothing");
    expect(filter).toHaveValue("nothing");
    expect(filter).toHaveFocus();
    expect(screen.getByText("No matching rows.")).toBeInTheDocument();
    await user.clear(filter);
    expect(query).toHaveBeenLastCalledWith(expect.objectContaining({filter:"",page:0}));
    expect(screen.getByText("name-0")).toBeInTheDocument();
  });

  it("keeps the filter available while a server response is loading", async () => {
    const {rerender} = render(<DataTable columns={columns} rows={rows(3)} rowKey={r=>r.id} serverSide totalRows={3}/>);
    const filter = screen.getByRole("textbox",{name:"Filter table"});
    await userEvent.type(filter,"missing");
    rerender(<DataTable columns={columns} rows={[]} rowKey={r=>r.id} serverSide totalRows={0} loading/>);
    expect(screen.getByRole("textbox",{name:"Filter table"})).toBe(filter);
    expect(filter).toHaveValue("missing");
    expect(screen.queryByText("No matching rows.")).not.toBeInTheDocument();
    expect(screen.getByRole("status",{name:"Loading table"})).toBeInTheDocument();
  });

  it("announces empty local results and restores rows when the filter is cleared", async () => {
    const user=userEvent.setup();
    render(<DataTable columns={columns} rows={rows(3)} rowKey={r=>r.id}/>);
    const filter=screen.getByRole("textbox",{name:"Filter table"});
    await user.type(filter,"missing");
    expect(screen.getByRole("status")).toHaveTextContent("No matching rows.");
    await user.clear(filter);
    expect(screen.getByText("name-0")).toBeInTheDocument();
  });

  it("localizes filter controls and empty feedback on first Persian render", () => {
    window.localStorage.setItem("eye.admin.language","fa");
    try {
      render(<LanguageProvider><DataTable columns={columns} rows={[]} rowKey={r=>r.id}/></LanguageProvider>);
      expect(screen.getByRole("textbox",{name:"فیلتر جدول"})).toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent("هنوز داده‌ای وجود ندارد.");
    } finally {window.localStorage.removeItem("eye.admin.language");}
  });
});

describe("row detail accessibility", () => {
  it("dismisses row details with Escape and returns keyboard focus", async () => {
    const user = userEvent.setup();
    render(<DataTable columns={columns} rows={rows(1)} rowKey={r=>r.id}/>);
    const trigger = screen.getByRole("button", { name: "Inspect row r0" });
    await user.click(trigger);
    expect(screen.getByRole("button", { name: "Close row details" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it("does not claim clipboard success when writing fails", async () => {
    const user = userEvent.setup();
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValueOnce(new Error("denied"));
    render(<DataTable columns={columns} rows={rows(1)} rowKey={r=>r.id}/>);
    await user.click(screen.getByRole("button", { name: "Inspect row r0" }));
    await user.click(screen.getByRole("button", { name: "Copy values" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not copy values.");
    expect(screen.queryByText("Copied")).not.toBeInTheDocument();
    vi.restoreAllMocks();
  });
});

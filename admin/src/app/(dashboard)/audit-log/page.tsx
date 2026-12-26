"use client";
import { PageHeader, Section } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { useTimeRange } from "@/components/TimeRangeContext";
import { api } from "@/lib/api";
import { translate, useLanguage } from "@/components/LanguageContext";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
type Audit = {
  ID: string;
  Action: string;
  Resource: string;
  ActorKey: string;
  StatusCode: number;
  BodySnippet: string;
  CreatedAt: number;
};
export default function AuditLogPage() {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [items, setItems] = useState<Audit[]>([]),
    [total, setTotal] = useState(0),
    [loading, setLoading] = useState(false),
    [error, setError] = useState("");
  const { from, to } = useTimeRange();
  const load = useCallback(
    async (query?: TableQuery) => {
      if (!to) return;
      setLoading(true);
      setError("");
      try {
        const page = await api.operations.auditLogPage({
          from_ts: from,
          to_ts: to,
          filter: query?.filter,
          sort: query?.sortKey ?? "created",
          dir: query?.sortDir,
          limit: 10,
          offset: (query?.page ?? 0) * 10,
        });
        setItems(page.items as Audit[]);
        setTotal(page.total);
      } catch (e) {
        setError(e instanceof Error ? e.message : "Failed to load audit log");
      } finally {
        setLoading(false);
      }
    },
    [from, to],
  );
  useEffect(() => {
    void load();
  }, [load]);
  const columns: Column<Audit>[] = [
    { key: "actor", header: "Actor", render: row => row.ActorKey || "—", sortValue: row => row.ActorKey || "" },
    {
      key: "action",
      header: "Action",
      render: (row) => <span className="font-medium">{row.Action}</span>,
      sortValue: (row) => row.Action,
    },
    {
      key: "resource",
      header: "Resource",
      render: (row) => <span className="break-all">{row.Resource}</span>,
      sortValue: (row) => row.Resource,
    },
    { key: "status", header: "Status", render: (row) => row.StatusCode, sortValue: (row) => row.StatusCode },
    { key: "evidence", header: "Evidence", render: row => row.BodySnippet ?
      <details><summary className="cursor-pointer text-accent">{t("View evidence")}</summary>
        <pre className="max-w-sm whitespace-pre-wrap break-all text-xs">{row.BodySnippet}</pre>
      </details> : "—" },
    {
      key: "created",
      header: "Created",
      render: (row) => new Date(row.CreatedAt * 1000).toLocaleString(language),
      sortValue: (row) => row.CreatedAt,
    },
  ];
  return (
    <div>
      <PageHeader
        title={<>Audit Log</>}
        description={
          <>Review administrative actions newest first. Filtering, sorting, and pagination are API-backed.</>
        }
      />
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <Section title={`Audit entries (${total})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={items}
          rowKey={(row) => row.ID}
          emptyMessage="No audit entries yet."
          loading={loading}
          serverSide
          totalRows={total}
          defaultSortKey="created"
          onQueryChange={(query) => void load(query)}
        />
      </Section>
    </div>
  );
}

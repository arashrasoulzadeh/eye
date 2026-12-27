"use client";
import { useConfirm } from "@/components/useConfirm";
import { Section, ControlInput, PageHeader, Button, Combobox } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api, Tenant, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { validateAggregationDraft } from "@/lib/aggregation-draft";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTenant } from "@/components/TenantContext";
type Aggregation = {
  ID: string;
  TenantID: string;
  Name: string;
  Rule: string;
  OutputEvent: string;
  Threshold: number;
  Window: string;
};
export default function AggregationsPage() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [draftError, setDraftError] = useState("");
  const [notice, setNotice] = useState("");
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState(""),
    [items, setItems] = useState<Aggregation[]>([]),
    [total, setTotal] = useState(0),
    [name, setName] = useState(""),
    [rule, setRule] = useState("{}"),
    [output, setOutput] = useState("aggregated_event"),
    [threshold, setThreshold] = useState(1),
    [windowSize, setWindowSize] = useState("1h"),
    [editing, setEditing] = useState<string | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [saving, setSaving] = useState(false),
    [busy, setBusy] = useState("");
  const load = useCallback(
    async (query?: TableQuery) => {
      if (!tenant) return;
      setLoading(true);
      setError("");
      try {
        const page = await api.operations.aggregationsPage(tenant, {
          filter: query?.filter,
          dir: query?.sortDir,
          limit: 10,
          offset: (query?.page ?? 0) * 10,
        });
        setItems(page.items as Aggregation[]);
        setTotal(page.total);
      } catch (e) {
        setError(e instanceof ApiError ? e.message : "Failed to load aggregations");
      } finally {
        setLoading(false);
      }
    },
    [tenant],
  );
  useEffect(() => {
    api.tenants
      .list()
      .then((x) => {
        setTenants(x);
        if (x[0]) setTenant(x[0].ID);
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    if (globalTenant && globalTenant !== tenant) setTenant(globalTenant);
  }, [globalTenant, tenant]);
  useEffect(() => {
    void load();
  }, [load]);
  function reset() {
    setEditing(null);
    setDraftError("");
    setName("");
    setRule("{}");
    setOutput("aggregated_event");
    setThreshold(1);
    setWindowSize("1h");
  }
  async function save() {
    const validation = validateAggregationDraft(rule, windowSize);
    if (validation) { setDraftError(validation); return; }
    setDraftError("");
    setSaving(true);
    setError("");
    try {
      const body = {
        tenant_id: tenant,
        name: name.trim(),
        rule: rule.trim(),
        output_event: output.trim(),
        threshold,
        window: windowSize.trim(),
      };
      if (editing) await api.operations.updateAggregation(editing, body);
      else await api.operations.createAggregation(body);
      reset();
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to save aggregation");
    } finally {
      setSaving(false);
    }
  }
  async function remove(id: string) {
    if (!await confirm({ title: "Delete this aggregation?", confirmLabel: "Delete", danger: true })) return;
    setBusy(id);
    try {
      await api.operations.deleteAggregation(id);
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to delete aggregation");
    } finally {
      setBusy("");
    }
  }
  async function refreshMaterialized() {
    setBusy("refresh");
    setError("");
    try {
      await api.operations.refreshAggregations(tenant);
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to refresh materialized aggregations");
    } finally {
      setBusy("");
    }
  }
  async function backfill(item: Aggregation) {
    setNotice("");
    const id = item.ID;
    if (!await confirm({ title: "Backfill this aggregation?", description: item.Name + " · " + item.OutputEvent + " · " + item.Window + " · " + item.Threshold + " · " + t("This may emit many derived events."), confirmLabel: "Backfill" })) return;
    setBusy(id);
    setError("");
    try {
      const result = await api.operations.backfillAggregation(id);
      setNotice(item.Name + " · " + String(result.emitted ?? 0));
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to backfill aggregation");
    } finally {
      setBusy("");
    }
  }
  const columns: Column<Aggregation>[] = [
    {
      key: "name",
      header: "Name",
      render: (item) => <span className="font-medium">{item.Name}</span>,
      sortValue: (item) => item.Name,
    },
    {
      key: "output",
      header: "Output event",
      render: (item) => item.OutputEvent,
      sortValue: (item) => item.OutputEvent,
    },
    {
      key: "threshold",
      header: "Threshold",
      render: (item) => item.Threshold,
      sortValue: (item) => item.Threshold,
    },
    { key: "window", header: "Window", render: (item) => item.Window, sortValue: (item) => item.Window },
    {
      key: "actions",
      header: "Actions",
      render: (item) => (
        <div className="flex justify-end gap-2">
          <Button
            variant="secondary"
            onClick={() => {
              setEditing(item.ID);
              setName(item.Name);
              setRule(item.Rule);
              setOutput(item.OutputEvent);
              setThreshold(item.Threshold);
              setWindowSize(item.Window);
            }}
          >
            Edit
          </Button>
          <Button variant="secondary" onClick={() => void backfill(item)} loading={busy === item.ID}>
            Backfill
          </Button>
          <Button variant="danger" onClick={() => void remove(item.ID)} loading={busy === item.ID}>
            Delete
          </Button>
        </div>
      ),
    },
  ];
  return (
    <div>
      <div className="flex flex-wrap items-end justify-between gap-4">
        {confirmation}
        <PageHeader
          title={<>Aggregations</>}
          description={
            <>
              Rules create materialized event counts. Edit carefully: backfills can emit many derived events.
            </>
          }
        />
        <div className="flex gap-2">
          <Combobox
            value={tenant}
            onChange={setTenant}
            options={tenants.map((t) => ({ value: t.ID, label: t.Name }))}
            placeholder="Select tenant"
          />
          <Button variant="secondary" onClick={() => void load()} loading={loading}>
            Refresh
          </Button>
          <Button
            variant="secondary"
            onClick={() => void refreshMaterialized()}
            loading={busy === "refresh"}
            disabled={!tenant}
          >
            Refresh materialized
          </Button>
        </div>
      </div>
      {notice && <p role="status" className="mt-4 text-sm text-fg-muted">{t("Backfill completed")}: {notice}</p>}
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <Section title={editing ? "Edit aggregation" : "Create aggregation"} className="mt-6">
        <div className="grid gap-3 p-5 md:grid-cols-3">
          <ControlInput
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="hourly_clicks"
            className="rounded border border-border bg-surface px-3 py-2"
          />
          <ControlInput
            value={output}
            onChange={(e) => setOutput(e.target.value)}
            placeholder="aggregated_clicks"
            className="rounded border border-border bg-surface px-3 py-2"
          />
          <ControlInput
            value={windowSize}
            onChange={(e) => { setWindowSize(e.target.value); setDraftError(""); }}
            placeholder="1h"
            className="rounded border border-border bg-surface px-3 py-2"
          />
          <ControlInput
            value={rule}
            onChange={(e) => { setRule(e.target.value); setDraftError(""); }}
            placeholder='{"event_name":"click"}'
            className="rounded border border-border bg-surface px-3 py-2 md:col-span-2"
          />
          <ControlInput
            type="number"
            min="1"
            value={threshold}
            onChange={(e) => setThreshold(Number(e.target.value) || 1)}
            className="rounded border border-border bg-surface px-3 py-2"
          />
          {draftError && <p role="alert" className="text-sm text-danger md:col-span-3">{t(draftError)}</p>}
          <div className="flex gap-2">
            <Button
              onClick={() => void save()}
              loading={saving}
              disabled={!tenant || !name.trim() || !output.trim()}
            >
              {editing ? "Save changes" : "Create"}
            </Button>
            {editing && (
              <Button variant="secondary" onClick={reset}>
                Cancel
              </Button>
            )}
          </div>
        </div>
      </Section>
      <Section title={`Aggregations (${total})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={items}
          rowKey={(item) => item.ID}
          emptyMessage="No aggregations for this tenant yet."
          loading={loading}
          serverSide
          totalRows={total}
          defaultSortKey="name"
          onQueryChange={(query) => void load(query)}
        />
      </Section>
    </div>
  );
}

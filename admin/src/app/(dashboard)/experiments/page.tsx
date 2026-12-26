"use client";
import { useConfirm } from "@/components/useConfirm";
import { Section, ControlInput, PageHeader, Button, Combobox, Dialog, FormField } from "@/components/DesignSystem";
import { translate, useLanguage } from "@/components/LanguageContext";

import { useCallback, useEffect, useState } from "react";
import { api, Tenant, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { useTenant } from "@/components/TenantContext";

type Experiment = {
  ID: string;
  TenantID: string;
  Name: string;
  Variants: string;
  Traffic: number;
  Enabled: boolean;
  CreatedAt: number;
};
export default function ExperimentsPage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { confirm, confirmation } = useConfirm();
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState(""),
    [items, setItems] = useState<Experiment[]>([]),
    [total, setTotal] = useState(0),
    [name, setName] = useState(""),
    [variants, setVariants] = useState("control,variant"),
    [traffic, setTraffic] = useState(100),
    [editing, setEditing] = useState<string | null>(null),
    [assignItem, setAssignItem] = useState<Experiment | null>(null),
    [editorOpen, setEditorOpen] = useState(false),
    [enabled, setEnabled] = useState(true),
    [sessionId, setSessionId] = useState(""),
    [result, setResult] = useState(""),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [saving, setSaving] = useState(false),
    [assigning, setAssigning] = useState(false);
  const load = useCallback(
    async (query: TableQuery = { filter: "", sortKey: "created", sortDir: "desc", page: 0 }) => {
      if (!tenant) return;
      setLoading(true);
      setError("");
      try {
        const page = await api.operations.experimentsPage(tenant, {
          filter: query.filter,
          dir: query.sortDir,
          limit: 10,
          offset: query.page * 10,
        });
        setItems(page.items as Experiment[]);
        setTotal(page.total);
      } catch (e) {
        setError(e instanceof ApiError ? e.message : "Failed to load experiments");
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
    setEditorOpen(false);
    setEnabled(true);
    setEditing(null);
    setName("");
    setVariants("control,variant");
    setTraffic(100);
  }
  async function save() {
    setSaving(true);
    setError("");
    try {
      const body = {
        name: name.trim(),
        variants: variants.trim(),
        traffic,
        enabled,
        tenant_id: tenant,
      };
      if (editing) await api.operations.updateExperiment(editing, body);
      else await api.operations.createExperiment(body);
      reset();
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to save experiment");
    } finally {
      setSaving(false);
    }
  }
  async function remove(id: string) {
    if (!await confirm({ title: "Delete this experiment and its configuration?", confirmLabel: "Delete", danger: true })) return;
    try {
      await api.operations.deleteExperiment(id);
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to delete experiment");
    }
  }
  async function assign() {
    if (!assignItem) return;
    setAssigning(true);
    setError("");
    try {
      setResult(
        JSON.stringify(await api.operations.assignExperiment(assignItem.ID, sessionId.trim()), null, 2),
      );
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to assign experiment");
    } finally {
      setAssigning(false);
    }
  }
  const columns: Column<Experiment>[] = [
    {
      key: "name",
      header: "Name",
      render: (item) => <span className="font-medium text-fg">{item.Name}</span>,
      sortValue: (item) => item.Name,
    },
    {
      key: "variants",
      header: "Variants",
      render: (item) => <span className="text-xs text-fg-muted">{item.Variants}</span>,
    },
    {
      key: "traffic",
      header: "Traffic",
      render: (item) => `${item.Traffic}%`,
      sortValue: (item) => item.Traffic,
    },
    {
      key: "status",
      header: "Status",
      render: (item) => (item.Enabled ? "enabled" : "stopped"),
      sortValue: (item) => (item.Enabled ? 1 : 0),
    },
    {
      key: "actions",
      header: "Actions",
      render: (item) => (
        <div className="flex gap-2">
          <Button
            variant="secondary"
            onClick={() => {
              setEditing(item.ID);
              setEditorOpen(true);
              setEnabled(item.Enabled);
              setName(item.Name);
              setVariants(item.Variants);
              setTraffic(item.Traffic);
            }}
          >
            Edit
          </Button>
          <Button variant="secondary" onClick={() => {
            setAssignItem(item);
            setSessionId("");
            setResult("");
            setError("");
          }}>{t("Assign session")}</Button>
          <Button variant="danger" onClick={() => void remove(item.ID)}>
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
          title={<>Experiments</>}
          description={
            <>
              Create and manage sticky traffic experiments. Variants are comma-separated names; traffic is the
              inclusion percentage.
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
          <Button onClick={() => { reset(); setError(""); setEditorOpen(true); }}>{t("Create experiment")}</Button>
        </div>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      {editorOpen && <Dialog title={t(editing ? "Edit experiment" : "Create experiment")} onClose={reset} dismissOnBackdrop={!saving}>
        <div className="grid gap-3">
          {error && <p role="alert" className="text-sm text-danger">{error}</p>}
          <FormField label={t("Experiment name")}>
          <ControlInput
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t("Experiment name")}
            className="rounded border border-border bg-surface px-3 py-2"
          />
          </FormField>
          <FormField label={t("Variants")}>
          <ControlInput
            value={variants}
            onChange={(e) => setVariants(e.target.value)}
            placeholder="control,variant"
            className="rounded border border-border bg-surface px-3 py-2"
          />
          </FormField>
          <FormField label={t("Traffic")}>
          <ControlInput
            type="number"
            min="1"
            max="100"
            value={traffic}
            onChange={(e) => setTraffic(Math.min(100, Math.max(1, Number(e.target.value) || 1)))}
            className="rounded border border-border bg-surface px-3 py-2"
          />
          </FormField>
          {editing && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} />{t("Enabled")}</label>}
          <Button
            onClick={() => void save()}
            loading={saving}
            disabled={!tenant || !name.trim() || !variants.trim()}
          >
            {t(editing ? "Save changes" : "Create")}
          </Button>
          {(
            <Button variant="secondary" onClick={reset}>
              {t("Cancel")}
            </Button>
          )}
        </div>
      </Dialog>}
      <Section title={`Experiments (${items.length})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={items}
          rowKey={(item) => item.ID}
          emptyMessage="No experiments for this tenant yet."
          loading={loading}
          serverSide
          totalRows={total}
          defaultSortKey="created"
          onQueryChange={(query) => void load(query)}
        />
      </Section>
      {assignItem && <Dialog title={t("Assign session variant")} onClose={() => setAssignItem(null)} dismissOnBackdrop={!assigning}>
        <p className="text-sm font-medium">{assignItem.Name}</p>
        {error && <p role="alert" className="text-sm text-danger">{error}</p>}
        <div className="flex flex-wrap gap-3 p-5">
          <ControlInput
            value={sessionId}
            onChange={(e) => setSessionId(e.target.value)}
            placeholder={t("Session ID")}
            className="rounded border border-border bg-surface px-3 py-2"
          />
          <Button
            onClick={() => void assign()}
            loading={assigning}
            disabled={!sessionId.trim()}
          >
            {t("Assign variant")}
          </Button>
        </div>
        {result && <pre className="border-t border-border p-5 text-sm text-fg-muted">{result}</pre>}
      </Dialog>}
    </div>
  );
}

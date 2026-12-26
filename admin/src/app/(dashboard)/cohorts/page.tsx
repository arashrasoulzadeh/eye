"use client";
import { useConfirm } from "@/components/useConfirm";
import { PageHeader, Section } from "@/components/DesignSystem";

import { useRequestGate } from "@/lib/request-gate";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, Cohort, Tenant, ApiError } from "@/lib/api";

import { Button } from "@/components/Button";
import { Input, Label, Select } from "@/components/Input";
import { Combobox, ComboOption } from "@/components/Combobox";
import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { Badge } from "@/components/Badge";
import { useToast } from "@/components/Toast";
import { useTenant } from "@/components/TenantContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { AdvancedCohortPreview } from "@/components/AdvancedCohortPreview";

export default function CohortsPage() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState("");
  const activeTenant = useRef(tenantId);
  useLayoutEffect(() => {
    activeTenant.current = tenantId;
  }, [tenantId]);
  const requestId = useRequestGate();
  useEffect(() => {
    if (globalTenant && globalTenant !== tenantId) setTenantId(globalTenant);
  }, [globalTenant, tenantId]);
  const [cohorts, setCohorts] = useState<Cohort[]>([]);
  const [resultTenant, setResultTenant] = useState("");
  const [totalCohorts, setTotalCohorts] = useState(0);
  const [deleting, setDeleting] = useState<string | null>(null);
  const [eventNameOptions, setEventNameOptions] = useState<ComboOption[]>([]);

  const [name, setName] = useState("");
  const [eventName, setEventName] = useState("");
  const [minCount, setMinCount] = useState(1);
  const [creating, setCreating] = useState(false);
  const [loading, setLoading] = useState(true);
  const [memberCounts, setMemberCounts] = useState<Record<string, number>>({});
  const [materializing, setMaterializing] = useState<string | null>(null);
  const { push } = useToast();

  useEffect(() => {
    api.tenants
      .list()
      .then((ts) => {
        setTenants(ts);
        if (ts[0]) setTenantId(ts[0].ID);
      })
      .catch((e) => push("error", e instanceof ApiError ? e.message : "Failed to load tenants"));
  }, [push]);

  useEffect(() => {
    if (!tenantId) return;
    api.events
      .list({ tenant_id: tenantId, limit: 100, sort: "desc" })
      .then((events) => {
        const items = Array.isArray(events) ? events : [];
        setEventNameOptions([...new Set(items.map((event) => event.EventName))].map((value) => ({ value })));
      })
      .catch((e) => push("error", e instanceof ApiError ? e.message : "Failed to load event names"));
  }, [push, tenantId, requestId]);

  const refresh = useCallback(
    async (query: TableQuery = { filter: "", sortKey: "created", sortDir: "desc", page: 0 }) => {
      if (!tenantId || activeTenant.current !== tenantId) return;
      const id = requestId.begin();
      setLoading(true);
      try {
        const page = await api.cohorts.listPage(tenantId, {
          filter: query.filter,
          dir: query.sortDir,
          limit: 10,
          offset: query.page * 10,
        });
        if (!requestId.isCurrent(id) || activeTenant.current !== tenantId) return;
        if (page.items.some((item) => item.TenantID !== tenantId)) throw Error("cohort scope mismatch");
        setCohorts(page.items);
        setTotalCohorts(page.total);
        setResultTenant(tenantId);
      } catch (e) {
        if (requestId.isCurrent(id) && activeTenant.current === tenantId)
          push("error", e instanceof ApiError ? e.message : "Failed to load cohorts");
      } finally {
        if (requestId.isCurrent(id) && activeTenant.current === tenantId) setLoading(false);
      }
    },
    [push, tenantId, requestId],
  );

  useEffect(() => {
    void refresh();
    return () => {
      requestId.invalidate();
    };
  }, [refresh, requestId]);

  async function create() {
    if (!name.trim() || !eventName.trim() || !tenantId) return;
    setCreating(true);
    try {
      await api.cohorts.create(tenantId, name.trim(), eventName.trim(), minCount);
      setName("");
      setEventName("");
      setMinCount(1);
      push("success", `Cohort "${name.trim()}" created`);
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to create cohort");
    } finally {
      setCreating(false);
    }
  }

  async function materialize(c: Cohort) {
    if (c.TenantID !== activeTenant.current) return;
    setMaterializing(c.ID);
    try {
      const { members } = await api.cohorts.materialize(c.ID, c.TenantID);
      setMemberCounts((prev) => ({ ...prev, [c.ID]: members }));
      push("success", `"${c.Name}" now has ${members} member${members === 1 ? "" : "s"}`);
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to materialize cohort");
    } finally {
      setMaterializing(null);
    }
  }
  async function remove(c: Cohort) {
    if (c.TenantID !== activeTenant.current) return;
    if (!await confirm({ title: "Delete cohort?", description: c.Name, confirmLabel: "Delete", danger: true })) return;
    setDeleting(c.ID);
    try {
      await api.cohorts.remove(c.ID, c.TenantID);
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to delete cohort");
    } finally {
      setDeleting(null);
    }
  }

  const columns: Column<Cohort>[] = [
    {
      key: "name",
      header: "Name",
      render: (c) => <span className="font-medium text-fg">{c.Name}</span>,
      sortValue: (c) => c.Name,
    },
    {
      key: "rule",
      header: "Rule",
      render: (c) => (
        <span className="text-fg-muted">
          {c.RuleJSON ? (
            t("Advanced fixed-window rule")
          ) : (
            <>
              {c.EventName} &ge; {c.MinCount}&times;
            </>
          )}
        </span>
      ),
    },
    {
      key: "members",
      header: "Members",
      render: (c) =>
        c.ID in memberCounts ? (
          <Badge tone="accent">{memberCounts[c.ID]}</Badge>
        ) : (
          <span className="text-fg-muted">not materialized</span>
        ),
    },
    {
      key: "actions",
      header: "",
      render: (c) => (
        <div className="flex justify-end">
          <Button variant="secondary" onClick={() => materialize(c)} loading={materializing === c.ID}>
            Materialize
          </Button>
          <Button variant="danger" onClick={() => void remove(c)} loading={deleting === c.ID}>
            Delete
          </Button>
        </div>
      ),
    },
  ];

  return (
    <div>
      {confirmation}
      <PageHeader
        title={<>Cohorts</>}
        description={
          <>
            Rule-based segments: sessions with at least N occurrences of an event. Materialization is
            on-demand (run it below), not a live stream — matching the backend&apos;s honest recompute job
            (see phases.md Phase 6).
          </>
        }
      />
      <details className="eye-page-guide">
        <summary className="cursor-pointer font-medium text-fg">Cohort help</summary>
        <p className="mt-2 text-fg-muted">
          Creating a cohort stores its rule. Use Materialize to recompute matching sessions; membership is a
          snapshot, not a live subscription.
        </p>
      </details>

      <Section title="New cohort" className="mt-6">
        <div className="flex flex-wrap items-end gap-3 p-5">
          <div className="min-w-[160px]">
            <Label>Tenant</Label>
            <Select searchable value={tenantId} onChange={(e) => setTenantId(e.target.value)}>
              {tenants.length === 0 && <option value="">Create a tenant first</option>}
              {tenants.map((t) => (
                <option key={t.ID} value={t.ID}>
                  {t.Name}
                </option>
              ))}
            </Select>
          </div>
          <div className="min-w-[180px]">
            <Label>Name</Label>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="power_users" />
          </div>
          <div className="min-w-[180px]">
            <Label>Event name</Label>
            <Combobox
              value={eventName}
              onChange={setEventName}
              options={eventNameOptions}
              placeholder="purchase"
            />
          </div>
          <div className="w-28">
            <Label>Min count</Label>
            <Input
              type="number"
              min={1}
              value={minCount}
              onChange={(e) => setMinCount(Math.max(1, Number(e.target.value) || 1))}
            />
          </div>
          <Button
            onClick={create}
            loading={creating}
            disabled={!name.trim() || !eventName.trim() || !tenantId}
          >
            Create cohort
          </Button>
        </div>
      </Section>

      <AdvancedCohortPreview tenantId={tenantId} onSaved={() => void refresh()} />

      <Section title={`Cohorts (${resultTenant === tenantId ? cohorts.length : 0})`} className="mt-6">
        <DataTable
          key={tenantId}
          columns={columns}
          rows={resultTenant === tenantId ? cohorts : []}
          rowKey={(c) => c.ID}
          emptyMessage="No cohorts yet for this tenant."
          loading={loading}
          serverSide
          onQueryChange={(query) => void refresh(query)}
          totalRows={resultTenant === tenantId ? totalCohorts : 0}
        />
      </Section>
    </div>
  );
}

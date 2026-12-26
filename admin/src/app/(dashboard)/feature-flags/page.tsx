"use client";
import { ActionDialog } from "@/components/ActionDialog";
import { useConfirm } from "@/components/useConfirm";
import { Section, ControlInput, PageHeader, Button, Combobox } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api, Tenant, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { useTenant } from "@/components/TenantContext";

type Flag = { TenantID: string; Key: string; Enabled: boolean; CreatedAt?: number; UpdatedAt?: number };

export default function FeatureFlagsPage() {
  const [createOpen, setCreateOpen] = useState(false);
  const { confirm, confirmation } = useConfirm();
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState(""),
    [flags, setFlags] = useState<Flag[]>([]),
    [total, setTotal] = useState(0),
    [key, setKey] = useState("");
  const [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(""),
    [error, setError] = useState("");
  const load = useCallback(
    async (query: TableQuery = { filter: "", sortKey: "updated", sortDir: "desc", page: 0 }) => {
      if (!tenant) return;
      setLoading(true);
      setError("");
      try {
        const page = await api.operations.flagsPage(tenant, {
          filter: query.filter,
          dir: query.sortDir,
          limit: 10,
          offset: query.page * 10,
        });
        setFlags(page.items as Flag[]);
        setTotal(page.total);
      } catch (e) {
        setError(e instanceof ApiError ? e.message : "Failed to load flags");
      } finally {
        setLoading(false);
      }
    },
    [tenant],
  );
  useEffect(() => {
    api.tenants
      .list()
      .then((items) => {
        setTenants(items);
        if (items[0]) setTenant(items[0].ID);
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    if (globalTenant && globalTenant !== tenant) setTenant(globalTenant);
  }, [globalTenant, tenant]);
  useEffect(() => {
    void load();
  }, [load]);
  async function save(flagKey: string, enabled: boolean) {
    if (!tenant || !flagKey.trim()) return false;
    setBusy(flagKey);
    setError("");
    try {
      await api.operations.setFlag(tenant, flagKey.trim(), enabled);
      await load();
      return true;
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to save flag");
      return false;
    } finally {
      setBusy("");
    }
  }
  async function create() {
    const flagKey = key.trim();
    if (!flagKey) return;
    if (await save(flagKey, true)) {
      setKey("");
      setCreateOpen(false);
    }
  }
  async function toggle(flag: Flag) {
    if (!await confirm({
      title: flag.Enabled ? "Disable feature flag?" : "Enable feature flag?",
      description: tenant + " · " + flag.Key,
      confirmLabel: flag.Enabled ? "Disable" : "Enable",
      danger: flag.Enabled,
    })) return;
    await save(flag.Key, !flag.Enabled);
  }
  async function remove(flagKey: string) {
    if (!await confirm({ title: "Delete feature flag?", description: flagKey, confirmLabel: "Delete", danger: true })) return;
    setBusy(flagKey);
    setError("");
    try {
      await api.operations.deleteFlag(tenant, flagKey);
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to delete flag");
    } finally {
      setBusy("");
    }
  }
  const columns: Column<Flag>[] = [
    {
      key: "key",
      header: "Key",
      render: (flag) => <span className="font-medium text-fg">{flag.Key}</span>,
      sortValue: (flag) => flag.Key,
    },
    {
      key: "status",
      header: "Status",
      render: (flag) => (flag.Enabled ? "enabled" : "disabled"),
      sortValue: (flag) => (flag.Enabled ? 1 : 0),
    },
    {
      key: "updated",
      header: "Updated",
      render: (flag) => (flag.UpdatedAt ? new Date(flag.UpdatedAt * 1000).toLocaleString() : "—"),
      sortValue: (flag) => flag.UpdatedAt || 0,
    },
    {
      key: "actions",
      header: "Actions",
      render: (flag) => (
        <div className="flex gap-2">
          <Button
            variant="secondary"
            loading={busy === flag.Key}
            disabled={!!busy}
            onClick={() => void toggle(flag)}
          >
            {flag.Enabled ? "Disable" : "Enable"}
          </Button>
          <Button variant="danger" disabled={!!busy} loading={busy === flag.Key} onClick={() => void remove(flag.Key)}>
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
          title={<>Feature Flags</>}
          description={
            <>Tenant-scoped switches used to roll out behavior safely. Changes are persisted immediately.</>
          }
        />
        <div className="flex gap-2">
          <Combobox
            value={tenant}
            onChange={setTenant}
            options={tenants.map((item) => ({ value: item.ID, label: item.Name }))}
            placeholder="Select tenant"
          />
          <Button variant="secondary" onClick={() => void load()} loading={loading}>
            Refresh
          </Button>
        </div>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <div className="mt-4"><ActionDialog title="Create or update flag" open={createOpen} onOpenChange={setCreateOpen}>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void create();
          }}
          className="flex flex-wrap gap-3 p-5"
        >
          <ControlInput
            value={key}
            onChange={(event) => setKey(event.target.value)}
            placeholder="checkout.v2"
            className="rounded border border-border bg-surface px-3 py-2 text-sm"
          />
          <Button type="submit" loading={busy === key.trim()} disabled={!tenant || !key.trim()}>
            Enable flag
          </Button>
        </form>
      </ActionDialog></div>
      <Section title={`Flags (${flags.length})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={flags}
          rowKey={(flag) => flag.Key}
          emptyMessage="No flags for this tenant yet."
          loading={loading}
          serverSide
          totalRows={total}
          defaultSortKey="updated"
          onQueryChange={(query) => void load(query)}
        />
      </Section>
    </div>
  );
}

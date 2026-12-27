"use client";
import { PageHeader, Section, Button, Input, Label, Select, Combobox, ComboOption, Badge, ConfirmDialog, Dialog } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api, AlertRule, Tenant, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { useConfirm } from "@/components/useConfirm";
import { useToast } from "@/components/Toast";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTenant } from "@/components/TenantContext";

export default function AlertsPage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [formOpen, setFormOpen] = useState(false);
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState("");
  useEffect(() => {
    if (globalTenant && globalTenant !== tenantId) setTenantId(globalTenant);
  }, [globalTenant, tenantId]);
  const [rules, setRules] = useState<AlertRule[]>([]);
  const [totalRules, setTotalRules] = useState(0);
  const [eventNameOptions, setEventNameOptions] = useState<ComboOption[]>([]);

  const [eventName, setEventName] = useState("");
  const [dimsKey, setDimsKey] = useState("");
  const [metric, setMetric] = useState("count");
  const [windowSeconds, setWindowSeconds] = useState(300);
  const [threshold, setThreshold] = useState(10);
  const [webhookUrl, setWebhookUrl] = useState("");
  const [destination, setDestination] = useState("webhook");
  const [editing, setEditing] = useState<AlertRule | null>(null);
  const [creating, setCreating] = useState(false);
  const [loading, setLoading] = useState(true);
  const [toDelete, setToDelete] = useState<AlertRule | null>(null);
  const { push } = useToast();
  const { confirm, confirmation } = useConfirm();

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
  }, [push, tenantId]);

  const refresh = useCallback(
    async (query: TableQuery = { filter: "", sortKey: "created", sortDir: "desc", page: 0 }) => {
      if (!tenantId) return;
      setLoading(true);
      try {
        const page = await api.alerts.listPage(tenantId, {
          filter: query.filter,
          dir: query.sortDir,
          limit: 10,
          offset: query.page * 10,
        });
        setRules(page.items);
        setTotalRules(page.total);
      } catch (e) {
        push("error", e instanceof ApiError ? e.message : "Failed to load alert rules");
      } finally {
        setLoading(false);
      }
    },
    [push, tenantId],
  );

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function create() {
    if (!eventName.trim() || !webhookUrl.trim() || !tenantId) return;
    setCreating(true);
    try {
      await api.alerts.create({
        tenant_id: tenantId,
        event_name: eventName.trim(),
        ...(dimsKey.trim() ? { dims_key: dimsKey.trim() } : {}),
        metric,
        ...((metric === "absence" || metric === "conversion") ? { window_seconds: windowSeconds } : {}),
        threshold,
        webhook_url: webhookUrl.trim(),
        ...(destination !== "webhook" ? { destination } : {}),
      });
      setEventName("");
      setDimsKey("");
      setMetric("count");
      setWindowSeconds(300);
      setThreshold(10);
      setWebhookUrl("");
      setDestination("webhook");
      setFormOpen(false);
      push("success", "Alert rule created");
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to create alert rule");
    } finally {
      setCreating(false);
    }
  }

  function beginEdit(rule: AlertRule) {
    setFormOpen(true);
    setEditing(rule);
    setEventName(rule.EventName);
    setDimsKey(rule.DimsKey);
    setMetric(rule.Metric);
    setWindowSeconds(rule.WindowSeconds || 300);
    setThreshold(rule.Threshold);
    setWebhookUrl(rule.WebhookURL);
    setDestination(rule.Destination || "webhook");
  }

  function cancelEdit() {
    setFormOpen(false);
    setEditing(null);
    setEventName("");
    setDimsKey("");
    setMetric("count");
    setWindowSeconds(300);
    setThreshold(10);
    setWebhookUrl("");
    setDestination("webhook");
  }

  async function saveEdit() {
    if (!editing || !eventName.trim() || !webhookUrl.trim()) return;
    if (editing.Enabled && !await confirm({
      title: "Update active alert rule?",
      description: editing.EventName,
      confirmLabel: "Save changes",
    })) return;
    setCreating(true);
    try {
      await api.alerts.update(editing.ID, {
        event_name: eventName.trim(),
        dims_key: dimsKey.trim(),
        metric,
        ...((metric === "absence" || metric === "conversion") ? { window_seconds: windowSeconds } : {}),
        threshold,
        webhook_url: webhookUrl.trim(),
        destination,
      });
      push("success", "Alert rule updated");
      cancelEdit();
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to update alert rule");
    } finally {
      setCreating(false);
    }
  }

  async function testDelivery(rule: AlertRule) {
    if (!await confirm({ title: "Send test notification?", description: rule.EventName, confirmLabel: "Send test" })) return;
    try {
      await api.alerts.test(rule.ID);
      push("success", t("Test notification sent"));
    } catch {
      push("error", t("Test delivery failed. Check the destination configuration."));
    }
  }

  async function toggle(r: AlertRule) {
    if (!await confirm({
      title: r.Enabled ? "Disable alert rule?" : "Enable alert rule?",
      description: r.EventName,
      confirmLabel: r.Enabled ? "Disable" : "Enable",
      danger: r.Enabled,
    })) return;
    try {
      await api.alerts.setEnabled(r.ID, !r.Enabled);
      push("success", `Rule ${r.Enabled ? "disabled" : "enabled"}`);
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to update rule");
    }
  }

  async function remove(r: AlertRule) {
    try {
      await api.alerts.remove(r.ID);
      push("success", "Alert rule deleted");
      setToDelete(null);
      await refresh();
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to delete rule");
    }
  }

  const columns: Column<AlertRule>[] = [
    {
      key: "event",
      header: "Event",
      render: (r) => <span className="font-medium text-fg">{r.EventName}</span>,
      sortValue: (r) => r.EventName,
    },
    {
      key: "threshold",
      header: "Threshold",
      render: (r) => (
        <span className="text-fg-muted">
          {r.Metric} &ge; {r.Threshold}
        </span>
      ),
    },
    {
      key: "window",
      header: "Window",
      render: (r) =>
        r.Metric === "count" ? (
          <span className="text-xs text-fg-muted">lifetime</span>
        ) : (
          <span className="text-xs text-fg-muted">{Math.round((r.WindowSeconds || 300) / 60)} min</span>
        ),
      sortValue: (r) => r.WindowSeconds || 0,
    },
    {
      key: "dimensions",
      header: "Dimensions",
      render: (r) => <span className="text-xs text-fg-muted">{r.DimsKey || "all dimensions"}</span>,
      sortValue: (r) => r.DimsKey,
    },
    {
      key: "webhook",
      header: "Webhook",
      render: (r) => <span className="truncate text-xs text-fg-muted">{r.WebhookURL}</span>,
    },
    {
      key: "destination",
      header: "Destination",
      render: (r) => <Badge>{r.Destination || "webhook"}</Badge>,
      sortValue: (r) => r.Destination || "webhook",
    },
    {
      key: "status",
      header: "Status",
      render: (r) => (
        <Badge tone={r.Enabled ? "success" : "neutral"}>{r.Enabled ? "enabled" : "disabled"}</Badge>
      ),
    },
    {
      key: "fired",
      header: "Last fired",
      render: (r) => (r.LastFiredAt ? new Date(r.LastFiredAt * 1000).toLocaleString() : "never"),
    },
    {
      key: "actions",
      header: "",
      render: (r) => (
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => beginEdit(r)}>
            Edit
          </Button>
          <Button variant="secondary" onClick={() => void testDelivery(r)}>{t("Send test")}</Button>
          <Button variant="secondary" onClick={() => toggle(r)}>
            {r.Enabled ? "Disable" : "Enable"}
          </Button>
          <Button variant="danger" onClick={() => setToDelete(r)}>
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
        title={<>Alerts</>}
        description={
          <>
            Threshold rules checked against materialized event counts and dispatched to a webhook. Evaluation
            is a 1-minute poll, not real-time push (see phases.md Phase 8).
          </>
        }
      />

      <div className="mt-4 flex justify-end">
        <Button onClick={() => setFormOpen(true)} disabled={!tenantId}>{t("New rule")}</Button>
      </div>
      {formOpen && <Dialog title={t(editing ? "Edit alert rule" : "New rule")} onClose={cancelEdit}>
        <div className="space-y-4">
        <fieldset className="grid gap-3 sm:grid-cols-2">
          <legend className="mb-2 font-semibold">{t("Rule conditions")}</legend>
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
            <Label>Event name</Label>
            <Combobox
              value={eventName}
              onChange={setEventName}
              options={eventNameOptions}
              placeholder={metric === "conversion" ? "landing,purchase" : "error"}
            />
            {metric === "conversion" && (
              <p className="mt-1 text-[11px] text-fg-muted">
                Enter the ordered sequence as comma-separated event names.
              </p>
            )}
          </div>
          <div className="w-36">
            <Label>Rule type</Label>
            <Select value={metric} onChange={(e) => setMetric(e.target.value)}>
              <option value="count">Count</option>
              <option value="absence">Absence</option>
              <option value="conversion">Conversion</option>
              <option value="anomaly">Anomaly (z-score)</option>
            </Select>
          </div>
          {(metric === "absence" || metric === "conversion") && (
            <div className="w-36">
              <Label>Window (seconds)</Label>
              <Input
                type="number"
                min={30}
                value={windowSeconds}
                onChange={(e) => setWindowSeconds(Math.max(30, Number(e.target.value) || 30))}
              />
            </div>
          )}
          <div className="w-28">
            <Label>Threshold (count)</Label>
            <Input
              type="number"
              min={1}
              value={threshold}
              onChange={(e) => setThreshold(Math.max(1, Number(e.target.value) || 1))}
            />
          </div>
          <div className="min-w-[180px]">
            <Label>Dimensions key (optional)</Label>
            <Input value={dimsKey} onChange={(e) => setDimsKey(e.target.value)} placeholder="country=ir" />
          </div>
        </fieldset>
        <fieldset className="grid gap-3 sm:grid-cols-2 border-t border-border pt-3">
          <legend className="mb-2 font-semibold">{t("Delivery settings")}</legend>
          <div className="min-w-0">
            <Label>Destination</Label>
            <Select searchable value={destination} onChange={(e) => setDestination(e.target.value)}>
              <option value="webhook">Generic webhook</option>
              <option value="slack">Slack webhook</option>
              <option value="teams">{t("Teams workflow")}</option>
              <option value="pagerduty">PagerDuty Events API</option>
              <option value="email">Email HTTP gateway</option>
            </Select>
          </div>
          <div className="min-w-[220px] flex-1">
            <Label>Webhook URL</Label>
            <Input
              value={webhookUrl}
              onChange={(e) => setWebhookUrl(e.target.value)}
              placeholder={destination === "email" ? "mailto:alerts@example.com" : "https://example.com/hook"}
            />
          </div>
        </fieldset>
        <div className="flex flex-wrap justify-end gap-2">
          {editing ? (
            <>
              <Button
                onClick={saveEdit}
                loading={creating}
                disabled={!eventName.trim() || !webhookUrl.trim() || !tenantId}
              >
                Save rule
              </Button>
              <Button variant="secondary" onClick={cancelEdit}>
                Cancel
              </Button>
            </>
          ) : (
            <Button
              onClick={create}
              loading={creating}
              disabled={!eventName.trim() || !webhookUrl.trim() || !tenantId}
            >
              Create rule
            </Button>
          )}
        </div>
        </div>
      </Dialog>}

      <Section title={`Alert rules (${rules.length})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={rules}
          rowKey={(r) => r.ID}
          emptyMessage="No alert rules yet for this tenant."
          loading={loading}
          serverSide
          onQueryChange={(query) => void refresh(query)}
          totalRows={totalRules}
        />
      </Section>

      <ConfirmDialog
        open={!!toDelete}
        title="Delete alert rule?"
        description="This permanently removes the rule. It will stop being evaluated and will no longer dispatch webhooks."
        confirmLabel="Delete rule"
        danger
        onConfirm={() => toDelete && remove(toDelete)}
        onCancel={() => setToDelete(null)}
      />
    </div>
  );
}

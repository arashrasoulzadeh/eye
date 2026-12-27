"use client";
import { readSchemaCompatibility, type SchemaCompatibility } from "@/lib/schema-compatibility";
import { ActionDialog } from "@/components/ActionDialog";
import { PageHeader, Section, FormField, Button, Input, Label, Select, Textarea, Badge } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api, Tenant, Schema, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { useToast } from "@/components/Toast";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTenant } from "@/components/TenantContext";

export default function SchemasPage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [createOpen, setCreateOpen] = useState(false);
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState("");
  useEffect(() => {
    if (globalTenant && globalTenant !== tenantId) setTenantId(globalTenant);
  }, [globalTenant, tenantId]);
  const [schemas, setSchemas] = useState<Schema[]>([]);
  const [totalSchemas, setTotalSchemas] = useState(0);
  const [name, setName] = useState("");
  const [definition, setDefinition] = useState('{\n  "type": "object",\n  "properties": {}\n}');
  const [jsonError, setJsonError] = useState("");
  const [previous, setPrevious] = useState<Schema | null>(null);
  const [preview, setPreview] = useState<{ key: string; result: SchemaCompatibility | null } | null>(null);
  const [previewBusy, setPreviewBusy] = useState(false);
  const previewKey = JSON.stringify([previous?.ID, definition]);
  async function compare() {
    if (!previous || previewBusy) return;
    const key = previewKey;
    setPreviewBusy(true);
    try {
      const response = await fetch("/api/proxy/schemas/" + encodeURIComponent(previous.ID) + "/compatibility", {
        method: "POST", headers: { "Content-Type": "application/json" }, body: definition,
      });
      setPreview({ key, result: response.ok ? readSchemaCompatibility(await response.json()) : null });
    } catch { setPreview({ key, result: null }); }
    finally { setPreviewBusy(false); }
  }
  function newVersion(schema: Schema) {
    setPrevious(schema); setName(schema.Name); setDefinition(schema.Definition);
    setJsonError(""); setPreview(null); setCreateOpen(true);
  }
  useEffect(() => { setCreateOpen(false); setPrevious(null); setPreview(null); }, [tenantId]);
  function changeDialog(open: boolean) {
    setCreateOpen(open);
    if (!open) { setPrevious(null); setPreview(null); }
  }

  const [saving, setSaving] = useState(false),
    [loading, setLoading] = useState(true);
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

  const loadSchemas = useCallback(
    async (id: string, query: TableQuery = { filter: "", sortKey: "version", sortDir: "desc", page: 0 }) => {
      if (!id) return;
      setLoading(true);
      try {
        const page = await api.schemas.listPage(id, {
          filter: query.filter,
          dir: query.sortDir,
          limit: 10,
          offset: query.page * 10,
        });
        setSchemas(page.items);
        setTotalSchemas(page.total);
      } catch (e) {
        push("error", e instanceof ApiError ? e.message : "Failed to load schemas");
      } finally {
        setLoading(false);
      }
    },
    [push],
  );

  useEffect(() => {
    void loadSchemas(tenantId);
  }, [loadSchemas, tenantId]);

  async function register() {
    try {
      JSON.parse(definition);
    } catch {
      setJsonError("Definition must be valid JSON");
      return;
    }
    setJsonError("");
    setSaving(true);
    try {
      await api.schemas.register(tenantId, name.trim(), definition);
      push("success", `Registered "${name.trim()}"`);
      setName("");
      changeDialog(false);
      await loadSchemas(tenantId);
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to register schema");
    } finally {
      setSaving(false);
    }
  }

  const columns: Column<Schema>[] = [
    {
      key: "name",
      header: "Name",
      render: (s) => <span className="font-medium text-fg">{s.Name}</span>,
      sortValue: (s) => s.Name,
    },
    {
      key: "version",
      header: "Version",
      render: (s) => <Badge tone="accent">v{s.Version}</Badge>,
      sortValue: (s) => s.Version,
    },
    {
      key: "definition",
      header: "Definition",
      render: (s) => <pre className="max-w-xs overflow-auto text-xs text-fg-muted">{s.Definition}</pre>,
    },
    {
      key: "actions", header: "Actions",
      render: (schema) => <Button variant="secondary" onClick={() => newVersion(schema)}>{t("New version")}</Button>,
    },
  ];

  return (
    <div>
      <PageHeader
        title={<>Schemas</>}
        description={<>Register and version event payload schemas per tenant.</>}
      />

      <div className="mt-4 max-w-sm">
          <div>
            <Label>Tenant</Label>
            <Select searchable value={tenantId} onChange={(e) => setTenantId(e.target.value)}>
              {tenants.length === 0 && <option value="">No tenants yet</option>}
              {tenants.map((t) => (
                <option key={t.ID} value={t.ID}>
                  {t.Name}
                </option>
              ))}
            </Select>
          </div>
      </div>
      <div className="mt-4"><ActionDialog title="Register schema" open={createOpen} onOpenChange={changeDialog}>
        <div className="space-y-3 p-5">
          <FormField label={<>Schema name</>}>
            <Input value={name} readOnly={!!previous} onChange={(e) => setName(e.target.value)} placeholder="click_event" />
          </FormField>
          <div>
            <Label>Definition (JSON)</Label>
            <Textarea rows={6} value={definition} onChange={(e) => setDefinition(e.target.value)} />
            {jsonError && <p className="mt-1 text-xs text-danger">{jsonError}</p>}
          </div>
          {previous && <div className="space-y-2">
            <p className="text-sm text-fg-muted">{t("Compare with version")} {previous.Version}</p>
            <Button variant="secondary" onClick={compare} loading={previewBusy}>{t("Check compatibility")}</Button>
            {preview?.key === previewKey && (preview.result
              ? <p role="status">{t(preview.result.compatible ? "Compatible" : "Incompatible")}{
                  !preview.result.compatible && <> · {t(preview.result.reason === "required_added" ? "Required field added" : "Type narrowed")} · <bdi>{preview.result.path || "/"}</bdi></>
                }</p>
              : <p role="alert">{t("Compatibility preview unavailable. Check the strict schema definition.")}</p>)}
            <p className="text-xs text-fg-muted">{t("The preview compares payload constraints and excludes redaction policy.")}</p>
          </div>}
          <Button onClick={register} loading={saving} disabled={!tenantId || !name.trim()}>
            Register version
          </Button>
        </div>
      </ActionDialog></div>

      <Section title={`Versions for this tenant (${schemas.length})`} className="mt-6">
        <DataTable
          columns={columns}
          rows={schemas}
          rowKey={(s) => s.ID}
          emptyMessage="No schemas registered for this tenant yet."
          loading={loading}
          serverSide
          onQueryChange={(query) => void loadSchemas(tenantId, query)}
          totalRows={totalSchemas}
        />
      </Section>
    </div>
  );
}

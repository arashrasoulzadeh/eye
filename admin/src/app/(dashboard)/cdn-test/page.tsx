"use client";
import { PageHeader, Section } from "@/components/DesignSystem";

import { FormField } from "@/components/FormField";
import { useEffect, useState } from "react";
import { api, Tenant, ApiError } from "@/lib/api";

import { Button } from "@/components/Button";
import { Input, Label, Select } from "@/components/Input";
import { CopyButton } from "@/components/CopyButton";
import { useToast } from "@/components/Toast";
import { useTenant } from "@/components/TenantContext";

export default function CdnTestPage() {
  const { tenantId: globalTenant } = useTenant();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState("");
  useEffect(() => {
    if (globalTenant && globalTenant !== tenantId) setTenantId(globalTenant);
  }, [globalTenant, tenantId]);
  const [apiKey, setApiKey] = useState("");
  const [rotating, setRotating] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [endpoint, setEndpoint] = useState("http://localhost:8080");
  const [scriptUrl, setScriptUrl] = useState("/cdn-eye.min.js");
  const { push } = useToast();

  useEffect(() => {
    api.tenants
      .list()
      .then((ts) => {
        setTenants(ts);
        if (ts[0]) setTenantId(ts[0].ID);
      })
      .catch((e) => setError(e instanceof ApiError ? e.message : "Failed to load tenants"))
      .finally(() => setLoading(false));
  }, []);

  async function rotateAndFillKey() {
    if (!tenantId) return;
    setRotating(true);
    setError("");
    try {
      const res = await api.tenants.rotateKey(tenantId);
      setApiKey(res.api_key);
      push(
        "success",
        "New key generated — any existing integration using the old key for this tenant just broke",
      );
    } catch (e) {
      push("error", e instanceof ApiError ? e.message : "Failed to rotate key");
    } finally {
      setRotating(false);
    }
  }

  const landingUrl =
    tenantId && apiKey
      ? `/cdn-test-landing.html?${new URLSearchParams({
          tenant: tenantId,
          apiKey,
          endpoint,
          script: scriptUrl,
        }).toString()}`
      : "";

  function openTestTab() {
    if (!landingUrl) {
      push("error", "Pick a tenant and provide an API key first");
      return;
    }
    window.open(landingUrl, "_blank", "noopener,noreferrer");
  }

  return (
    <div>
      <PageHeader
        title={<>CDN Test</>}
        description={
          <>
            Open a plain, standalone HTML page in a new tab that loads the CDN build of the web SDK (
            <code className="text-xs">web-sdk/src/cdn.ts</code> → <code className="text-xs">window.Eye</code>)
            exactly the way a customer&apos;s site would, and fires its auto-tracked events for real against
            this backend.
          </>
        }
      />
      <details className="mt-4 rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm">
        <summary className="cursor-pointer font-medium text-fg">How to use this page</summary>
        <p className="mt-2 text-fg-muted">
          Use a disposable tenant, rotate its key, verify the endpoint and CDN script URL, then open the
          standalone test page. Key rotation immediately invalidates the previous key.
        </p>
      </details>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}

      <Section title="Test configuration" className="mt-6">
        <div className="space-y-3 p-5">
          <FormField label="Tenant">
            <Select
              value={tenantId}
              onChange={(e) => {
                setTenantId(e.target.value);
                setApiKey("");
              }}
            >
              {loading && <option value="">Loading tenants…</option>}
              {!loading && tenants.length === 0 && <option value="">Create a tenant first</option>}
              {tenants.map((t) => (
                <option key={t.ID} value={t.ID}>
                  {t.Name}
                </option>
              ))}
            </Select>
          </FormField>

          <div>
            <Label>Tenant API key (plaintext — only ever shown once, on creation/rotation)</Label>
            <div className="flex flex-wrap gap-2">
              <Input
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder="paste a tenant API key, or rotate one below"
              />
              <Button variant="secondary" onClick={rotateAndFillKey} loading={rotating} disabled={!tenantId}>
                Rotate &amp; use
              </Button>
            </div>
            <p className="mt-1 text-xs text-fg-muted">
              Rotating invalidates this tenant&apos;s current key for any real integration — only do this for
              a throwaway/test tenant.
            </p>
          </div>

          <FormField label={<>Backend endpoint</>}>
            <Input
              value={endpoint}
              onChange={(e) => setEndpoint(e.target.value)}
              placeholder="http://localhost:8080"
            />
          </FormField>

          <div>
            <FormField label="Script URL">
              <Input
                value={scriptUrl}
                onChange={(e) => setScriptUrl(e.target.value)}
                placeholder="/cdn-eye.min.js"
              />
            </FormField>
            <p className="mt-1 text-xs text-fg-muted">
              Defaults to the build copied into this admin app&apos;s <code>public/</code> (run{" "}
              <code>npm run sync:cdn</code> in <code>admin/</code> after rebuilding the SDK). Point this at a
              jsDelivr URL (e.g.{" "}
              <code>https://cdn.jsdelivr.net/gh/&lt;owner&gt;/&lt;repo&gt;@cdn/eye.min.js</code>) to test the
              real published CDN build instead.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2 pt-2">
            <Button onClick={openTestTab} disabled={!tenantId || !apiKey}>
              Open test page in new tab
            </Button>
            {landingUrl && <CopyButton value={window.location.origin + landingUrl} label="copy link" />}
          </div>
        </div>
      </Section>
    </div>
  );
}

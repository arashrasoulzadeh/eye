"use client";
import { useConfirm } from "@/components/useConfirm";
import { PageHeader, Section, Notice, Button, Combobox } from "@/components/DesignSystem";

import { useEffect, useRef, useState } from "react";
import { api, Tenant, ApiError } from "@/lib/api";

import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";
import { readReplayRecovery, REPLAY_RECOVERY_KEY, type ReplayRecovery } from "@/lib/replay-recovery";
import { translate, useLanguage } from "@/components/LanguageContext";

type Operation = ReplayRecovery;
type Result = Awaited<ReturnType<typeof api.operations.replay>>;

function newOperationID() {
  const bytes = new Uint8Array(16);
  window.crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export default function ReplayPage() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { tenantId: globalTenant } = useTenant();
  const { from: globalFrom, to: globalTo, hours } = useTimeRange();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenant, setTenant] = useState("");
  const [pending, setPending] = useState<Operation | null>(null);
  const [result, setResult] = useState<Result | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  const [restored, setRestored] = useState(false);
  const [storageUnavailable, setStorageUnavailable] = useState(false);

  useEffect(() => {
    try {
      setPending(readReplayRecovery(window.sessionStorage.getItem(REPLAY_RECOVERY_KEY)));
    } catch {
      setStorageUnavailable(true);
    }
    setRestored(true);
  }, []);

  function remember(operation: Operation | null) {
    setPending(operation);
    try {
      if (operation) window.sessionStorage.setItem(REPLAY_RECOVERY_KEY, JSON.stringify(operation));
      else window.sessionStorage.removeItem(REPLAY_RECOVERY_KEY);
    } catch {
      setStorageUnavailable(true);
    }
  }

  useEffect(() => {
    let active = true;
    api.tenants
      .list()
      .then((rows) => {
        if (!active) return;
        setTenants(rows);
        setTenant((previous) => previous || rows[0]?.ID || "");
      })
      .catch(() => {
        if (active) setError("Could not load tenants");
      });
    return () => {
      active = false;
    };
  }, []);
  const selectedTenant = globalTenant || tenant;

  async function submit(operation: Operation) {
    if (inFlight.current) return;
    inFlight.current = true;
    setLoading(true);
    setError("");
    setResult(null);
    remember(operation);
    try {
      const response = await api.operations.replay(
        operation.tenant,
        operation.from,
        operation.to,
        operation.id,
      );
      setResult(response);
      if (response.operation_id !== operation.id) {
        remember({ ...operation, status: "unconfirmed" });
        setError(
          "Server did not confirm the replay operation ID. Do not retry until all replicas are upgraded.",
        );
      } else {
        remember(null);
      }
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) {
        remember(null);
        setError("Replay range exceeds 500 events or 16 MiB. Choose a smaller range.");
      } else {
        setError("Replay result is uncertain. Retry the same operation instead of starting another.");
      }
    } finally {
      inFlight.current = false;
      setLoading(false);
    }
  }

  async function start() {
    if (
      !selectedTenant ||
      !Number.isFinite(globalFrom) ||
      !Number.isFinite(globalTo) ||
      globalFrom >= globalTo
    ) {
      setError("Choose a valid replay range");
      return;
    }
    if (pending || inFlight.current) return;
    if (!await confirm({ title: "Replay creates additional events. Confirm this tenant and range?", description: selectedTenant + " · " + new Date(globalFrom).toLocaleString(language) + " – " + new Date(globalTo).toLocaleString(language), confirmLabel: "Replay" })) return;
    void submit({ tenant: selectedTenant, from: globalFrom, to: globalTo, id: newOperationID(), status: "uncertain" });
  }

  async function abandon() {
    if (!await confirm({ title: "Discard the uncertain operation?", description: "A new replay may create additional events.", confirmLabel: "Discard", danger: true }))
      return;
    remember(null);
    setError("");
  }

  const retryAllowed = pending?.status === "uncertain" && selectedTenant === pending.tenant;
  return (
    <div>
      {confirmation}
      <PageHeader
        title={<>{t("Event Replay")}</>}
        description={
          <>
            {t(
              "Replay admits historical events to the durable queue with new event identities. Results report admission, not completed processing.",
            )}
          </>
        }
      />
      <Section title={t("Replay range")} className="mt-6">
        <div className="flex flex-wrap items-end gap-3 p-5">
          <label className="text-sm text-fg-muted">
            {t("Tenant")}
            <Combobox
              value={selectedTenant}
              onChange={setTenant}
              options={tenants
                .filter((row) => !globalTenant || row.ID === globalTenant)
                .map((row) => ({ value: row.ID, label: row.Name }))}
              placeholder={t("Select tenant")}
            />
          </label>
          <p className="text-sm text-fg-muted">
            {t("Global range")}:{" "}
            <span className="font-medium text-fg">{formatTimeRange(hours, language)}</span>.
          </p>
          <Button onClick={start} loading={loading} disabled={!restored || !selectedTenant || Boolean(pending)}>
            {t("Replay events")}
          </Button>
        </div>
      </Section>
      {storageUnavailable && <Notice tone="warning">{t("Replay recovery cannot be saved in this browser session. Keep this page open until the result is confirmed.")}</Notice>}
      {error && <Notice tone="danger">{t(error)}</Notice>}
      {pending && !loading && (
        <Section title={t("Uncertain replay operation")} className="mt-6">
          <div className="space-y-3 p-5 text-sm text-fg-muted">
            <p>
              {t("Operation ID")}: <code>{pending.id}</code>
            </p>
            <p>
              {t("Tenant")}: {tenants.find((row) => row.ID === pending.tenant)?.Name || pending.tenant}
            </p>
            <p>
              {new Date(pending.from).toLocaleString(language)} –{" "}
              {new Date(pending.to).toLocaleString(language)}
            </p>
            {pending.status === "unconfirmed" ? (
              <p>{t("Server did not confirm the replay operation ID. Do not retry until all replicas are upgraded.")}</p>
            ) : selectedTenant !== pending.tenant ? (
              <p>{t("Select the original tenant before retrying.")}</p>
            ) : null}
            <div className="flex flex-wrap gap-3">
              <Button disabled={!retryAllowed} onClick={() => void submit(pending)}>
                {t("Retry same operation")}
              </Button>
              <Button onClick={abandon}>{t("Discard operation")}</Button>
            </div>
          </div>
        </Section>
      )}
      {result && (
        <Section title={t("Replay result")} className="mt-6">
          <div className="space-y-2 p-5 text-sm text-fg-muted">
            <p>
              {t("Newly admitted")}:{" "}
              <span className="font-medium text-fg">{result.replayed.toLocaleString(language)}</span>
            </p>
            {typeof result.rejected === "number" && (
              <p>
                {t("Not admitted (duplicate, quota or validation)")}:{" "}
                {result.rejected.toLocaleString(language)}
              </p>
            )}
            {result.operation_id && (
              <p>
                {t("Operation ID")}: <code>{result.operation_id}</code>
              </p>
            )}
          </div>
        </Section>
      )}
    </div>
  );
}

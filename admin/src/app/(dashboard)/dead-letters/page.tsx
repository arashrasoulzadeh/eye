"use client";
import { useConfirm } from "@/components/useConfirm";
import { Section, ControlInput, PageHeader, SmartSelect as ControlSelect, Button, JsonView } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useClipboardFeedback } from "@/components/useClipboardFeedback";
import { translate, useLanguage } from "@/components/LanguageContext";

type DeadLetter = {
  ID: string;
  URL: string;
  Payload: string;
  LastError: string;
  Attempts: number;
  FailedAt: number;
};
export default function DeadLettersPage() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const clipboard = useClipboardFeedback(2500);
  const [rows, setRows] = useState<DeadLetter[]>([]),
    [total, setTotal] = useState(0),
    [page, setPage] = useState(0),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true),
    [busy, setBusy] = useState(""),
    [filter, setFilter] = useState(""),
    [direction, setDirection] = useState("desc");
  const load = useCallback(
    async (query = filter, nextPage = page, nextDirection = direction) => {
      setLoading(true);
      try {
        const result = await api.operations.deadLetters({
          filter: query,
          page: nextPage,
          dir: nextDirection,
        });
        setRows(result.items as DeadLetter[]);
        setTotal(result.total);
        setError("");
      } catch (e) {
        setError((e as Error).message);
      } finally {
        setLoading(false);
      }
    },
    [direction, filter, page],
  );
  useEffect(() => {
    void load();
  }, [load]);
  async function replay(row: DeadLetter) {
    const id = row.ID;
    if (!await confirm({
      title: t("Replay this webhook delivery?"),
      description: `${row.URL}\n\n${row.Payload}`,
      confirmLabel: t("Replay"),
    })) return;
    setBusy(id);
    try {
      await api.operations.replayDeadLetter(id);
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy("");
    }
  }
  async function remove(id: string) {
    if (!await confirm({ title: "Delete this dead-letter record?", description: "This cannot be undone.", confirmLabel: "Delete", danger: true })) return;
    setBusy(id);
    try {
      await api.operations.deleteDeadLetter(id);
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy("");
    }
  }
  return (
    <div>
      <div className="flex items-end justify-between gap-4">
        {confirmation}
        <PageHeader
          title={<>Webhook Dead Letters</>}
          description={
            <>
              Inspect exhausted deliveries, replay after fixing the destination, or permanently discard them.
            </>
          }
        />
        <Button variant="secondary" onClick={() => void load()} loading={loading}>
          Refresh
        </Button>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      {clipboard.status !== "idle" && <p role="status" className="mt-3 text-sm text-fg-muted">
        {t(clipboard.status === "copied" ? "Copied" : "Could not copy to clipboard.")}
      </p>}
      <Section title={`Dead letters (${total})`} className="mt-6">
        <div className="flex flex-wrap gap-2 border-b border-border p-4">
          <ControlInput
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value);
              setPage(0);
              void load(e.target.value, 0);
            }}
            placeholder="Filter URL, ID, or error…"
            className="w-full max-w-md rounded border border-border bg-surface px-3 py-2 text-sm"
          />
          <ControlSelect
            aria-label="Sort dead letters"
            value={direction}
            onChange={(e) => {
              setDirection(e.target.value);
              setPage(0);
              void load(filter, 0, e.target.value);
            }}
            className="rounded border border-border bg-surface px-3 py-2 text-sm"
          >
            <option value="desc">Newest first</option>
            <option value="asc">Oldest first</option>
          </ControlSelect>
        </div>
        {loading && !rows.length ? (
          <p className="p-5 text-sm text-fg-muted">Loading dead letters…</p>
        ) : !rows.length ? (
          <p className="p-5 text-sm text-fg-muted">No exhausted webhook deliveries.</p>
        ) : (
          <div className="divide-y divide-border">
            {rows.map((row) => (
              <div key={row.ID} className="flex flex-wrap items-start justify-between gap-4 p-5">
                <div className="min-w-0 space-y-1 text-sm">
                  <p className="break-all font-medium text-fg">{row.URL}</p>
                  <p className="text-xs text-fg-muted">
                    ID {row.ID} · {row.Attempts} attempts · {new Date(row.FailedAt * 1000).toLocaleString()}
                  </p>
                  <p className="text-xs text-danger">{row.LastError}</p>
                  <JsonView value={row.Payload} />
                </div>
                <div className="flex gap-2">
                  <Button
                    variant="secondary"
                    onClick={() => void clipboard.copy(row.Payload)}
                  >
                    Copy payload
                  </Button>
                  <Button variant="secondary" onClick={() => void clipboard.copy(row.URL)}>
                    Copy URL
                  </Button>
                  <Button variant="secondary" onClick={() => void replay(row)} loading={busy === row.ID}>
                    Replay
                  </Button>
                  <Button variant="danger" onClick={() => void remove(row.ID)} loading={busy === row.ID}>
                    Delete
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
        <div className="flex items-center justify-between border-t border-border p-4 text-sm">
          <span className="text-fg-muted">
            Page {page + 1} of {Math.max(1, Math.ceil(total / 25))}
          </span>
          <div className="flex gap-2">
            <Button
              variant="secondary"
              disabled={page === 0 || loading}
              onClick={() => {
                const nextPage = page - 1;
                setPage(nextPage);
                void load(filter, nextPage);
              }}
            >
              Previous
            </Button>
            <Button
              variant="secondary"
              disabled={(page + 1) * 25 >= total || loading}
              onClick={() => {
                const nextPage = page + 1;
                setPage(nextPage);
                void load(filter, nextPage);
              }}
            >
              Next
            </Button>
          </div>
        </div>
      </Section>
    </div>
  );
}

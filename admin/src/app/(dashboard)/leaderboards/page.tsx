"use client";
import { useConfirm } from "@/components/useConfirm";

import { ControlInput, PageTitle, Tabs, SmartSelect as ControlSelect } from "@/components/DesignSystem";
import { useEffect, useState } from "react";
import { BarBreakdown } from "@/components/Chart";
import { useTenant } from "@/components/TenantContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api } from "@/lib/api";

const rule = () => ({
  Event: "",
  Field: "",
  Fixed: 10,
  Multiplier: 1,
  Filter: "",
  Equals: "",
  DailyCap: 0,
  Cooldown: 0,
  Minimum: 0,
  Maximum: 0,
  Trusted: false,
});
type Rule = ReturnType<typeof rule>;
const fresh = () => ({
  ID: "",
  Name: "",
  Slug: "",
  Version: 0,
  Period: "weekly",
  Timezone: "Asia/Tehran",
  Algorithm: "SUM",
  Ascending: false,
  Active: false,
  Public: false,
  Starts: "",
  Ends: "",
  Rules: [rule()],
});
type Board = ReturnType<typeof fresh>;
type Preview = { total_players: number; top: { player_id: string; rank: number; score: number }[] };
const input = "w-full rounded-lg border border-border bg-surface px-3 py-2 text-sm text-fg";
const button = "rounded-lg border border-border px-4 py-2 text-sm hover:bg-surface-2 disabled:opacity-50";
const panel = "rounded-xl border border-border bg-surface p-5 space-y-4";
const grid = "grid gap-3 sm:grid-cols-2 lg:grid-cols-3";

function useText() {
  const { language } = useLanguage();
  return (s: string) => translate(s, language);
}

export default function Leaderboards() {
  const { tenantId } = useTenant();
  const t = useText();
  return (
    <main className="space-y-5">
      <PageTitle>{t("Leaderboards")}</PageTitle>
      {tenantId ? <Editor key={tenantId} tenant={tenantId} /> : <p>{t("Select a tenant in the sidebar")}</p>}
    </main>
  );
}

function RuleEditor({
  tenant,
  value,
  events,
  change,
}: {
  tenant: string;
  value: Rule;
  events: string[];
  change: (r: Rule) => void;
}) {
  const t = useText();
  const [fields, setFields] = useState<string[]>([]);
  const [manual, setManual] = useState(false);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let alive = true;
    if (value.Event)
      api
        .boards<string[]>(
          tenant,
          "/dimensions",
          undefined,
          "GET",
          "&event=" + encodeURIComponent(value.Event),
        )
        .then((v) => {
          if (alive) {
            setFields(v);
            setFailed(false);
          }
        })
        .catch(() => {
          if (alive) setFailed(true);
        });
    return () => {
      alive = false;
    };
  }, [tenant, value.Event]);
  const patch = (r: Partial<Rule>) => change({ ...value, ...r });
  return (
    <>
      <div className={grid}>
        <label>
          {t("Scoring event")}
          <ControlSelect searchable
            required
            className={input}
            value={value.Event}
            onChange={(e) => {
              setFields([]);
              patch({ Event: e.target.value, Field: "", Filter: "" });
            }}
          >
            <option value="">{t("Choose event")}</option>
            {Array.from(new Set([...events, value.Event]))
              .filter(Boolean)
              .map((n) => (
                <option key={n}>{n}</option>
              ))}
          </ControlSelect>
        </label>
        <label>
          {t("Score source")}
          <ControlSelect searchable
            className={input}
            value={value.Field || manual ? "field" : "fixed"}
            onChange={(e) => {
              setManual(e.target.value === "field");
              patch({ Field: "" });
            }}
          >
            <option value="fixed">{t("Fixed points")}</option>
            <option value="field">{t("Dimension value")}</option>
          </ControlSelect>
        </label>
        {value.Field || manual ? (
          <label>
            {t("Score dimension")}
            <ControlSelect searchable
              required
              className={input}
              value={value.Field}
              onChange={(e) => patch({ Field: e.target.value })}
            >
              <option value="">{t("Choose dimension")}</option>
              {Array.from(new Set([...fields, value.Field]))
                .filter(Boolean)
                .map((f) => (
                  <option key={f}>{f}</option>
                ))}
            </ControlSelect>
          </label>
        ) : (
          <label>
            {t("Fixed points")}
            <ControlInput
              className={input}
              type="number"
              step="any"
              value={value.Fixed}
              onChange={(e) => patch({ Fixed: Number(e.target.value) })}
            />
          </label>
        )}
      </div>
      {failed && <p role="alert">{t("Could not load dimensions")}</p>}
      <details>
        <summary className="cursor-pointer text-accent">{t("Filters and limits")}</summary>
        <div className={grid + " mt-3"}>
          <label>
            {t("Filter dimension")}
            <ControlSelect
              className={input}
              value={value.Filter}
              onChange={(e) => patch({ Filter: e.target.value })}
            >
              <option value="">{t("No filter")}</option>
              {fields.map((f) => (
                <option key={f}>{f}</option>
              ))}
            </ControlSelect>
          </label>
          <label>
            {t("Equals value")}
            <ControlInput
              className={input}
              value={value.Equals}
              onChange={(e) => patch({ Equals: e.target.value })}
            />
          </label>
          {(["Multiplier", "Minimum", "Maximum", "DailyCap", "Cooldown"] as const).map((k) => (
            <label key={k}>
              {t(k)}
              <ControlInput
                type="number"
                className={input}
                step={k === "Cooldown" ? 1 : "any"}
                value={value[k]}
                onChange={(e) => patch({ [k]: Number(e.target.value) })}
              />
            </label>
          ))}
        </div>
        <p className="my-2 text-xs text-fg-muted">{t("Zero disables limits. Cooldown is in seconds.")}</p>
        <label>
          <ControlInput
            type="checkbox"
            checked={value.Trusted}
            onChange={(e) => patch({ Trusted: e.target.checked })}
          />{" "}
          {t("Require server attestation")}
        </label>
      </details>
    </>
  );
}

function Editor({ tenant }: { tenant: string }) {
  const { confirm, confirmation } = useConfirm();
  const t = useText();
  const [tab, setTab] = useState("settings");
  const [boards, setBoards] = useState<Board[]>([]);
  const [events, setEvents] = useState<string[]>([]);
  const [b, set] = useState(fresh);
  const [preview, show] = useState<Preview>();
  const [note, notify] = useState("");
  const [busy, lock] = useState(false);
  const [player, select] = useState("");
  const [reason, explain] = useState("");
  const [amount, adjust] = useState(0);
  const [generation, reset] = useState(0);
  useEffect(() => {
    if (!b.ID || (tab !== "standings" && tab !== "analytics")) return;
    let active = true;
    api.boards<Preview>(tenant, "/preview", {
      ...b, Starts: b.Starts || "0001-01-01T00:00:00Z", Ends: b.Ends || "0001-01-01T00:00:00Z",
    }).then(result => { if (active) show(result); })
      .catch(() => { if (active) notify("Could not load standings preview"); });
    return () => { active = false; };
  }, [tenant, tab, b]);
  useEffect(() => {
    let alive = true;
    Promise.all([api.boards<Board[]>(tenant), api.eventOptions(tenant, "", true)])
      .then(([list, opts]) => {
        if (alive) {
          setBoards(list);
          setEvents(opts.map((o) => o.value));
        }
      })
      .catch(() => {
        if (alive) notify("Could not load leaderboards");
      });
    return () => {
      alive = false;
    };
  }, [tenant]);
  function edit(next: Board) {
    set(next);
    setTab("settings");
    show(undefined);
    notify("");
    select("");
    explain("");
    reset((g) => g + 1);
  }
  function patch(part: Partial<Board>) {
    set({ ...b, ...part });
    show(undefined);
    notify("");
  }
  async function run(action: string) {
    lock(true);
    notify("");
    try {
      const data = {
        ...b,
        Starts: b.Starts || "0001-01-01T00:00:00Z",
        Ends: b.Ends || "0001-01-01T00:00:00Z",
      };
      if (action === "preview") show(await api.boards<Preview>(tenant, "/preview", data));
      else if (action === "save") {
        const saved = await api.boards<Board>(tenant, "", data, b.ID ? "PUT" : "POST");
        setBoards((old) => [saved, ...old.filter((x) => x.ID !== saved.ID)]);
        edit(saved);
        notify("Leaderboard saved");
      } else {
        if (action !== "rebuild")
          await api.boards(tenant, action === "adjust" ? "/adjust" : "/ban", {
            Player: player,
            BoardID: b.ID,
            Reason: reason,
            Amount: amount,
            Banned: action === "ban",
          });
        await api.boards(tenant, "/rebuild", {}, "POST", "&id=" + encodeURIComponent(b.ID));
        show(await api.boards<Preview>(tenant, "/preview", data));
        notify("Standings refreshed");
      }
    } catch {
      notify("Check permissions, rules and unique slug. Reload if another admin edited this board.");
    } finally {
      lock(false);
    }
  }
  return (
    <div className="grid items-start gap-5 xl:grid-cols-[240px_1fr]">
      {confirmation}
      <aside className={panel}>
        <button className={button + " w-full"} disabled={busy} onClick={() => edit(fresh())}>
          {t("New leaderboard")}
        </button>
        {boards.map((x) => (
          <button
            key={x.ID}
            disabled={busy}
            className={
              "block w-full rounded-lg p-2 text-start " +
              (b.ID === x.ID ? "bg-accent/10 text-accent" : "hover:bg-surface-2")
            }
            onClick={() => edit(x)}
          >
            <strong>{x.Name}</strong>
            <small className="block">
              {t(x.Active ? "Active" : "Draft")} · {x.Slug}
            </small>
          </button>
        ))}
      </aside>
      <fieldset disabled={busy} className="min-w-0 space-y-4">
        <Tabs label={t("Leaderboard")} value={tab} onChange={setTab}
          items={[["settings", "Settings"], ["standings", "Standings"], ["analytics", "Analytics"], ["moderation", "Player moderation"]]
            .map(([value, label]) => ({ value, label: t(label) }))} />
        {tab === "settings" && <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            void run((e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") || "save");
          }}
        >
          <section className={panel}>
            <div className={grid}>
              {(["Name", "Slug", "Timezone"] as const).map((k) => (
                <label key={k}>
                  {t(k)}
                  <ControlInput
                    className={input}
                    required
                    pattern={k === "Slug" ? "[a-z0-9][a-z0-9_\\-]{0,79}" : undefined}
                    value={b[k]}
                    onChange={(e) => patch({ [k]: e.target.value })}
                  />
                </label>
              ))}
              <label>
                {t("Ranking period")}
                <ControlSelect
                  className={input}
                  value={b.Period}
                  onChange={(e) => patch({ Period: e.target.value })}
                >
                  {["all", "daily", "weekly", "monthly", "custom"].map((v) => (
                    <option key={v} value={v}>
                      {t(v)}
                    </option>
                  ))}
                </ControlSelect>
              </label>
              <label>
                {t("Scoring algorithm")}
                <ControlSelect
                  className={input}
                  value={b.Algorithm}
                  onChange={(e) => patch({ Algorithm: e.target.value })}
                >
                  {["SUM", "MAX", "MIN", "AVG", "COUNT", "UNIQUE_COUNT", "LAST"].map((v) => (
                    <option key={v} value={v}>
                      {t(v)}
                    </option>
                  ))}
                </ControlSelect>
              </label>
              {(["Starts", "Ends"] as const).map((k) => (
                <label key={k}>
                  {t(k)} (UTC)
                  <ControlInput
                    type="datetime-local"
                    required={b.Period === "custom"}
                    className={input}
                    value={b[k].startsWith("0001") ? "" : b[k].slice(0, 16)}
                    onChange={(e) => patch({ [k]: e.target.value ? e.target.value + ":00Z" : "" })}
                  />
                </label>
              ))}
            </div>
            <div className="flex flex-wrap gap-5">
              {(["Active", "Ascending", "Public"] as const).map((k) => (
                <label key={k}>
                  <ControlInput
                    type="checkbox"
                    checked={b[k]}
                    onChange={(e) => patch({ [k]: e.target.checked })}
                  />{" "}
                  {t(k)}
                </label>
              ))}
            </div>
            {b.ID && (
              <code className="text-xs">
                {b.ID} · v{b.Version}
              </code>
            )}
          </section>
          {b.Rules.map((r, i) => (
            <section className={panel} key={generation + "-" + i + "-" + b.Rules.length}>
              <div className="flex items-center justify-between">
                <strong>
                  {t("Scoring rule")} {i + 1}
                </strong>
                {b.Rules.length > 1 && (
                  <button
                    className={button}
                    type="button"
                    onClick={() => patch({ Rules: b.Rules.filter((_, n) => n !== i) })}
                  >
                    {t("Remove rule")}
                  </button>
                )}
              </div>
              <RuleEditor
                tenant={tenant}
                events={events}
                value={r}
                change={(next) => patch({ Rules: b.Rules.map((v, n) => (n === i ? next : v)) })}
              />
            </section>
          ))}
          <div className="flex flex-wrap gap-3">
            <button type="button" className={button} onClick={() => patch({ Rules: [...b.Rules, rule()] })}>
              {t("Add rule")}
            </button>
            <button className={button} value="preview">
              {t("Preview scores")}
            </button>
            <button className="rounded-lg bg-accent px-5 py-2 text-white" value="save">
              {t("Save leaderboard")}
            </button>
            {b.ID && (
              <button type="button" className={button} onClick={() => run("rebuild")}>
                {t("Rebuild standings")}
              </button>
            )}
          </div>
        </form>}
        {(tab === "standings" || tab === "analytics") && <section className={panel}>
          <div className="flex items-center justify-between gap-3">
            <strong>{t(tab === "standings" ? "Standings" : "Score distribution")}</strong>
            <button type="button" className={button} disabled={!b.ID} onClick={() => void run("preview")}>{t("Refresh preview")}</button>
          </div>
          {!b.ID && <p className="text-sm text-fg-muted">{t("Save leaderboard")}</p>}
          {tab === "analytics" && preview && <>
            <p className="text-sm text-fg-muted">{t("Top player scores")} · {preview.total_players.toLocaleString()}</p>
            <BarBreakdown data={preview.top.map(row => ({ label: row.player_id, value: row.score }))} />
          </>}
        </section>}
        <p role="status">{note && t(note)}</p>
        {preview && tab === "standings" && (
          <section className={panel}>
            <strong>
              {t("Ranked players")} · {preview.total_players}
            </strong>
            {preview.top.map((row) => (
              <button
                type="button"
                className="flex w-full justify-between gap-2 text-sm"
                key={row.player_id}
                onClick={() => select(row.player_id)}
              >
                <span>#{row.rank}</span>
                <code>{row.player_id}</code>
                <strong>{row.score}</strong>
              </button>
            ))}
          </section>
        )}
        {b.ID && tab === "moderation" && (
          <details open className={panel}>
            <summary>{t("Player moderation")}</summary>
            <div className={grid}>
              <label>
                {t("Player ID")}
                <ControlInput className={input} value={player} onChange={(e) => select(e.target.value)} />
              </label>
              <label>
                {t("Adjustment")}
                <ControlInput
                  className={input}
                  type="number"
                  value={amount}
                  onChange={(e) => adjust(Number(e.target.value))}
                />
              </label>
              <label>
                {t("Reason")}
                <ControlInput className={input} value={reason} onChange={(e) => explain(e.target.value)} />
              </label>
            </div>
            {["adjust", "ban", "unban"].map((action) => (
              <button
                key={action}
                disabled={!player || !reason.trim()}
                className={button}
                onClick={async () => {
                  if (await confirm({ title: t(action), description: player, confirmLabel: t(action), danger: action === "ban" })) void run(action);
                }}
              >
                {t(action)}
              </button>
            ))}
          </details>
        )}
      </fieldset>
    </div>
  );
}

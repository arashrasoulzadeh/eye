"use client";

import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { Card, CardHeader } from "./Card";
import { translate, useLanguage } from "./LanguageContext";
import { useTimeRange } from "./TimeRangeContext";

type Condition = { event: string; min_count: number };

export function AdvancedCohortPreview({ tenantId }: { tenantId: string }) {
  return <Preview key={tenantId} tenantId={tenantId} />;
}
function Preview({ tenantId }: { tenantId: string }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { from, to } = useTimeRange();
  const [conditions, setConditions] = useState<Condition[]>([{event:"",min_count:1}]);
  const [mode,setMode] = useState<"all"|"any">("all");
  const [state,setState] = useState<{key:string;count?:number;error?:boolean;busy?:boolean}>();
  const controller = useRef<AbortController | null>(null);
  const key = JSON.stringify([tenantId,from,to,mode,conditions]);
  useEffect(() => () => { controller.current?.abort(); }, [key]);
  const scoped = !!tenantId && to > 0 && from >= 0 && to >= from && to-from <= 31*86400000;
  const valid = scoped && conditions.every(c=>!!c.event.trim() && new TextEncoder().encode(c.event).length<=1024 &&
    Number.isInteger(c.min_count) && c.min_count>=1 && c.min_count<=100000) &&
    new Set(conditions.map(c=>c.event)).size===conditions.length;
  const current = state?.key===key ? state : undefined;
  function edit(index:number, changes:Partial<Condition>) {
    setConditions(old=>old.map((c,i)=>i===index?{...c,...changes}:c));
  }
  async function run() {
    if(!valid || current?.busy)return;
    controller.current?.abort();
    const request=new AbortController();
    controller.current=request;
    setState({key,busy:true});
    try {
      const result=await api.cohorts.preview(tenantId,from,to,mode,conditions,request.signal);
      if(!request.signal.aborted) {
        if(!Number.isSafeInteger(result.sessions)||result.sessions<0) throw Error();
        setState({key,count:result.sessions});
      }
    } catch { if(!request.signal.aborted)setState({key,error:true}); }
  }
  return <Card className="mt-6">
    <CardHeader title={t("Advanced cohort preview")} />
    <form className="space-y-4 p-5 text-sm" onSubmit={e=>{e.preventDefault();void run();}}>
      <p className="text-fg-muted">{t("Combine up to five event-count conditions in the selected time range. This preview does not save or change membership.")}</p>
      <label className="block">{t("Match conditions")}
        <select value={mode} onChange={e=>setMode(e.target.value==="any"?"any":"all")} className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2">
          <option value="all">{t("All conditions (AND)")}</option>
          <option value="any">{t("Any condition (OR)")}</option>
        </select>
      </label>
      {conditions.map((c,i)=><fieldset key={i} className="grid min-w-0 gap-2 rounded border border-border p-3 sm:grid-cols-2">
        <legend className="px-1">{t("Event condition")} {i+1}</legend>
        <label className="min-w-0">{t("Event name")}
          <input value={c.event} onChange={e=>edit(i,{event:e.target.value})} maxLength={1024} className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"/>
        </label>
        <label>{t("Min count")}
          <input type="number" min={1} max={100000} value={Number.isNaN(c.min_count)?"":c.min_count} onChange={e=>edit(i,{min_count:e.target.valueAsNumber})} className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"/>
        </label>
        {conditions.length>1&&<button type="button" className="text-start text-danger" onClick={()=>setConditions(old=>old.filter((_,index)=>index!==i))}>{t("Remove event condition")} {i+1}</button>}
      </fieldset>)}
      <div className="flex flex-wrap gap-3">
        <button type="button" disabled={conditions.length>=5} onClick={()=>setConditions(old=>[...old,{event:"",min_count:1}])} className="rounded border border-border px-3 py-2 disabled:opacity-50">{t("Add event condition")}</button>
        <button type="submit" disabled={!valid||current?.busy} className="rounded bg-accent px-3 py-2 text-accent-fg disabled:opacity-50">{t("Preview matching sessions")}</button>
      </div>
      {!scoped&&<p role="status">{t("Cohort preview requires a tenant and a time range of at most 31 days.")}</p>}
      {current?.busy&&<p role="status">{t("Calculating cohort preview…")}</p>}
      {current?.error&&<p role="alert">{t("Cohort preview unavailable.")}</p>}
      {current?.count!==undefined&&<p role="status">{t("Matching session count")}: {current.count.toLocaleString(language)}</p>}
      <p className="text-xs text-fg-muted">{t("Only retained raw events with nonempty session IDs are counted. Conditions do not require a particular event order.")}</p>
    </form>
  </Card>;
}

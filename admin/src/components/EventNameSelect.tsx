"use client";

import { useCallback } from "react";
import { RemoteSelect } from "./RemoteSelect";
import { translate, useLanguage } from "./LanguageContext";
import { api } from "@/lib/api";

export function EventNameSelect({ id, value, onChange, tenant, from, to }: {
  id?: string; value: string; onChange: (value: string) => void; tenant: string; from: number; to: number;
}) {
  const { language } = useLanguage();
  const load = useCallback(async (search: string) => {
    const rows = await api.eventOptions(tenant, search, false, { from_ts: from, to_ts: to });
    return rows.map(row => ({ value: row.value }));
  }, [tenant, from, to]);
  return <RemoteSelect key={JSON.stringify([tenant, from, to])} id={id} value={value}
    onChange={onChange} loadOptions={load} placeholder={translate("Search event names", language)} />;
}

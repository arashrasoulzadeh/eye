"use client";

import { useEffect, useState } from "react";
import { Combobox, type ComboOption } from "./DesignSystem";
import { translate, useLanguage } from "./LanguageContext";

export function RemoteSelect({ id, value, onChange, loadOptions, placeholder }: {
  id?: string;
  value: string;
  onChange: (value: string) => void;
  loadOptions: (search: string) => Promise<ComboOption[]>;
  placeholder: string;
}) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [enabled, setEnabled] = useState(false);
  const [search, setSearch] = useState("");
  const [options, setOptions] = useState<ComboOption[]>([]);
  const [failed, setFailed] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    const timer = window.setTimeout(() => {
      setFailed(false);
      loadOptions(search).then(rows => { if (active) setOptions(rows); })
        .catch(() => { if (active) { setOptions([]); setFailed(true); } });
    }, 250);
    return () => { active = false; window.clearTimeout(timer); };
  }, [enabled, search, loadOptions, revision]);
  return <div onFocusCapture={() => setEnabled(true)}>
    <Combobox id={id} selectionOnly value={value} onChange={onChange} options={options}
      onSearch={setSearch} placeholder={placeholder} emptyMessage={t("No results")} />
    {failed && <p role="alert" className="text-xs text-danger">{t("Could not load options.")}{" "}
      <button type="button" onClick={() => setRevision(n => n + 1)} className="underline">{t("Retry")}</button></p>}
  </div>;
}

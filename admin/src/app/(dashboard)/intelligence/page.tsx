"use client";

import { useEffect, useId, useState } from "react";
import { PageHeader, Tabs } from "@/components/DesignSystem";
import { IntelligenceModelOperations } from "@/components/IntelligenceModelOperations";
import { IntelligenceOverview } from "@/components/IntelligenceOverview";
import { IntelligenceProfiles, IntelligenceTraining, IntelligenceModels, IntelligenceQuality } from "@/components/IntelligencePanels";
import { JourneyGeneration } from "@/components/JourneyGeneration";
import { useTenant } from "@/components/TenantContext";
import { translate, useLanguage } from "@/components/LanguageContext";

const tabs = [
  ["overview", "Overview"], ["profiles", "Profiles & labels"], ["training", "Training"],
  ["models", "Models"], ["quality", "Quality & alerts"], ["journey", "Journey simulator"],
] as const;

export default function IntelligencePage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { tenantId, loading } = useTenant();
  const [tab, setTab] = useState<string>("overview");
  useEffect(() => {
    const read = () => {
      const requested = new URLSearchParams(window.location.search).get("tab");
      setTab(tabs.some(([value]) => value === requested) ? requested! : "overview");
    };
    read();
    window.addEventListener("popstate", read);
    return () => window.removeEventListener("popstate", read);
  }, []);
  function changeTab(value: string) {
    setTab(value);
    const url = new URL(window.location.href);
    url.searchParams.set("tab", value);
    window.history.pushState(window.history.state, "", url);
  }
  const id = useId();
  return (
    <div className="space-y-5">
      <PageHeader title={t("Intelligence")} description={t("Review behavioral signals, models and data quality.")} />
      <Tabs label={t("Intelligence")} value={tab} onChange={changeTab} panelId={id}
        items={tabs.map(([value, label]) => ({ value, label: t(label) }))} />
      <div role="tabpanel" id={id} aria-labelledby={`${id}-tab-${tabs.findIndex(([value]) => value === tab)}`}>
        {tab === "overview" ? loading ? <p role="status">{t("Loading…")}</p> : tenantId ? <IntelligenceOverview key={tenantId} tenant={tenantId} onNavigate={changeTab} /> : <p>{t("Select tenant")}</p> : tab === "journey" ? <JourneyGeneration /> :
          loading ? <p role="status">{t("Loading…")}</p> : !tenantId ? <p>{t("Select tenant")}</p> :
          tab === "profiles" ? <IntelligenceProfiles key={tenantId} tenant={tenantId} /> :
          tab === "training" ? <IntelligenceTraining key={tenantId} tenant={tenantId} /> :
          tab === "models" ? <div className="space-y-4"><IntelligenceModels key={tenantId} tenant={tenantId} /><details><summary className="cursor-pointer text-accent">{t("Model operations")}</summary><IntelligenceModelOperations /></details></div> :
          <IntelligenceQuality key={tenantId} tenant={tenantId} />}
      </div>
    </div>
  );
}

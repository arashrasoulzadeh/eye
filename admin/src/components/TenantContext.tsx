"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { api, type Tenant } from "@/lib/api";
import { loadAllTenants, TENANT_DIRECTORY_CHANGED } from "@/lib/tenant-directory";

type TenantContextValue = {
  tenants: Tenant[];
  tenantId: string;
  setTenantId: (value: string) => void;
  loading: boolean;
  error: boolean;
  refreshTenants: () => void;
};

const TenantContext = createContext<TenantContextValue | null>(null);
const STORAGE_KEY = "eye.admin.tenant";

export function TenantProvider({ children }: { children: React.ReactNode }) {
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantIdState] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(false);
  const [revision, setRevision] = useState(0);

  const refreshTenants = useCallback(() => {
    setLoading(true);
    setError(false);
    setRevision(value => value + 1);
  }, []);

  useEffect(() => {
    window.addEventListener(TENANT_DIRECTORY_CHANGED, refreshTenants);
    return () => window.removeEventListener(TENANT_DIRECTORY_CHANGED, refreshTenants);
  }, [refreshTenants]);

  useEffect(() => {
    let active = true;
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored) setTenantIdState(stored);
    loadAllTenants(api.tenants.listPage).then((available) => {
      if (!active) return;
      setTenants(available);
      const selected = window.localStorage.getItem(STORAGE_KEY) || "";
      if (selected && !available.some(item => item.ID === selected)) {
        window.localStorage.removeItem(STORAGE_KEY);
        setTenantIdState("");
      } else {
        setTenantIdState(selected);
      }
    }).catch(() => {
      if (active) setError(true);
    }).finally(() => {
      if (active) setLoading(false);
    });
    return () => { active = false; };
  }, [revision]);

  const setTenantId = useCallback((value: string) => {
    if (value === tenantId) return;
    setTenantIdState(value);
    if (value) window.localStorage.setItem(STORAGE_KEY, value);
    else window.localStorage.removeItem(STORAGE_KEY);
    window.dispatchEvent(new CustomEvent("eye-tenant-change", { detail: value }));
    window.location.reload();
  }, [tenantId]);

  const value = useMemo(() => ({ tenants, tenantId, setTenantId, loading, error, refreshTenants }),
    [tenants, tenantId, setTenantId, loading, error, refreshTenants]);
  return <TenantContext.Provider value={value}>{children}</TenantContext.Provider>;
}

export function useTenant() {
  const value = useContext(TenantContext);
  return value || { tenants: [], tenantId: "", setTenantId: () => undefined, loading: false, error: false, refreshTenants: () => undefined };
}

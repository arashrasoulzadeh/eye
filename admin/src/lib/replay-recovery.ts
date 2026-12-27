export type ReplayRecovery = {
  tenant: string;
  from: number;
  to: number;
  id: string;
  status: "uncertain" | "unconfirmed";
};

export const REPLAY_RECOVERY_KEY = "eye.admin.replay-recovery.v1";

// Only restore operations that can be retried with their original identity
// and exact time range. The server still enforces authorization on retry.
export function readReplayRecovery(raw: string | null): ReplayRecovery | null {
  if (!raw) return null;
  try {
    const value = JSON.parse(raw);
    if (!value || typeof value !== "object" || typeof value.tenant !== "string" ||
        !value.tenant.trim() || value.tenant.length > 256 ||
        typeof value.id !== "string" || !/^[a-f0-9]{32}$/.test(value.id) ||
        !Number.isSafeInteger(value.from) || !Number.isSafeInteger(value.to) ||
        value.from < 0 || value.to > 8_640_000_000_000_000 || value.from >= value.to ||
        (value.status !== "uncertain" && value.status !== "unconfirmed")) return null;
    const { tenant, from, to, id, status } = value;
    return { tenant, from, to, id, status };
  } catch {
    return null;
  }
}

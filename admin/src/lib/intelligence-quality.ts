export function normalizeQuality(value: Record<string, unknown>) {
  const number = (key: string, goKey: string) => {
    const n = Number(value[key] ?? value[goKey] ?? 0);
    return Number.isFinite(n) ? n : 0;
  };
  return {
    status: String(value.status ?? value.Status ?? ""),
    coverage_score: number("coverage_score", "CoverageScore"),
    profiles: number("profiles", "Profiles"),
    events: number("events", "Events"),
    sessions: number("sessions", "Sessions"),
    missing_identity: number("missing_identity", "MissingIdentity"),
    missing_features: number("missing_features", "MissingFeatures"),
    duplicate_users: number("duplicate_users", "DuplicateUsers"),
  };
}

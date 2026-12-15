export type AnomalyBucket = { bucket: number; count: number };
export type AnomalyEvidence = {
  latest: AnomalyBucket;
  baseline: AnomalyBucket[];
  threshold: number;
  direction: "increase" | "decrease";
};

function record(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === "object" && !Array.isArray(value)
    ? value as Record<string, unknown> : null;
}

function readBucket(value: unknown): AnomalyBucket | null {
  const item = record(value);
  if (!item) return null;
  const { bucket, count } = item;
  if (typeof bucket !== "number" || !Number.isSafeInteger(bucket) || bucket < 0 ||
      bucket > 8_640_000_000_000 || typeof count !== "number" || !Number.isSafeInteger(count) || count < 0) return null;
  return { bucket, count };
}

// Reject absent or inconsistent evidence, including responses from older
// servers. Snapshot timestamps are seconds, not the event-time range.
export function readAnomalyEvidence(value: unknown, observedCount: number): AnomalyEvidence | null {
  const source = record(value);
  if (!source) return null;
  const { threshold, direction } = source;
  const latest = readBucket(source.latest);
  if (!latest || latest.count !== observedCount || typeof threshold !== "number" ||
      !Number.isFinite(threshold) || threshold < 0 ||
      (direction !== "increase" && direction !== "decrease") ||
      !Array.isArray(source.baseline) || source.baseline.length < 2) return null;
  const baseline: AnomalyBucket[] = [];
  let previous = -1;
  for (const raw of source.baseline) {
    const sample = readBucket(raw);
    if (!sample || sample.bucket <= previous || sample.bucket >= latest.bucket) return null;
    baseline.push(sample);
    previous = sample.bucket;
  }
  const mean = baseline.reduce((sum, sample) => sum + sample.count, 0) / baseline.length;
  if (direction === "increase" ? latest.count <= mean : latest.count >= mean) return null;
  return { latest, baseline, threshold, direction };
}

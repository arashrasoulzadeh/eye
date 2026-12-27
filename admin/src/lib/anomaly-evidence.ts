export type AnomalyBucket = { bucket: number; count: number };
export type AnomalyPeer = { event_name: string; z_score: number; direction: "increase" | "decrease" };
export type AnomalyEvidence = {
  peers?: AnomalyPeer[];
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
  const result: AnomalyEvidence = { latest, baseline, threshold, direction };
  if (Array.isArray(source.peers) && source.peers.length > 0 && source.peers.length <= 3) {
    const peers: AnomalyPeer[] = [];
    for (const raw of source.peers) {
      const peer = record(raw);
      if (!peer || typeof peer.event_name !== "string" || !peer.event_name.trim() ||
          typeof peer.z_score !== "number" || !Number.isFinite(peer.z_score) ||
          (peer.direction !== "increase" && peer.direction !== "decrease") ||
          peers.some(item => item.event_name === peer.event_name)) return result;
      peers.push({ event_name: peer.event_name, z_score: peer.z_score, direction: peer.direction });
    }
    result.peers = peers;
  }
  return result;
}

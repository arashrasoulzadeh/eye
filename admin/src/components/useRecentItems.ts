"use client";

import { useCallback, useEffect, useRef, useState } from "react";

const HIGHLIGHT_MS = 3000;
const MAX_SEEN = 10000;

/** Track arrivals between snapshots without highlighting the initial history. */
export function useRecentItems() {
  const [recent, setRecent] = useState<ReadonlySet<string>>(() => new Set());
  const scope = useRef<string | null>(null);
  const seen = useRef(new Set<string>());
  const deadlines = useRef(new Map<string, number>());
  const timer = useRef<number | undefined>(undefined);

  const schedule = useCallback(function schedule() {
    window.clearTimeout(timer.current);
    const now = Date.now();
    for (const [id, deadline] of deadlines.current) {
      if (deadline <= now) deadlines.current.delete(id);
    }
    setRecent(new Set(deadlines.current.keys()));
    if (deadlines.current.size) {
      const next = Math.min(...deadlines.current.values());
      timer.current = window.setTimeout(schedule, Math.max(0, next - now));
    }
  }, []);

  const observe = useCallback((key: string, ids: string[]) => {
    const initial = scope.current !== key;
    if (initial) {
      scope.current = key;
      seen.current.clear();
      deadlines.current.clear();
    }
    const now = Date.now();
    for (const id of ids) {
      if (!seen.current.has(id)) {
        seen.current.add(id);
        if (!initial) deadlines.current.set(id, now + HIGHLIGHT_MS);
      }
    }
    while (seen.current.size > MAX_SEEN) {
      const oldest = seen.current.values().next().value;
      if (oldest === undefined) break;
      seen.current.delete(oldest);
    }
    schedule();
  }, [schedule]);

  useEffect(() => () => window.clearTimeout(timer.current), []);
  return { recent, observe };
}

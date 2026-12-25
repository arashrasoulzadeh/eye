"use client";

import { useEffect, useRef, useState } from "react";

type Status = "idle" | "copied" | "error";

/** Keep clipboard confirmation truthful and ignore stale writes after reset. */
export function useClipboardFeedback(clearAfter?: number) {
  const [status, setStatus] = useState<Status>("idle");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const revision = useRef(0);

  function reset() {
    revision.current++;
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
    setStatus("idle");
  }

  useEffect(() => () => {
    revision.current++;
    if (timer.current !== null) clearTimeout(timer.current);
  }, []);

  async function copy(value: string) {
    reset();
    const id = revision.current;
    try {
      await navigator.clipboard.writeText(value);
      if (revision.current !== id) return;
      setStatus("copied");
      if (clearAfter !== undefined) timer.current = setTimeout(() => setStatus("idle"), clearAfter);
    } catch {
      if (revision.current === id) setStatus("error");
    }
  }

  return { status, copy, reset };
}

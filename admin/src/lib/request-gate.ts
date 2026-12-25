import { useState } from "react";

/** Ignore out-of-order results and invalidate in-flight requests on teardown. */
export function createRequestGate() {
  let version = 0;
  return {
    begin: () => ++version,
    isCurrent: (id: number) => version === id,
    invalidate: () => { version++; },
  };
}

export function useRequestGate() {
  const [gate] = useState(createRequestGate);
  return gate;
}

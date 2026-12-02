import { checkCancellation } from "./receipt";

export type ReceiptRetryPolicy = {
  maxRetries?: number;
  baseDelayMs?: number;
  maxDelayMs?: number;
  maxElapsedMs?: number;
};

export function normalizeRetryPolicy(options?: ReceiptRetryPolicy): Required<ReceiptRetryPolicy> | undefined {
  if (options === undefined) return;
  const policy = { maxRetries: options.maxRetries ?? 2, baseDelayMs: options.baseDelayMs ?? 250, maxDelayMs: options.maxDelayMs ?? 5000, maxElapsedMs: options.maxElapsedMs ?? 30000 };
  for (const [name, value] of Object.entries(policy)) {
    const min = name === "maxRetries" ? 0 : 1;
    const max = name === "maxRetries" ? 10 : 120000;
    if (!Number.isSafeInteger(value) || value < min || value > max) throw new Error("invalid receiptRetry." + name);
  }
  if (policy.baseDelayMs > policy.maxDelayMs) throw new Error("receiptRetry.baseDelayMs exceeds maxDelayMs");
  return policy;
}

export async function retryWait(delay: number, signal?: AbortSignal): Promise<void> {
  checkCancellation(signal);
  await new Promise<void>((resolve, reject) => {
    const cleanup = () => { clearTimeout(timer); signal?.removeEventListener("abort", abort); };
    const abort = () => { cleanup(); reject(new Error("receipt flush cancelled")); };
    const timer = setTimeout(() => { cleanup(); resolve(); }, delay);
    signal?.addEventListener("abort", abort, { once: true });
    if (signal?.aborted) abort();
  });
  checkCancellation(signal);
}

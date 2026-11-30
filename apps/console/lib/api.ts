import { en as t } from "@/i18n/en";
export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public code: string,
    public retryAfter?: number,
  ) {
    super(message);
  }
}
// The console waits this long for a reply, its body included.
const replyTimeout = 30000;
export async function api<T>(
  path: string,
  body?: unknown,
  method = body === undefined ? "GET" : "POST",
  signal?: AbortSignal,
): Promise<T> {
  const controller = new AbortController();
  const abort = () => controller.abort();
  if (signal?.aborted) controller.abort();
  signal?.addEventListener("abort", abort, { once: true });
  let timedOut = false;
  const timeout = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, replyTimeout);
  try {
    const response = await fetch(path, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: controller.signal,
      cache: "no-store",
    });
    const data = await response.json().catch(() => ({}));
    // A body an abort cut short is no reply, not an empty one.
    if (controller.signal.aborted)
      throw controller.signal.reason ?? new DOMException("The request was aborted.", "AbortError");
    if (!response.ok)
      throw new ApiError(
        data.error?.message || `Request failed (${response.status})`,
        response.status,
        data.error?.code || "request_failed",
        Number(
          data.error?.retry_after || response.headers.get("Retry-After"),
        ) || undefined,
      );
    return data as T;
  } catch (error) {
    // The browser words this abort "signal is aborted without reason".
    if (timedOut) throw new ApiError(t.requestTimedOut, 0, "request_timeout");
    throw error;
  } finally {
    clearTimeout(timeout);
    signal?.removeEventListener("abort", abort);
  }
}
export function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}
export function money(micros: number, precise = false) {
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: 2,
    maximumFractionDigits: precise ? 6 : 2,
  }).format((micros || 0) / 1e6);
}
// An upstream balance as the provider states it: an exact decimal string in
// its own currency. It is formatted from the string, never converted to USD
// or added to RelayPine's micro-USD amounts.
export function currencyAmount(value: string, currency: string) {
  if (!/^[0-9]{1,12}(\.[0-9]{1,6})?$/.test(value) || !/^[A-Z]{3}$/.test(currency))
    return `${value} ${currency}`;
  try {
    return new Intl.NumberFormat("en-US", {
      style: "currency",
      currency,
      minimumFractionDigits: 2,
      maximumFractionDigits: 6,
    }).format(value as Intl.StringNumericLiteral);
  } catch {
    return `${value} ${currency}`;
  }
}
export function count(n: number) {
  return new Intl.NumberFormat("en-US").format(n || 0);
}
// Whether a time the gateway sent is a real one. Go sends its zero time,
// 0001-01-01, for a time that never happened.
export const knownTime = (value?: string) => !!value && Date.parse(value) > 0;
export function date(value: string) {
  return new Date(value).toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
export const dollars = (value: unknown) => Math.round(Number(value) * 1e6);

import type { Credential, Endpoint, Proxy, RequestLog } from "./types";
import type { StatusTone } from "./status";

// A credential's health, derived from the requests the snapshot carries. The
// snapshot holds the latest 100 requests, so this is a statement about that
// window and never a live health check: the UI says so wherever it shows one.

// The five states the console prints for a key, in the order they win.
export type CredentialHealthKind =
  | "disabled"
  | "budget"
  | "failing"
  | "healthy"
  | "idle";

// Why a key cannot serve: its own switch, its host, or its egress.
export type CredentialBlocker = "key" | "host" | "proxy";

export interface CredentialRequest {
  id: string;
  model: string;
  created_at: string;
  /** The request's own status, as the gateway recorded it. */
  status: string;
  /** The error this key met in this request, when it met one. */
  error_code?: string;
  /** "served" the request, "failed" while serving it, or was "rerouted" from. */
  outcome: "served" | "failed" | "rerouted";
}

export interface CredentialHealth {
  kind: CredentialHealthKind;
  tone: StatusTone;
  blocker?: CredentialBlocker;
  /** Every loaded request this key took part in, newest first. */
  requests: CredentialRequest[];
  /** How many loaded requests used this key, served or tried. */
  touched: number;
  /** How many of those met an error on this key. */
  failures: number;
  lastError?: { code: string; at: string };
  lastUsed?: string;
  /** A key an operator has to act on: it cannot serve, or its last use failed. */
  needsAttention: boolean;
}

// An attempt status that means the key refused the request, whatever error
// code the gateway recorded with it.
const refused = new Set(["failed_over", "failed", "error", "rejected"]);

/** The part each credential played in every loaded request, newest first. */
export function credentialRequestsById(
  requests: RequestLog[],
): Map<string, CredentialRequest[]> {
  const index = new Map<string, CredentialRequest[]>();
  const ordered = [...requests].sort(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
  );
  for (const request of ordered) {
    const entries = [...(request.attempts ?? [])];
    // A request that was not rerouted lists no attempts: the key that served
    // it is the one on the request, with the request's own error, if any.
    if (
      request.credential_id &&
      !entries.some((entry) => entry.credential_id === request.credential_id)
    )
      entries.push({
        credential_id: request.credential_id,
        status: "served",
        error_code: request.error_code,
      });
    for (const entry of entries) {
      if (!entry.credential_id) continue;
      const failed = !!entry.error_code || refused.has(entry.status);
      const list = index.get(entry.credential_id) ?? [];
      list.push({
        id: request.id,
        model: request.model,
        created_at: request.created_at,
        status: request.status,
        error_code: entry.error_code,
        outcome: !failed
          ? "served"
          : entry.credential_id === request.credential_id
            ? "failed"
            : "rerouted",
      });
      index.set(entry.credential_id, list);
    }
  }
  return index;
}

/** How much of a key's local cap is left; 0 when it is used up. */
export function localBudgetLeft(credential: Credential) {
  if (!credential.budget_micros) return Infinity;
  return Math.max(
    0,
    credential.budget_micros - credential.spent_micros - credential.held_micros,
  );
}

/**
 * The state of one key. `requests` is what `credentialRequestsById` collected
 * for it, newest first.
 */
export function credentialHealth({
  credential,
  host,
  proxy,
  requests,
}: {
  credential: Credential;
  host?: Endpoint;
  proxy?: Proxy;
  requests: CredentialRequest[];
}): CredentialHealth {
  const failures = requests.filter((request) => request.outcome !== "served");
  const lastError = failures[0]
    ? { code: failures[0].error_code ?? "", at: failures[0].created_at }
    : undefined;
  const base = {
    requests,
    touched: requests.length,
    failures: failures.length,
    lastError: lastError?.code ? lastError : undefined,
    lastUsed: requests[0]?.created_at,
  };
  const blocker: CredentialBlocker | undefined = !credential.enabled
    ? "key"
    : host && !host.enabled
      ? "host"
      : proxy && !proxy.enabled
        ? "proxy"
        : undefined;
  if (blocker)
    return {
      ...base,
      kind: "disabled",
      tone: "neutral",
      blocker,
      // A key switched off on purpose is not an outage; one stranded by its
      // host or its egress is.
      needsAttention: blocker !== "key",
    };
  if (localBudgetLeft(credential) <= 0)
    return { ...base, kind: "budget", tone: "warning", needsAttention: true };
  if (!requests.length)
    return { ...base, kind: "idle", tone: "neutral", needsAttention: false };
  if (requests[0].outcome !== "served")
    return { ...base, kind: "failing", tone: "danger", needsAttention: true };
  return { ...base, kind: "healthy", tone: "positive", needsAttention: false };
}

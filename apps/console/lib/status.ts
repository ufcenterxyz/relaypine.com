import { statusEn as s } from "@/i18n/status-en";
import type { RequestLog } from "./types";

// The one status vocabulary of the console: a tone the Status chip styles and
// a label it prints. Raw gateway values never reach the screen.
export type StatusTone = "positive" | "warning" | "danger" | "neutral";

export interface StatusValue {
  tone: StatusTone;
  label: string;
}

// An error code that describes the usage or its price, not the request: the
// reply reached the client, only the token totals or the charge are untrusted.
const usageErrors = new Set([
  "invalid_usage",
  "service_tier_unknown",
  "reconciliation_expired",
]);

export function requestStatus(request: RequestLog): StatusValue {
  // An error of the request itself makes it a failure even while its usage is
  // still being settled; the Errors filter counts it, so the chip says so
  // too. A usage error does not: the request went through, and its own status
  // already says what is known about the usage.
  if (
    request.error_code &&
    !usageErrors.has(request.error_code) &&
    ["pending_usage", "usage_unavailable", "in_progress", "unknown"].includes(
      request.status,
    )
  )
    return { tone: "danger", label: s.failed };
  switch (request.status) {
    case "completed":
    case "success":
      // A reply that went out but whose usage could not be trusted is not a
      // success: the row is in the Errors filter and carries an error code.
      return request.error_code
        ? { tone: "warning", label: s.usageUnavailable }
        : { tone: "positive", label: s.completed };
    case "failed":
    case "error":
      return { tone: "danger", label: s.failed };
    case "canceled":
      return { tone: "neutral", label: s.canceled };
    case "not_sent":
      return { tone: "warning", label: s.notSent };
    case "in_progress":
      return { tone: "neutral", label: s.inProgress };
    case "pending_usage":
      return { tone: "warning", label: s.billingPending };
    case "unknown":
      return { tone: "neutral", label: s.usageUnknown };
    case "usage_unavailable":
      return { tone: "warning", label: s.usageUnavailable };
    default:
      // A state the console does not know is shown as it came, never hidden.
      return { tone: "neutral", label: request.status };
  }
}

export function costStatus(status?: string): StatusValue {
  switch (status) {
    case "pending":
      return { tone: "warning", label: s.costPending };
    case "untracked":
      return { tone: "neutral", label: s.costUntracked };
    case "bounded":
      return { tone: "warning", label: s.costBounded };
    case "recorded":
      return { tone: "positive", label: s.costRecorded };
    default:
      return { tone: "neutral", label: status ?? "" };
  }
}

export function resourceStatus(
  enabled: boolean,
  kind: "resource" | "key" = "resource",
): StatusValue {
  if (kind === "key")
    return enabled
      ? { tone: "positive", label: s.keyActive }
      : { tone: "neutral", label: s.keyRevoked };
  return enabled
    ? { tone: "positive", label: s.enabled }
    : { tone: "neutral", label: s.disabled };
}

export function tenantStatus(status: string): StatusValue {
  return status === "active"
    ? { tone: "positive", label: s.tenantActive }
    : { tone: "warning", label: s.tenantSuspended };
}

// The Errors filter of a request list means an error code is set, whatever
// the request's own status says.
export function isErrorRequest(request: RequestLog): boolean {
  return !!request.error_code;
}

// Whether the status chip already tells the reader that the usage is not
// known. The tokens cell says it only when the chip does not, so one row
// never prints it twice.
export function chipExplainsUsage(request: RequestLog): boolean {
  const { label } = requestStatus(request);
  return label === s.usageUnknown || label === s.usageUnavailable;
}

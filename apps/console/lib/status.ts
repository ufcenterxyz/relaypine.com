import { statusEn as s } from "@/i18n/status-en";
import type { RequestLog } from "./types";

// The one status vocabulary of the console: a tone the Status chip styles and
// a label it prints. Raw gateway values never reach the screen.
export type StatusTone = "positive" | "warning" | "danger" | "neutral";

export interface StatusValue {
  tone: StatusTone;
  label: string;
}

export function requestStatus(request: RequestLog): StatusValue {
  // An error code makes the request a failure even while its usage is still
  // being settled; the Errors filter counts it, so the chip says so too.
  if (
    request.error_code &&
    ["pending_usage", "usage_unavailable", "in_progress", "unknown"].includes(
      request.status,
    )
  )
    return { tone: "danger", label: s.failed };
  switch (request.status) {
    case "completed":
    case "success":
      return { tone: "positive", label: s.completed };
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

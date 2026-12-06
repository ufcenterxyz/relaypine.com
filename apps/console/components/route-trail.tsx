"use client";
import { backupEn as b } from "@/i18n/backup-en";
import { statusEn as s } from "@/i18n/status-en";
import { usageEn as u } from "@/i18n/areas/usage-en";
import { backupVendors, servedByBackup } from "@/lib/backups";
import type { StatusValue } from "@/lib/status";
import type { RequestLog } from "@/lib/types";
import { useConsole } from "./console-provider";
import { Status } from "./shared";

// One line under a request in the administrator's table: the backup that
// served it, or how many routes were tried. Customers never see routing.
export function RouteHint({ request }: { request: RequestLog }) {
  const { state } = useConsole();
  if (state.surface !== "admin" || !state.user.operator) return null;
  const backup = servedByBackup(request, state.endpoints, state.credentials);
  const tried = request.attempts?.length ?? 1;
  if (!backup && tried < 2) return null;
  return (
    <span className="rp-usage-hint">
      {backup
        ? `${b.requestBackup} · ${backup.name}`
        : b.requestAttempts.replace("{count}", String(tried))}
    </span>
  );
}

// The state of one upstream attempt, in the console's status vocabulary.
function attemptStatus(status: string): StatusValue {
  switch (status) {
    case "failed_over":
      return { tone: "neutral", label: b.attemptRerouted };
    case "settled":
      return { tone: "positive", label: u.attemptServed };
    case "pending_usage":
    case "usage_pending":
      return { tone: "warning", label: u.attemptUsagePending };
    case "usage_recorded":
      return { tone: "positive", label: u.attemptUsageRecorded };
    case "usage_unavailable":
      return { tone: "warning", label: s.usageUnavailable };
    default:
      // A state the console does not know is never printed as it came: the
      // chip says so, and the value itself stays in the tooltip.
      return { tone: "neutral", label: u.attemptUnknown };
  }
}

// Every route tried for a rerouted request, oldest first.
export function RouteTrail({ request }: { request: RequestLog }) {
  const { state } = useConsole();
  if (state.surface !== "admin" || !state.user.operator || (request.attempts?.length ?? 0) < 2)
    return null;
  const label = (credentialID: string) => {
    const credential = state.credentials?.find((item) => item.id === credentialID);
    if (!credential)
      return (
        <span title={credentialID}>
          {u.credentialRemoved} ({credentialID.slice(0, 13)}…)
        </span>
      );
    const endpoint = state.endpoints?.find((item) => item.id === credential.endpoint_id);
    const vendor = backupVendors.find((item) => item.id === endpoint?.vendor);
    if (vendor) return `${b.requestBackup} · ${vendor.name}`;
    return endpoint ? `${credential.name} · ${endpoint.name}` : credential.name;
  };
  return (
    <section className="rp-request-trail">
      <h3 className="rp-request-label">{b.routesTried}</h3>
      <ol>
        {request.attempts!.map((attempt, index) => (
          <li key={`${attempt.credential_id}-${index}`}>
            <span className="rp-request-trail-route">
              <span className="rp-request-trail-index" aria-hidden="true">
                {index + 1}
              </span>
              {label(attempt.credential_id)}
            </span>
            <span className="rp-request-trail-state">
              {attempt.error_code && <code>{attempt.error_code}</code>}
              {/* The gateway's own value stays in the tooltip, as it does for
                  a request's status. */}
              <span className="rp-request-trail-status" title={attempt.status}>
                <Status {...attemptStatus(attempt.status)} />
              </span>
            </span>
          </li>
        ))}
      </ol>
      <p className="rp-request-note">{b.routeHelp}</p>
    </section>
  );
}

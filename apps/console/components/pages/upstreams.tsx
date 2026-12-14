"use client";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Button, Chip, Select, SelectItem, Skeleton, addToast } from "@heroui/react";
import { Edit3, LifeBuoy, Plus, Power, RefreshCw } from "lucide-react";
import { t, b, im, lm, ds, up } from "@/i18n";

import { localBudgetLeft } from "@/lib/credential-budget";
import { sourceLabels } from "@/lib/upstream-keys";
import { planStatus } from "@/lib/plan-status";
import { supportsBackup, upstreamRoutes } from "@/lib/upstream-routes";
import { ApiError, api, errorMessage } from "@/lib/api";
import {
  count,
  dateShort,
  dateTime,
  money,
  moneyExact,
  relativeTime,
  timeShort,
} from "@/lib/format";
import { requestStatus, resourceStatus, type StatusTone } from "@/lib/status";
import { backupRoutes, isBackup, type BackupRoute } from "@/lib/backups";
import {
  beijingWorkspace,
  deepSeekAddresses,
  deepSeekHost,
  hostNameAfterPreset,
  isDeepSeekEndpoint,
  isLegacyDeepSeekHost,
  vendorLabel,
} from "@/lib/vendors";
import type {
  BackupBalance,
  Credential,
  Endpoint,
  Proxy,
  ReportedLimit,
  RequestLog,
  UpstreamAccount,
  UpstreamBalance,
  UpstreamPlan,
} from "@/lib/types";
import { useConsole } from "../console-provider";
import { BackupForm } from "../backup-form";
import { UpstreamBalanceCell } from "../deepseek";
import { CredentialForm } from "../credential-form";
import { CredentialUsage } from "../credential-usage";
import { UpstreamAccounts } from "../upstream-accounts";
import { UpstreamPlans } from "../upstream-plans";
import {
  BusyButton,
  DataTable,
  Dialog,
  Empty,
  ErrorBox,
  FilterTabs,
  IconButton,
  InfoTip,
  ListToolbar,
  PageHeader,
  SearchInput,
  Status,
  Truncated,
  useUrlState,
} from "../shared";
import {
  ResourceForm,
  enabledField,
  type FormConfig,
  type FormValues,
} from "../resource-form";
import { VendorCell, modelList } from "./models-shared";

// A function, not a constant: its labels follow the active locale.
const hostProviders = () => [
  { key: "openai", label: t.openai },
  { key: "anthropic", label: t.anthropic },
  { key: "deepseek", label: ds.hostPreset },
  { key: "bailian", label: up.bailianHost },
];
// The official address and authentication each provider choice starts with.
const hostPresets: Record<string, { base_url: string; auth_mode: string }> = {
  openai: { base_url: "https://api.openai.com", auth_mode: "bearer" },
  anthropic: { base_url: "https://api.anthropic.com", auth_mode: "x-api-key" },
  deepseek: { base_url: deepSeekAddresses.openai, auth_mode: "bearer" },
  bailian: { base_url: "", auth_mode: "bearer" },
};
// Errors whose text the console words itself.
export function hostError(error: unknown) {
  if (error instanceof ApiError && error.code === "deepseek_host_requires_preset") return new Error(ds.hostRequiresPreset);
  if (error instanceof ApiError && error.code === "endpoint_provider_locked") return new Error(ds.providerLocked);
  if (error instanceof ApiError && error.code === "endpoint_origin_locked") return new Error(up.originLocked);
  return error;
}

// --- Credential health ----------------------------------------------------
// A credential's health, derived from the requests the snapshot carries. The
// snapshot holds the latest 100 requests, so this is a statement about that
// window and never a live health check: the UI says so wherever it shows one.

// The states the console prints for a key, in the order they win.
type CredentialHealthKind =
  | "disabled"
  | "budget"
  | "unmatched"
  | "failing"
  | "healthy"
  | "idle";

// Why a key cannot serve: its own switch, its host, or its egress.
type CredentialBlocker = "key" | "host" | "proxy";

interface CredentialRequest {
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

interface CredentialHealth {
  kind: CredentialHealthKind;
  tone: StatusTone;
  blocker?: CredentialBlocker;
  /** Every loaded request this key took part in, newest first. */
  requests: CredentialRequest[];
  /** How many loaded requests used this key, served or tried. */
  touched: number;
  /** How many of those met an error on this key. */
  failures: number;
  /** The newest failure on this key; its code is empty when the gateway
      recorded the attempt without one. */
  lastError?: { code: string; at: string };
  lastUsed?: string;
  /** A key an operator has to act on: it cannot serve, or its last use failed. */
  needsAttention: boolean;
}

// An attempt status that means the key refused the request, whatever error
// code the gateway recorded with it.
const refused = new Set(["failed_over", "failed", "error", "rejected"]);

/** The part each credential played in every loaded request, newest first. */
function credentialRequestsById(
  requests: RequestLog[],
): Map<string, CredentialRequest[]> {
  const index = new Map<string, CredentialRequest[]>();
  const ordered = [...requests].sort(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
  );
  for (const request of ordered) {
    // An unfinished request has no final outcome for the health indicator.
    if (request.status === "in_progress") continue;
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

/**
 * The state of one key. `requests` is what `credentialRequestsById` collected
 * for it, newest first.
 */
function credentialHealth({
  credential,
  host,
  proxy,
  requests,
  matched,
}: {
  credential: Credential;
  host?: Endpoint;
  proxy?: Proxy;
  requests: CredentialRequest[];
  matched: boolean;
}): CredentialHealth {
  const failures = requests.filter((request) => request.outcome !== "served");
  const base = {
    requests,
    touched: requests.length,
    failures: failures.length,
    lastError: failures[0]
      ? { code: failures[0].error_code ?? "", at: failures[0].created_at }
      : undefined,
    lastUsed: requests[0]?.created_at,
  };
  const blocker: CredentialBlocker | undefined = !credential.enabled
    ? "key"
    : !host?.enabled
      ? "host"
      : credential.proxy_id && !proxy?.enabled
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
  if (!matched)
    return { ...base, kind: "unmatched", tone: "warning", needsAttention: true };
  if (!requests.length)
    return { ...base, kind: "idle", tone: "neutral", needsAttention: false };
  if (requests[0].outcome !== "served")
    return { ...base, kind: "failing", tone: "danger", needsAttention: true };
  return { ...base, kind: "healthy", tone: "positive", needsAttention: false };
}

// The filters of this page, which also live in the address bar: the admin
// Overview links to ?filter=budget-used and ?filter=disabled-hosts.
const urlDefaults = { filter: "all", q: "", source: "all", plan: "" };
const upstreamFilterDefaults = { ...urlDefaults, tab: "" };
const filterKeys = ["all", "attention", "budget-used", "disabled-hosts"] as const;
type FilterKey = (typeof filterKeys)[number];
const filterLabels = (): Record<FilterKey, string> => ({
  all: up.filterAll,
  attention: up.filterAttention,
  "budget-used": up.filterBudgetUsed,
  "disabled-hosts": up.filterDisabledHosts,
});

const healthLabels = () => ({
  healthy: up.healthHealthy,
  failing: up.healthFailing,
  idle: up.healthIdle,
  budget: up.healthBudgetUsed,
  unmatched: up.healthUnmatched,
  disabled: up.healthDisabled,
} as const);

const plural = (one: string, many: string, n: number) =>
  n === 1 ? one : many.replace("{count}", count(n));

// Include reservations in the budget filter, just as in the health indicator.
const budgetUsedUp = (credential: Credential) => localBudgetLeft(credential) === 0;

// An identifier in a cell: enough of it to match the raw value a request
// detail prints, with the whole value in the tooltip.
const shortId = (id: string) => (id.length > 16 ? `${id.slice(0, 13)}…` : id);

// A name or label that may hold " · " segments: each segment stays whole and
// the only break falls before a separator, so no token splits and no line
// ends on a dot.
function Segments({ text }: { text: string }) {
  const parts = text.split(" · ");
  return (
    <>
      {parts.map((part, index) => (
        <span key={index}>
          {index > 0 && (
            <>
              {" "}
              <span className="rp-upstream-separator">{"· "}</span>
            </>
          )}
          <span className="rp-upstream-segment">{part}</span>
        </span>
      ))}
    </>
  );
}

interface CredentialRow {
  credential: Credential;
  host?: Endpoint;
  proxy?: Proxy;
  health: CredentialHealth;
}

function HealthCell({
  row,
  onOpen,
}: {
  row: CredentialRow;
  onOpen: (row: CredentialRow) => void;
}) {
  const { health, credential } = row;
  const succeeded = up.healthSucceeded
    .replace("{ok}", count(health.touched - health.failures))
    .replace("{total}", count(health.touched));
  const failed = up.healthFailed
    .replace("{failed}", count(health.failures))
    .replace("{total}", count(health.touched));
  const last = health.lastUsed
    ? up.healthLastUsed.replace("{when}", relativeTime(health.lastUsed))
    : "";
  // A Healthy key always says what share of its requests succeeded; the
  // failures it did meet are a second line, never a swap of the sentence.
  const detail =
    health.kind === "disabled"
      ? health.blocker === "host"
        ? up.healthHostDisabled
        : health.blocker === "proxy"
          ? up.healthProxyDisabled
          : up.healthKeyDisabled
      : health.kind === "budget"
        ? up.healthBudgetDetail
        : health.kind === "unmatched"
          ? up.healthUnmatchedDetail
          : health.kind === "idle"
            ? up.healthNoTraffic
            : health.kind === "failing"
              ? health.lastError?.code
                ? up.healthLastError
                    .replace("{code}", health.lastError.code)
                    .replace("{when}", relativeTime(health.lastError.at))
                : up.healthLastErrorNoCode.replace(
                    "{when}",
                    relativeTime(health.lastError?.at ?? health.lastUsed ?? ""),
                  )
              : succeeded;
  const second =
    health.kind === "failing"
      ? failed
      : health.kind === "healthy"
        ? health.failures > 0
          ? failed
          : last
        : health.touched
          ? succeeded
          : last;
  // A key that met an error keeps its failure share beside the success
  // sentence, so the two sentences never replace one another.
  const third =
    health.kind === "failing"
      ? ""
      : health.kind === "healthy"
        ? health.failures > 0
          ? last
          : ""
        : health.failures > 0
          ? failed
          : "";
  const body = (
    <>
      <Status tone={health.tone} label={healthLabels()[health.kind]} />
      <p className="rp-upstream-health-detail">{detail}</p>
      {second && <p className="rp-upstream-health-count">{second}</p>}
      {third && <p className="rp-upstream-health-count">{third}</p>}
    </>
  );
  // The visible label has to be part of the accessible name (WCAG 2.5.3), so
  // the state, its detail and the key's name are all named here.
  const name = [healthLabels()[health.kind], detail, second, third]
    .filter(Boolean)
    .concat(up.requestsTitle.replace("{name}", credential.name))
    .join(". ");
  return health.requests.length ? (
    <button
      type="button"
      className="rp-upstream-health"
      onClick={() => onOpen(row)}
      aria-label={name}
    >
      {body}
    </button>
  ) : (
    <div className="rp-upstream-health">{body}</div>
  );
}

function BudgetCell({ credential }: { credential: Credential }) {
  const spent = credential.spent_micros;
  const spentLine = (
    <p className="rp-upstream-budget-spent" title={moneyExact(spent)}>
      {up.budgetSpent.replace("{amount}", money(spent))}
    </p>
  );
  if (!credential.budget_micros)
    return (
      <div className="rp-upstream-budget">
        <p className="rp-upstream-budget-left">{t.unlimited}</p>
        {spentLine}
      </div>
    );
  const left = localBudgetLeft(credential);
  const used = Math.min(
    1,
    (credential.spent_micros + credential.held_micros) / credential.budget_micros,
  );
  const exhausted = left <= 0;
  const low = !exhausted && left < credential.budget_micros * 0.1;
  return (
    <div className="rp-upstream-budget">
      {exhausted && <Status tone="warning" label={up.budgetExhausted} />}
      {low && <Status tone="warning" label={up.budgetLow} />}
      {!exhausted && (
        <p className="rp-upstream-budget-left">
          {low
            ? up.budgetLeft.replace("{amount}", money(left))
            : money(left)}
        </p>
      )}
      <span
        className="rp-upstream-budget-bar"
        data-tone={exhausted ? "warning" : low ? "warning" : "default"}
        aria-hidden="true"
      >
        <span style={{ width: `${Math.round(used * 100)}%` }} />
      </span>
      {spentLine}
    </div>
  );
}

// The limits a key's provider last reported for the models it served. Empty
// reported limits add nothing.
function ReportedLimitsTip({ reported }: { reported: ReportedLimit[] }) {
  const shown = [...reported].sort(
    (a, b) =>
      (b.tokens ?? b.input_tokens ?? 0) - (a.tokens ?? a.input_tokens ?? 0),
  );
  if (shown.length === 0) return null;
  return (
    <span className="rp-upstream-reported">
      <InfoTip
        label={up.reportedLimitsLabel.replace("{count}", count(shown.length))}
        title={up.reportedLimitsTitle}
      >
        <ul className="rp-upstream-reported-list">
          {shown.map((limit) => (
            <li key={limit.model}>
              <span className="rp-upstream-limit-model">{limit.model}</span>
              <span>
                <b>{limit.requests ? count(limit.requests) : "—"}</b>{" "}
                {up.rpmShort}
              </span>
              {limit.input_tokens || limit.output_tokens ? (
                <>
                  <span>
                    <b>
                      {limit.input_tokens
                        ? count(limit.input_tokens)
                        : "—"}
                    </b>{" "}
                    {up.inputTpm}
                  </span>
                  <span>
                    <b>
                      {limit.output_tokens
                        ? count(limit.output_tokens)
                        : "—"}
                    </b>{" "}
                    {up.outputTpm}
                  </span>
                </>
              ) : (
                <span>
                  <b>{limit.tokens ? count(limit.tokens) : "—"}</b>{" "}
                  {up.tpmShort}
                </span>
              )}
              <span className="rp-upstream-limit-observed">
                {dateShort(limit.observed_at)}
              </span>
            </li>
          ))}
        </ul>
        <p>{lm.reportedTitle.replace("{date}", dateShort(shown[0].observed_at))}</p>
      </InfoTip>
    </span>
  );
}

// A key's local limits, and one button that opens the limits its provider
// last reported for the models it served.
function LimitsCell({
  credential,
  reported,
}: {
  credential: Credential;
  reported: ReportedLimit[];
}) {
  return (
    <div className="rp-upstream-limits">
      <div className="rp-upstream-limit-line">
        <span>
          <b>{count(credential.rpm)}</b> {up.rpmShort}
        </span>
        <span>
          <b>{count(credential.tpm)}</b> {up.tpmShort}
        </span>
        <span>
          <b>{count(credential.max_concurrency)}</b> {up.concurrencyShort}
        </span>
      </div>
      <ReportedLimitsTip reported={reported} />
    </div>
  );
}

// The requests behind a health cell: what this key did in the loaded window.
function CredentialRequestsDialog({
  row,
  onClose,
}: {
  row: CredentialRow;
  onClose: () => void;
}) {
  return (
    <Dialog
      isOpen
      onClose={onClose}
      size="2xl"
      title={up.requestsTitle.replace("{name}", row.credential.name)}
      description={up.requestsScope}
      className="rp-upstream-dialog"
      footer={
        <Button variant="light" onPress={onClose}>
          {t.close}
        </Button>
      }
    >
      {row.health.requests.length ? (
        <div className="rp-upstream-request-list">
          <div className="rp-upstream-request-row rp-upstream-request-head">
            <span>{t.model}</span>
            <span>{t.status}</span>
            <span>{up.outcome}</span>
            <span>{t.errorCode}</span>
            <span>{t.date}</span>
          </div>
          {row.health.requests.map((request) => (
            <div className="rp-upstream-request-row" key={`${request.id}-${request.outcome}`}>
              <span className="rp-upstream-request-model">{request.model}</span>
              <span>
                <Status {...requestStatus({ status: request.status } as RequestLog)} />
              </span>
              <span>
                {request.outcome === "served"
                  ? up.outcomeServed
                  : request.outcome === "failed"
                    ? up.outcomeFailed
                    : up.outcomeRerouted}
              </span>
              <span className="rp-upstream-request-code">
                {request.error_code || t.emptyValue}
              </span>
              <span className="rp-upstream-request-time">
                <time dateTime={request.created_at}>
                  {dateTime(request.created_at)}
                </time>
              </span>
            </div>
          ))}
        </div>
      ) : (
        <p className="text-sm text-default-500">{up.requestsEmpty}</p>
      )}
    </Dialog>
  );
}

// The primary button of a confirmation names the action. The dialog title
// already carries the whole name, so the button caps it and keeps the full
// label in its tooltip.
const ACTION_NAME_MAX = 24;
function actionName(name: string) {
  const trimmed = name.trim();
  return trimmed.length <= ACTION_NAME_MAX
    ? trimmed
    : `${trimmed.slice(0, ACTION_NAME_MAX - 1).trimEnd()}…`;
}

// A destructive confirmation that names the resource and states the impact.
// Confirm (shared) prints one paragraph; this page needs the impact list.
function DisableDialog({
  title,
  body,
  action,
  fullAction,
  impact,
  onConfirm,
  onClose,
}: {
  title: string;
  body: string;
  action: string;
  fullAction: string;
  impact: React.ReactNode;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const mounted = useRef(true);
  const cancelRef = useRef<HTMLButtonElement | null>(null);
  const errorRef = useRef<HTMLDivElement | null>(null);
  // A destructive confirmation opens on its safe action, not on the dialog.
  useEffect(() => {
    cancelRef.current?.focus();
  }, []);
  // Strict Mode unmounts and remounts every component once in development, so
  // the flag has to be set again by the effect itself; otherwise it stays
  // false and neither the close nor the error ever happens.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // A failed write keeps the dialog open and moves the focus to its error.
  useEffect(() => {
    if (error) errorRef.current?.focus();
  }, [error]);
  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={title}
      size="md"
      className="rp-modal max-h-[85dvh]"
      classNames={{ backdrop: "bg-[#080d16]/55" }}
      footer={
        <>
          <Button ref={cancelRef} variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton
            color="danger"
            busy={busy}
            title={fullAction}
            onPress={async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              try {
                await onConfirm();
                if (mounted.current) onClose();
              } catch (e) {
                if (mounted.current) setError(errorMessage(e));
                else addToast({ title: errorMessage(e), color: "danger" });
              } finally {
                if (mounted.current) setBusy(false);
              }
            }}
          >
            {action}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorRef} tabIndex={-1} className="rp-upstream-error">
          <ErrorBox message={error} />
        </div>
      )}
      <p className="text-sm leading-6 text-default-600">{body}</p>
      {impact}
    </Dialog>
  );
}

function showSaved() {
  addToast({ title: t.saved, color: "success", timeout: 2000, classNames: { base: "rp-upstream-saved" } });
}

export function Upstreams() {
  const { state, refresh } = useConsole();
  const router = useRouter();
  const search = useSearchParams();
  // Preserve bookmarks from the former combined keys and hosts page.
  const legacyTab = search.get("filter") === "disabled-hosts" ? "hosts"
    : Object.keys(urlDefaults).some((key) => search.has(key)) ? "keys" : "accounts";
  const tab = search.get("tab") ?? legacyTab;
  const accounts = state.upstream_accounts ?? [];
  const plans = state.upstream_plans ?? [];
  async function savePlan(input: UpstreamPlan) {
    try {
      const plan = await api<UpstreamPlan>("/api/admin/upstream-plans", input);
      await refresh();
      if (tab === "plans") showSaved();
      return plan;
    } catch (e) {
      if (e instanceof ApiError && e.code === "invalid_upstream_plan") throw new Error(up.planSaveError);
      if (e instanceof ApiError && e.code === "not_found") throw new Error(up.planUnavailable);
      throw e;
    }
  }
  if (tab === "keys" || tab === "hosts") {
    return <UpstreamKeys key={tab} hostsOnly={tab === "hosts"} plans={plans} />;
  }
  return (
    <>
      <PageHeader title={t.upstreamsTitle} description={t.upstreamsDescription} />
      <UpstreamNav tab={tab === "usage" ? "usage" : "accounts"} />
      {tab === "usage" ? (
        <CredentialUsage credentials={state.credentials ?? []} endpoints={state.endpoints ?? []} accounts={accounts} />
      ) : tab === "plans" ? (
        <UpstreamPlans
          plans={plans}
          accounts={accounts}
          credentials={state.credentials ?? []}
          onSelect={(id) => router.push(`/app/upstreams?tab=keys&source=plan_credits&plan=${encodeURIComponent(id)}`)}
          onSave={async (plan) => { await savePlan(plan); }}
        />
      ) : <UpstreamAccounts />}
    </>
  );
}

function UpstreamNav({ tab }: { tab: "accounts" | "keys" | "usage" | "hosts" }) {
  const tabs = { accounts: up.accountsTab, keys: up.credentialsTab, usage: up.usageTab, hosts: t.hosts };
  return (
    <nav className="rp-upstream-nav" aria-label={t.upstreams}>
      {Object.entries(tabs).map(([id, label]) => (
        <Link key={id} href={id === "accounts" ? "/app/upstreams" : "/app/upstreams?tab=" + id}
          aria-current={tab === id ? "page" : undefined}>
          {label}
        </Link>
      ))}
    </nav>
  );
}

function UpstreamKeys({ plans, hostsOnly }: { plans: UpstreamPlan[]; hostsOnly: boolean }) {
  const { state, refresh } = useConsole();
  const [filters, updateFilters] = useUrlState(upstreamFilterDefaults);
  const setFilters = (next: Partial<typeof urlDefaults>) =>
    updateFilters({ ...next, tab: hostsOnly ? "hosts" : "keys" });
  const ownerByKey = useMemo(() => {
    const owners = new Map<string, UpstreamAccount>();
    for (const account of state.upstream_accounts ?? [])
      for (const key of account.members) owners.set(key.credential_id, account);
    return owners;
  }, [state.upstream_accounts]);
  const [form, setForm] = useState<FormConfig | null>(null);
  const [credentialDialog, setCredentialDialog] = useState<{
    credential?: Credential;
  } | null>(null);
  const [disable, setDisable] = useState<{
    title: string;
    body: string;
    action: string;
    fullAction: string;
    impact: React.ReactNode;
    run: () => Promise<void>;
  } | null>(null);
  const [requestsDialog, setRequestsDialog] = useState<CredentialRow | null>(
    null,
  );
  const [busy, setBusy] = useState("");
  const [backupDialog, setBackupDialog] = useState<{
    backup?: BackupRoute;
  } | null>(null);
  // Backups have their own section; the generic tables list primary routes.
  const backups = backupRoutes(state.endpoints, state.credentials);
  const backupEndpointIDs = new Set(backups.map((route) => route.endpoint.id));
  const endpoints = (state.endpoints ?? []).filter((endpoint) => !isBackup(endpoint));
  const credentials = (state.credentials ?? []).filter(
    (credential) => !backupEndpointIDs.has(credential.endpoint_id),
  );
  const proxies = state.proxies ?? [];
  const [balances, setBalances] = useState<Record<string, BackupBalance>>({});
  const [loadedSignature, setLoadedSignature] = useState("");
  const [refreshingBalances, setRefreshingBalances] = useState(false);
  const fetchBalances = useCallback(
    (refresh: boolean) =>
      api<{ balances: BackupBalance[] }>("/api/admin/backups/balances", { refresh }).then((data) =>
        setBalances(Object.fromEntries(data.balances.map((balance) => [balance.vendor, balance]))),
      ),
    [],
  );
  // Read balances whenever a backup is added, removed or reconfigured.
  const backupSignature = hostsOnly ? "" : backups
    .map((route) => `${route.vendor}:${route.credential?.masked_key}:${route.credential?.proxy_id}:${route.endpoint.management_key}`)
    .join("|");
  useEffect(() => {
    if (!backupSignature) return;
    let active = true;
    fetchBalances(false)
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoadedSignature(backupSignature);
      });
    return () => {
      active = false;
    };
  }, [backupSignature, fetchBalances]);
  const balancesLoading = refreshingBalances || (!!backupSignature && loadedSignature !== backupSignature);
  async function refreshBalances() {
    setRefreshingBalances(true);
    try {
      await fetchBalances(true);
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setRefreshingBalances(false);
    }
  }
  // DeepSeek account balances, read through each key's own proxy.
  const deepSeekEndpointIDs = new Set(endpoints.filter(isDeepSeekEndpoint).map((endpoint) => endpoint.id));
  const deepSeekCredentials = credentials.filter((credential) => deepSeekEndpointIDs.has(credential.endpoint_id));
  const [upstreamBalances, setUpstreamBalances] = useState<Record<string, UpstreamBalance>>({});
  const [loadedUpstreamSignature, setLoadedUpstreamSignature] = useState("");
  const [refreshingUpstream, setRefreshingUpstream] = useState(false);
  const fetchUpstreamBalances = useCallback(
    (refresh: boolean) =>
      api<{ balances: UpstreamBalance[] }>("/api/admin/credentials/balances", { refresh }).then((data) =>
        setUpstreamBalances(
          Object.fromEntries((data.balances ?? []).filter((balance) => balance.credential_id).map((balance) => [balance.credential_id!, balance])),
        ),
      ),
    [],
  );
  // Read them whenever a DeepSeek key is added, removed, rotated or rerouted.
  const upstreamSignature = hostsOnly ? "" : deepSeekCredentials
    .map((credential) => `${credential.id}:${credential.endpoint_id}:${credential.masked_key}:${credential.proxy_id}`)
    .join("|");
  useEffect(() => {
    if (!upstreamSignature) return;
    let active = true;
    fetchUpstreamBalances(false)
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoadedUpstreamSignature(upstreamSignature);
      });
    return () => {
      active = false;
    };
  }, [upstreamSignature, fetchUpstreamBalances]);
  const upstreamLoading = refreshingUpstream || (!!upstreamSignature && loadedUpstreamSignature !== upstreamSignature);
  async function refreshUpstreamBalances() {
    setRefreshingUpstream(true);
    try {
      await fetchUpstreamBalances(true);
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setRefreshingUpstream(false);
    }
  }
  const routes = useMemo(() => upstreamRoutes(state), [state]);
  const needsModels = routes.primary.some((key) => !routes.available.has(key.id));

  // Health comes from the loaded requests, once for the whole page.
  const rows = useMemo<CredentialRow[]>(() => {
    const index = credentialRequestsById(state.requests ?? []);
    return credentials.map((credential) => {
      const host = endpoints.find((item) => item.id === credential.endpoint_id);
      const proxy = proxies.find((item) => item.id === credential.proxy_id);
      return {
        credential,
        host,
        proxy,
        health: credentialHealth({
          credential,
          host,
          proxy,
          requests: index.get(credential.id) ?? [],
          matched: routes.available.has(credential.id),
        }),
      };
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state.requests, state.credentials, state.endpoints, state.proxies, routes]);

  const activeFilters = filterKeys.filter((key) => hostsOnly ? key !== "budget-used" : key !== "disabled-hosts");
  const filter = (activeFilters as readonly string[]).includes(filters.filter)
    ? (filters.filter as FilterKey)
    : "all";
  const query = filters.q.trim().toLowerCase();
  const matchesQuery = useCallback(
    (row: CredentialRow) =>
      !query ||
      row.credential.name.toLowerCase().includes(query) ||
      (ownerByKey.get(row.credential.id)?.name ?? "").toLowerCase().includes(query) ||
      row.credential.id.toLowerCase().includes(query) ||
      (row.host?.name ?? "").toLowerCase().includes(query) ||
      row.credential.quota_group.toLowerCase().includes(query) ||
      (row.proxy?.name ?? "").toLowerCase().includes(query) ||
      row.credential.masked_key.toLowerCase().includes(query),
    [query, ownerByKey],
  );
  const matchesFilter = useCallback(
    (row: CredentialRow) => {
      if (filter === "attention") return row.health.needsAttention;
      if (filter === "budget-used") return budgetUsedUp(row.credential);
      if (filter === "disabled-hosts") return !!row.host && !row.host.enabled;
      return true;
    },
    [filter],
  );
  const labels = sourceLabels();
  const plansById = new Map(plans.map((plan) => [plan.id, plan]));
  const boundPlan = plansById.get(filters.plan);
  const source = hostsOnly ? "all" : filters.plan ? "plan_credits"
    : Object.hasOwn(labels, filters.source) ? filters.source : "all";
  // Linked keys inherit every funding method of the account. Older unlinked
  // records retain their existing labels until an account is assigned.
  function funding(key: Credential) {
    const account = ownerByKey.get(key.id);
    const ids = account ? account.plan_ids : key.plan_id ? [key.plan_id] : [];
    const metered = account ? account.metered : key.billing_source === "metered";
    const credits = ids.length > 0 || (!account && key.billing_source === "plan_credits");
    return { account, ids, metered, credits };
  }
  function matchesSource(key: Credential) {
    if (source === "all") return true;
    const { metered, credits, ids } = funding(key);
    if (source === "metered") return metered;
    if (source === "unclassified") return !credits && !metered;
    return credits && (!filters.plan || (filters.plan === "unlinked" ? !ids.length : ids.includes(filters.plan)));
  }
  const inSource = rows.filter(({ credential }) => matchesSource(credential));
  function fundingLabel(credential: Credential) {
    const { account, ids, metered, credits } = funding(credential);
    const methods = [metered && labels.metered, credits && !ids.length && labels.plan_credits]
      .filter(Boolean).join(" + ");
    return (
      <>
        <Link className="rp-funding-link" href={"/app/upstreams?tab=accounts&key=" + encodeURIComponent(credential.id)}>
          {account?.name ?? up.accountsUi.unassigned}
        </Link>
        {methods ? " · " + methods : !ids.length ? " · " + labels.unclassified : null}
        {ids.map((id) => {
          const plan = plansById.get(id);
          return (
            <span key={id}> · <button type="button" className="rp-funding-link"
              onClick={() => setFilters({ ...urlDefaults, source: "plan_credits", plan: id })}>
              {plan?.name ?? up.planUnavailable}
            </button>
            {plan?.archived && <span> · {up.plansUi.archived}</span>}
            {plan && planStatus(plan) !== "normal" && <span className="text-warning-700"> · {up.needsReview}</span>}
            </span>
          );
        })}
      </>
    );
  }
  const searched = inSource.filter(matchesQuery);
  const visibleRows = searched.filter(matchesFilter);
  const hostMatchesQuery = useCallback(
    (endpoint: Endpoint) =>
      !query ||
      endpoint.name.toLowerCase().includes(query) ||
      endpoint.base_url.toLowerCase().includes(query) ||
      endpoint.provider.toLowerCase().includes(query),
    [query],
  );
  const hostMatchesFilter = (endpoint: Endpoint) => {
    const own = inSource.filter((row) => row.host?.id === endpoint.id);
    if (filter === "attention")
      return !endpoint.enabled || own.some((row) => row.health.needsAttention);
    if (filter === "budget-used")
      return own.some((row) => budgetUsedUp(row.credential));
    if (filter === "disabled-hosts") return !endpoint.enabled;
    return true;
  };
  const searchedHosts = endpoints.filter(hostMatchesQuery);
  const visibleBackups = backups.filter((route) => source === "all" ||
    (route.credential && matchesSource(route.credential)));
  const visibleHosts = searchedHosts.filter(hostMatchesFilter);
  const attention = rows.filter((row) => row.health.needsAttention).length;
  const enabledHosts = endpoints.filter((endpoint) => endpoint.enabled).length;
  const enabledCredentials = credentials.filter((credential) => credential.enabled).length;

  async function save(path: string, body: unknown) {
    try {
      await api(`/api/admin/${path}`, body);
    } catch (e) {
      if (e instanceof ApiError && e.code === "invalid_plan_id") throw new Error(up.planUnavailable);
      throw e;
    }
    await refresh();
    showSaved();
  }
  async function toggleBackup(route: BackupRoute) {
    const enabled = !!route.credential?.enabled && route.endpoint.enabled;
    // proxy_id is authoritative on the backup API, so resend the saved exit.
    const run = () =>
      save("backups", { vendor: route.vendor, enabled: !enabled, proxy_id: route.credential?.proxy_id ?? "" });
    if (enabled) {
      const other = routes.backups.find((item) => item.vendor !== route.vendor);
      setDisable({
        title: up.disableBackupTitle.replace("{name}", route.name),
        body: up.disableBackupBody,
        action: up.disableBackupAction.replace("{name}", actionName(route.name)),
        fullAction: up.disableBackupAction.replace("{name}", route.name),
        impact: (
          <ul className="rp-upstream-impact">
            <li>
              {other
                ? up.disableBackupOther.replace("{name}", other.name)
                : up.disableBackupNoOther}
            </li>
          </ul>
        ),
        run,
      });
      return;
    }
    setBusy(route.endpoint.id);
    try {
      await run();
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setBusy("");
    }
  }
  function hostForm(endpoint?: Endpoint) {
    // Disabled credentials are still bound, including during discovery.
    const bound = endpoint && credentials.some((key) => key.endpoint_id === endpoint.id);

    // DeepSeek's addresses are fixed, and a saved host keeps its provider.
    const deepSeek = (values: FormValues) => values.provider === "deepseek";
    const bailian = (values: FormValues) => values.provider === "bailian";
    const legacy = (values: FormValues) =>
      (values.provider === "openai" || values.provider === "anthropic") && deepSeekHost(String(values.base_url));
    setForm({
      title: endpoint ? t.editHost : t.addHost,
      // An Add dialog names the action; an Edit dialog says "Save changes".
      submitLabel: endpoint ? t.save : t.addHost,
      // An Edit dialog never repeats the instructions for choosing a provider.
      description: endpoint ? up.editHostIntro : t.apiHostHelp,
      fields: [
        { key: "name", label: t.name, required: true },
        {
          key: "provider",
          label: t.provider,
          type: "select",
          options: hostProviders(),
          required: true,
          readOnly: !!endpoint,
          description: endpoint ? ds.providerLocked : undefined,
        },
        {
          key: "base_url",
          label: t.baseURL,
          required: true,
          readOnly: deepSeek,
          description: (values) => deepSeek(values)
            ? ds.hostLocked
            : [bailian(values) && up.bailianURL, bound && up.originLocked, legacy(values) && ds.legacyHostHelp].filter(Boolean).join(" "),
          validate: (value, values) => {
            if (bailian(values) && !beijingWorkspace(value)) return up.bailianURL;
            try {
              const url = new URL(value);
              if (!["https:", "http:"].includes(url.protocol)) return t.urlRequired;
              if (endpoint && bound && url.origin !== new URL(endpoint.base_url).origin)
                return up.originLocked;
            } catch {
              return t.urlRequired;
            }
          },
        },
        {
          key: "auth_mode",
          label: t.authMode,
          type: "select",
          readOnly: (values) => deepSeek(values) || bailian(values),
          options: [
            { key: "bearer", label: t.bearer },
            { key: "x-api-key", label: t.apiKeyHeader },
          ],
        },
        {
          key: "models",
          label: t.allowedModels,
          readOnly: bailian,
          description: (values) => bailian(values) ? up.bailianMapping : deepSeek(values) ? ds.hostAllowlistHelp : t.endpointModelsHelp,
        },
        enabledField(),
      ],
      initial: endpoint
        ? { ...endpoint, models: endpoint.models.join(", ") }
        : {
            name: "",
            provider: "openai",
            ...hostPresets.openai,
            models: "",
            enabled: true,
          },
      // A preset brings its address and authentication, and its default
      // name, if any, replaces only an empty name or a preset's default name.
      onChange: (key, value, values) =>
        key === "provider" && hostPresets[value]
          ? {
              ...values,
              ...hostPresets[value],
              models: value === "bailian" ? "deepseek-flash" : values.models === "deepseek-flash" ? "" : values.models,
              name: hostNameAfterPreset(String(values.name ?? ""), value),
            }
          : values,
      onSubmit: async (values) => {
        try {
          await save("endpoints", {
            // official is computed by the gateway and never saved.
            ...Object.fromEntries(Object.entries(values).filter(([key]) => key !== "official")),
            ...(deepSeek(values) ? hostPresets.deepseek : {}),
            id: endpoint?.id,
            models: bailian(values) ? ["deepseek-flash"] : modelList(values.models),
          });
        } catch (e) {
          throw hostError(e);
        }
      },
    });
  }
  function credentialForm(credential?: Credential) {
    setCredentialDialog({ credential });
  }
  // Evaluate each enabled model separately. Another key might cover only a
  // subset, and a backup is never interchangeable with a primary route.
  function routeImpact(removed: (key: Credential) => boolean) {
    const affected = routes.coverage.filter(({ keys }) => keys.some(removed));
    const lost = affected.filter(({ keys }) => keys.every(removed));
    if (!affected.length) return <li>{up.disableNoMatch}</li>;
    const backup = routes.backups[0];
    const possible = backup ? lost.filter(({ model }) => supportsBackup(model)) : [];
    return (
      <>
        <li>
          {lost.length
            ? plural(up.disableModelsOnlyOne, up.disableModelsOnly, lost.length)
            : up.disableNoModelsOnly}
          {lost.length > 0 && (
            <span className="rp-upstream-impact-names">
              {" "}{lost.map(({ model }) => model.id).join(", ")}
            </span>
          )}
        </li>
        {lost.length > 0 && (
          <li>
            {backup && possible.length
              ? up.disableBackupCovers
                  .replace("{name}", backup.name)
                  .replace("{models}", possible.map(({ model }) => model.id).join(", "))
              : up.disableNoBackup}
          </li>
        )}
        <li>{up.disableRouteCaveat}</li>
      </>
    );
  }
  function hostImpact(endpoint: Endpoint) {
    const own = credentials.filter(
      (credential) => credential.endpoint_id === endpoint.id && credential.enabled,
    );
    return (
      <ul className="rp-upstream-impact">
        {own.length > 0 && (
          <li>
            {plural(up.disableCredentialsStopOne, up.disableCredentialsStop, own.length)}{" "}
            <span className="rp-upstream-impact-names">
              {own.slice(0, 3).map((credential) => credential.name).join(", ")}
              {own.length > 3 &&
                ` ${up.disableAndMore.replace("{count}", count(own.length - 3))}`}
            </span>
          </li>
        )}
        {routeImpact((key) => key.endpoint_id === endpoint.id)}
      </ul>
    );
  }
  async function toggle(kind: "endpoints" | "credentials", row: Endpoint | Credential) {
    const run = async () => {
      try {
        await save(kind, Object.fromEntries(Object.entries({ ...row, enabled: !row.enabled }).filter(([key]) => key !== "official")));
      } catch (e) {
        throw hostError(e);
      }
    };
    if (row.enabled) {
      if (kind === "endpoints") {
        const endpoint = row as Endpoint;
        setDisable({
          title: up.disableHostTitle.replace("{name}", endpoint.name),
          body: up.disableHostBody,
          action: up.disableHostAction.replace("{name}", actionName(endpoint.name)),
          fullAction: up.disableHostAction.replace("{name}", endpoint.name),
          impact: hostImpact(endpoint),
          run,
        });
      } else {
        setDisable({
          title: up.disableCredentialTitle.replace("{name}", row.name),
          body: up.disableCredentialBody,
          action: up.disableCredentialAction.replace("{name}", actionName(row.name)),
          fullAction: up.disableCredentialAction.replace("{name}", row.name),
          impact: (
            <ul className="rp-upstream-impact">
              {routeImpact((key) => key.id === row.id)}
            </ul>
          ),
          run,
        });
      }
      return;
    }
    setBusy(row.id);
    try {
      await run();
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setBusy("");
    }
  }

  const credentialActions = (row: CredentialRow) => (
    <div className="rp-upstream-actions">
      <IconButton
        label={`${t.edit} ${row.credential.name}`}
        onPress={() => credentialForm(row.credential)}
      >
        <Edit3 size={16} />
      </IconButton>
      <IconButton
        label={`${row.credential.enabled ? t.disable : t.enable} ${row.credential.name}`}
        busy={busy === row.credential.id}
        onPress={() => void toggle("credentials", row.credential)}
      >
        <Power size={16} />
      </IconButton>
    </div>
  );
  const hostActions = (endpoint: Endpoint) => (
    <div className="rp-upstream-actions">
      <IconButton
        label={`${t.edit} ${endpoint.name}`}
        onPress={() => hostForm(endpoint)}
      >
        <Edit3 size={16} />
      </IconButton>
      <IconButton
        label={`${endpoint.enabled ? t.disable : t.enable} ${endpoint.name}`}
        busy={busy === endpoint.id}
        onPress={() => void toggle("endpoints", endpoint)}
      >
        <Power size={16} />
      </IconButton>
    </div>
  );
  const backupActions = (route: BackupRoute) => (
    <div className="rp-upstream-actions">
      <IconButton
        label={`${t.edit} ${route.name}`}
        onPress={() => setBackupDialog({ backup: route })}
      >
        <Edit3 size={16} />
      </IconButton>
      <IconButton
        label={`${route.credential?.enabled && route.endpoint.enabled ? t.disable : t.enable} ${route.name}`}
        busy={busy === route.endpoint.id}
        onPress={() => void toggleBackup(route)}
      >
        <Power size={16} />
      </IconButton>
    </div>
  );

  const credentialCells = (row: CredentialRow) => {
    const { credential, host, proxy } = row;
    return [
      <div key="name" className="rp-upstream-name">
        <p className="rp-upstream-name-text">
          <Truncated text={credential.name} />
        </p>
        <div className="rp-upstream-chips">
          {credential.quota_group ? (
            <span className="rp-upstream-chip" title={credential.quota_group}>
              <b>{up.groupChip}</b>
              <span>{credential.quota_group}</span>
            </span>
          ) : (
            <span className="rp-upstream-chip rp-upstream-chip-empty">
              {t.emptyValue}
            </span>
          )}
          <span className="rp-upstream-chip" title={proxy?.name ?? t.direct}>
            <b>{up.egressChip}</b>
            <span>{proxy?.name ?? t.direct}</span>
          </span>
        </div>
        <p className="rp-upstream-id" title={credential.id}>
          {shortId(credential.id)}
        </p>
      </div>,
      <div key="host" className="rp-upstream-host">
        <p className="rp-upstream-name-text">
          <Truncated text={host?.name ?? credential.endpoint_id} />
        </p>
        <code className="rp-upstream-secret">{credential.masked_key}</code>
        <p className="rp-upstream-source">{fundingLabel(credential)}</p>
        {host && !host.enabled && (
          <span className="rp-upstream-chip rp-upstream-chip-warn">
            {up.hostDisabledChip}
          </span>
        )}
        {proxy && !proxy.enabled && (
          <span className="rp-upstream-chip rp-upstream-chip-warn">
            {up.proxyDisabledChip}
          </span>
        )}
      </div>,
      <HealthCell key="health" row={row} onOpen={setRequestsDialog} />,
      <BudgetCell key="budget" credential={credential} />,
      ...(deepSeekCredentials.length
        ? [
            deepSeekEndpointIDs.has(credential.endpoint_id) ? (
              <UpstreamBalanceCell
                key="balance"
                balance={upstreamBalances[credential.id]}
                loading={upstreamLoading && !upstreamBalances[credential.id]}
              />
            ) : (
              <span key="balance" className="text-default-400">
                {im.notApplicable}
              </span>
            ),
          ]
        : []),
      <LimitsCell
        key="limits"
        credential={credential}
        reported={state.reported_limits?.[credential.id] ?? []}
      />,
      <span key="priority" className="rp-upstream-priority tabular-nums">
        {count(credential.priority)}
      </span>,
      <Status key="enabled" {...resourceStatus(credential.enabled)} />,
      <div key="actions">{credentialActions(row)}</div>,
    ];
  };

  return (
    <>
      <PageHeader
        title={t.upstreamsTitle}
        description={t.upstreamsDescription}
        action={
          <Button color="primary" startContent={<Plus size={15} />}
            onPress={() => hostsOnly ? hostForm() : credentialForm()}>
            {hostsOnly ? t.addHost : t.addCredential}
          </Button>
        }
      />
      <UpstreamNav tab={hostsOnly ? "hosts" : "keys"} />
      <p className="rp-upstream-summary">
        <a href={hostsOnly ? "#rp-upstream-hosts" : "#rp-upstream-credentials"}>
          {hostsOnly ? plural(up.hostCountOne, up.hostCount, endpoints.length)
            : plural(up.credentialCountOne, up.credentialCount, credentials.length)}
        </a>
        <span>
          {up.enabledOf
            .replace("{enabled}", count(hostsOnly ? enabledHosts : enabledCredentials))
            .replace("{total}", count(hostsOnly ? endpoints.length : credentials.length))}
        </span>
        {!hostsOnly && (source === "all" || visibleBackups.length > 0) && <a href="#rp-upstream-backups">
          {plural(up.backupCountOne, up.backupCount, visibleBackups.length)}
        </a>}
        {!hostsOnly && attention > 0 && (
          <button
            type="button"
            className="rp-upstream-summary-attention"
            aria-pressed={filter === "attention"}
            onClick={() =>
              setFilters({ ...urlDefaults, filter: filter === "attention" ? "all" : "attention" })
            }
          >
            {plural(up.attentionOne, up.attention, attention)}
          </button>
        )}
      </p>
      {!hostsOnly && needsModels && (
        <div className="mb-6 flex flex-wrap items-center justify-between gap-4 rounded-[3px] border border-default-200 p-5">
          <div>
            <h2 className="text-sm font-medium">{up.modelsNextStepTitle}</h2>
            <p className="mt-2 max-w-2xl text-sm leading-6 text-default-500">
              {up.modelsNextStepBody}
            </p>
          </div>
          <Button as={Link} href="/app/models" variant="bordered">
            {t.configureModels}
          </Button>
        </div>
      )}
      <div className="rp-upstream-toolbar">
      <ListToolbar
        summary={<span>
          {hostsOnly ? up.showingHosts.replace("{shown}", count(visibleHosts.length)).replace("{total}", count(endpoints.length))
            : up.showingCredentials.replace("{shown}", count(visibleRows.length)).replace("{total}", count(rows.length))}
        </span>}
      >
        <FilterTabs
          label={up.filterLabel}
          value={filter}
          onChange={(key) => setFilters({ filter: key })}
          options={activeFilters.map((key) => ({
            key,
            label: filterLabels()[key],
            count: hostsOnly
              ? searchedHosts.filter((host) => key === "all" || !host.enabled ||
                (key === "attention" && rows.some((row) => row.host?.id === host.id && row.health.needsAttention))).length
              : searched.filter((row) => key === "all" || (key === "attention" ? row.health.needsAttention : budgetUsedUp(row.credential))).length,
          }))}
        />
        {!hostsOnly && <Select
          aria-label={up.billingSource}
          className="rp-source-filter"
          size="sm"
          variant="bordered"
          selectedKeys={[source]}
          disallowEmptySelection
          onChange={(event) => setFilters({ source: event.target.value, plan: "" })}
        >
          {Object.entries({ all: up.allSources, ...labels }).map(([key, label]) => (
            <SelectItem key={key}>{label}</SelectItem>
          ))}
        </Select>}
        <SearchInput
          value={filters.q}
          onChange={(value) => setFilters({ q: value })}
          label={up.searchLabel}
          placeholder={hostsOnly ? up.searchHosts : up.searchPlaceholder}
          className="rp-upstream-search"
        />
      </ListToolbar>
      {!hostsOnly && filters.plan ? (
        <div className="rp-funding-filter">
          <span>{up.boundFilter} · {filters.plan === "unlinked" ? up.noPlanBinding : boundPlan?.name ?? up.planUnavailable}</span>
          <button type="button" className="rp-funding-link" onClick={() => setFilters({ plan: "", source: "plan_credits" })}>
            {up.clearPlanFilter}
          </button>
        </div>
      ) : source === "plan_credits" && inSource.some(({ credential }) => !funding(credential).ids.length) ? (
        <div className="rp-funding-filter">
          <button type="button" className="rp-funding-link" onClick={() => setFilters({ plan: "unlinked" })}>
            {up.selectUnbound}
          </button>
        </div>
      ) : null}
      </div>

      {!hostsOnly && <section id="rp-upstream-credentials" className="rp-upstream-section">
        <div className="rp-management-section-heading rp-upstream-section-heading">
          <h2>
            {t.credentials}
            <span>{count(visibleRows.length)}</span>
          </h2>
          <div className="rp-upstream-heading-tools">
            <InfoTip label={t.credentials} title={t.credentials}>
              <dl className="rp-upstream-help">
                {[
                  [up.healthTipTitle, up.healthTip],
                  [up.budgetTipTitle, up.budgetTip],
                  [up.quotaTipTitle, up.quotaTip],
                  [up.limitsTipTitle, up.limitsTip],
                ].map(([term, description]) => (
                  <div key={term}>
                    <dt>{term}</dt>
                    <dd>{description}</dd>
                  </div>
                ))}
              </dl>
            </InfoTip>
            {deepSeekCredentials.length > 0 && (
              <IconButton
                label={ds.balanceRefresh}
                busy={refreshingUpstream}
                onPress={() => void refreshUpstreamBalances()}
              >
                <RefreshCw size={16} />
              </IconButton>
            )}
            <IconButton label={t.addCredential} onPress={() => credentialForm()}>
              <Plus size={18} />
            </IconButton>
          </div>
        </div>
        <div
          className={`rp-upstream-table${
            deepSeekCredentials.length ? " rp-upstream-table-balance" : ""
          }`}
        >
        <DataTable
          caption={t.credentials}
          dense
          resetKey={`${filter}:${source}:${filters.plan}:${filters.q}`}
          columns={[
            t.name,
            t.endpoint,
            up.healthColumn,
            up.localBudget,
            ...(deepSeekCredentials.length ? [ds.balanceLabel] : []),
            lm.limits,
            { key: "priority", label: t.priority, align: "right" },
            t.status,
            { key: "actions", label: t.actions, className: "rp-upstream-actions-cell" },
          ]}
          rows={visibleRows.map(credentialCells)}
          mobileCard={(_row, index) => {
            const row = visibleRows[index];
            const { credential, host, proxy } = row;
            return (
              <div className="rp-upstream-card">
                <div className="rp-upstream-card-head">
                  <p className="rp-upstream-card-title">
                    <Segments text={credential.name} />
                  </p>
                  {credentialActions(row)}
                </div>
                <p className="rp-upstream-card-meta">
                  <Segments text={host?.name ?? credential.endpoint_id} />
                  {" · "}
                  <code>{credential.masked_key}</code>
                  {" · "}
                  {fundingLabel(credential)}
                </p>
                {/* The id is the only way to match the raw credential_id a
                    request detail prints. */}
                <p className="rp-upstream-id" title={credential.id}>
                  {shortId(credential.id)}
                </p>
                <div className="rp-upstream-chips">
                  {credential.quota_group ? (
                    <span className="rp-upstream-chip" title={credential.quota_group}>
                      <b>{up.groupChip}</b>
                      <span>{credential.quota_group}</span>
                    </span>
                  ) : (
                    <span className="rp-upstream-chip rp-upstream-chip-empty">
                      {t.emptyValue}
                    </span>
                  )}
                  <span className="rp-upstream-chip" title={proxy?.name ?? t.direct}>
                    <b>{up.egressChip}</b>
                    <span>{proxy?.name ?? t.direct}</span>
                  </span>
                  {host && !host.enabled && (
                    <span className="rp-upstream-chip rp-upstream-chip-warn">
                      {up.hostDisabledChip}
                    </span>
                  )}
                  {proxy && !proxy.enabled && (
                    <span className="rp-upstream-chip rp-upstream-chip-warn">
                      {up.proxyDisabledChip}
                    </span>
                  )}
                </div>
                <div className="rp-upstream-limit-line">
                  <span>
                    <b>{count(credential.rpm)}</b> {up.rpmShort}
                  </span>
                  <span>
                    <b>{count(credential.tpm)}</b> {up.tpmShort}
                  </span>
                  <span>
                    <b>{count(credential.max_concurrency)}</b> {up.concurrencyShort}
                  </span>
                  <span>
                    {t.priority} <b>{count(credential.priority)}</b>
                  </span>
                  <ReportedLimitsTip
                    reported={state.reported_limits?.[credential.id] ?? []}
                  />
                </div>
                <div className="rp-upstream-card-foot">
                  <Status {...resourceStatus(credential.enabled)} />
                  <HealthCell row={row} onOpen={setRequestsDialog} />
                  <BudgetCell credential={credential} />
                </div>
              </div>
            );
          }}
          footer={up.credentialsScope}
          empty={
            <Empty
              title={rows.length ? up.noMatches : t.noCredentials}
              body={rows.length ? up.noMatchesBody : t.noCredentialsBody}
              action={
                rows.length ? (
                  <Button
                    variant="bordered"
                    onPress={() => setFilters(urlDefaults)}
                  >
                    {up.clearFilters}
                  </Button>
                ) : (
                  <Button
                    color="primary"
                    startContent={<Plus size={15} />}
                    onPress={() => credentialForm()}
                  >
                    {t.addCredential}
                  </Button>
                )
              }
            />
          }
        />
        </div>
      </section>}

      {hostsOnly && <section id="rp-upstream-hosts" className="rp-upstream-section">
        <div className="rp-management-section-heading rp-upstream-section-heading">
          <h2>
            {t.hosts}
            <span>{count(visibleHosts.length)}</span>
          </h2>
          <div className="rp-upstream-heading-tools">
            <IconButton label={t.addHost} onPress={() => hostForm()}>
              <Plus size={18} />
            </IconButton>
          </div>
        </div>
        <div className="rp-upstream-table">
        <DataTable
          caption={t.hosts}
          resetKey={`${filter}:${source}:${filters.plan}:${filters.q}`}
          columns={[
            t.name,
            t.provider,
            up.auth,
            t.status,
            { key: "credentials", label: up.credentialsColumn, align: "right" },
            { key: "actions", label: t.actions, className: "rp-upstream-actions-cell" },
          ]}
          rows={visibleHosts.map((endpoint) => {
            const own = credentials.filter(
              (credential) => credential.endpoint_id === endpoint.id,
            );
            return [
              <div key="name" className="rp-upstream-host-name">
                <p className="rp-upstream-name-text">
                  <Truncated text={endpoint.name} />
                </p>
                {isDeepSeekEndpoint(endpoint) ? (
                  <div className="rp-upstream-urls">
                    <p>
                      <span>{up.urlOpenAIFormat}</span>
                      <code>{deepSeekAddresses.openai}</code>
                    </p>
                    <p>
                      <span>{up.urlAnthropicFormat}</span>
                      <code>{deepSeekAddresses.anthropic}</code>
                    </p>
                  </div>
                ) : (
                  <code className="rp-upstream-url">{endpoint.base_url}</code>
                )}
              </div>,
              <div key="provider">
                <VendorCell
                  provider={endpoint.provider}
                  detail={isDeepSeekEndpoint(endpoint) ? ds.hostFormats : undefined}
                />
                {isLegacyDeepSeekHost(endpoint) && (
                  <div className="mt-2">
                    <Chip radius="sm" size="sm" variant="flat" color="warning">
                      {ds.legacyHost}
                    </Chip>
                  </div>
                )}
              </div>,
              <span key="auth">
                {endpoint.auth_mode === "x-api-key" ? t.apiKeyHeader : t.bearer}
              </span>,
              <Status key="enabled" {...resourceStatus(endpoint.enabled)} />,
              <span key="credentials" className="rp-upstream-count tabular-nums">
                {count(own.length)}
                {own.some((credential) => !credential.enabled) && (
                  <small>
                    {up.enabledOf
                      .replace(
                        "{enabled}",
                        count(own.filter((credential) => credential.enabled).length),
                      )
                      .replace("{total}", count(own.length))}
                  </small>
                )}
              </span>,
              <div key="actions">{hostActions(endpoint)}</div>,
            ];
          })}
          mobileCard={(_row, index) => {
            const endpoint = visibleHosts[index];
            const own = credentials.filter(
              (credential) => credential.endpoint_id === endpoint.id,
            );
            return (
              <div className="rp-upstream-card">
                <div className="rp-upstream-card-head">
                  <p className="rp-upstream-card-title">
                    <Segments text={endpoint.name} />
                  </p>
                  {hostActions(endpoint)}
                </div>
                <p className="rp-upstream-card-meta">
                  {vendorLabel(endpoint.provider)}
                  {isDeepSeekEndpoint(endpoint) ? ` · ${ds.hostFormats}` : ""}
                  {" · "}
                  {endpoint.auth_mode === "x-api-key" ? t.apiKeyHeader : t.bearer}
                </p>
                <div className="rp-upstream-card-meta">
                  {isDeepSeekEndpoint(endpoint) ? (
                    <div className="rp-upstream-urls">
                      <p>
                        <span>{up.urlOpenAIFormat}</span>
                        <code>{deepSeekAddresses.openai}</code>
                      </p>
                      <p>
                        <span>{up.urlAnthropicFormat}</span>
                        <code>{deepSeekAddresses.anthropic}</code>
                      </p>
                    </div>
                  ) : (
                    <code>{endpoint.base_url}</code>
                  )}
                </div>
                <div className="rp-upstream-card-foot">
                  <Status {...resourceStatus(endpoint.enabled)} />
                  <span className="rp-upstream-count tabular-nums">
                    {plural(up.credentialCountOne, up.credentialCount, own.length)}
                  </span>
                </div>
              </div>
            );
          }}
          empty={
            <Empty
              title={endpoints.length ? up.noHostMatches : t.noHosts}
              body={endpoints.length ? up.noHostMatchesBody : t.noHostsBody}
              action={
                endpoints.length ? (
                  <Button
                    variant="bordered"
                    onPress={() => setFilters(urlDefaults)}
                  >
                    {up.clearFilters}
                  </Button>
                ) : (
                  <Button
                    color="primary"
                    startContent={<Plus size={15} />}
                    onPress={() => hostForm()}
                  >
                    {t.addHost}
                  </Button>
                )
              }
            />
          }
        />
        </div>
      </section>}

      {!hostsOnly && (source === "all" || visibleBackups.length > 0) && <section id="rp-upstream-backups" className="rp-upstream-section">
        <div className="rp-management-section-heading rp-upstream-section-heading">
          <h2>
            {b.section}
            <span>{count(visibleBackups.length)}</span>
          </h2>
          <div className="rp-upstream-heading-tools">
            {backups.length > 0 && (
              <IconButton
                label={b.refreshBalances}
                busy={refreshingBalances}
                onPress={() => void refreshBalances()}
              >
                <RefreshCw size={16} />
              </IconButton>
            )}
            {/* The empty state carries the one add action; a second one here
                would be the same button twice. */}
            {backups.length > 0 && backups.length < 2 && (
              <IconButton label={b.add} onPress={() => setBackupDialog({})}>
                <Plus size={18} />
              </IconButton>
            )}
          </div>
        </div>
        <p className="rp-upstream-backup-help">{b.sectionHelp}</p>
        {backups.length ? (
          <div className="rp-upstream-table">
          <DataTable
            caption={b.section}
            columns={[
              t.provider,
              up.upstreamSecret,
              b.balance,
              { key: "order", label: b.order, align: "right" },
              { key: "rpm", label: t.rpm, align: "right" },
              t.proxy,
              t.status,
              { key: "actions", label: t.actions, className: "rp-upstream-actions-cell" },
            ]}
            rows={visibleBackups.map((route) => [
              <div key="vendor" className="font-medium">{route.name}
                {route.credential && <p className="rp-upstream-source">{fundingLabel(route.credential)}</p>}
              </div>,
              <code key="secret" className="text-xs">
                {route.credential?.masked_key || t.emptyValue}
              </code>,
              <BackupBalanceCell key="balance" balance={balances[route.vendor]} loading={balancesLoading && !balances[route.vendor]} />,
              <span key="order" className="tabular-nums">{backups.indexOf(route) + 1}</span>,
              count(route.credential?.rpm ?? 0),
              proxies.find((p) => p.id === route.credential?.proxy_id)?.name || t.direct,
              <Status key="enabled" {...resourceStatus(!!route.credential?.enabled && route.endpoint.enabled)} />,
              <div key="actions">{backupActions(route)}</div>,
            ])}
            mobileCard={(_row, index) => {
              const route = visibleBackups[index];
              return (
                <div className="rp-upstream-card">
                  <div className="rp-upstream-card-head">
                    <p className="rp-upstream-card-title">{route.name}</p>
                    {backupActions(route)}
                  </div>
                  <p className="rp-upstream-card-meta">
                    <code>{route.credential?.masked_key || t.emptyValue}</code>
                    {route.credential && <> · {fundingLabel(route.credential)}</>}
                  </p>
                  <div className="rp-upstream-card-foot">
                    <Status
                      {...resourceStatus(
                        !!route.credential?.enabled && route.endpoint.enabled,
                      )}
                    />
                    <BackupBalanceCell
                      balance={balances[route.vendor]}
                      loading={balancesLoading && !balances[route.vendor]}
                    />
                  </div>
                </div>
              );
            }}
            empty={<span />}
          />
          </div>
        ) : (
          <div className="rp-upstream-backup-empty">
            <div>
              <h3>{up.backupsEmptyTitle}</h3>
              <p>{up.backupsEmptyBody}</p>
            </div>
            <Button color="primary" startContent={<Plus size={15} />} onPress={() => setBackupDialog({})}>
              {b.add}
            </Button>
          </div>
        )}
      </section>}

      {!hostsOnly && (source === "all" || visibleBackups.length > 0) && <div className="rp-console-inline-note">
        <LifeBuoy size={19} strokeWidth={1.6} />
        <div>
          <h2>{b.noteTitle}</h2>
          <p>
            {b.scopeNote} {b.spendNote}
          </p>
        </div>
      </div>}
      {backupDialog && (
        <BackupForm
          backup={backupDialog.backup}
          configured={backups.map((route) => route.vendor)}
          proxies={proxies}
          onClose={() => setBackupDialog(null)}
          onSave={async (body) => {
            await api("/api/admin/backups", body);
            await refresh();
            void fetchBalances(false).catch(() => undefined);
            addToast({ title: b.savedToast, color: "success" });
          }}
        />
      )}
      {credentialDialog && (
        <CredentialForm
          credential={credentialDialog.credential}
          account={credentialDialog.credential && ownerByKey.get(credentialDialog.credential.id)}
          credentials={credentials}
          endpoints={endpoints}
          proxies={proxies}
          onClose={() => setCredentialDialog(null)}
          onSave={(body) => save("credentials", body)}
          onAddHost={() => {
            setCredentialDialog(null);
            hostForm();
          }}
        />
      )}
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}
      {requestsDialog && (
        <CredentialRequestsDialog
          row={requestsDialog}
          onClose={() => setRequestsDialog(null)}
        />
      )}
      {disable && (
        <DisableDialog
          title={disable.title}
          body={disable.body}
          action={disable.action}
          fullAction={disable.fullAction}
          impact={disable.impact}
          onClose={() => setDisable(null)}
          onConfirm={disable.run}
        />
      )}
    </>
  );
}

// The latest vendor balance of one backup: the account balance when a
// management key is saved, and an OpenRouter key's own remaining cap.
export function BackupBalanceCell({ balance, loading }: { balance?: BackupBalance; loading: boolean }) {
  if (loading) return <Skeleton className="h-4 w-20 rounded-sm" />;
  if (!balance) return <span className="text-default-400">{t.emptyValue}</span>;
  const updated = b.balanceUpdated.replace("{time}", timeShort(balance.checked_at));
  const keyLimit =
    balance.key_limit_remaining_micros !== undefined
      ? b.keyLimitLeft.replace("{amount}", money(balance.key_limit_remaining_micros))
      : "";
  if (balance.error)
    return <p className="rp-upstream-balance-note text-warning-700 dark:text-warning-400">{balance.error}</p>;
  if (balance.balance_micros === undefined)
    return (
      <div className="rp-upstream-balance-note">
        {keyLimit && <p className="text-sm text-foreground tabular-nums">{keyLimit}</p>}
        <p>{b.balanceNeedsKey}</p>
      </div>
    );
  return (
    <div className="tabular-nums">
      <p>{money(balance.balance_micros)}</p>
      <p className="mt-1 text-xs text-default-500">{keyLimit || updated}</p>
    </div>
  );
}

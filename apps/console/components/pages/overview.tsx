"use client";
import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import Link from "next/link";
import { Button, Tooltip } from "@heroui/react";
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  Boxes,
  Check,
  Code2,
  Eye,
  KeyRound,
  Network,
  Plus,
  ReceiptText,
  Server,
  Users,
  Wallet,
  Waypoints,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { statusEn } from "@/i18n/status-en";
import { overviewEn as o } from "@/i18n/areas/overview-en";
import { count, dateShort, money, moneyExact, percent } from "@/lib/format";
import { isErrorRequest, requestStatus } from "@/lib/status";
import { isBackup } from "@/lib/backups";
import { isPriced, totalTokens as requestTokens } from "@/lib/images";
import type { Model, RequestLog, Snapshot } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  CopyButton,
  DataTable,
  DateText,
  Empty,
  Metric,
  MetricStrip,
  PageHeader,
  Truncated,
} from "../shared";
import {
  Integration,
  modelCount,
  sdkBaseURL,
  sdkLabel,
  sdkModels,
  sdkOrder,
} from "../marketing";
import {
  RequestDetailModal,
  RequestStatus,
  requestCharge,
} from "../request-detail";

// One bar per request for the latest 28, and the latest 8 as rows.
const CHART_BARS = 28;
const RECENT_ROWS = 8;
// The snapshot caps: 100 requests and 500 workspaces.
const REQUEST_CAP = 100;
const WORKSPACE_CAP = 500;
// An error rate above this share of the loaded requests needs attention.
const ERROR_RATE_LIMIT = 0.2;

const fill = (template: string, values: Record<string, string | number>) =>
  template.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ""));

const plural = (one: string, many: string, n: number) =>
  n === 1 ? one : fill(many, { count: count(n) });

// A request that finished without an error. The success rate and the chart's
// legend count the same thing, so the two never disagree.
const isCompleted = (request: RequestLog) =>
  !isErrorRequest(request) &&
  (request.status === "completed" || request.status === "success");

// A model the gateway can serve but that has no rates to charge with. A
// usage-only model is billed by its upstream, so it never needs rates here:
// the Models page's "Needs pricing" tab counts the same thing.
const needsPricing = (model: Model) =>
  model.billing_mode !== "usage_only" && !isPriced(model);

// The tokens of a request as text. "Usage unknown" is printed once per row:
// the status says it when the request's own status is unknown, so the tokens
// text says it otherwise.
const tokensText = (request: RequestLog) =>
  request.usage.known
    ? `${count(requestTokens(request.usage))} ${t.tokens}`
    : request.status === "unknown"
      ? "—"
      : statusEn.usageUnknown;

// The row's keyboard control. IconButton gives one string to both the tooltip
// and the accessible name, and the name has to carry the request id to be
// unique per row. Until IconButton takes an ariaLabel of its own (shared
// change request), the page renders the same button with a short tooltip.
function DetailsButton({
  label,
  onPress,
}: {
  label: string;
  onPress: () => void;
}) {
  return (
    <Tooltip content={t.details}>
      <Button
        aria-label={label}
        isIconOnly
        variant="light"
        size="sm"
        className="rp-icon-button"
        onPress={onPress}
      >
        <Eye size={16} />
      </Button>
    </Tooltip>
  );
}

// The hosts and credentials of the Upstreams page's own tables. Backup routes
// are listed there in a section of their own, so the counts here match it.
const primaryRoutes = (state: Snapshot) => {
  const hosts = (state.endpoints ?? []).filter(
    (endpoint) => !isBackup(endpoint),
  );
  const hostIDs = new Set(hosts.map((host) => host.id));
  return {
    hosts,
    credentials: (state.credentials ?? []).filter((credential) =>
      hostIDs.has(credential.endpoint_id),
    ),
  };
};

// A count with its total beside it: "7 / 8" on screen, "7 of 8" to a reader.
function OfTotal({ enabled, total }: { enabled: number; total: number }) {
  return (
    <>
      {count(enabled)}
      <span className="rp-overview-metric-total" aria-hidden="true">
        {" / "}
        {count(total)}
      </span>
      <span className="sr-only">
        {fill(o.enabledOfTotal, { enabled: count(enabled), total: count(total) })}
      </span>
    </>
  );
}

// The last 28 requests as bars, oldest to newest. Every number the panel
// prints counts the bars that are drawn, so the legend adds up.
function RequestActivity({
  requests,
  allWorkspaces,
}: {
  requests: RequestLog[];
  allWorkspaces: boolean;
}) {
  const recent = requests.slice(0, CHART_BARS).reverse();
  // The scale is the peak of everything loaded, not of the bars in view, so a
  // refresh that brings a taller request into the window does not rescale the
  // whole chart.
  const peak = Math.max(
    0,
    ...requests
      .filter((request) => request.usage.known)
      .map((request) => requestTokens(request.usage)),
  );
  const scaleMax = Math.max(1, peak);
  const completed = recent.filter(isCompleted).length;
  const errors = recent.filter(isErrorRequest).length;
  const others = recent.filter(
    (request) => !isCompleted(request) && !isErrorRequest(request),
  );
  const otherLabel =
    new Set(others.map((request) => request.status)).size === 1
      ? requestStatus(others[0]).label
      : o.legendOther;
  const tokens = recent.reduce(
    (n, request) =>
      n + (request.usage.known ? requestTokens(request.usage) : 0),
    0,
  );
  const withoutUsage = recent.filter((request) => !request.usage.known).length;
  const first = recent[0];
  const last = recent[recent.length - 1];
  const summary = fill(o.chartSummary, {
    count: count(recent.length),
    from: dateShort(first.created_at),
    to: dateShort(last.created_at),
    completed: count(completed),
    errors: count(errors),
    other: others.length ? `, ${count(others.length)} ${otherLabel}` : "",
    tokens: count(tokens),
    peak: peak ? `; the scale maximum is ${count(peak)} tokens` : "",
    unknown: withoutUsage
      ? `; ${count(withoutUsage)} requests have no usage`
      : "",
  });
  return (
    <section
      className="rp-console-activity-panel"
      aria-labelledby="request-activity-title"
    >
      <div className="rp-console-activity-heading">
        <div>
          <p className="rp-console-eyebrow">{c.trafficEyebrow}</p>
          <h2 id="request-activity-title">{c.requestActivity}</h2>
          <p className="rp-overview-chart-scope">
            {fill(allWorkspaces ? o.chartScopeAll : o.chartScope, {
              shown: count(recent.length),
              total: count(requests.length),
            })}
          </p>
        </div>
      </div>
      <div className="rp-console-activity-totals">
        <strong>{count(tokens)}</strong>
        <span>
          {fill(o.tokensInBars, { count: count(recent.length) })}
          {withoutUsage > 0 &&
            ` · ${fill(o.withoutUsage, { count: count(withoutUsage) })}`}
        </span>
      </div>
      <div
        className="rp-console-activity-chart"
        role="img"
        aria-label={summary}
      >
        <div className="rp-console-chart-grid" aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        {peak > 0 && (
          <span className="rp-overview-chart-peak" aria-hidden="true">
            {fill(o.peakTokens, { peak: count(peak) })}
          </span>
        )}
        <div className="rp-console-chart-bars">
          {recent.map((request) => {
            const known = request.usage.known;
            const error = isErrorRequest(request);
            const status = requestStatus(request);
            return (
              <div
                key={request.id}
                className={[
                  "rp-console-chart-column",
                  error ? "has-error" : "",
                  !known ? "is-unknown" : "",
                  !error && !isCompleted(request) ? "is-other" : "",
                ]
                  .filter(Boolean)
                  .join(" ")}
                title={`${request.model} · ${tokensText(request)} · ${status.label} · ${dateShort(request.created_at)}`}
              >
                {/* Usage that was never reported keeps its own mark, so a
                    request that also failed is drawn as both. */}
                {!known && <i className="rp-overview-chart-unknown" />}
                {(known || error) && (
                  <span
                    style={
                      known
                        ? {
                            height: `${(requestTokens(request.usage) / scaleMax) * 100}%`,
                          }
                        : undefined
                    }
                  />
                )}
              </div>
            );
          })}
        </div>
      </div>
      <div className="rp-console-chart-axis">
        <DateText value={first.created_at} />
        <DateText value={last.created_at} />
      </div>
      {/* The bars themselves, for a screen reader: the table below the panel
          shows the same requests, but not in this order or with these words. */}
      <ul className="sr-only">
        {recent.map((request) => (
          <li key={request.id}>
            {fill(o.chartRow, {
              time: dateShort(request.created_at),
              model: request.model,
              tokens: tokensText(request),
              status: requestStatus(request).label,
            })}
          </li>
        ))}
      </ul>
      <div className="rp-console-activity-footer">
        <span>
          <i />
          {count(completed)} {c.completedRequests}
        </span>
        <span>
          <i className="is-error" />
          {count(errors)} {c.failedRequests}
        </span>
        {others.length > 0 && (
          <span>
            <i className="is-other" />
            {count(others.length)} {otherLabel}
          </span>
        )}
      </div>
    </section>
  );
}

// The latest requests as rows. The row opens the request for a pointer; the
// Details button is the keyboard control.
function RecentRequests({
  requests,
  total,
  allWorkspaces,
  workspaceName,
  onOpen,
}: {
  requests: RequestLog[];
  total: number;
  allWorkspaces: boolean;
  workspaceName: (id: string) => string;
  onOpen: (request: RequestLog) => void;
}) {
  const tokensCell = (request: RequestLog) =>
    request.usage.known
      ? count(requestTokens(request.usage))
      : tokensText(request);
  // The name of the row action is unique per row: two requests of one model in
  // the same minute are told apart by the request id.
  const detailsLabel = (request: RequestLog) =>
    fill(o.detailsFor, {
      model: request.model,
      time: dateShort(request.created_at),
      id: request.id,
    });
  return (
    <DataTable
      caption={t.recentRequests}
      dense={allWorkspaces}
      columns={[
        { key: "time", label: o.time },
        ...(allWorkspaces
          ? [
              {
                key: "workspace",
                label: t.tenant,
                className: "rp-overview-col-workspace",
              },
            ]
          : []),
        { key: "model", label: t.model },
        { key: "status", label: t.status },
        { key: "tokens", label: t.tokens, align: "right" },
        { key: "charge", label: t.charge, align: "right" },
        { key: "details", label: t.details },
      ]}
      rows={requests.map((request) => [
        <DateText key="time" value={request.created_at} />,
        ...(allWorkspaces
          ? [
              <Truncated
                key="workspace"
                text={workspaceName(request.tenant_id)}
                className="max-w-44"
              />,
            ]
          : []),
        <span key="model" className="rp-overview-model">
          {/* A long model id, and the workspace printed under it at the narrow
              widths, are cut short with the whole value in the tooltip, so the
              Details column never leaves the table. */}
          <Truncated text={request.model} className="rp-overview-model-name" />
          {allWorkspaces && (
            <Truncated
              text={workspaceName(request.tenant_id)}
              className="rp-overview-model-workspace"
            />
          )}
        </span>,
        <RequestStatus key="status" request={request} />,
        <span key="tokens" className="tabular-nums">
          {tokensCell(request)}
        </span>,
        <span key="charge" className="font-mono text-xs">
          {requestCharge(request)}
        </span>,
        <DetailsButton
          key="details"
          label={detailsLabel(request)}
          onPress={() => onOpen(request)}
        />,
      ])}
      rowKeys={requests.map((request) => request.id)}
      onRowClick={(index) => onOpen(requests[index])}
      mobileCard={(_, index) => {
        const request = requests[index];
        return (
          <div className="rp-overview-request-card">
            <div className="rp-overview-request-card-body">
              <span className="rp-overview-request-card-model">
                {request.model}
              </span>
              {allWorkspaces && (
                <span className="rp-overview-request-card-workspace">
                  {workspaceName(request.tenant_id)}
                </span>
              )}
              <RequestStatus request={request} />
              <div className="rp-overview-request-card-meta">
                <DateText value={request.created_at} />
                <span>{tokensText(request)}</span>
                <span>{requestCharge(request)}</span>
              </div>
            </div>
            <DetailsButton
              label={detailsLabel(request)}
              onPress={() => onOpen(request)}
            />
          </div>
        );
      }}
      footer={fill(allWorkspaces ? o.tableScopeAll : o.tableScope, {
        shown: count(requests.length),
        total: count(total),
      })}
      empty={
        <Empty
          title={t.noRequests}
          body={t.noRequestsBody}
          action={
            <Button as={Link} href="/app/keys" variant="flat">
              {t.createKey}
            </Button>
          }
        />
      }
    />
  );
}

// The SDK base URLs of the workspace. Without a chart beside it the panel
// takes the full width and lists the endpoints side by side.
function EndpointsPanel({
  models,
  baseURL,
  wide = false,
}: {
  models: Model[];
  baseURL: string;
  wide?: boolean;
}) {
  const byApi = sdkModels(models);
  const enabled = models.filter((model) => model.enabled).length;
  return (
    <aside
      className={`rp-console-developer-panel${wide ? " rp-overview-endpoints-wide" : ""}`}
    >
      <div className="rp-console-panel-topline">
        <p className="rp-console-eyebrow">{c.developerResources}</p>
        <Code2 size={19} strokeWidth={1.6} />
      </div>
      <h2>{c.endpointTitle}</h2>
      <p className="rp-console-panel-description">{c.endpointBody}</p>
      <div className="rp-console-endpoint-list">
        {sdkOrder(byApi).map((provider) => (
          <div className="rp-console-endpoint" key={provider}>
            <div>
              <span>
                {sdkLabel(provider)}
                <small>{modelCount(byApi[provider].length)}</small>
              </span>
              <CopyButton value={sdkBaseURL(baseURL, provider)} />
            </div>
            <code>{sdkBaseURL(baseURL, provider)}</code>
          </div>
        ))}
      </div>
      <Link className="rp-console-model-count" href="/app/models">
        <Waypoints size={15} strokeWidth={1.6} />
        <span>{c.availableModels}</span>
        <strong>{count(enabled)}</strong>
        <ArrowRight size={14} />
      </Link>
    </aside>
  );
}

// What an operator has to act on, gateway-wide. The block is not rendered
// when nothing needs action.
function GatewayOverview({ state }: { state: Snapshot }) {
  const { hosts, credentials } = primaryRoutes(state);
  const proxies = state.proxies ?? [];
  const customers = state.customers ?? [];
  const enabledHosts = hosts.filter((host) => host.enabled).length;
  const enabledCredentials = credentials.filter(
    (credential) => credential.enabled,
  ).length;
  const enabledModels = state.models.filter((model) => model.enabled).length;
  const enabledProxies = proxies.filter((proxy) => proxy.enabled).length;
  const notPriced = state.models.filter(needsPricing).length;
  const suspended = customers.filter(
    (customer) => customer.status !== "active",
  ).length;
  // A zero budget disables the local cap, so only a positive budget can be
  // used up. What a credential holds for requests in flight counts against the
  // cap as well, which is what the Upstreams page's budget filter does.
  const budgetUsed = credentials.filter(
    (credential) =>
      credential.budget_micros > 0 &&
      credential.spent_micros + credential.held_micros >=
        credential.budget_micros,
  ).length;
  const errorRate = state.requests.length
    ? state.requests.filter(isErrorRequest).length / state.requests.length
    : 0;
  const disabled = (enabled: number, total: number) =>
    enabled < total
      ? fill(o.disabledCount, { count: count(total - enabled) })
      : o.noneDisabled;
  const attention: { key: string; text: string; link: string; href: string }[] =
    [];
  if (budgetUsed)
    attention.push({
      key: "budget",
      text: plural(o.budgetOne, o.budgetMany, budgetUsed),
      link: o.reviewCredentials,
      href: "/app/upstreams?filter=budget-used",
    });
  if (enabledHosts < hosts.length)
    attention.push({
      key: "hosts",
      text: plural(o.hostOne, o.hostMany, hosts.length - enabledHosts),
      link: o.reviewHosts,
      href: "/app/upstreams?filter=disabled-hosts",
    });
  if (notPriced)
    attention.push({
      key: "models",
      text: plural(o.modelOne, o.modelMany, notPriced),
      link: o.setRates,
      href: "/app/models?filter=needs-pricing",
    });
  if (enabledProxies < proxies.length)
    attention.push({
      key: "proxies",
      text: plural(o.proxyOne, o.proxyMany, proxies.length - enabledProxies),
      link: o.reviewProxies,
      href: "/app/proxies?filter=disabled",
    });
  if (errorRate > ERROR_RATE_LIMIT)
    attention.push({
      key: "errors",
      text: fill(o.errorsRate, {
        rate: percent(errorRate),
        count: count(state.requests.length),
      }),
      link: o.viewErrors,
      href: "/app/usage?status=errors",
    });
  return (
    <section
      className="rp-overview-gateway"
      aria-labelledby="gateway-overview-title"
    >
      <div className="rp-console-section-heading">
        <div>
          <p className="rp-console-eyebrow">{o.gatewayEyebrow}</p>
          <h2 id="gateway-overview-title">{o.gatewayTitle}</h2>
        </div>
      </div>
      <MetricStrip>
        <Metric
          label={c.hostCount}
          value={<OfTotal enabled={enabledHosts} total={hosts.length} />}
          caption={disabled(enabledHosts, hosts.length)}
          icon={Server}
          href="/app/upstreams"
        />
        <Metric
          label={c.credentialCount}
          value={
            <OfTotal enabled={enabledCredentials} total={credentials.length} />
          }
          caption={disabled(enabledCredentials, credentials.length)}
          icon={KeyRound}
          href="/app/upstreams"
        />
        <Metric
          label={o.models}
          value={<OfTotal enabled={enabledModels} total={state.models.length} />}
          caption={
            notPriced
              ? plural(o.needsPricingOne, o.needsPricing, notPriced)
              : o.allPriced
          }
          icon={Boxes}
          href="/app/models"
        />
        <Metric
          label={c.proxyCount}
          value={<OfTotal enabled={enabledProxies} total={proxies.length} />}
          caption={disabled(enabledProxies, proxies.length)}
          icon={Network}
          href="/app/proxies"
        />
        <Metric
          label={t.customers}
          value={count(customers.length)}
          caption={
            customers.length >= WORKSPACE_CAP
              ? o.workspacesCap
              : suspended
                ? fill(o.suspendedCount, { count: count(suspended) })
                : o.allActive
          }
          icon={Users}
          href="/app/customers"
        />
      </MetricStrip>
      {attention.length > 0 && (
        <div className="rp-overview-attention">
          <h3>{o.attentionTitle}</h3>
          <ul>
            {attention.map((item) => (
              <li key={item.key}>
                <AlertTriangle size={15} strokeWidth={1.8} aria-hidden="true" />
                <p>
                  {item.text}
                  <Link href={item.href}>
                    {item.link}
                    <ArrowRight size={13} aria-hidden="true" />
                  </Link>
                </p>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}

// The operator is a customer of their own gateway: their workspace's balance
// and keys stay one click away.
function OwnWorkspace({
  name,
  available,
  activeKeys,
  totalKeys,
}: {
  name: string;
  available: number;
  activeKeys: number;
  totalKeys: number;
}) {
  return (
    <aside className="rp-overview-own" aria-labelledby="your-workspace-title">
      <p className="rp-console-eyebrow">{o.ownEyebrow}</p>
      <h2 id="your-workspace-title">{name}</h2>
      <dl>
        <div>
          <dt>{t.balance}</dt>
          <dd title={moneyExact(available)}>{money(available)}</dd>
        </div>
        <div>
          <dt>{c.activeKeys}</dt>
          <dd>{fill(o.keysOfTotal, { active: count(activeKeys), total: count(totalKeys) })}</dd>
        </div>
      </dl>
      <Link className="rp-overview-own-link" href="/app/keys">
        {t.keys}
        <ArrowRight size={14} aria-hidden="true" />
      </Link>
    </aside>
  );
}

function SetupChecklist({
  steps,
  completed,
  isOperator,
}: {
  steps: { title: string; body: string; done: boolean; href: string }[];
  completed: number;
  isOperator: boolean;
}) {
  return (
    <section className="rp-console-setup">
      <div className="rp-console-setup-intro">
        <p className="rp-console-eyebrow">{c.setupEyebrow}</p>
        <h2>{isOperator ? c.setupTitle : o.setupTitle}</h2>
        <p className="rp-console-setup-description">
          {isOperator ? c.setupBody : c.customerSetupBody}
        </p>
        <div className="rp-console-setup-progress">
          <div
            className="rp-console-setup-progress-track"
            aria-hidden="true"
          >
            {steps.map((step) => (
              <span
                key={step.title}
                className={step.done ? "is-complete" : ""}
              />
            ))}
          </div>
          <span>
            {completed} / {steps.length} {c.setupProgress}
          </span>
        </div>
      </div>
      <div className="rp-console-setup-steps">
        {steps.map((step, index) => (
          <Link
            key={step.title}
            href={step.href}
            className={`rp-console-setup-step ${step.done ? "is-complete" : ""}`}
          >
            <span
              className="rp-console-step-index"
              aria-label={step.done ? c.complete : c.pending}
            >
              {step.done ? (
                <Check size={15} />
              ) : (
                String(index + 1).padStart(2, "0")
              )}
            </span>
            <div>
              <p>{step.title}</p>
              <span>{step.body}</span>
            </div>
            <ArrowRight size={16} strokeWidth={1.6} />
          </Link>
        ))}
      </div>
    </section>
  );
}

// The integration dialog is shared with the landing page and renders no
// footer of its own, and it may not be changed here. The dialog keeps its
// header and body fixed, so this page's footer is portalled into the open
// dialog as its last child: Tab reaches it and Escape still closes.
function DialogFooter({ children }: { children: ReactNode }) {
  const [dialog, setDialog] = useState<HTMLElement | null>(null);
  useEffect(() => {
    let frame = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const find = () => {
      const element = document.querySelector<HTMLElement>(".rp-dialog");
      if (element || frame >= 40) {
        setDialog(element);
        return;
      }
      frame += 1;
      timer = setTimeout(find, 50);
    };
    find();
    return () => {
      frame = 40;
      if (timer) clearTimeout(timer);
    };
  }, []);
  if (!dialog) return null;
  return createPortal(
    <footer className="rp-dialog-footer">{children}</footer>,
    dialog,
  );
}

export function Overview() {
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  const [docs, setDocs] = useState(false);
  const [detail, setDetail] = useState<RequestLog | null>(null);
  // Escape with the focus on a control that carries a tooltip closes the
  // tooltip, and the shared Dialog then leaves every later Escape to HeroUI,
  // which stops closing the dialog for as long as the focus stays there. The
  // page closes its own dialog on an Escape that has no nested overlay left to
  // close; the fix itself belongs in the shared Dialog (change request filed).
  useEffect(() => {
    if (!docs && !detail) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const dialog = document.querySelector<HTMLElement>("[role='dialog']");
      const active = document.activeElement;
      if (!dialog || !active || !dialog.contains(active)) return;
      // A tooltip, listbox or menu inside the dialog closes first.
      if (
        document.querySelector("[role='tooltip'], [role='listbox'], [role='menu']")
      )
        return;
      setDocs(false);
      setDetail(null);
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [docs, detail]);
  const requests = state.requests;
  const hasActivity = requests.length > 0;
  const available = state.wallet.balance_micros - state.wallet.held_micros;
  const spend = requests.reduce((n, request) => n + request.charge_micros, 0);
  const activeKeys = state.keys.filter((key) => key.enabled).length;
  const enabledModels = state.models.filter((model) => model.enabled).length;
  const baseURL = state.app_url.replace(/\/$/, "");
  const { hosts, credentials } = primaryRoutes(state);
  const steps = isOperator
    ? [
        {
          title: c.hostStep,
          body: c.hostStepBody,
          done: hosts.some((host) => host.enabled),
          href: "/app/upstreams",
        },
        {
          title: c.credentialStep,
          body: c.credentialStepBody,
          done: credentials.some((credential) => credential.enabled),
          href: "/app/upstreams",
        },
        {
          title: c.modelStep,
          body: c.modelStepBody,
          done: enabledModels > 0,
          href: "/app/models",
        },
      ]
    : [
        {
          title: c.keyStep,
          body: c.keyStepBody,
          done: activeKeys > 0,
          href: "/app/keys",
        },
        {
          title: c.balanceStep,
          body: c.balanceStepBody,
          done: available > 0,
          href: "/app/billing",
        },
        {
          title: c.requestStep,
          body: c.requestStepBody,
          done: hasActivity,
          href: "/app/usage",
        },
      ];
  const completedSteps = steps.filter((step) => step.done).length;
  // The Requests tile never reads as a total: at the cap it says so.
  const requestsScope =
    requests.length >= REQUEST_CAP
      ? o.requestsScopeCap
      : fill(o.requestsScope, { count: count(requests.length) });
  const metrics = [
    {
      label: t.balance,
      value: money(available),
      caption: o.balanceCaption,
      icon: Wallet,
      href: "/app/billing",
    },
    {
      label: o.spend,
      // One precision in the strip: two decimals, with the exact amount in the
      // tooltip.
      value: <span title={moneyExact(spend)}>{money(spend)}</span>,
      caption: fill(o.spendCaption, { count: count(requests.length) }),
      icon: ReceiptText,
      href: "/app/billing",
    },
    {
      label: t.requests,
      value: count(requests.length),
      caption: hasActivity
        ? `${requestsScope} · ${fill(o.successRate, {
            rate: percent(requests.filter(isCompleted).length / requests.length),
          })}`
        : requestsScope,
      icon: Activity,
      href: "/app/usage",
    },
    {
      label: c.activeKeys,
      value: count(activeKeys),
      caption: fill(o.keysCaption, {
        active: count(activeKeys),
        total: count(state.keys.length),
      }),
      icon: KeyRound,
      href: "/app/keys",
    },
  ];
  const workspaceName = (id: string) =>
    state.customers?.find((customer) => customer.id === id)?.name || id;
  const ownWorkspace = (
    <OwnWorkspace
      name={state.tenant.name}
      available={available}
      activeKeys={activeKeys}
      totalKeys={state.keys.length}
    />
  );
  return (
    <div className="rp-overview">
      <PageHeader
        title={t.overview}
        description={
          isOperator ? c.operatorOverviewBody : c.customerOverviewBody
        }
        action={
          <div className="rp-console-header-actions">
            <Button
              variant="bordered"
              onPress={() => setDocs(true)}
              startContent={<Code2 size={16} />}
            >
              {t.integration}
            </Button>
            <Button
              color="primary"
              as={Link}
              href="/app/keys"
              startContent={<Plus size={16} />}
            >
              {t.createKey}
            </Button>
          </div>
        }
      />
      {/* The next step comes before everything else, so an empty workspace
          opens on it. */}
      {completedSteps < steps.length && (
        <SetupChecklist
          steps={steps}
          completed={completedSteps}
          isOperator={isOperator}
        />
      )}
      {isOperator ? (
        <GatewayOverview state={state} />
      ) : (
        <MetricStrip>
          {metrics.map((metric) => (
            <Metric
              key={metric.label}
              label={metric.label}
              value={metric.value}
              caption={metric.caption}
              icon={metric.icon}
              href={metric.href}
            />
          ))}
        </MetricStrip>
      )}
      {/* With no request there is no chart and no table to draw. */}
      {hasActivity ? (
        <div
          className={`rp-console-observation-grid${isOperator ? " rp-overview-observation-admin" : ""}`}
        >
          <RequestActivity requests={requests} allWorkspaces={isOperator} />
          {isOperator ? (
            ownWorkspace
          ) : (
            <EndpointsPanel models={state.models} baseURL={baseURL} />
          )}
        </div>
      ) : isOperator ? (
        ownWorkspace
      ) : (
        <EndpointsPanel models={state.models} baseURL={baseURL} wide />
      )}
      {hasActivity && (
        <section className="rp-console-recent-section">
          <div className="rp-console-section-heading">
            <div>
              <p className="rp-console-eyebrow">{c.requestLogEyebrow}</p>
              <h2>{t.recentRequests}</h2>
            </div>
            <Button
              as={Link}
              href="/app/usage"
              variant="bordered"
              size="sm"
              endContent={<ArrowRight size={14} />}
            >
              {t.seeAll}
            </Button>
          </div>
          <RecentRequests
            requests={requests.slice(0, RECENT_ROWS)}
            total={requests.length}
            allWorkspaces={isOperator}
            workspaceName={workspaceName}
            onOpen={setDetail}
          />
        </section>
      )}
      {docs && (
        <>
          <Integration
            models={state.models}
            appURL={baseURL}
            onClose={() => setDocs(false)}
          />
          <DialogFooter>
            <Button variant="bordered" onPress={() => setDocs(false)}>
              {t.close}
            </Button>
            {state.keys.length === 0 && (
              <Button
                color="primary"
                as={Link}
                href="/app/keys"
                startContent={<Plus size={16} />}
              >
                {t.createKey}
              </Button>
            )}
          </DialogFooter>
        </>
      )}
      {detail && (
        <RequestDetailModal
          key={detail.id}
          request={detail}
          onClose={() => setDetail(null)}
        />
      )}
    </div>
  );
}

"use client";

import { useState } from "react";
import Link from "next/link";
import { Button } from "@heroui/react";
import {
  Activity,
  ArrowRight,
  Check,
  ChevronRight,
  CircleCheck,
  GitBranch,
  KeyRound,
  Network,
  Server,
  TriangleAlert,
  Wallet,
} from "lucide-react";
import { c, gw, o, s, t } from "@/i18n";
import { isBackup, backupVendors } from "@/lib/backups";
import { localBudgetLeft } from "@/lib/credential-budget";
import {
  count,
  dateTime,
  money,
  moneyExact,
  percent,
  timeShort,
} from "@/lib/format";
import { totalTokens } from "@/lib/images";
import { needsPricing } from "@/lib/model-rates";
import { planStatus } from "@/lib/plan-status";
import { isErrorRequest, requestStatus } from "@/lib/status";
import type { Credential, Endpoint, RequestLog, Snapshot } from "@/lib/types";
import { upstreamRoutes } from "@/lib/upstream-routes";
import { officialVendor, servedByDeepSeek, vendorLabel } from "@/lib/vendors";
import { useConsole } from "../console-provider";
import {
  Empty,
  FilterTabs,
  InfoTip,
  Metric,
  MetricStrip,
  PageHeader,
} from "../shared";
import { VendorMark } from "../vendor-mark";

const withCount = (text: string, n: number) =>
  text.replace("{count}", count(n));
const plural = (one: string, many: string, n: number) =>
  n === 1 ? one : withCount(many, n);
const completed = (row: RequestLog) =>
  !isErrorRequest(row) &&
  (row.status === "completed" || row.status === "success");
const sequence = (index: number) => "#" + count(index + 1).padStart(2, "0");

function median(rows: RequestLog[]) {
  const sorted = rows
    .filter(completed)
    .map((row) => row.latency_ms)
    .sort((a, b) => a - b);
  if (!sorted.length) return "—";
  const mid = Math.floor(sorted.length / 2);
  return (
    count((sorted[mid] + sorted[Math.floor((sorted.length - 1) / 2)]) / 2) +
    " ms"
  );
}

function Distribution({ rows }: { rows: RequestLog[] }) {
  const [metric, setMetric] = useState("latency");
  const [cursor, setCursor] = useState<number | null>(null);
  const latency = metric === "latency";
  const chronological = [...rows].reverse();
  const values = chronological.map((row) =>
    latency
      ? row.status === "in_progress"
        ? null
        : row.latency_ms
      : row.usage.known
        ? totalTokens(row.usage)
        : null,
  );
  const measured = values.filter((x) => x !== null);
  const high = Math.max(1, ...measured);
  const rounding = 10 ** Math.max(0, Math.floor(Math.log10(high / 4)));
  const step = Math.ceil(high / 4 / rounding) * rounding;
  const ticks = Array.from(
    new Set(
      [0, 0.25, 0.5, 0.75, 1].map((n) =>
        Math.max(0, Math.round(n * rows.length) - 1),
      ),
    ),
  );
  const active = Math.min(cursor ?? rows.length - 1, rows.length - 1);
  const selected = chronological[active];
  const value = values[active];
  const amount =
    value === null
      ? latency
        ? s.inProgress
        : gw.unknown
      : count(value) + (latency ? " ms" : " Token");
  const summary = [
    sequence(active),
    selected.model,
    amount,
    requestStatus(selected).label,
  ].join(" · ");
  const inspect = cursor !== null;
  return (
    <section
      className="rp-gw-panel rp-gw-distribution"
      aria-labelledby="gateway-traffic-title"
    >
      <div className="rp-gw-heading">
        <h2 id="gateway-traffic-title">{gw.distribution}</h2>
        <FilterTabs
          label={gw.distribution}
          value={metric}
          onChange={setMetric}
          options={[
            { key: "latency", label: t.latency },
            { key: "tokens", label: t.tokens },
          ]}
        />
      </div>
      <p className="rp-gw-stat">
        {latency ? gw.median : gw.tokens}
        <strong>
          {latency
            ? median(rows)
            : measured.length
              ? count(measured.reduce((n, v) => n + v, 0))
              : "—"}
        </strong>
      </p>
      <div className="rp-gw-chart">
        <div className="rp-gw-scale" aria-hidden>
          {[4, 3, 2, 1, 0].map((n) => (
            <span key={n}>
              {count(n * step)}
              {latency ? " ms" : ""}
            </span>
          ))}
        </div>
        <div className="rp-gw-plot">
          <div className="rp-gw-bars" aria-hidden>
            {chronological.map((row, i) => (
              <span
                key={row.id}
                data-selected={inspect && i === active}
                data-kind={
                  isErrorRequest(row)
                    ? "error"
                    : values[i] === null
                      ? "unknown"
                      : completed(row)
                        ? "ok"
                        : "other"
                }
              >
                <i
                  style={{
                    height: ((values[i] ?? 0) / (4 * step)) * 100 + "%",
                  }}
                />
              </span>
            ))}
          </div>
          <input
            type="range"
            min={0}
            max={rows.length - 1}
            value={active}
            aria-label={gw.distribution}
            aria-valuetext={summary + " · " + dateTime(selected.created_at)}
            aria-describedby="gateway-chart-help"
            onChange={(e) => setCursor(e.target.valueAsNumber)}
            onFocus={() => setCursor(active)}
            onBlur={() => setCursor(null)}
            onPointerMove={(e) => {
              if (e.pointerType !== "mouse") return;
              const rect = e.currentTarget.getBoundingClientRect();
              setCursor(
                Math.max(
                  0,
                  Math.floor(
                    ((e.clientX - rect.left) / rect.width) * rows.length,
                  ),
                ),
              );
            }}
            onPointerLeave={(e) => {
              if (!e.currentTarget.matches(":focus-visible")) setCursor(null);
            }}
          />
          {inspect && (
            <div className="rp-gw-inspection" aria-hidden>
              {summary}
              <small>{dateTime(selected.created_at)}</small>
            </div>
          )}
          <div className="rp-gw-ticks" aria-hidden>
            {ticks.map((i) => (
              <span
                key={i}
                style={{
                  left: `clamp(1.6ch, ${((i + 0.5) / rows.length) * 100}%, 100% - 2.1ch)`,
                }}
              >
                {sequence(i)}
              </span>
            ))}
          </div>
        </div>
      </div>
      <p className="sr-only" id="gateway-chart-help">
        {gw.chartOrder} {gw.chartKeys}
      </p>
    </section>
  );
}

interface Issue {
  title: string;
  detail: string;
  href: string;
  request?: boolean;
}
function issuesFor(
  state: Snapshot,
  hosts: Endpoint[],
  credentials: Credential[],
  errors: RequestLog[],
  unrouted: Set<string>,
  finished: number,
) {
  const issues: Issue[] = [];
  const exhausted = credentials.filter((key) => localBudgetLeft(key) === 0);
  const disabledHosts = hosts.filter((host) => !host.enabled).length;
  const disabledProxies = (state.proxies ?? []).filter(
    (proxy) => !proxy.enabled,
  ).length;
  const unpriced = state.models.filter(needsPricing).length;
  // One manual plan can cover multiple keys. Its reminder never affects eligibility.
  const plansToReview = new Set<string>();
  for (const plan of state.upstream_plans ?? []) {
    if (planStatus(plan) !== "normal") plansToReview.add(plan.id);
  }
  if (unrouted.size)
    issues.push({
      title: plural(gw.unroutedOne, gw.unroutedMany, unrouted.size),
      detail: Array.from(unrouted).join(", "),
      href: "/app/models?filter=no-primary",
    });
  if (exhausted.length)
    issues.push({
      title: plural(o.budgetOne, o.budgetMany, exhausted.length),
      detail: exhausted.length === 1 ? exhausted[0].name : o.reviewCredentials,
      href: "/app/upstreams?tab=keys&filter=budget-used",
    });
  if (plansToReview.size)
    issues.push({
      title: plural(gw.planOne, gw.planMany, plansToReview.size),
      detail: gw.planReview,
      href: "/app/upstreams?tab=plans",
    });
  if (disabledHosts)
    issues.push({
      title: plural(o.hostOne, o.hostMany, disabledHosts),
      detail: o.reviewHosts,
      href: "/app/upstreams?tab=hosts&filter=disabled-hosts",
    });
  if (unpriced)
    issues.push({
      title: plural(o.modelOne, o.modelMany, unpriced),
      detail: o.setRates,
      href: "/app/models?filter=needs-pricing",
    });
  if (disabledProxies)
    issues.push({
      title: plural(o.proxyOne, o.proxyMany, disabledProxies),
      detail: o.reviewProxies,
      href: "/app/proxies?filter=disabled",
    });
  if (errors.length > finished * 0.2)
    issues.push({
      title: withCount(gw.errorsRate, finished).replace(
        "{rate}",
        percent(errors.length / finished),
      ),
      detail: o.viewErrors,
      href: "/app/usage?status=errors",
    });
  const keyNames = new Map(state.credentials?.map((key) => [key.id, key.name]));
  for (const request of errors) {
    const title =
      request.error_code === "upstream_timeout"
        ? gw.timeout
        : request.error_code === "rate_limit_exceeded"
          ? gw.rateLimit
          : request.error_code || requestStatus(request).label;
    const name = keyNames.get(request.credential_id ?? "") || request.model;
    issues.push({
      title,
      detail: name + " · " + timeShort(request.created_at),
      href: "/app/usage?request=" + encodeURIComponent(request.id),
      request: true,
    });
  }
  return issues;
}

function Attention({ issues }: { issues: Issue[] }) {
  return (
    <section
      className="rp-gw-panel rp-gw-review"
      aria-labelledby="gateway-review-title"
    >
      <div className="rp-gw-heading">
        <h2 id="gateway-review-title">{gw.review}</h2>
        {issues.length > 0 && (
          <span className="rp-gw-badge">
            {count(issues.length).padStart(2, "0")}
          </span>
        )}
      </div>
      {!issues.length ? (
        <p>
          <CircleCheck size={20} aria-hidden />
          {gw.clear}
        </p>
      ) : (
        <ul>
          {issues.map((item) => {
            const Icon = item.request ? Activity : TriangleAlert;
            return (
              <li key={item.href}>
                <Link href={item.href} prefetch={false}>
                  <Icon size={17} aria-hidden />
                  <span>
                    <strong title={item.title}>{item.title}</strong>
                    <small title={item.detail}>{item.detail}</small>
                  </span>
                  <ChevronRight size={15} aria-hidden />
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function UpstreamTraffic({ state }: { state: Snapshot }) {
  // A reroute still represents a single request. Only DeepSeek is pinned
  // in the price snapshot. Otherwise use the final key’s current host.
  const hosts = new Map(state.endpoints?.map((host) => [host.id, host]));
  const keys = new Map(
    state.credentials?.map((key) => [key.id, key.endpoint_id]),
  );
  const groups = new Map<
    string,
    { label: string; provider?: string; amount: number }
  >();
  for (const request of state.requests) {
    const host = hosts.get(keys.get(request.credential_id ?? "") ?? "");
    const provider = servedByDeepSeek(request) ? "deepseek" : officialVendor(host);
    const backup = isBackup(host)
      ? backupVendors.find((item) => item.id === host?.vendor)
      : undefined;
    const label = provider
      ? vendorLabel(provider)
      : (backup?.name ?? host?.name ?? gw.unknownHost);
    const id = provider ?? backup?.id ?? host?.id ?? "";
    const group = groups.get(id) ?? { label, provider, amount: 0 };
    group.amount++;
    groups.set(id, group);
  }
  return (
    <section
      className="rp-gw-panel rp-gw-traffic"
      aria-labelledby="gateway-upstreams-title"
    >
      <div className="rp-gw-heading">
        <h2 id="gateway-upstreams-title">
          {gw.traffic}
          <InfoTip label={gw.traffic}>{gw.trafficHelp}</InfoTip>
        </h2>
        <Link href="/app/upstreams?tab=keys">
          {t.seeAll}
          <ArrowRight size={14} aria-hidden />
        </Link>
      </div>
      <ul>
        {Array.from(groups)
          .sort((a, b) => b[1].amount - a[1].amount)
          .map(([id, group]) => (
            <li key={id}>
              {group.provider ? (
                <VendorMark provider={group.provider} />
              ) : (
                <Server size={16} aria-hidden />
              )}
              <strong title={group.label}>{group.label}</strong>
              <span aria-hidden>
                <i
                  style={{
                    width: (100 * group.amount) / state.requests.length + "%",
                  }}
                />
              </span>
              <b>{plural(gw.oneRequest, gw.requests, group.amount)}</b>
            </li>
          ))}
      </ul>
    </section>
  );
}

function Setup({
  steps,
}: {
  steps: { title: string; detail: string; done: boolean; href: string }[];
}) {
  if (steps.every((step) => step.done)) return null;
  return (
    <section className="rp-gw-panel rp-gw-setup">
      <div className="rp-gw-heading">
        <h2>{c.setupTitle}</h2>
        <span>
          {count(steps.filter((step) => step.done).length)} /{" "}
          {count(steps.length)} {c.setupProgress}
        </span>
      </div>
      <ol>
        {steps.map((step, i) => (
          <li key={step.title}>
            <Link href={step.href}>
              <b aria-label={step.done ? c.complete : c.pending}>
                {step.done ? <Check size={16} aria-hidden /> : i + 1}
              </b>
              <span>
                {step.title}
                <small>{step.detail}</small>
              </span>
              <ChevronRight size={15} aria-hidden />
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}

export function GatewayOverview() {
  const { state } = useConsole();
  const {
    requests,
    proxies = [],
    customers = [],
    models,
    keys,
    wallet,
  } = state;
  const hosts = (state.endpoints ?? []).filter((host) => !isBackup(host));
  const enabledHosts = new Set(hosts.filter((h) => h.enabled).map((h) => h.id));
  const hostIds = new Set(hosts.map((h) => h.id));
  const credentials = (state.credentials ?? []).filter((k) =>
    hostIds.has(k.endpoint_id),
  );
  const enabled = credentials.filter((k) => k.enabled);
  const exits = new Set(proxies.filter((p) => p.enabled).map((p) => p.id));
  const assigned = new Set(
    (state.credentials ?? [])
      .filter((k) => k.enabled && k.proxy_id)
      .map((k) => k.proxy_id),
  );
  const { primary, available, unrouted } = upstreamRoutes(state);
  const finished = requests.filter((row) => row.status !== "in_progress");
  const enabledModels = models.filter((m) => m.enabled).length;
  const completedCount = finished.filter(completed).length;
  const errors = finished.filter(isErrorRequest);
  const issues = issuesFor(state, hosts, credentials, errors, unrouted, finished.length);
  const balance = wallet.balance_micros - wallet.held_micros;
  const strategy = state.routing.strategy;
  const routingLabel =
    strategy === "least_load"
      ? t.leastLoad
      : strategy === "highest_balance"
        ? t.highestBalance
        : strategy === "balanced"
          ? t.balanced
          : t.routing;
  const scope = requests.length
    ? plural(gw.lastRequest, gw.lastRequests, requests.length)
    : gw.allWorkspaces;

  return (
    <div className="rp-gw">
      <PageHeader
        title={gw.title}
        description={scope}
        action={
          <Button
            variant="bordered"
            as={Link}
            href="/app/routing"
            aria-label={t.routing + " · " + routingLabel}
            startContent={<GitBranch size={15} />}
            endContent={<ChevronRight size={14} />}
          >
            {routingLabel}
          </Button>
        }
      />
      <Setup
        steps={[
          {
            title: c.hostStep,
            detail: c.hostStepBody,
            done: enabledHosts.size > 0,
            href: "/app/upstreams?tab=hosts",
          },
          {
            title: c.credentialStep,
            detail: c.credentialStepBody,
            done: primary.length > 0,
            href: "/app/upstreams?tab=keys",
          },
          {
            title: enabledModels ? gw.modelStep : c.modelStep,
            detail: enabledModels ? gw.modelStepBody : c.modelStepBody,
            done: available.size > 0,
            href:
              enabledModels && !available.size
                ? "/app/models?filter=no-primary"
                : "/app/models",
          },
        ]}
      />
      <div className="rp-gw-metrics" data-errors={!!errors.length}>
        <MetricStrip>
          <Metric
            icon={Activity}
            href="/app/usage?status=completed"
            label={gw.success}
            value={
              finished.length ? percent(completedCount / finished.length) : "—"
            }
            caption={withCount(gw.completed, completedCount)}
          />
          <Metric
            icon={TriangleAlert}
            href="/app/usage?status=errors"
            label={gw.errors}
            value={count(errors.length).padStart(2, "0")}
            caption={
              finished.length
                ? gw.errorRate.replace(
                    "{rate}",
                    percent(errors.length / finished.length),
                  )
                : requests.length
                  ? s.inProgress
                  : t.noRequests
            }
          />
          <Metric
            icon={KeyRound}
            href="/app/upstreams?tab=keys"
            label={gw.available}
            value={
              <span title={gw.availableHelp}>
                {count(available.size).padStart(2, "0")}
                <small> / {count(credentials.length).padStart(2, "0")}</small>
              </span>
            }
            caption={withCount(gw.enabled, enabled.length)}
          />
          <Metric
            icon={Network}
            href="/app/proxies"
            label={c.proxyCount}
            value={count(proxies.length).padStart(2, "0")}
            caption={
              exits.size === proxies.length
                ? withCount(gw.inUse, assigned.size)
                : withCount(gw.enabled, exits.size)
            }
          />
        </MetricStrip>
      </div>
      <div className="rp-gw-panels">
        {requests.length ? (
          <Distribution rows={requests} />
        ) : (
          <Empty
            icon={<Activity size={22} />}
            title={t.noRequests}
            body={t.noRequestsBody}
            action={
              <Button variant="bordered" as={Link} href="/app/keys">
                {t.keys}
              </Button>
            }
          />
        )}
        <Attention issues={issues} />
      </div>
      {!!requests.length && <UpstreamTraffic state={state} />}
      <div className="rp-gw-resources">
        <Link href="/app/upstreams?tab=hosts">
          {c.hostCount}
          <b>
            {count(enabledHosts.size)} / {count(hosts.length)}
          </b>
        </Link>
        <Link href="/app/models">
          {t.models}
          <b>
            {count(enabledModels)} / {count(models.length)}
          </b>
        </Link>
        <Link href="/app/customers">
          {t.customers}
          <b>
            {customers.length >= 500
              ? o.workspacesCap
              : count(customers.length)}
          </b>
        </Link>
        <strong title={state.tenant.name}>
          {gw.personal} · {state.tenant.name}
        </strong>
        <Link href="/app/billing" title={moneyExact(balance)}>
          <Wallet size={15} aria-hidden />
          {t.balance}
          <b>{money(balance)}</b>
        </Link>
        <Link href="/app/keys">
          {t.keys}
          <b>
            {count(keys.filter((k) => k.enabled).length)} /{" "}
            {keys.length >= 500 ? gw.keyCap : count(keys.length)}
          </b>
        </Link>
      </div>
    </div>
  );
}

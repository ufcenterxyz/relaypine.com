"use client";
import Link from "next/link";
import { ArrowRight, Check, Layers, Wallet, KeyRound } from "lucide-react";
import { o, t, c } from "@/i18n";
import { count, dateRange, money } from "@/lib/format";
import { useConsole } from "../console-provider";
import { CopyButton, FilterTabs, useUrlState, Truncated } from "../shared";
import { modelCount, sdkBaseURL, sdkModels, sdkOrder } from "../marketing";
import { RequestWorkbench } from "../request-workbench";
import { GatewayOverview } from "./gateway-overview";
import { RequestTimeline } from "./request-timeline";

const rangeDefaults = { limit: "100", request: "" };

function ConnectionGuide({
  ready,
  funded,
  used,
}: {
  ready: boolean;
  funded: boolean;
  used: boolean;
}) {
  const { state } = useConsole();
  const byApi = sdkModels(state.models);
  const steps = [
    { title: c.keyStep, body: c.keyStepBody, href: "/app/keys", done: ready },
    {
      title: c.balanceStep,
      body: c.balanceStepBody,
      href: "/app/billing",
      done: funded,
    },
    {
      title: c.requestStep,
      body: c.requestStepBody,
      href: "/app/models",
      done: used,
    },
  ];
  return (
    <section className="rp-connect">
      <div>
        <h2>{o.setupTitle}</h2>
        {steps.map((step, i) => (
          <Link key={step.href} href={step.href} className="rp-connect-step">
            <span data-done={step.done}>
              {step.done ? <Check size={15} aria-label={c.complete} /> : i + 1}
            </span>
            <div>
              <strong>{step.title}</strong>
              <p>{step.body}</p>
            </div>
            <ArrowRight size={16} />
          </Link>
        ))}
      </div>
      <div>
        <h2>{o.api}</h2>
        {sdkOrder(byApi).map((provider) => {
          const url = sdkBaseURL(state.app_url, provider);
          return (
            <div className="rp-connect-url" key={provider}>
              <div>
                <strong>{t[provider]}</strong>
                <small>{modelCount(byApi[provider].length)}</small>
                <CopyButton value={url} />
              </div>
              <code>{url}</code>
            </div>
          );
        })}
      </div>
    </section>
  );
}

function Workspace() {
  const { state } = useConsole();
  const [params, setParams] = useUrlState(rangeDefaults);
  const limits = [20, 50, 100].filter(
    (size) => size === 100 || size < state.requests.length,
  );
  const limit = limits.includes(Number(params.limit))
    ? Number(params.limit)
    : 100;
  const rows = state.requests.slice(0, limit);
  const available = state.wallet.balance_micros - state.wallet.held_micros;
  const active = state.keys.filter((k) => k.enabled).length;
  const ready = active > 0 && available > 0 && rows.length > 0;
  const range = rows.length
    ? dateRange(rows[rows.length - 1].created_at, rows[0].created_at)
    : "";
  return (
    <div className="rp-pulse-overview" data-ready={ready}>
      <div className="rp-workspace-band">
        <h1>
          <Layers size={17} aria-hidden />
          <Truncated text={state.tenant.name} />
          <i>/</i>
          <Truncated text={state.project.name} />
        </h1>
        {range && <span className="rp-snapshot-range">{range}</span>}
        <div className="rp-workspace-links">
          <Link href="/app/keys" aria-label={c.activeKeys + " " + active}>
            <KeyRound size={14} />
            {active}
          </Link>
          <Link
            href="/app/billing"
            aria-label={t.balance + " " + money(available)}
          >
            <Wallet size={14} />
            {money(available)}
          </Link>
        </div>
        {state.requests.length > 20 && (
          <FilterTabs
            label={o.sample}
            value={String(limit)}
            options={limits.map((num) => ({
              key: String(num),
              label: o.limit.replace(
                "{count}",
                count(Math.min(num, state.requests.length)),
              ),
            }))}
            onChange={(value) => setParams({ limit: value })}
          />
        )}
      </div>
      {!ready && (
        <ConnectionGuide
          ready={active > 0}
          funded={available > 0}
          used={!!rows.length}
        />
      )}
      {rows.length > 0 && <RequestTimeline rows={rows} />}
      {(rows.length > 0 || !!params.request) && (
        <RequestWorkbench requests={rows} compact resetKey={String(limit)} />
      )}
    </div>
  );
}

export function Overview() {
  const { state } = useConsole();
  const [{ request }] = useUrlState(rangeDefaults);
  if (state.surface === "admin" && state.user.operator) {
    return (
      <div className="rp-pulse-operations">
        <GatewayOverview />
        {(state.requests.length > 0 || !!request) && (
          <RequestWorkbench requests={state.requests.slice(0, 8)} compact />
        )}
      </div>
    );
  }
  return <Workspace />;
}

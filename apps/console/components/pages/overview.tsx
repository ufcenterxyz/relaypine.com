"use client";
import { useState } from "react";
import Link from "next/link";
import { Button } from "@heroui/react";
import {
  Activity,
  ArrowRight,
  Check,
  Code2,
  KeyRound,
  Plus,
  ReceiptText,
  Wallet,
  Waypoints,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { count, money, moneyExact } from "@/lib/format";
import { useConsole } from "../console-provider";
import {
  CopyButton,
  Metric,
  MetricStrip,
  PageHeader,
} from "../shared";
import {
  Integration,
  modelCount,
  sdkBaseURL,
  sdkLabel,
  sdkModels,
  sdkOrder,
} from "../marketing";
import { RequestTable } from "../request-table";
import { totalTokens as requestTokens } from "@/lib/images";

export function Overview() {
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  const sum = state.requests.reduce((n, r) => n + r.charge_micros, 0);
  const activeKeys = state.keys.filter((key) => key.enabled).length;
  const available = state.wallet.balance_micros - state.wallet.held_micros;
  const enabledModels = state.models.filter((model) => model.enabled).length;
  const byApi = sdkModels(state.models);
  const [docs, setDocs] = useState(false);
  const baseURL = state.app_url.replace(/\/$/, "");
  const steps = isOperator
    ? [
        {
          title: c.hostStep,
          body: c.hostStepBody,
          done: !!state.endpoints?.some((host) => host.enabled),
          href: "/app/upstreams",
        },
        {
          title: c.credentialStep,
          body: c.credentialStepBody,
          done: !!state.credentials?.some((credential) => credential.enabled),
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
          done: state.requests.length > 0,
          href: "/app/usage",
        },
      ];
  const completedSteps = steps.filter((step) => step.done).length;
  const recent = state.requests.slice(0, 28).reverse();
  const peakTokens = Math.max(
    1,
    ...recent
      .filter((request) => request.usage.known)
      .map((request) => requestTokens(request.usage)),
  );
  const totalTokens = state.requests.reduce(
    (n, request) =>
      n +
      (request.usage.known ? requestTokens(request.usage) : 0),
    0,
  );
  const unknownUsage = state.requests.filter(
    (request) => !request.usage.known,
  ).length;
  const completed = state.requests.filter(
    (request) =>
      request.status === "completed" || request.status === "succeeded",
  ).length;
  const errors = state.requests.filter(
    (request) => !!request.error_code,
  ).length;
  const metrics = [
    {
      label: t.balance,
      value: money(available),
      help: c.availableToSpend,
      icon: Wallet,
      href: "/app/billing",
    },
    {
      label: c.recentSpend,
      value: moneyExact(sum),
      help: c.loadedRequests,
      icon: ReceiptText,
      href: "/app/billing",
    },
    {
      label: t.requests,
      value: count(state.requests.length),
      help: c.loadedRequests,
      icon: Activity,
      href: "/app/usage",
    },
    {
      label: c.activeKeys,
      value: count(activeKeys),
      help: state.project.name,
      icon: KeyRound,
      href: "/app/keys",
    },
  ];
  return (
    <>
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
      <MetricStrip>
        {metrics.map((metric) => (
          <Metric
            key={metric.label}
            label={metric.label}
            value={metric.value}
            caption={metric.help}
            icon={metric.icon}
            href={metric.href}
          />
        ))}
      </MetricStrip>
      <div className="rp-console-observation-grid">
        <section
          className="rp-console-activity-panel"
          aria-labelledby="request-activity-title"
        >
          <div className="rp-console-activity-heading">
            <div>
              <p className="rp-console-eyebrow">{c.trafficEyebrow}</p>
              <h2 id="request-activity-title">{c.requestActivity}</h2>
            </div>
            <span className="rp-console-data-label">
              {c.latestRequests.replace("{count}", String(recent.length))}
            </span>
          </div>
          <div className="rp-console-activity-totals">
            <strong>{count(totalTokens)}</strong>
            <span>{c.tokensInView}</span>
          </div>
          {recent.length ? (
            <>
              <div
                className="rp-console-activity-chart"
                role="img"
                aria-label={c.chartDescription.replace(
                  "{count}",
                  String(recent.length),
                )}
              >
                <div className="rp-console-chart-grid" aria-hidden="true">
                  <span />
                  <span />
                  <span />
                </div>
                <div className="rp-console-chart-bars">
                  {recent.map((request) => {
                    const tokens = requestTokens(request.usage);
                    return (
                      <div
                        key={request.id}
                        className={`rp-console-chart-column ${request.error_code ? "has-error" : ""} ${!request.usage.known ? "is-unknown" : ""}`}
                        title={`${request.model} · ${request.usage.known ? `${count(tokens)} ${t.tokens}` : c.unknownUsage} · ${request.status}`}
                      >
                        <span
                          style={{
                            height: request.usage.known
                              ? `${Math.max(3, (tokens / peakTokens) * 100)}%`
                              : "7px",
                          }}
                        />
                      </div>
                    );
                  })}
                </div>
              </div>
              <div className="rp-console-chart-axis">
                <span>{c.earlierRequests}</span>
                <span>{c.latestRequest}</span>
              </div>
            </>
          ) : (
            <div className="rp-console-chart-empty">
              <Activity size={25} strokeWidth={1.25} />
              <p>{c.noActivityYet}</p>
              <span>{c.noActivityBody}</span>
            </div>
          )}
          <div className="rp-console-activity-footer">
            <span>
              <i />
              {count(completed)} {c.completedRequests}
            </span>
            <span>
              <i className="is-error" />
              {count(errors)} {c.failedRequests}
            </span>
            {unknownUsage > 0 && (
              <span>
                <i className="is-unknown" />
                {count(unknownUsage)} {c.unknownUsage}
              </span>
            )}
            <Link href="/app/usage">
              {t.seeAll}
              <ArrowRight size={14} />
            </Link>
          </div>
        </section>
        <aside className="rp-console-developer-panel">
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
            <strong>{count(enabledModels)}</strong>
            <ArrowRight size={14} />
          </Link>
        </aside>
      </div>
      {completedSteps < steps.length && (
        <section className="rp-console-setup">
          <div className="rp-console-setup-intro">
            <p className="rp-console-eyebrow">{c.setupEyebrow}</p>
            <h2>{c.setupTitle}</h2>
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
                {completedSteps} / {steps.length} {c.setupProgress}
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
      )}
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
        <RequestTable requests={state.requests.slice(0, 6)} short />
      </section>
      {docs && (
        <Integration models={state.models} appURL={baseURL} onClose={() => setDocs(false)} />
      )}
    </>
  );
}

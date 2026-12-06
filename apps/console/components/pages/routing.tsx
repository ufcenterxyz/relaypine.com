"use client";
import { useState } from "react";
import { Input, Radio, RadioGroup, addToast } from "@heroui/react";
import {
  ArrowDown,
  ArrowUpRight,
  Check,
  GitBranch,
  LifeBuoy,
  Network,
  SlidersHorizontal,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { backupEn as b } from "@/i18n/backup-en";
import { api, errorMessage } from "@/lib/api";
import { useConsole } from "../console-provider";
import { BusyButton, ErrorBox, PageHeader } from "../shared";

export function Routing() {
  const { state, refresh } = useConsole();
  const [strategy, setStrategy] = useState(state.routing.strategy);
  const [rpm, setRPM] = useState(String(state.routing.tenant_rpm));
  const [concurrency, setConcurrency] = useState(
    String(state.routing.tenant_concurrency),
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <>
      <PageHeader title={t.routing} description={t.routingDescription} />
      <form
        noValidate
        className="rp-console-routing-form"
        onSubmit={async (e) => {
          e.preventDefault();
          if (busy) return;
          setError("");
          if (
            !Number.isInteger(Number(rpm)) ||
            Number(rpm) < 1 ||
            !Number.isInteger(Number(concurrency)) ||
            Number(concurrency) < 1
          ) {
            setError(t.invalidNumber);
            return;
          }
          setBusy(true);
          try {
            await api("/api/admin/routing", {
              strategy,
              tenant_rpm: Number(rpm),
              tenant_concurrency: Number(concurrency),
            });
            await refresh();
            addToast({ title: t.routingSaved, color: "success" });
          } catch (e) {
            setError(errorMessage(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <div className="rp-console-routing-main">
          <section className="rp-console-routing-section">
            <div className="rp-console-setting-header">
              <span className="rp-console-setting-icon">
                <SlidersHorizontal size={20} strokeWidth={1.6} />
              </span>
              <div>
                <h2>{t.strategy}</h2>
                <p>{t.routingDescription}</p>
              </div>
            </div>
            <RadioGroup
              aria-label={t.strategy}
              value={strategy}
              onValueChange={setStrategy}
              classNames={{ wrapper: "rp-console-strategy-options" }}
            >
              {[
                {
                  value: "least_load",
                  title: t.leastLoad,
                  body: t.leastLoadBody,
                },
                {
                  value: "highest_balance",
                  title: t.highestBalance,
                  body: t.highestBalanceBody,
                },
                { value: "balanced", title: t.balanced, body: t.balancedBody },
              ].map((option) => (
                <Radio
                  key={option.value}
                  value={option.value}
                  description={option.body}
                  classNames={{
                    base: "rp-console-strategy-option",
                    label: "text-sm font-medium",
                    description: "text-xs leading-6",
                    labelWrapper: "ml-2",
                  }}
                >
                  {option.title}
                </Radio>
              ))}
            </RadioGroup>
          </section>
          <section className="rp-console-routing-section rp-console-limits-section">
            <div className="rp-console-setting-header">
              <span className="rp-console-setting-icon">
                <GitBranch size={20} strokeWidth={1.6} />
              </span>
              <div>
                <h2>{t.tenantLimits}</h2>
                <p>{c.limitsBody}</p>
              </div>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Input
                label={t.rpm}
                type="number"
                min={1}
                value={rpm}
                onValueChange={setRPM}
              />
              <Input
                label={t.concurrency}
                type="number"
                min={1}
                value={concurrency}
                onValueChange={setConcurrency}
              />
            </div>
          </section>
        </div>
        <aside className="rp-console-routing-explainer">
          <p className="rp-console-eyebrow">{c.routingEyebrow}</p>
          <h2>{c.routingPipeline}</h2>
          <p className="rp-console-panel-description">
            {c.routingPipelineBody}
          </p>
          <div className="rp-console-routing-flow">
            {[
              {
                title: c.routingEligibility,
                body: c.routingEligibilityBody,
                icon: Check,
              },
              {
                title: c.routingSelect,
                body: c.routingSelectBody,
                icon: GitBranch,
              },
              {
                title: c.routingDeliver,
                body: c.routingDeliverBody,
                icon: ArrowUpRight,
              },
            ].map((step, index) => (
              <div key={step.title}>
                <div className="rp-console-routing-flow-step">
                  <span>
                    <step.icon size={17} strokeWidth={1.6} />
                  </span>
                  <div>
                    <h3>{step.title}</h3>
                    <p>{step.body}</p>
                  </div>
                </div>
                {index < 2 && (
                  <ArrowDown
                    className="rp-console-routing-flow-arrow"
                    size={15}
                  />
                )}
              </div>
            ))}
          </div>
          <div className="rp-console-routing-note">
            <Network size={16} strokeWidth={1.6} />
            <p>{t.routingNote}</p>
          </div>
          <div className="rp-console-routing-note mt-4">
            <LifeBuoy size={16} strokeWidth={1.6} />
            <p>{b.routingBody}</p>
          </div>
        </aside>
        <div className="rp-console-routing-submit">
          {error && <ErrorBox message={error} />}
          <BusyButton type="submit" color="primary" busy={busy}>
            {t.save}
          </BusyButton>
        </div>
      </form>
    </>
  );
}

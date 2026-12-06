"use client";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  Button,
  Input,
  Radio,
  RadioGroup,
  Spinner,
  addToast,
} from "@heroui/react";
import {
  AlertTriangle,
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
import { routingEn as r } from "@/i18n/areas/routing-en";
import { api, errorMessage } from "@/lib/api";
import { isBackup } from "@/lib/backups";
import { useConsole } from "../console-provider";
import { ErrorBox, PageHeader, Status } from "../shared";

// The three strategies the gateway accepts, each with the rule it sorts by,
// the situation it suits, and the one line the explainer shows for it.
const STRATEGIES = [
  {
    value: "least_load",
    title: t.leastLoad,
    rule: r.leastLoadRule,
    when: r.leastLoadWhen,
    select: r.leastLoadSelect,
  },
  {
    value: "highest_balance",
    title: t.highestBalance,
    rule: r.highestBalanceRule,
    when: r.highestBalanceWhen,
    select: r.highestBalanceSelect,
  },
  {
    value: "balanced",
    title: t.balanced,
    rule: r.balancedRule,
    when: r.balancedWhen,
    select: r.balancedSelect,
  },
] as const;

// The ranges services/gateway/internal/api/server.go accepts.
const RPM_MAX = 100000;
const CONCURRENCY_MAX = 1000;

// One message per field: a whole number inside the gateway's own range.
function limitError(value: string, max: number, message: string) {
  const text = value.trim();
  const n = Number(text);
  return text && Number.isInteger(n) && n >= 1 && n <= max ? "" : message;
}

// "0600" and "1e3" are the numbers 600 and 1000; the field shows what was saved.
function canonical(value: string) {
  const n = Number(value.trim());
  return Number.isInteger(n) ? String(n) : value;
}

export function Routing() {
  const { state, refresh } = useConsole();
  const saved = state.routing;
  const [synced, setSynced] = useState(saved);
  const [strategy, setStrategy] = useState(saved.strategy);
  const [rpm, setRPM] = useState(String(saved.tenant_rpm));
  const [concurrency, setConcurrency] = useState(
    String(saved.tenant_concurrency),
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [wasDirty, setWasDirty] = useState(false);
  const form = useRef<HTMLFormElement | null>(null);
  const fields = useRef<HTMLDivElement | null>(null);
  const errorBlock = useRef<HTMLDivElement | null>(null);
  const save = useRef<HTMLButtonElement | null>(null);
  const bar = useRef<HTMLDivElement | null>(null);
  // A refresh that lands while the form is clean updates it; an edit in
  // progress is kept, so a second operator cannot wipe it.
  if (saved !== synced) {
    const clean =
      strategy === synced.strategy &&
      rpm === String(synced.tenant_rpm) &&
      concurrency === String(synced.tenant_concurrency);
    setSynced(saved);
    if (clean) {
      setStrategy(saved.strategy);
      setRPM(String(saved.tenant_rpm));
      setConcurrency(String(saved.tenant_concurrency));
    }
  }
  const dirty =
    strategy !== saved.strategy ||
    rpm !== String(saved.tenant_rpm) ||
    concurrency !== String(saved.tenant_concurrency);
  const rpmError = limitError(rpm, RPM_MAX, r.rpmError);
  const concurrencyError = limitError(concurrency, CONCURRENCY_MAX, r.concurrencyError);
  const selected =
    STRATEGIES.find((option) => option.value === strategy) ?? STRATEGIES[0];
  const backups = (state.endpoints ?? []).filter(isBackup);
  // A failed save's message belongs to a dirty form: once the form is clean
  // again there is nothing left to save, so the message goes with it. A
  // refresh that lands while dirty and makes the form clean ends here too.
  if (dirty !== wasDirty) {
    setWasDirty(dirty);
    if (!dirty) setError("");
  }

  // The bar bleeds to the edges of the content area. The form column is capped
  // at 1440px and centred inside it, so the distance to the edge is not a
  // constant: above the cap a fixed gutter stops short of it. CSS cannot see
  // the scroller's width from here, so the distance is measured.
  useLayoutEffect(() => {
    const element = form.current;
    const scroller = element?.closest<HTMLElement>(".rp-console-content");
    if (!element || !scroller) return;
    const measure = () =>
      element.style.setProperty(
        "--rp-routing-bleed",
        `${element.getBoundingClientRect().left - scroller.getBoundingClientRect().left}px`,
      );
    measure();
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(scroller);
    return () => observer?.disconnect();
  }, []);

  // The bar that arrives with the first edit must not cover the field being
  // edited: bring the whole field, with the message under it, above the bar.
  useEffect(() => {
    if (!dirty) return;
    const focused = document.activeElement;
    const scroller = form.current?.closest<HTMLElement>(".rp-console-content");
    const barTop = bar.current?.getBoundingClientRect().top;
    if (
      !scroller ||
      barTop === undefined ||
      !(focused instanceof HTMLElement) ||
      !form.current?.contains(focused)
    )
      return;
    // A limit field's box carries its helper text; a strategy card is its input.
    const field = focused.closest<HTMLElement>('[data-slot="base"]') ?? focused;
    const covered = field.getBoundingClientRect().bottom - (barTop - 8);
    if (covered > 0) scroller.scrollTop += covered;
  }, [dirty]);

  // A failed save says what failed and takes the focus.
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus({ preventScroll: true });
    errorBlock.current?.scrollIntoView({ block: "nearest", behavior: "instant" });
  }, [error]);

  function discard() {
    if (busy) return;
    setStrategy(saved.strategy);
    setRPM(String(saved.tenant_rpm));
    setConcurrency(String(saved.tenant_concurrency));
    // The button that was pressed is gone; Save beside it keeps the place.
    save.current?.focus({ preventScroll: true });
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy || !dirty) return;
    setError("");
    if (rpmError || concurrencyError) {
      const invalid = fields.current?.querySelector<HTMLElement>(
        '[aria-invalid="true"]',
      );
      invalid?.focus({ preventScroll: true });
      invalid?.scrollIntoView({ block: "center", behavior: "instant" });
      return;
    }
    const nextRPM = canonical(rpm);
    const nextConcurrency = canonical(concurrency);
    setRPM(nextRPM);
    setConcurrency(nextConcurrency);
    setBusy(true);
    try {
      await api("/api/admin/routing", {
        strategy,
        tenant_rpm: Number(nextRPM),
        tenant_concurrency: Number(nextConcurrency),
      });
      await refresh();
      addToast({ title: t.routingSaved, color: "success" });
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title={t.routing} description={r.pageDescription} />
      <form
        ref={form}
        noValidate
        className="rp-console-routing-form"
        onSubmit={submit}
      >
        <div className="rp-console-routing-main">
          <section className="rp-console-routing-section">
            <div className="rp-console-setting-header">
              <span className="rp-console-setting-icon">
                <SlidersHorizontal size={20} strokeWidth={1.6} />
              </span>
              <div>
                <h2>{t.strategy}</h2>
                <p>{r.strategyBody}</p>
              </div>
            </div>
            <div className="rp-routing-section-body">
              <RadioGroup
                aria-label={t.strategy}
                value={strategy}
                onValueChange={setStrategy}
                classNames={{
                  wrapper: "rp-routing-strategies",
                }}
              >
                {STRATEGIES.map((option) => (
                  <Radio
                    key={option.value}
                    value={option.value}
                    description={
                      <>
                        <span className="rp-routing-strategy-rule">
                          {option.rule}
                        </span>
                        <span className="rp-routing-strategy-when">
                          {option.when}
                        </span>
                      </>
                    }
                    classNames={{
                      base: "rp-routing-strategy",
                      labelWrapper: "rp-routing-strategy-text",
                      label: "rp-routing-strategy-title",
                      description: "rp-routing-strategy-body",
                    }}
                  >
                    {option.title}
                  </Radio>
                ))}
              </RadioGroup>
              {/* A footnote, not the group's description: HeroUI appends the
                  group's description id to every radio's aria-describedby,
                  so the note was announced once per option. */}
              <p className="rp-routing-footnote">{r.tieNote}</p>
            </div>
          </section>
          <section className="rp-console-routing-section rp-console-limits-section">
            <div className="rp-console-setting-header">
              <span className="rp-console-setting-icon">
                <GitBranch size={20} strokeWidth={1.6} />
              </span>
              <div>
                <h2>{t.tenantLimits}</h2>
                <p>{c.limitsBody}</p>
                <p>{r.limitsConsequence}</p>
              </div>
            </div>
            <div className="rp-routing-section-body rp-routing-limits" ref={fields}>
              <Input
                label={t.rpm}
                type="number"
                inputMode="numeric"
                min={1}
                max={RPM_MAX}
                step={1}
                value={rpm}
                onValueChange={setRPM}
                description={r.rpmHelp}
                isInvalid={!!rpmError}
                errorMessage={rpmError || undefined}
                validationBehavior="aria"
              />
              <Input
                label={t.concurrency}
                type="number"
                inputMode="numeric"
                min={1}
                max={CONCURRENCY_MAX}
                step={1}
                value={concurrency}
                onValueChange={setConcurrency}
                description={r.concurrencyHelp}
                isInvalid={!!concurrencyError}
                errorMessage={concurrencyError || undefined}
                validationBehavior="aria"
              />
            </div>
          </section>
        </div>
        <aside className="rp-console-routing-explainer">
          <p className="rp-console-eyebrow">{c.routingEyebrow}</p>
          <h2>{c.routingPipeline}</h2>
          <p className="rp-console-panel-description">{r.pipelineBody}</p>
          <p className="rp-routing-selected">
            <span>{r.selectedStrategy}</span>
            <strong>{selected.title}</strong>
          </p>
          <div className="rp-console-routing-flow">
            {[
              {
                title: c.routingEligibility,
                body: r.eligibilityBody,
                icon: Check,
              },
              {
                title: c.routingSelect,
                body: selected.select,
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
            <p>{r.eligibilityNote}</p>
          </div>
          {backups.length > 0 && (
            <div className="rp-console-routing-note rp-routing-note-next">
              <LifeBuoy size={16} strokeWidth={1.6} />
              {/* The note names the providers that are configured: the shared
                  sentence already names both supported ones, and the gateway
                  keeps one route per supported provider. */}
              <p>
                {backups.length === 1
                  ? r.backupNote.replace("{providers}", backups[0].name)
                  : b.routingBody}
              </p>
            </div>
          )}
        </aside>
        <div
          className="rp-routing-bar"
          data-dirty={dirty || undefined}
          ref={bar}
        >
          {error && (
            <div className="rp-routing-error" ref={errorBlock} tabIndex={-1}>
              <AlertTriangle size={16} strokeWidth={1.7} aria-hidden="true" />
              <ErrorBox message={error} />
            </div>
          )}
          <div className="rp-routing-actions">
            {/* Save is disabled until something changes and stays focusable
                while it is, so a save never drops the operator's focus.
                BusyButton cannot say it: it owns aria-disabled itself. */}
            <Button
              ref={save}
              type="submit"
              color="primary"
              aria-busy={busy || undefined}
              aria-disabled={!dirty || busy || undefined}
              startContent={
                busy ? (
                  <Spinner size="sm" color="current" aria-hidden="true" />
                ) : undefined
              }
              onClick={(event) => {
                if (!dirty || busy) event.preventDefault();
              }}
            >
              {t.save}
            </Button>
            {/* The dirty state is announced here: the Chip has no role of its
                own, so nothing else says that the form changed. */}
            <div className="rp-routing-status" aria-live="polite">
              {dirty ? <Status tone="warning" label={r.unsaved} /> : r.allSaved}
            </div>
            {dirty && (
              <Button
                variant="light"
                aria-disabled={busy || undefined}
                onPress={discard}
              >
                {r.discard}
              </Button>
            )}
          </div>
        </div>
      </form>
    </>
  );
}

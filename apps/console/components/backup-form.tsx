"use client";

import { useEffect, useRef, useState } from "react";
import {
  Accordion,
  AccordionItem,
  Button,
  Chip,
  Input,
  Radio,
  RadioGroup,
  Select,
  SelectItem,
  Switch,
  addToast,
} from "@heroui/react";
import { Check, Eye, EyeOff, LifeBuoy, RefreshCw } from "lucide-react";
import { t, b, up } from "@/i18n";

import { api, errorMessage } from "@/lib/api";
import { invalidUpstreamKey } from "@/lib/upstream-keys";
import { count, money } from "@/lib/format";
import { backupVendors, type BackupRoute } from "@/lib/backups";
import type { BackupCheck, BackupVendor, Proxy } from "@/lib/types";
import { BusyButton, Dialog, ErrorBox } from "./shared";

interface Values {
  vendor: BackupVendor;
  secret: string;
  management_key: string;
  remove_management_key: boolean;
  proxy_id: string;
  priority: string;
  rpm: string;
  tpm: string;
  max_concurrency: string;
  enabled: boolean;
}
type NumericField = "priority" | "rpm" | "tpm" | "max_concurrency";
// A function, not a constant: its labels are read in the active locale when
// the form is built.
const numericFields = (): { key: NumericField; label: string; min: number; max: number }[] => [
  { key: "priority", label: b.order, min: 0, max: 1000 },
  { key: "rpm", label: t.rpm, min: 1, max: 100000 },
  { key: "tpm", label: t.tpm, min: 1, max: 100000000 },
  { key: "max_concurrency", label: t.concurrency, min: 1, max: 1000 },
];

export function BackupForm({
  backup,
  configured,
  proxies,
  onSave,
  onClose,
}: {
  backup?: BackupRoute;
  configured: BackupVendor[];
  proxies: Proxy[];
  onSave: (body: unknown) => Promise<void>;
  onClose: () => void;
}) {
  const choices = backupVendors.filter((vendor) => !configured.includes(vendor.id));
  const [values, setValues] = useState<Values>(() => ({
    vendor: backup?.vendor ?? choices[0]?.id ?? "openrouter",
    secret: "",
    management_key: "",
    remove_management_key: false,
    proxy_id: backup?.credential?.proxy_id || "direct",
    // Added first, tried first: a later backup starts below the existing one.
    priority: String(backup?.credential?.priority ?? (configured.length ? 0 : 1)),
    rpm: String(backup?.credential?.rpm ?? 60),
    tpm: String(backup?.credential?.tpm ?? 100000),
    max_concurrency: String(backup?.credential?.max_concurrency ?? 10),
    enabled: backup ? !!backup.credential?.enabled && backup.endpoint.enabled : true,
  }));
  const [result, setResult] = useState<BackupCheck | null>(null);
  const [phase, setPhase] = useState<"idle" | "check" | "save">("idle");
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [revealKey, setRevealKey] = useState(false);
  const [revealManagement, setRevealManagement] = useState(false);
  const [errors, setErrors] = useState<Partial<Record<keyof Values, string>>>({});
  const [advanced, setAdvanced] = useState(false);
  const [slow, setSlow] = useState(false);
  const busy = useRef(false);
  const revision = useRef(0);
  const pending = useRef<AbortController | null>(null);
  const errorElement = useRef<HTMLDivElement | null>(null);
  const fieldsElement = useRef<HTMLDivElement | null>(null);
  const resultElement = useRef<HTMLElement | null>(null);
  const mounted = useRef(true);
  const vendor = backupVendors.find((item) => item.id === values.vendor);
  const checked = !!result;
  const saving = phase === "save";

  useEffect(() => {
    if (error) {
      errorElement.current?.scrollIntoView({ block: "nearest" });
      // A failed write says what failed and takes the focus (plan 6.2).
      errorElement.current?.focus({ preventScroll: true });
    }
  }, [error]);
  // A check started from the footer finishes above the fold when the
  // advanced settings are open; bring its result into view.
  useEffect(() => {
    if (result) resultElement.current?.scrollIntoView({ block: "nearest" });
  }, [result]);
  // A field that fails validation takes the focus; a field inside a collapsed
  // section is mounted by the same commit that opens it.
  useEffect(() => {
    if (!Object.keys(errors).length) return;
    const invalid = fieldsElement.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    invalid?.focus({ preventScroll: true });
    invalid?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);
  // Strict Mode unmounts and remounts every component once in development, so
  // the flag has to be set again by the effect itself; otherwise it stays
  // false and neither the close nor the error ever happens.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      revision.current += 1;
      pending.current?.abort();
    };
  }, []);
  useEffect(() => {
    if (phase === "idle") return;
    const timer = setTimeout(() => setSlow(true), 10000);
    return () => clearTimeout(timer);
  }, [phase]);

  // Escape and Close stay available while a request is in flight: a check is
  // abandoned, and a save finishes in the background and reports by toast.
  function close() {
    pending.current?.abort();
    onClose();
  }
  function cancelRequest() {
    revision.current += 1;
    pending.current?.abort();
    pending.current = null;
    busy.current = false;
    setPhase("idle");
    setSlow(false);
    setError(t.credentialDiscoveryInterrupted);
  }
  function update<K extends keyof Values>(key: K, value: Values[K]) {
    if (key === "vendor" && value === values.vendor) return;
    // A different key, provider or exit invalidates the previous check.
    if (["vendor", "secret", "proxy_id", "management_key", "remove_management_key"].includes(key)) {
      revision.current += 1;
      pending.current?.abort();
      pending.current = null;
      busy.current = false;
      setPhase("idle");
      setSlow(false);
      setResult(null);
      setStatus("");
    }
    setError("");
    setErrors((current) => ({ ...current, [key]: undefined }));
    if (key === "vendor") {
      setRevealKey(false);
      setRevealManagement(false);
      setErrors({});
    }
    setValues((current) => ({
      ...current,
      [key]: value,
      ...(key === "vendor" ? { secret: "", management_key: "" } : {}),
    }));
  }
  function validate(full: boolean) {
    const next: Partial<Record<keyof Values, string>> = {};
    if (!backup && !values.secret.trim()) next.secret = b.keyRequired;
    if (invalidUpstreamKey(values.secret)) next.secret = up.invalidKey;
    if (!values.remove_management_key && invalidUpstreamKey(values.management_key)) {
      next.management_key = up.invalidKey;
      setAdvanced(true);
    }
    if (full) {
      for (const field of numericFields()) {
        const value = Number(values[field.key]);
        if (
          !values[field.key].trim() ||
          !Number.isInteger(value) ||
          value < field.min ||
          value > field.max
        )
          next[field.key] = b.invalidLimit;
      }
    }
    setErrors(next);
    if (numericFields().some((field) => next[field.key])) setAdvanced(true);
    return !Object.keys(next).length;
  }
  async function check() {
    if (busy.current || !validate(false)) return;
    const version = ++revision.current;
    const controller = new AbortController();
    pending.current = controller;
    busy.current = true;
    setPhase("check");
    setSlow(false);
    setError("");
    setStatus("");
    setResult(null);
    try {
      const data = await api<BackupCheck>(
        "/api/admin/backups/check",
        {
          vendor: values.vendor,
          secret: values.secret.trim(),
          management_key: values.remove_management_key ? "" : values.management_key.trim(),
          remove_management_key: values.remove_management_key,
          proxy_id: values.proxy_id === "direct" ? "" : values.proxy_id,
        },
        "POST",
        controller.signal,
      );
      if (version === revision.current) {
        setResult(data);
        const enabled = data.models.filter((model) => model.enabled);
        setStatus(
          `${b.keyAccepted}. ${count(enabled.filter((model) => model.available).length)} ${b.coverage.replace("{total}", count(enabled.length))}`,
        );
      }
    } catch (failure) {
      if (version === revision.current && !controller.signal.aborted)
        setError(errorMessage(failure));
    } finally {
      if (version === revision.current) {
        busy.current = false;
        pending.current = null;
        setPhase("idle");
        setSlow(false);
      }
    }
  }
  async function save() {
    if (busy.current || !validate(true)) return;
    busy.current = true;
    setPhase("save");
    setSlow(false);
    setError("");
    try {
      await onSave({
        vendor: values.vendor,
        secret: values.secret.trim(),
        management_key: values.remove_management_key ? "" : values.management_key.trim(),
        remove_management_key: values.remove_management_key,
        proxy_id: values.proxy_id === "direct" ? "" : values.proxy_id,
        enabled: values.enabled,
        priority: Number(values.priority),
        rpm: Number(values.rpm),
        tpm: Number(values.tpm),
        max_concurrency: Number(values.max_concurrency),
      });
      if (mounted.current) onClose();
    } catch (failure) {
      // A dialog closed while the save was in flight still reports.
      if (mounted.current) setError(errorMessage(failure));
      else addToast({ title: errorMessage(failure), color: "danger" });
    } finally {
      if (mounted.current) {
        busy.current = false;
        setPhase("idle");
        setSlow(false);
      }
    }
  }

  const enabledModels = result?.models.filter((model) => model.enabled) ?? [];
  const accountBalance = result?.balance.balance_micros;
  const managementSaved = !!backup?.endpoint.management_key;
  const covered = enabledModels.filter((model) => model.available).length;

  return (
    <Dialog
      isOpen
      onClose={close}
      size="2xl"
      title={backup ? b.edit : b.add}
      eyebrow={
        <>
          <LifeBuoy size={14} />
          {backup ? `${b.eyebrow} · ${backup.name}` : b.eyebrow}
        </>
      }
      description={backup ? b.editIntro : b.addIntro}
      className="rp-upstream-dialog"
      classNames={{ body: "gap-4" }}
      onSubmit={(event) => {
        event.preventDefault();
        void (backup || checked ? save() : check());
      }}
      footer={
        <>
          {!backup && !checked && (
            <BusyButton
              type="button"
              variant="bordered"
              color="default"
              busy={saving || phase === "check"}
              onPress={() => void save()}
            >
              {b.saveUnchecked}
            </BusyButton>
          )}
          {backup && (
            <BusyButton
              type="button"
              variant="bordered"
              color="default"
              busy={phase === "check" || saving}
              onPress={() => void check()}
            >
              {checked ? b.recheck : b.check}
            </BusyButton>
          )}
          <Button variant="light" onPress={close}>
            {t.cancel}
          </Button>
          <BusyButton
            type="submit"
            color="primary"
            busy={backup || checked ? saving : phase === "check"}
          >
            {backup ? t.save : checked ? b.add : b.check}
          </BusyButton>
        </>
      }
    >
      {/* One polite line says what the last check found; the coverage list
          below it is not a live region. */}
      <p role="status" aria-live="polite" className="sr-only">
        {status}
      </p>
      {error && (
        <div ref={errorElement} tabIndex={-1} className="rp-upstream-error">
          <ErrorBox message={error} />
        </div>
      )}
      <div ref={fieldsElement} className="flex flex-col gap-4">
        {!backup && (
          <RadioGroup
            label={b.vendor}
            value={values.vendor}
            onValueChange={(value) => update("vendor", value as BackupVendor)}
            isDisabled={saving}
            classNames={{ wrapper: "rp-console-strategy-options", label: "text-xs" }}
          >
            {backupVendors.map((item) => (
              <Radio
                key={item.id}
                value={item.id}
                isDisabled={configured.includes(item.id)}
                description={
                  configured.includes(item.id) ? b.alreadyAdded : b.vendorHelp[item.id]
                }
                classNames={{
                  base: "rp-console-strategy-option",
                  label: "text-sm font-medium",
                  description: "text-xs leading-6",
                  labelWrapper: "ml-2",
                }}
              >
                {item.name}
              </Radio>
            ))}
          </RadioGroup>
        )}
        <p className="rp-form-legend">
          <span aria-hidden="true">*</span>
          {t.requiredLegend}
        </p>
        <Input
          autoFocus
          label={backup ? b.replaceKey : `${vendor?.name ?? ""} ${b.apiKey}`.trim()}
          variant="bordered"
          type={revealKey ? "text" : "password"}
          autoComplete="new-password"
          isRequired={!backup}
          value={values.secret}
          onValueChange={(value) => update("secret", value)}
          description={backup ? b.keepKey : b.keyHelp}
          endContent={
            <button
              type="button"
              className="rp-upstream-reveal"
              aria-label={revealKey ? up.hideSecret : up.revealSecret}
              aria-pressed={revealKey}
              onClick={() => setRevealKey((current) => !current)}
            >
              {revealKey ? <EyeOff size={15} /> : <Eye size={15} />}
            </button>
          }
          isDisabled={saving}
          isInvalid={!!errors.secret}
          errorMessage={errors.secret}
        />
        {!backup && !checked && (
          <p className="rp-upstream-status-line">{b.saveUncheckedHelp}</p>
        )}
        {result && (
          <section ref={resultElement} className="rp-management-verified space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Chip
                radius="sm"
                color="success"
                variant="flat"
                size="sm"
                startContent={<Check size={14} />}
              >
                {b.keyAccepted}
              </Chip>
              <BusyButton
                type="button"
                variant="light"
                size="sm"
                color="default"
                onPress={() => void check()}
                busy={phase === "check" || saving}
                startContent={<RefreshCw size={14} />}
              >
                {b.recheck}
              </BusyButton>
            </div>
            {(result.key_label || accountBalance !== undefined || result.balance.key_limit_remaining_micros !== undefined) && (
              <dl className="grid grid-cols-2 gap-3 text-xs">
                {accountBalance !== undefined && (
                  <div>
                    <dt className="text-default-500">{b.accountBalance}</dt>
                    <dd className="mt-1 text-sm font-medium tabular-nums">{money(accountBalance)}</dd>
                  </div>
                )}
                {result.balance.key_limit_remaining_micros !== undefined && (
                  <div>
                    <dt className="text-default-500">{b.keyLimit}</dt>
                    <dd className="mt-1 tabular-nums">{money(result.balance.key_limit_remaining_micros)}</dd>
                  </div>
                )}
                {result.key_label && (
                  <div>
                    <dt className="text-default-500">{b.keyLabel}</dt>
                    <dd className="mt-1 break-all">{result.key_label}</dd>
                  </div>
                )}
              </dl>
            )}
            {result.balance.error && (
              <p role="alert" className="text-xs leading-5 text-warning-700 dark:text-warning-400">
                {result.balance.error}
              </p>
            )}
            {enabledModels.length ? (
              <>
                <div className="rp-management-discovery-count">
                  <strong>{count(covered)}</strong>
                  <span>{b.coverage.replace("{total}", count(enabledModels.length))}</span>
                  <p className="mt-1 text-xs leading-5 text-default-500">{b.coverageHelp}</p>
                </div>
                <ul aria-label={b.coverage.replace("{total}", count(enabledModels.length))} className="rp-management-discovered-list">
                  {enabledModels.map((model) => (
                    <li key={model.id} className="flex flex-wrap justify-between gap-x-3 gap-y-1 text-xs">
                      <span>{model.name || model.id}</span>
                      <code className={`break-all ${model.available ? "text-default-500" : "text-default-400"}`}>
                        {model.available
                          ? model.backup_model
                          : model.backup_model
                            ? b.notOffered
                            : b.noMatch}
                      </code>
                    </li>
                  ))}
                </ul>
              </>
            ) : (
              <p className="text-xs leading-5 text-default-500">{b.coverageEmpty}</p>
            )}
            <p className="text-xs leading-5 text-default-500">{b.checkScope}</p>
          </section>
        )}
        <Accordion
          variant="light"
          selectedKeys={advanced ? ["advanced"] : []}
          onSelectionChange={(keys) => setAdvanced(keys === "all" || keys.has("advanced"))}
          className="rp-management-advanced px-0"
          itemClasses={{ trigger: "py-3", title: "text-sm font-medium", content: "pb-2" }}
        >
          <AccordionItem key="advanced" aria-label={b.advanced} title={b.advanced}>
            <div className="space-y-4">
              <div className="rp-upstream-numeric-grid">
                {numericFields().map((field) => (
                  <Input
                    key={field.key}
                    type="number"
                    label={field.label}
                    isRequired
                    value={values[field.key]}
                    onValueChange={(value) => update(field.key, value)}
                    min={field.min}
                    max={field.max}
                    step={1}
                    description={field.key === "priority" ? b.orderHelp : undefined}
                    isDisabled={saving}
                    isInvalid={!!errors[field.key]}
                    errorMessage={errors[field.key]}
                  />
                ))}
                <Select
                  label={t.proxy}
                  selectedKeys={[values.proxy_id]}
                  disallowEmptySelection
                  onChange={(event) => update("proxy_id", event.target.value || "direct")}
                  isDisabled={saving}
                >
                  {[{ id: "direct", name: t.direct }, ...proxies].map((proxy) => (
                    <SelectItem key={proxy.id}>{proxy.name}</SelectItem>
                  ))}
                </Select>
              </div>
              <p className="text-xs leading-5 text-default-500">{b.limitsHelp}</p>
              <div>
                <Switch
                  isSelected={values.enabled}
                  onValueChange={(value) => update("enabled", value)}
                  isDisabled={saving}
                >
                  {t.enabled}
                </Switch>
              </div>
              <Input
                label={b.managementKey}
                type={revealManagement ? "text" : "password"}
                autoComplete="new-password"
                value={values.management_key}
                onValueChange={(value) => update("management_key", value)}
                description={
                  managementSaved
                    ? `${b.managementKeySaved} ${b.managementKeyHelp[values.vendor]}`
                    : b.managementKeyHelp[values.vendor]
                }
                endContent={
                  <button
                    type="button"
                    className="rp-upstream-reveal"
                    aria-label={
                      revealManagement ? up.hideManagementKey : up.revealManagementKey
                    }
                    aria-pressed={revealManagement}
                    onClick={() => setRevealManagement((current) => !current)}
                  >
                    {revealManagement ? <EyeOff size={15} /> : <Eye size={15} />}
                  </button>
                }
                isDisabled={saving || values.remove_management_key}
                isInvalid={!!errors.management_key}
                errorMessage={errors.management_key}
              />
              {managementSaved && (
                <div>
                  <Switch
                    size="sm"
                    isSelected={values.remove_management_key}
                    onValueChange={(value) => update("remove_management_key", value)}
                    isDisabled={saving}
                  >
                    <span className="text-sm">{b.removeManagementKey}</span>
                  </Switch>
                </div>
              )}
            </div>
          </AccordionItem>
        </Accordion>
        {slow && (
          <p role="status" className="rp-upstream-status-line">
            {t.stillWorking}{" "}
            {phase === "check" && (
              <button
                type="button"
                className="rp-upstream-summary-attention"
                onClick={cancelRequest}
              >
                {up.cancelRequest}
              </button>
            )}
          </p>
        )}
      </div>
    </Dialog>
  );
}

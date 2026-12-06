"use client";
import { useState } from "react";
import { Button, addToast } from "@heroui/react";
import {
  AlertTriangle,
  ArrowDownToLine,
  CalendarClock,
  Plus,
  RefreshCw,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { api, dollars, errorMessage, knownTime } from "@/lib/api";
import { count, dateShort, moneyExact } from "@/lib/format";
import { isPriced } from "@/lib/images";
import {
  longContextFormKeys,
  longContextRates,
  maxLongContextThreshold,
} from "@/lib/long-context";
import { isBackup } from "@/lib/backups";
import { isDeepSeekModel, deepSeekModelID, deepSeekOutputLimit } from "@/lib/vendors";
import type { Model, Snapshot } from "@/lib/types";
import { useConsole } from "../console-provider";
import { Confirm, PageHeader } from "../shared";
import {
  ResourceForm,
  enabledField,
  type Field,
  type FormConfig,
  type FormValues,
} from "../resource-form";
import { ModelImport } from "../model-import";
import { ModelPriceUpdate } from "../model-price-update";
import {
  ModelCatalog,
  deepSeekFormKeys,
  deepSeekModelKeys,
  imageRateFields,
  imageRateLabels,
  longRateLabels,
  modelProviders,
  rateFields,
  rateLabels,
  requiredRates,
  routesImages,
} from "./models-shared";

// The operator's view of Models & rates: the catalog plus the actions that
// change it and the dialogs behind them.
export function ModelsAdmin() {
  const { state, refresh } = useConsole();
  const [importing, setImporting] = useState(false);
  const [updatingPrices, setUpdatingPrices] = useState(false);
  const [form, setForm] = useState<FormConfig | null>(null);
  const [disable, setDisable] = useState<Model | null>(null);
  const [busy, setBusy] = useState("");
  async function save(body: Model | Record<string, unknown>) {
    if (
      body.enabled &&
      requiredRates(body as Record<string, unknown>).some(
        (key) =>
          !Number.isFinite(Number(body[key as keyof typeof body])) ||
          Number(body[key as keyof typeof body]) <= 0,
      )
    )
      throw new Error(t.modelPositiveRates);
    // protocols is computed by the gateway, and off_peak comes only with
    // DeepSeek's reference price, which the gateway keeps itself.
    await api(
      "/api/admin/models",
      Object.fromEntries(Object.entries(body).filter(([key]) => key !== "protocols" && key !== "off_peak")),
    );
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }
  function open(model?: Model) {
    // Long context rates are edited with the other manual rates. A verified
    // reference keeps the provider's published long context price. DeepSeek
    // has no long context price.
    const deepSeek = (values: FormValues) => values.provider === "deepseek";
    const editsLongContext = (values: FormValues) =>
      !routesImages(values) && !deepSeek(values) && (!model?.pricing_reference || !!values.manual_pricing);
    // DeepSeek may produce up to its output limit, never below 393,216, so a
    // DeepSeek model's cap may go that high.
    const outputCap = (values: FormValues) =>
      deepSeek(values) ? Math.max(Number(values.output_limit) || 0, deepSeekOutputLimit) : 65536;
    // A DeepSeek model must not carry another vendor's model name.
    const vendorNamed = (value: string, values: FormValues) =>
      deepSeek(values) && /^(claude|anthropic|gpt|chatgpt|codex|o[0-9])/i.test(value.trim()) ? ds.vendorNamed : undefined;
    const offPeak = isDeepSeekModel(model) ? model?.off_peak : undefined;
    setForm({
      title: model ? t.editModel : t.addModel,
      // An Add dialog names the action; an Edit dialog says "Save changes".
      submitLabel: model ? t.save : t.addModel,
      description: `${p.balanceHelp} ${p.manualHelp}`,
      fields: [
        {
          key: "id",
          label: t.modelID,
          required: true,
          readOnly: !!model,
          validate: (value, values) =>
            !model &&
            state.models.some((existing) => existing.id === value.trim())
              ? t.modelIDExists
              : vendorNamed(value, values),
        },
        { key: "name", label: t.name, required: true, validate: vendorNamed },
        {
          key: "provider",
          label: t.provider,
          type: "select",
          options: modelProviders,
          required: true,
          validate: (value, values) => model?.pricing_reference && !values.manual_pricing && value !== model.provider ? p.manualRequired : undefined,
        },
        { key: "upstream_model", label: t.upstreamModel, required: true,
          description: (values) => (deepSeek(values) ? ds.upstreamHint : undefined),
          validate: (value, values) =>
            model?.pricing_reference && !values.manual_pricing && value !== model.upstream_model
              ? p.manualRequired
              : deepSeek(values) && !deepSeekModelID(value.trim())
                ? ds.upstreamInvalid
                : undefined,
        },
        {
          key: "manual_pricing", label: p.useManual, type: "switch",
          description: p.manualHelp, visibleWhen: () => !!model?.pricing_reference,
        },
        ...rateFields.map(
          (key, i): Field => ({
            key,
            label: rateLabels[i],
            type: "number",
            required: true,
            visibleWhen: (values) => !model?.pricing_reference || !!values.manual_pricing,
            description: i === 0 ? t.modelExplicitCacheRates : undefined,
            validate: (value, values) =>
              values.enabled &&
              requiredRates(values).includes(key) &&
              (!Number.isFinite(Number(value)) || dollars(value) <= 0)
                ? t.modelPositiveRate
                : undefined,
            section: i === 0 ? t.salesRates : i === 4 ? t.costRates : undefined,
          }),
        ),
        ...imageRateFields.map(
          (key, i): Field => ({
            key,
            label: imageRateLabels[i],
            type: "number",
            required: true,
            visibleWhen: (values) => routesImages(values) && (!model?.pricing_reference || !!values.manual_pricing),
            description: i === 0 ? im.imageRatesHelp : undefined,
            validate: (value, values) =>
              values.enabled && (!Number.isFinite(Number(value)) || dollars(value) <= 0) ? t.modelPositiveRate : undefined,
            section: i === 0 ? im.imageRates : undefined,
          }),
        ),
        {
          key: "off_peak_rates",
          label: ds.offPeakRates,
          type: "note",
          visibleWhen: (values) => !!offPeak && deepSeek(values) && !values.manual_pricing,
          description: offPeak
            ? ds.offPeakRatesValue
                .replace("{input}", moneyExact(offPeak.input_rate))
                .replace("{output}", moneyExact(offPeak.output_rate))
                .replace("{cached}", moneyExact(offPeak.cached_rate))
                .replace("{write}", moneyExact(offPeak.cache_write_rate))
            : undefined,
        },
        {
          key: "margin_warning",
          label: ds.marginWarningTitle,
          type: "note",
          tone: "warning",
          visibleWhen: (values) => !!model?.pricing_reference && isDeepSeekModel(model) && !!values.manual_pricing,
          description: ds.marginWarning,
        },
        {
          key: "context_window",
          label: ds.contextWindow,
          type: "number",
          description: ds.contextWindowHelp,
          half: true,
          section: ds.limitsSection,
          visibleWhen: deepSeek,
          validate: (value) =>
            value.trim() && (!Number.isInteger(Number(value)) || Number(value) < 0 || Number(value) > 100_000_000) ? ds.contextWindowRange : undefined,
        },
        {
          key: "output_limit",
          label: ds.outputLimit,
          type: "number",
          half: true,
          visibleWhen: deepSeek,
          validate: (value) =>
            value.trim() && (!Number.isInteger(Number(value)) || Number(value) < 0 || Number(value) > 1_000_000) ? ds.outputLimitRange : undefined,
        },
        {
          key: "accepts_images",
          label: ds.acceptsImages,
          type: "switch",
          description: ds.acceptsImagesHelp,
          visibleWhen: deepSeek,
        },
        {
          key: "default_thinking_disabled",
          label: ds.defaultThinking,
          type: "switch",
          visibleWhen: deepSeek,
        },
        {
          key: "long_context_enabled",
          label: lc.longContextEnabled,
          type: "switch",
          description: lc.longContextHelp,
          section: lc.longContextRates,
          visibleWhen: (values) => editsLongContext(values),
        },
        {
          key: "long_context_above",
          label: lc.longContextAbove,
          type: "number",
          min: 1,
          required: true,
          visibleWhen: (values) => editsLongContext(values) && !!values.long_context_enabled,
          validate: (value) =>
            !Number.isInteger(Number(value)) || Number(value) < 1 || Number(value) > maxLongContextThreshold
              ? lc.thresholdRange
              : undefined,
        },
        ...longContextRates.map(
          ({ field, standard }, i): Field => ({
            key: field,
            label: longRateLabels[i],
            type: "number",
            required: true,
            visibleWhen: (values) => editsLongContext(values) && !!values.long_context_enabled,
            validate: (value, values) =>
              !Number.isFinite(Number(value))
                ? undefined
                : i % 4 < 2 && dollars(value) <= 0
                  ? lc.positiveRate
                  : dollars(value) < dollars(values[standard])
                    ? lc.belowStandard
                    : undefined,
          }),
        ),
        {
          key: "max_output_tokens",
          label: t.maxOutput,
          type: "number",
          min: 1,
          required: true,
          validate: (value, values) =>
            !Number.isInteger(Number(value)) ||
            Number(value) < 1 ||
            Number(value) > outputCap(values)
              ? t.modelOutputCapRange.replace("{max}", count(outputCap(values)))
              : undefined,
        },
        enabledField,
      ],
      initial: model
        ? {
            id: model.id,
            name: model.name,
            provider: model.provider,
            upstream_model: model.upstream_model,
            enabled: model.enabled,
            billing_mode: "metered",
            manual_pricing: !model.pricing_reference,
            max_output_tokens: model.max_output_tokens,
            ...Object.fromEntries(
              rateFields.map((key) => [
                key,
                (model[key as keyof Model] as number) / 1e6,
              ]),
            ),
            ...Object.fromEntries(
              imageRateFields.map((key) => [key, ((model[key as keyof Model] as number | undefined) ?? 0) / 1e6]),
            ),
            long_context_enabled: !!model.long_context,
            long_context_above: model.long_context?.above_input_tokens ?? "",
            ...Object.fromEntries(
              longContextRates.map(({ field, key }) => [field, model.long_context ? model.long_context[key] / 1e6 : ""]),
            ),
            context_window: model.context_window || "",
            output_limit: model.output_limit || "",
            accepts_images: !!model.input_modalities?.includes("image"),
            default_thinking_disabled: model.default_thinking === "disabled",
          }
        : {
            id: "",
            name: "",
            provider: "openai",
            upstream_model: "",
            enabled: true,
            billing_mode: "metered",
            manual_pricing: true,
            max_output_tokens: 4096,
            ...Object.fromEntries(rateFields.map((key) => [key, ""])),
            ...Object.fromEntries(imageRateFields.map((key) => [key, ""])),
            long_context_enabled: false,
            long_context_above: "",
            ...Object.fromEntries(longContextRates.map(({ field }) => [field, ""])),
            context_window: "",
            output_limit: "",
            accepts_images: false,
            default_thinking_disabled: false,
          },
      // A new DeepSeek model starts with DeepSeek's published limits.
      onChange: (key, value, values) =>
        key === "provider" && value === "deepseek" && !model
          ? {
              ...values,
              context_window: values.context_window || 1048576,
              output_limit: values.output_limit || deepSeekOutputLimit,
              max_output_tokens: Number(values.max_output_tokens) === 4096 ? deepSeekOutputLimit : values.max_output_tokens,
            }
          : values,
      onSubmit: async (values) => {
        if (model && values.id !== model.id)
          throw new Error(t.modelID + ": " + model.id);
        const id = String(values.id).trim();
        if (!model) {
          const latest = await api<Snapshot>("/api/state");
          if (latest.models.some((existing) => existing.id === id))
            throw new Error(t.modelIDExists);
        }
        // DeepSeek's limits and modes belong to DeepSeek models only.
        const deepSeekFields = deepSeek(values)
          ? {
              context_window: Number(values.context_window) || 0,
              output_limit: Number(values.output_limit) || 0,
              input_modalities: values.accepts_images ? ["text", "image"] : ["text"],
              default_thinking: values.default_thinking_disabled ? "disabled" : "",
            }
          : {};
        const formOnly = [...longContextFormKeys, ...deepSeekFormKeys, ...(deepSeek(values) ? [] : deepSeekModelKeys)];
        await save({
          ...Object.fromEntries(Object.entries(model ?? {}).filter(([key]) => deepSeek(values) || !deepSeekModelKeys.includes(key))),
          ...Object.fromEntries(Object.entries(values).filter(([key]) => !formOnly.includes(key))),
          ...deepSeekFields,
          billing_mode: "metered",
          manual_pricing: !!values.manual_pricing,
          ...(values.manual_pricing ? { pricing_reference: null, pricing_note: "" } : {}),
          id,
          ...(!model ? { create_only: true } : {}),
          ...Object.fromEntries(
            rateFields.map((key) => [
              key,
              dollars(values[key]),
            ]),
          ),
          ...Object.fromEntries(
            imageRateFields.map((key) => [key, routesImages(values) ? dollars(values[key]) : 0]),
          ),
          long_context:
            !routesImages(values) && !deepSeek(values) && values.long_context_enabled
              ? {
                  above_input_tokens: Number(values.long_context_above),
                  ...Object.fromEntries(longContextRates.map(({ field, key }) => [key, dollars(values[field])])),
                }
              : null,
          max_output_tokens: Number(values.max_output_tokens),
        });
      },
    });
  }
  const enabledCount = state.models.filter((model) => model.enabled).length;
  const referenceCount = state.models.filter((model) => !!model.pricing_reference).length;
  const missingPriceCount = state.models.filter((model) => !isPriced(model)).length;
  const hasDeepSeek = state.models.some(isDeepSeekModel);
  // The off-peak check's verdict. The reason says why prices are suspended: a
  // verified difference, or a verdict the gateway could not read, which comes
  // without a check time (Go's zero time), so none is shown.
  const offPeakState = hasDeepSeek ? state.deepseek_offpeak : undefined;
  // Holiday data that ends within 30 days, or is missing, leaves later lunar
  // holidays at peak prices.
  const [opened] = useState(() => Date.now());
  const calendarThrough = state.deepseek_calendar_through;
  const calendarNotice = !hasDeepSeek
    ? ""
    : !calendarThrough
      ? ds.calendarMissing
      : Date.parse(`${calendarThrough}T23:59:59Z`) - opened < 30 * 86_400_000
        ? ds.calendarWarning.replace("{date}", calendarThrough)
        : "";
  function toggle(model: Model) {
    if (model.enabled) {
      setDisable(model);
      return;
    }
    setBusy(model.id);
    void save({ ...model, enabled: true })
      .catch((e) => addToast({ title: errorMessage(e), color: "danger" }))
      .finally(() => setBusy(""));
  }
  return (
    <div className="rp-management-models">
      <PageHeader
        title={t.models}
        description={t.modelsDescription}
        action={
          <div className="rp-management-actions">
            <Button variant="light" startContent={<Plus size={15} />} onPress={() => open()}>{t.addModel}</Button>
            <Button variant="bordered" startContent={<RefreshCw size={15} />} isDisabled={!state.models.length} onPress={() => setUpdatingPrices(true)}>{p.update}</Button>
            <Button color="primary" startContent={<ArrowDownToLine size={16} />} onPress={() => setImporting(true)}>
              {t.modelImportTitle}
            </Button>
          </div>
        }
      />
      {offPeakState?.suspended && (
        <div className="rp-management-banner" role="status">
          <AlertTriangle size={17} aria-hidden="true" />
          <div>
            <h2>{ds.offPeakSuspended}</h2>
            <p>{ds.offPeakSuspendedBody}</p>
            {offPeakState.reason && <p>{ds.offPeakReason.replace("{reason}", offPeakState.reason)}</p>}
            {knownTime(offPeakState.checked_at) && <p>{ds.offPeakChecked.replace("{time}", dateShort(offPeakState.checked_at))}</p>}
          </div>
        </div>
      )}
      {calendarNotice && (
        <div className="rp-management-banner" role="status">
          <CalendarClock size={17} aria-hidden="true" />
          <div>
            <h2>{ds.scheduleTitle}</h2>
            <p>{calendarNotice}</p>
          </div>
        </div>
      )}
      <div className="rp-management-metrics" role="group" aria-label={p.catalog}>
        {[
          { label: p.enabledModels, value: enabledCount, total: state.models.length, tone: "active" },
          { label: p.referenceModels, value: referenceCount, total: null, tone: "reference" },
          { label: missingPriceCount ? p.needsPricing : p.customModels, value: missingPriceCount || state.models.filter((model) => !model.pricing_reference && isPriced(model)).length, total: null, tone: missingPriceCount ? "attention" : "custom" },
        ].map((metric) => (
          <div key={metric.label} className="rp-management-metric" data-tone={metric.tone}>
            <span className="rp-management-metric-label"><i aria-hidden="true" />{metric.label}</span>
            <strong>{count(metric.value)}{metric.total !== null && <span> / {count(metric.total)}</span>}</strong>
          </div>
        ))}
      </div>
      <ModelCatalog
        operator
        busy={busy}
        onEdit={(model) => open(model)}
        onToggle={toggle}
        onImport={() => setImporting(true)}
      />
      {updatingPrices && <ModelPriceUpdate onClose={() => setUpdatingPrices(false)} onUpdated={() => refresh({ throwOnError: true })} />}
      {importing && (
        <ModelImport
          credentials={(state.credentials || []).filter((credential) => !isBackup(state.endpoints?.find((endpoint) => endpoint.id === credential.endpoint_id)))}
          endpoints={(state.endpoints || []).filter((endpoint) => !isBackup(endpoint))}
          models={state.models}
          onClose={() => setImporting(false)}
          onCredentialSaved={refresh}
          onImported={() => refresh({ throwOnError: true })}
        />
      )}
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}
      {disable && (
        <Confirm
          title={`${t.disabledConfirmTitle}: ${disable.name}`}
          body={t.disabledConfirmBody}
          action={t.disable}
          onClose={() => setDisable(null)}
          onConfirm={() => save({ ...disable, enabled: false })}
        />
      )}
    </div>
  );
}

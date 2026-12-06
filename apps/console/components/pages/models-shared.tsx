"use client";
import { useState } from "react";
import Link from "next/link";
import { Button, Chip, Input, Select, SelectItem } from "@heroui/react";
import { ArrowUpRight, Edit3, Power, Search, ShieldCheck } from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { flexEn as fx } from "@/i18n/flex-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { safeReferenceURL } from "@/lib/pricing";
import { isImageUpstream, isPriced } from "@/lib/images";
import { compactTokens } from "@/lib/long-context";
import { count, moneyExact } from "@/lib/format";
import { resourceStatus } from "@/lib/status";
import { isDeepSeekModel, offPeakPriced, vendorGlyph, vendorLabel } from "@/lib/vendors";
import type { Model } from "@/lib/types";
import { useConsole } from "../console-provider";
import { ScheduleInfo } from "../deepseek";
import { DataTable, Empty, IconButton, Status } from "../shared";

// A comma-separated list of model IDs as one form value.
export const modelList = (value: unknown) =>
  String(value ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);

export const modelProviders = [
  { key: "openai", label: t.openai },
  { key: "anthropic", label: t.anthropic },
  { key: "deepseek", label: ds.vendor },
];

export const rateFields = [
  "input_rate",
  "output_rate",
  "cached_rate",
  "cache_write_rate",
  "cost_input_rate",
  "cost_output_rate",
  "cost_cached_rate",
  "cost_cache_write_rate",
];
export const rateLabels = [
  t.inputRate,
  t.outputRate,
  t.cachedRate,
  t.cacheWriteRate,
  t.costInputRate,
  t.costOutputRate,
  t.costCachedRate,
  t.costCacheWriteRate,
];
export const imageRateFields = ["image_input_rate", "image_output_rate", "cost_image_input_rate", "cost_image_output_rate"];
export const imageRateLabels = [im.imageInputRate, im.imageOutputRate, im.costImageInputRate, im.costImageOutputRate];
// Model fields only DeepSeek models have, and the form fields behind them.
export const deepSeekModelKeys = ["context_window", "output_limit", "input_modalities", "default_thinking"];
export const deepSeekFormKeys = ["accepts_images", "default_thinking_disabled", "off_peak_rates", "margin_warning"];
export const longRateLabels = [
  lc.longInputRate,
  lc.longOutputRate,
  lc.longCachedRate,
  lc.longCacheWriteRate,
  lc.costLongInputRate,
  lc.costLongOutputRate,
  lc.costLongCachedRate,
  lc.costLongCacheWriteRate,
];

export const routesImages = (values: Record<string, unknown>) =>
  isImageUpstream(String(values.provider ?? ""), String(values.upstream_model ?? ""));
// The rates an enabled model needs. Image models publish no text output price.
export const requiredRates = (values: Record<string, unknown>) =>
  routesImages(values)
    ? ["input_rate", "cost_input_rate", ...imageRateFields]
    : ["input_rate", "output_rate", "cost_input_rate", "cost_output_rate"];

// A vendor glyph and label; DeepSeek adds the APIs it serves.
export function VendorCell({ provider, detail }: { provider: string; detail?: string }) {
  return (
    <span className="rp-management-provider">
      <i aria-hidden="true" data-provider={provider}>{vendorGlyph(provider)}</i>
      <span>
        {vendorLabel(provider)}
        {detail && <small>{detail}</small>}
      </span>
    </span>
  );
}

// The models table keeps one set of columns. An image model shows its text and
// image prices together: input, output, cached input, and no cache writes. A
// text model with a long context or Flex price shows it under each standard
// rate.
export function modelRateCells(model: Model) {
  if (!isPriced(model))
    return [0, 1, 2, 3].map((i) => <span key={i} className="rp-management-rate">{t.notPriced}</span>);
  if (model.kind !== "image") {
    const long = model.long_context;
    const flex = model.flex;
    // A DeepSeek model's standard rates are its peak rates; its off-peak
    // price is half, and DeepSeek bills cache writes as cache-miss input.
    const offPeak = isDeepSeekModel(model) ? model.off_peak : undefined;
    const writeAsInput = isDeepSeekModel(model) && model.cache_write_rate === model.input_rate;
    const longRates = long ? [long.input_rate, long.output_rate, long.cached_rate, long.cache_write_rate] : [];
    const flexRates = flex ? [flex.input_rate, flex.output_rate, flex.cached_rate, flex.cache_write_rate] : [];
    const offPeakRates = offPeak ? [offPeak.input_rate, offPeak.output_rate, offPeak.cached_rate, offPeak.cache_write_rate] : [];
    // Second prices are compact lines, a text label and a figure, so a row of
    // them still fits the table.
    return [model.input_rate, model.output_rate, model.cached_rate, model.cache_write_rate].map((rate, i) =>
      long || flex || offPeak || writeAsInput ? (
        <span key={i} className="rp-management-rate flex flex-col gap-0.5">
          <span>{moneyExact(rate)}</span>
          {long && (
            <small>
              {lc.over.replace("{tokens}", compactTokens(long.above_input_tokens))}: <span>{moneyExact(longRates[i])}</span>
            </small>
          )}
          {flex && (
            <small>
              {fx.flex}: <span>{moneyExact(flexRates[i])}</span>
            </small>
          )}
          {offPeak && (
            <small>
              {ds.offPeakPrice}: <span>{moneyExact(offPeakRates[i])}</span>
              {i === 0 && <ScheduleInfo />}
            </small>
          )}
          {writeAsInput && i === 3 && <small>{ds.cacheWriteEqualsInput}</small>}
        </span>
      ) : (
        <span key={i} className="rp-management-rate">{moneyExact(rate)}</span>
      ),
    );
  }
  const line = (rate: number, label: string) => (
    <span key={label} className="flex items-baseline gap-1.5">
      <span>{moneyExact(rate)}</span>
      <small className="text-xs text-default-500">{label}</small>
    </span>
  );
  return [
    <span key="input" className="rp-management-rate flex flex-col gap-0.5">{line(model.input_rate, im.text)}{line(model.image_input_rate ?? 0, im.image)}</span>,
    <span key="output" className="rp-management-rate flex flex-col gap-0.5">{model.output_rate > 0 && line(model.output_rate, im.text)}{line(model.image_output_rate ?? 0, im.image)}</span>,
    <span key="cached" className="rp-management-rate">{moneyExact(model.cached_rate)}</span>,
    <span key="write" className="rp-management-rate text-default-400">{im.notApplicable}</span>,
  ];
}

// The catalog both Models views show: the status tabs, the filters, the table
// and the notes under it. An operator also gets the row actions.
export function ModelCatalog({
  operator,
  onEdit,
  onToggle,
  busy = "",
  onImport,
}: {
  operator: boolean;
  onEdit?: (model: Model) => void;
  onToggle?: (model: Model) => void;
  busy?: string;
  onImport?: () => void;
}) {
  const { state } = useConsole();
  const [search, setSearch] = useState("");
  const [provider, setProvider] = useState("all");
  const [status, setStatus] = useState("all");
  const models = state.models.filter(
    (model) =>
      (provider === "all" || model.provider === provider) &&
      (status === "all" || (status === "enabled" ? model.enabled : !model.enabled)) &&
      `${model.id} ${model.name}`.toLowerCase().includes(search.toLowerCase()),
  );
  const enabledCount = state.models.filter((model) => model.enabled).length;
  const hasFilters = !!search || provider !== "all" || status !== "all";
  const hasDeepSeek = state.models.some(isDeepSeekModel);
  return (
    <section className="rp-management-catalog" aria-label={p.catalog}>
      <div className="rp-management-catalog-heading">
        <div className="rp-management-tabs" role="group" aria-label={p.filterStatus}>
          {[
            { id: "all", label: p.allModels, count: state.models.length },
            { id: "enabled", label: t.enabled, count: enabledCount },
            { id: "disabled", label: p.inactiveModels, count: state.models.length - enabledCount },
          ].map((filter) => <button key={filter.id} type="button" aria-pressed={status === filter.id} onClick={() => setStatus(filter.id)}>{filter.label}<span>{count(filter.count)}</span></button>)}
        </div>
        <span className="rp-management-unit">{p.pricingBasis}</span>
      </div>
      <div className="rp-management-filters">
        <Input
          aria-label={t.search}
          placeholder={t.search}
          value={search}
          onValueChange={setSearch}
          startContent={<Search size={16} />}
          className="rp-management-search"
          variant="bordered"
          isClearable
          onClear={() => setSearch("")}
        />
        <Select
          aria-label={p.filterProvider}
          className="rp-management-provider-filter"
          variant="bordered"
          disallowEmptySelection
          selectedKeys={[provider]}
          onChange={(e) => setProvider(e.target.value)}
        >
          <SelectItem key="all">{t.all}</SelectItem>
          <SelectItem key="openai">{t.openai}</SelectItem>
          <SelectItem key="anthropic">{t.anthropic}</SelectItem>
          <SelectItem key="deepseek">{ds.vendor}</SelectItem>
        </Select>
        <span className="rp-management-result-count" role="status">{p.results.replace("{visible}", count(models.length)).replace("{total}", count(state.models.length))}</span>
      </div>
      <DataTable
        caption={t.models}
        dense
        columns={[
          t.model,
          t.provider,
          t.input,
          t.output,
          t.cached,
          t.cacheWrite,
          t.status,
          ...(operator ? [t.actions] : []),
        ]}
        rows={models.map((model) => [
          <div key="model" className="rp-management-model-name">
            <p className="font-medium">{model.name}</p>
            <p className="mt-1 font-mono text-xs text-default-500">
              {model.id}
            </p>
            {!isPriced(model) && (
              <Chip radius="sm" size="sm" variant="flat" className="mt-2">
                {p.legacy}
              </Chip>
            )}
            {model.kind === "image" && (
              <Chip radius="sm" size="sm" variant="flat" className="mt-2">
                {im.imageModel}
              </Chip>
            )}
            {operator && model.pricing_reference && safeReferenceURL(model.pricing_reference.source_url) && (
              <Link href={safeReferenceURL(model.pricing_reference.source_url)!} target="_blank" rel="noopener noreferrer" className="rp-management-source-link" title={p.updatedAt.replace("{time}", new Date(model.pricing_reference.checked_at).toLocaleString())}>
                {p.referenceShort}<ArrowUpRight size={11} />
              </Link>
            )}
          </div>,
          <VendorCell key="provider" provider={model.provider} detail={isDeepSeekModel(model) ? ds.apisBoth : undefined} />,
          ...modelRateCells(model),
          <Status key="enabled" {...resourceStatus(model.enabled)} />,
          ...(operator
            ? [
                <div key="actions" className="flex">
                  <IconButton label={t.edit} onPress={() => onEdit?.(model)}>
                    <Edit3 size={16} />
                  </IconButton>
                  <IconButton
                    label={model.enabled ? t.disable : t.enable}
                    busy={busy === model.id}
                    onPress={() => onToggle?.(model)}
                  >
                    <Power size={16} />
                  </IconButton>
                </div>,
              ]
            : []),
        ])}
        empty={
          <Empty
            title={hasFilters ? p.catalogEmpty : t.noModels}
            body={
              hasFilters
                ? t.resetSearch
                : operator
                  ? t.modelsEmptySetup
                  : t.noModelsBody
            }
            action={
              hasFilters ? <Button variant="bordered" onPress={() => { setSearch(""); setProvider("all"); setStatus("all"); }}>{p.resetFilters}</Button> : operator && onImport ? (
                <Button color="primary" onPress={onImport}>
                  {t.modelImportTitle}
                </Button>
              ) : undefined
            }
          />
        }
      />
      <div className="rp-management-catalog-footer"><ShieldCheck size={14} /><p>{p.balanceHelp}</p></div>
      {hasDeepSeek && (
        <div className="rp-management-catalog-footer">
          <ShieldCheck size={14} />
          <p>
            {ds.servedBy}
            {/* Without off-peak prices, as while the off-peak check is
                suspended, every DeepSeek request bills at peak. */}
            {offPeakPriced(state.models) && <ScheduleInfo />}
          </p>
        </div>
      )}
    </section>
  );
}

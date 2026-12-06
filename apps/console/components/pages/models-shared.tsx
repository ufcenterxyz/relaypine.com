"use client";
import { useState, type ReactNode } from "react";
import Link from "next/link";
import { Popover, PopoverContent, PopoverTrigger, addToast } from "@heroui/react";
import { ArrowUpRight, Check, ChevronDown, Copy } from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { flexEn as fx } from "@/i18n/flex-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { modelsEn as m } from "@/i18n/areas/models-en";
import { modelsAdminEn as ma } from "@/i18n/areas/modelsAdmin-en";
import { safeReferenceURL } from "@/lib/pricing";
import { isImageUpstream, isPriced } from "@/lib/images";
import { count, dateTime, getFormatLocale, moneyExact } from "@/lib/format";
import { protocolsOf, vendorGlyph, vendorLabel } from "@/lib/vendors";
import type { Model } from "@/lib/types";
import { ScheduleInfo } from "../deepseek";
import { resourceStatus } from "@/lib/status";
import { Status, Truncated } from "../shared";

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

// A model the gateway can serve but that has no rates to charge with. The
// tab, the phone card, the row tag, the "Set rates" action and the enable
// path all ask this one question, so a model with one rate but not the other
// reads the same everywhere.
export const needsPricing = (model: Model) =>
  model.billing_mode !== "usage_only" && !isPriced(model);

// The rates an enabled model needs. Image models publish no text output price.
export const requiredRates = (values: Record<string, unknown>) =>
  routesImages(values)
    ? ["input_rate", "cost_input_rate", ...imageRateFields]
    : ["input_rate", "output_rate", "cost_input_rate", "cost_output_rate"];

// The four rate categories of a model, each with the customer rate and the
// upstream cost the console shows side by side.
export const rateCategories = [
  { sales: "input_rate", cost: "cost_input_rate", label: t.input },
  { sales: "output_rate", cost: "cost_output_rate", label: t.output },
  { sales: "cached_rate", cost: "cost_cached_rate", label: t.cached },
  { sales: "cache_write_rate", cost: "cost_cache_write_rate", label: t.cacheWrite },
] as const;

type TierRates = Record<string, number>;
const salesOf = (tier: object) =>
  rateCategories.map(({ sales }) => (tier as TierRates)[sales] ?? 0);
const costsOf = (tier: object) =>
  rateCategories.map(({ cost }) => (tier as TierRates)[cost] ?? 0);

// The decimals a rate needs: two by default, up to six, never truncated.
export const rateDecimals = (rates: number[]) => {
  let decimals = 2;
  for (const rate of rates) {
    const fraction = (rate / 1e6).toFixed(6).replace(/0+$/, "").split(".")[1] ?? "";
    decimals = Math.max(decimals, Math.min(6, fraction.length));
  }
  return decimals;
};

// A rate in USD per one million tokens, padded to its column's decimals so
// the figures line up.
export const padMoney = (micros: number, decimals: number) =>
  new Intl.NumberFormat(getFormatLocale(), {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  }).format((micros || 0) / 1e6);

// A vendor glyph and label; DeepSeek adds the APIs it serves.
export function VendorCell({ provider, detail }: { provider: string; detail?: string }) {
  return (
    <span className="rp-management-provider rp-vendor">
      <i aria-hidden="true" data-provider={provider}>{vendorGlyph(provider)}</i>
      <span>
        {vendorLabel(provider)}
        {detail && <small>{detail}</small>}
      </span>
    </span>
  );
}

// The client API that serves a model: both for DeepSeek, the vendor's own
// format otherwise.
export function protocolLabel(model: Model) {
  const protocols = protocolsOf(model);
  if (protocols.length > 1) return ds.apisBoth;
  return protocols[0] === "anthropic" ? ds.apiAnthropic : ds.apiOpenAI;
}

// The model ID with a copy control. The button is named after the ID it
// copies, so a row's control is never just "Copy".
export function CopyID({ value, label }: { value: string; label: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="rp-model-copy"
      aria-label={label}
      title={label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          setCopied(true);
          setTimeout(() => setCopied(false), 1800);
          addToast({ title: t.copied, color: "success" });
        } catch {
          addToast({ title: t.copyFailed, color: "danger" });
        }
      }}
    >
      {copied ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
    </button>
  );
}

// A model ID line: the ID in mono with its copy control.
export function ModelID({ model }: { model: Model }) {
  return (
    <span className="rp-model-id">
      <code>{model.id}</code>
      <CopyID value={model.id} label={m.copyID.replace("{model}", model.id)} />
    </span>
  );
}

// One rate figure: the amount, or "Not charged" when the rate is zero.
export function RateFigure({ rate, decimals = 2 }: { rate: number; decimals?: number }) {
  return rate > 0 ? (
    <span className="rp-rate-figure">{padMoney(rate, decimals)}</span>
  ) : (
    <span className="rp-rate-none">{t.noRelayCharge}</span>
  );
}

// A text or image price of an image model: the amount and what it prices.
export function RateLine({ rate, label, decimals }: { rate: number; label: string; decimals: number }) {
  return (
    <span className="rp-rate-line">
      <span className="rp-rate-figure">{padMoney(rate, decimals)}</span>
      <small>{label}</small>
    </span>
  );
}

export interface Tier {
  key: string;
  title: string;
  help: ReactNode;
  sales: number[];
  costs: number[];
}

// The prices that replace the standard rates under a condition: a long
// prompt, OpenAI's Flex tier (itself with a long prompt price) and DeepSeek's
// off-peak period.
export function modelTiers(model: Model): Tier[] {
  const tiers: Tier[] = [];
  const long = model.long_context;
  if (long) {
    tiers.push({
      key: "long",
      title: lc.promptsOver.replace("{tokens}", count(long.above_input_tokens)),
      help: <p>{lc.longContextHelp}</p>,
      sales: salesOf(long),
      costs: costsOf(long),
    });
  }
  const flex = model.flex;
  if (flex) {
    const [before, after] = m.flexHelp.split("{tier}");
    tiers.push({
      key: "flex",
      title: fx.flexRates,
      help: (
        <>
          <p>
            {before}
            <code>service_tier: &quot;flex&quot;</code>
            {after}
          </p>
          {long && !flex.long_context && (
            <p>{m.flexLimit.replace("{tokens}", count(long.above_input_tokens))}</p>
          )}
        </>
      ),
      sales: salesOf(flex),
      costs: costsOf(flex),
    });
    if (flex.long_context) {
      tiers.push({
        key: "flex-long",
        title: fx.flexPromptsOver.replace("{tokens}", count(flex.long_context.above_input_tokens)),
        help: <p>{m.flexLongHelp}</p>,
        sales: salesOf(flex.long_context),
        costs: costsOf(flex.long_context),
      });
    }
  }
  const offPeak = model.off_peak;
  if (offPeak) {
    tiers.push({
      key: "off-peak",
      title: ds.offPeakRates,
      help: (
        <p>
          {m.offPeakHelp}
          <ScheduleInfo />
        </p>
      ),
      sales: salesOf(offPeak),
      costs: costsOf(offPeak),
    });
  }
  return tiers;
}

// The tier's four customer rates as label and figure pairs. With `decimals`
// the figures are padded like the grid above them, never below what the tier's
// own rate needs.
export function TierRates({
  sales,
  decimals,
}: {
  sales: number[];
  decimals?: number[];
}) {
  return (
    <dl className="rp-tier-rates">
      {rateCategories.map(({ sales: key, label }, index) => (
        <div key={key}>
          <dt>{label}</dt>
          <dd>
            <RateFigure
              rate={sales[index]}
              decimals={Math.max(
                decimals?.[index] ?? 0,
                rateDecimals([sales[index]]),
              )}
            />
          </dd>
        </div>
      ))}
    </dl>
  );
}

// When the model's rates were last verified against the vendor's own page.
export function ReferenceLine({ model }: { model: Model }) {
  const reference = model.pricing_reference;
  if (!reference) return null;
  const url = safeReferenceURL(reference.source_url);
  return (
    <p className="rp-tier-source">
      {m.checked.replace("{date}", dateTime(reference.checked_at))}
      {url && (
        <Link href={url} target="_blank" rel="noopener noreferrer">
          {reference.source_name || p.source}
          <ArrowUpRight size={12} aria-hidden="true" />
        </Link>
      )}
    </p>
  );
}

// The customer's "Pricing tiers" popover: every price that replaces the
// standard rates, each labelled with the condition that selects it.
export function PricingTiers({ model }: { model: Model }) {
  const tiers = modelTiers(model);
  if (!tiers.length && !model.pricing_reference) return null;
  return (
    <Popover placement="bottom-start" showArrow>
      <PopoverTrigger>
        <button
          type="button"
          className="rp-tier-trigger"
          aria-label={m.pricingTiersFor.replace("{model}", model.name)}
        >
          {m.pricingTiers}
          <ChevronDown size={12} aria-hidden="true" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="rp-tier-popover">
        <p className="rp-tier-heading">{m.pricingTiers}</p>
        {tiers.map((tier) => (
          <section key={tier.key} className="rp-tier">
            <h3>{tier.title}</h3>
            <div className="rp-tier-help">{tier.help}</div>
            <TierRates sales={tier.sales} />
          </section>
        ))}
        <ReferenceLine model={model} />
      </PopoverContent>
    </Popover>
  );
}

interface MatrixRow {
  label: string;
  sales: number;
  cost: number;
}

// The four prices of a model, as the operator sees them: an image model
// prices text input, image input, image output and cached input.
export const standardRows = (model: Model): MatrixRow[] =>
  model.kind === "image"
    ? [
        { label: im.textInput, sales: model.input_rate, cost: model.cost_input_rate },
        { label: im.imageInput, sales: model.image_input_rate ?? 0, cost: model.cost_image_input_rate ?? 0 },
        { label: im.imageOutput, sales: model.image_output_rate ?? 0, cost: model.cost_image_output_rate ?? 0 },
        { label: t.cached, sales: model.cached_rate, cost: model.cost_cached_rate },
      ]
    : rateCategories.map(({ sales, cost, label }) => ({
        label,
        sales: model[sales],
        cost: model[cost],
      }));
const tierRows = (tier: Tier): MatrixRow[] =>
  rateCategories.map(({ label }, index) => ({
    label,
    sales: tier.sales[index],
    cost: tier.costs[index],
  }));

// A table of the four categories with their customer rate and upstream cost.
function RateMatrix({ title, rows, help }: { title: string; rows: MatrixRow[]; help?: ReactNode }) {
  return (
    <section className="rp-rate-matrix">
      <h3>{title}</h3>
      {help && <div className="rp-tier-help">{help}</div>}
      <table>
        <caption className="sr-only">{title}</caption>
        <thead>
          <tr>
            <th scope="col" />
            <th scope="col">{ma.customerRate}</th>
            <th scope="col">{ma.upstreamCost}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.label}>
              <th scope="row">{row.label}</th>
              <td>{row.sales > 0 ? moneyExact(row.sales) : t.noRelayCharge}</td>
              <td>{row.cost > 0 ? moneyExact(row.cost) : t.noRelayCharge}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

// An image model's output price is its image output rate: it has no text
// output price.
const outputOf = (model: Model) =>
  model.kind === "image" ? model.image_output_rate ?? 0 : model.output_rate;
const costOutputOf = (model: Model) =>
  model.kind === "image" ? model.cost_image_output_rate ?? 0 : model.cost_output_rate;

// The operator's sales cell: input and output at a glance, with every other
// rate of the model in a popover.
export function AdminSalesRates({ model }: { model: Model }) {
  const usageOnly = model.billing_mode === "usage_only";
  const output = outputOf(model);
  const unpriced = needsPricing(model);
  return (
    <Popover placement="bottom-end" showArrow>
      <PopoverTrigger>
        <button
          type="button"
          className="rp-rate-trigger"
          aria-label={ma.allRates.replace("{model}", model.name)}
        >
          {usageOnly ? (
            <span className="rp-rate-none">{t.noRelayCharge}</span>
          ) : unpriced ? (
            <span className="rp-rate-none">{ma.noRateSet}</span>
          ) : (
            <>
              <span className="rp-rate-figure">{moneyExact(model.input_rate)}</span>
              <span aria-hidden="true">/</span>
              <span className="rp-rate-figure">{moneyExact(output)}</span>
            </>
          )}
          <ChevronDown size={12} aria-hidden="true" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="rp-rates-popover">
        <p className="rp-tier-heading">{ma.allRatesTitle}</p>
        {usageOnly ? (
          <p className="rp-rates-note">{ma.usageOnlyRates}</p>
        ) : unpriced ? (
          <p className="rp-rates-note">{ma.noRateSetHelp}</p>
        ) : (
          <>
            <RateMatrix title={t.salesRates} rows={standardRows(model)} />
            {modelTiers(model).map((tier) => (
              <RateMatrix
                key={tier.key}
                title={tier.title}
                rows={tierRows(tier)}
                help={tier.help}
              />
            ))}
            <ReferenceLine model={model} />
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}

// The operator's upstream cost cell: input and output at a glance.
export function AdminCostRates({ model }: { model: Model }) {
  if (model.billing_mode === "usage_only")
    return <span className="rp-rate-none">{t.noRelayCharge}</span>;
  const output = costOutputOf(model);
  if (!model.cost_input_rate && !output)
    return <span className="rp-rate-none">{ma.noRateSet}</span>;
  return (
    <span className="rp-rate-pair">
      <span className="rp-rate-figure">{moneyExact(model.cost_input_rate)}</span>
      <span aria-hidden="true">/</span>
      <span className="rp-rate-figure">{moneyExact(output)}</span>
    </span>
  );
}

// The operator's model cell: name, public ID with its copy control, the
// upstream ID when it differs, and the chips that explain the row.
export function AdminModelCell({
  model,
  onSetRates,
}: {
  model: Model;
  onSetRates?: (model: Model) => void;
}) {
  const reference = model.pricing_reference;
  const url = safeReferenceURL(reference?.source_url);
  const unpriced = needsPricing(model);
  return (
    <div className="rp-model-cell">
      <p className="rp-model-name">{model.name}</p>
      <div className="rp-model-line">
        <ModelID model={model} />
        {/* Below 1100px the Provider column is dropped and the vendor moves
            here, so the row still says which API serves the model. */}
        <span className="rp-model-vendor">
          <VendorCell provider={model.provider} />
        </span>
        {/* Below 1100px the Status column is dropped and the chip moves here. */}
        <span className="rp-model-status">
          <Status {...resourceStatus(model.enabled)} />
        </span>
        {model.billing_mode === "usage_only" && (
          <span className="rp-model-usage">
            <span className="rp-model-tag">{t.modelUsageOnly}</span>
          </span>
        )}
        {unpriced && (
          <span className="rp-model-tag" data-tone="warning">{p.needsPricing}</span>
        )}
        {model.kind === "image" && <span className="rp-model-tag">{im.imageModel}</span>}
        {unpriced && onSetRates && (
          <button
            type="button"
            className="rp-model-action"
            aria-label={ma.setRatesFor.replace("{model}", model.name)}
            onClick={() => onSetRates(model)}
          >
            {ma.setRates}
          </button>
        )}
        {reference && url && (
          <Link
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className="rp-management-source-link"
            title={p.updatedAt.replace("{time}", dateTime(reference.checked_at))}
          >
            {p.referenceShort}
            <ArrowUpRight size={11} aria-hidden="true" />
          </Link>
        )}
      </div>
      {model.upstream_model !== model.id && (
        <p className="rp-model-upstream" title={model.upstream_model}>
          <Truncated text={model.upstream_model} className="rp-model-upstream-text" />
        </p>
      )}
    </div>
  );
}

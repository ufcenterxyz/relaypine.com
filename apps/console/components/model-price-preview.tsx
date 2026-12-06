"use client";

import { Button, Checkbox, Chip, Link } from "@heroui/react";
import { ArrowUpRight, Clock3, ShieldCheck } from "lucide-react";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { flexEn as fx } from "@/i18n/flex-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { isPriced } from "@/lib/images";
import { isDeepSeekModel } from "@/lib/vendors";
import { ScheduleInfo } from "./deepseek";
import { compactTokens } from "@/lib/long-context";
import { count, dateShort, moneyExact } from "@/lib/format";
import { safeReferenceURL, type PricePreview } from "@/lib/pricing";
import type { FlexPrice, LongContext } from "@/lib/types";

const tierFields = ["input_rate", "output_rate", "cached_rate", "cache_write_rate"] as const;
const tierCosts = ["cost_input_rate", "cost_output_rate", "cost_cached_rate", "cost_cache_write_rate"] as const;
type TierRates = Pick<LongContext, (typeof tierFields)[number] | (typeof tierCosts)[number]>;

// A second price of a preview item, such as its long context or Flex price,
// after and before, under the standard grid. It shows only when either side
// has one.
function TierPrices({ title, after, before, importMode, labels, none }: {
  title: string;
  after?: TierRates | null;
  before?: TierRates | null;
  importMode: boolean;
  labels: readonly string[];
  none: string;
}) {
  if (!after && !before) return null;
  return (
    <div className="mt-3">
      <p className="mb-2 text-xs font-medium text-default-600">{title}</p>
      <div className="rp-management-price-grid">
        {tierFields.map((field, index) => (
          <div key={field} className="rp-management-price-cell">
            <span className="rp-management-price-label">{labels[index]}</span>
            <strong className="rp-management-new-price">{after ? moneyExact(after[field]) : none}</strong>
            {!importMode && <span className="rp-management-old-price">{p.before}: {before ? moneyExact(before[field]) : none}</span>}
            {!importMode && <span className="rp-management-old-price">{p.currentCost}: {before ? moneyExact(before[tierCosts[index]]) : none}</span>}
          </div>
        ))}
      </div>
    </div>
  );
}

const promptsOver = (title: string, after?: LongContext | null, before?: LongContext | null) =>
  title.replace("{tokens}", compactTokens(after?.above_input_tokens ?? before?.above_input_tokens ?? 0));

// The long context price, then OpenAI's Flex price and its long context
// price, of a text model in the preview.
function TextTierPrices({ after, before, importMode, labels }: {
  after: { long_context?: LongContext | null; flex?: FlexPrice | null };
  before: { long_context?: LongContext | null; flex?: FlexPrice | null };
  importMode: boolean;
  labels: readonly string[];
}) {
  const flexLong = { after: after.flex?.long_context, before: before.flex?.long_context };
  return (
    <>
      <TierPrices title={promptsOver(lc.promptsOver, after.long_context, before.long_context)} after={after.long_context} before={before.long_context} importMode={importMode} labels={labels} none={lc.noLongContext} />
      <TierPrices title={fx.flexRates} after={after.flex} before={before.flex} importMode={importMode} labels={labels} none={fx.noFlex} />
      <TierPrices title={promptsOver(fx.flexPromptsOver, flexLong.after, flexLong.before)} after={flexLong.after} before={flexLong.before} importMode={importMode} labels={labels} none={fx.noFlex} />
    </>
  );
}

export function ModelPricePreview({ preview, selected, onSelection, disabled = false }: {
  preview: PricePreview;
  selected: string[];
  onSelection?: (ids: string[]) => void;
  disabled?: boolean;
}) {
  // Image models show text input, image input, image output and cached input.
  const textPrices = {
    rates: ["input_rate", "output_rate", "cached_rate", "cache_write_rate"],
    costs: ["cost_input_rate", "cost_output_rate", "cost_cached_rate", "cost_cache_write_rate"],
    labels: [p.input, p.output, p.cached, p.cacheWrite],
  } as const;
  const imagePrices = {
    rates: ["input_rate", "image_input_rate", "image_output_rate", "cached_rate"],
    costs: ["cost_input_rate", "cost_image_input_rate", "cost_image_output_rate", "cost_cached_rate"],
    labels: [im.textInput, im.imageInput, im.imageOutput, p.cached],
  } as const;
  const importMode = preview.kind === "import";
  return (
    <div className="rp-management-price-preview">
      <div className="rp-management-preview-meta">
        <span>{p.perMillion}</span>
        <span><Clock3 size={12} />{p.checked}: {dateShort(preview.checked_at)}</span>
      </div>
      {onSelection && (
        <div className="rp-management-preview-tools">
          <Button variant="light" size="sm" className="min-h-11" isDisabled={disabled}
            onPress={() => onSelection(preview.items.filter((item) => item.status === "matched").map((item) => item.id))}>
            {p.selectAll}
          </Button>
          <strong role="status">{p.selected.replace("{count}", count(selected.length))}</strong>
        </div>
      )}
      <div className="rp-management-price-items" role="group" aria-label={p.prices}>
        {preview.items.map((item) => {
          const available = item.status !== "unmatched";
          const unchanged = !available && isPriced(item.after);
          const prices = item.after.kind === "image" ? imagePrices : textPrices;
          const sourceURL = safeReferenceURL(item.source_url);
          // DeepSeek's standard rates are its peak prices; off-peak is half,
          // and cache writes bill as cache-miss input.
          const deepSeek = isDeepSeekModel(item.after);
          const writeAsInput = deepSeek && item.after.cache_write_rate === item.after.input_rate;
          return (
            <section key={item.id} className="rp-management-price-item" data-selected={selected.includes(item.id)}>
              <div className="rp-management-price-item-heading">
                {onSelection && <Checkbox aria-label={item.name || item.id}
                  isSelected={selected.includes(item.id)} isDisabled={disabled || unchanged}
                  classNames={{ base: "m-0 min-h-10 min-w-8 p-1", label: "sr-only" }}
                  onValueChange={(checked) => onSelection(checked ? [...selected, item.id] : selected.filter((id) => id !== item.id))}>{item.name || item.id}</Checkbox>}
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="break-all text-sm font-medium">{item.name || item.id}</h3>
                    <Chip radius="sm" size="sm" variant="flat" color={available ? "default" : "warning"} className="rp-management-price-badge">
                      {item.status === "manual" ? p.manual : available ? p.matched : unchanged ? p.unchanged : importMode ? p.disabled : p.disableAction}
                    </Chip>
                  </div>
                  <p className="mt-1 break-all font-mono text-xs text-default-500">{item.id}</p>
                  {available && deepSeek && (
                    <p className="mt-1 text-xs text-default-500">
                      {ds.peakBasis}
                      <ScheduleInfo />
                    </p>
                  )}
                </div>
              </div>
              {available ? (
                <div className="rp-management-price-grid">
                  {prices.rates.map((field, index) => (
                    <div key={field} className="rp-management-price-cell">
                      <span className="rp-management-price-label">{prices.labels[index]}</span>
                      <strong className="rp-management-new-price">{moneyExact(item.after[field] ?? 0)}</strong>
                      {writeAsInput && field === "cache_write_rate" && <span className="rp-management-old-price">{ds.cacheWriteEqualsInput}</span>}
                      {!importMode && <span className="rp-management-old-price">{p.before}: {item.before.billing_mode === "usage_only" ? p.noPrice : moneyExact(item.before[field] ?? 0)}</span>}
                      {!importMode && <span className="rp-management-old-price">{p.currentCost}: {item.before.billing_mode === "usage_only" ? p.noPrice : moneyExact(item.before[prices.costs[index]] ?? 0)}</span>}
                    </div>
                  ))}
                </div>
              ) : <p className="mt-3 text-xs leading-5 text-default-500">{unchanged ? p.unchangedHelp : item.reason || p.noPriceHelp}</p>}
              {available && item.after.kind !== "image" && (
                <TextTierPrices after={item.after} before={item.before} importMode={importMode} labels={textPrices.labels} />
              )}
              {available && deepSeek && (
                <TierPrices title={ds.offPeakRates} after={item.after.off_peak} before={item.before.off_peak} importMode={importMode} labels={textPrices.labels} none={lc.noLongContext} />
              )}
              {available && item.reason && <p className="mt-2 text-xs leading-5 text-warning-700 dark:text-warning-400">{item.reason}</p>}
              {available && <div className="rp-management-price-source"><span>{p.nextRates}</span>{sourceURL && <Link href={sourceURL} target="_blank" rel="noopener noreferrer" size="sm" className="text-xs" color="foreground" underline="hover">
                {item.source_name || p.source}<ArrowUpRight size={12} />
              </Link>}</div>}
            </section>
          );
        })}
      </div>
      {preview.sources.some((source) => source.error) && <p className="text-sm leading-6 text-warning-700">{p.sourcesUnavailable}</p>}
      <div className="rp-management-pricing-note"><ShieldCheck size={17} /><div><strong>{p.financialNote}</strong><p>{importMode ? p.importNote : p.reviewNote}</p><p>{p.routeNote}</p></div></div>
    </div>
  );
}

"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Checkbox, Chip, Link, Switch } from "@heroui/react";
import { ArrowRight, ArrowUpRight, ChevronDown, Clock3, ShieldCheck } from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { flexEn as fx } from "@/i18n/flex-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { modelsAdminEn as ma } from "@/i18n/areas/modelsAdmin-en";
import { isPriced } from "@/lib/images";
import { isDeepSeekModel } from "@/lib/vendors";
import { ScheduleInfo } from "./deepseek";
import { count, dateTime, getFormatLocale, moneyExact } from "@/lib/format";
import { safeReferenceURL, type PricePreview, type PricePreviewItem } from "@/lib/pricing";
import type { FlexPrice, LongContext, Model, OffPeakPrice } from "@/lib/types";
import { SearchInput } from "./shared";

// Image models show text input, image input, image output and cached input.
const textPrices = {
  rates: ["input_rate", "output_rate", "cached_rate", "cache_write_rate"],
  costs: ["cost_input_rate", "cost_output_rate", "cost_cached_rate", "cost_cache_write_rate"],
  labels: [p.input, p.output, p.cached, p.cacheWrite],
  costLabels: [t.costInputRate, t.costOutputRate, t.costCachedRate, t.costCacheWriteRate],
} as const;
const imagePrices = {
  rates: ["input_rate", "image_input_rate", "image_output_rate", "cached_rate"],
  costs: ["cost_input_rate", "cost_image_input_rate", "cost_image_output_rate", "cost_cached_rate"],
  labels: [im.textInput, im.imageInput, im.imageOutput, p.cached],
  costLabels: [t.costInputRate, ma.costImageInput, ma.costImageOutput, t.costCachedRate],
} as const;
type Prices = {
  rates: readonly string[];
  costs: readonly string[];
  labels: readonly string[];
  costLabels: readonly string[];
};
const pricesOf = (model: Model): Prices =>
  model.kind === "image" ? imagePrices : textPrices;
const rateOf = (model: Model, key: string) =>
  (model as unknown as Record<string, number>)[key] ?? 0;

const tierFields = ["input_rate", "output_rate", "cached_rate", "cache_write_rate"] as const;
const tierCosts = ["cost_input_rate", "cost_output_rate", "cost_cached_rate", "cost_cache_write_rate"] as const;
type TierRates = Pick<LongContext, (typeof tierFields)[number] | (typeof tierCosts)[number]>;

// A dash for a price that does not exist, with the reason on hover.
const none = (note: string) => (
  <span className="rp-price-none" title={note}>{im.notApplicable}</span>
);

// A model imported without rates has nothing to compare the reference with:
// its current figures read as a dash, not as "$0.00".
const currentMissing = (
  item: PricePreviewItem,
  fields: readonly string[],
  importMode = false,
) =>
  !importMode &&
  item.before.billing_mode !== "usage_only" &&
  fields.every((field) => rateOf(item.before, field) === 0);

// A price that applies under a condition, such as a long context or Flex
// price, after and before, under the standard grid. It shows only when
// either side has one; a side without one says so once, not in every cell.
function TierPrices({ title, after, before, importMode, labels }: {
  title: string;
  after?: TierRates | null;
  before?: TierRates | null;
  importMode: boolean;
  labels: readonly string[];
}) {
  if (!after && !before) return null;
  return (
    <div className="rp-price-tier">
      <p className="rp-price-tier-title">{title}</p>
      {!importMode && !before && <p className="rp-price-tier-note">{ma.noCurrentTier}</p>}
      {!after && <p className="rp-price-tier-note">{ma.noReferenceTier}</p>}
      <div className="rp-management-price-grid">
        {tierFields.map((field, index) => (
          <div key={field} className="rp-management-price-cell">
            <span className="rp-management-price-label">{labels[index]}</span>
            <strong className="rp-management-new-price">
              {after ? moneyExact(after[field]) : none(ma.noReferenceTier)}
            </strong>
            {!importMode && (
              <span className="rp-management-old-price">
                {p.before}: {before ? moneyExact(before[field]) : none(ma.noCurrentTier)}
              </span>
            )}
            {!importMode && (
              <span className="rp-management-old-price">
                {p.currentCost}: {before ? moneyExact(before[tierCosts[index]]) : none(ma.noCurrentTier)}
              </span>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

const promptsOver = (title: string, after?: LongContext | null, before?: LongContext | null) =>
  title.replace("{tokens}", count(after?.above_input_tokens ?? before?.above_input_tokens ?? 0));

// The prices that replace the standard rates under a condition, on one side
// of the comparison.
type TierSide = LongContext | FlexPrice | OffPeakPrice | null | undefined;
const tierKeys = [...tierFields, ...tierCosts];
const tierNames = ["long", "flex", "flex-long", "off-peak"] as const;
type TierName = (typeof tierNames)[number];
const tierOf = (model: Model, name: TierName): TierSide =>
  name === "long"
    ? model.long_context
    : name === "flex"
      ? model.flex
      : name === "flex-long"
        ? model.flex?.long_context
        : model.off_peak;
const tierTitle = (name: TierName, left: TierSide, right: TierSide) => {
  if (name === "flex") return fx.flexRates;
  if (name === "off-peak") return ds.offPeakRates;
  return promptsOver(
    name === "long" ? lc.promptsOver : fx.flexPromptsOver,
    (right ?? left) as LongContext | null,
    null,
  );
};
const tiersDiffer = (left: TierSide, right: TierSide) => {
  if (!left || !right) return !!left !== !!right;
  return tierKeys.some(
    (key) =>
      (left as unknown as Record<string, number>)[key] !==
      (right as unknown as Record<string, number>)[key],
  );
};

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
      <TierPrices title={promptsOver(lc.promptsOver, after.long_context, before.long_context)} after={after.long_context} before={before.long_context} importMode={importMode} labels={labels} />
      <TierPrices title={fx.flexRates} after={after.flex} before={before.flex} importMode={importMode} labels={labels} />
      <TierPrices title={promptsOver(fx.flexPromptsOver, flexLong.after, flexLong.before)} after={flexLong.after} before={flexLong.before} importMode={importMode} labels={labels} />
    </>
  );
}

// A signed amount, for the change a reference price makes.
const signedMoney = (micros: number) =>
  new Intl.NumberFormat(getFormatLocale(), {
    style: "currency",
    currency: "USD",
    signDisplay: "exceptZero",
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  }).format(micros / 1e6);

// Whether applying the reference would change any rate of the model.
function ratesDiffer(before: Model, after: Model) {
  const prices = pricesOf(after);
  const keys = [...prices.rates, ...prices.costs];
  if (keys.some((key) => rateOf(before, key) !== rateOf(after, key))) return true;
  return tierNames.some((name) =>
    tiersDiffer(tierOf(before, name), tierOf(after, name)),
  );
}
// A row the operator can apply: the reference matched it, or it carries
// custom rates the reference would replace.
const applicable = (item: PricePreviewItem) => item.status !== "unmatched";
const changed = (item: PricePreviewItem) =>
  applicable(item) && ratesDiffer(item.before, item.after);
// Changed rows first, matches before custom rates, then the rest.
const rank = (item: PricePreviewItem) =>
  changed(item)
    ? item.status === "matched"
      ? 0
      : 1
    : applicable(item)
      ? 2
      : 3;

// The changed figures of a row on one line: the old rate, an arrow, the new
// rate and the difference, for the customer rates and the upstream costs,
// then the tiers the reference adds or removes.
function DiffList({ item, prices }: { item: PricePreviewItem; prices: Prices }) {
  // A group with no current rates has no "before" figure: it reads as a dash,
  // as it does in the expanded body, never as "$0.00".
  const diffs = (
    fields: readonly string[],
    labels: readonly string[],
    absent: boolean,
  ) =>
    fields
      .map((field, index) => ({
        field,
        label: labels[index],
        before: rateOf(item.before, field),
        after: rateOf(item.after, field),
        absent,
      }))
      .filter((diff) => diff.before !== diff.after);
  const rates = [
    ...diffs(prices.rates, prices.labels, currentMissing(item, prices.rates)),
    ...diffs(prices.costs, prices.costLabels, currentMissing(item, prices.costs)),
  ];
  const tiers = tierNames
    .map((name) => {
      const left = tierOf(item.before, name);
      const right = tierOf(item.after, name);
      if ((!left && !right) || !tiersDiffer(left, right)) return null;
      return { name, title: tierTitle(name, left, right), removed: !right };
    })
    .filter(
      (tier): tier is { name: TierName; title: string; removed: boolean } =>
        tier !== null,
    );
  if (!rates.length && !tiers.length)
    return <span className="rp-price-same">{ma.noChange}</span>;
  return (
    <ul className="rp-price-diffs">
      {rates.map((diff) => (
        <li key={diff.field}>
          <span className="rp-price-diff-label">{diff.label}</span>
          <span className="rp-price-old">
            {diff.absent ? none(ma.noRateSet) : moneyExact(diff.before)}
          </span>
          <span aria-hidden="true">→</span>
          <strong className="rp-price-new">{moneyExact(diff.after)}</strong>
          <span className="rp-price-delta">{signedMoney(diff.after - diff.before)}</span>
        </li>
      ))}
      {tiers.map((tier) => (
        <li key={tier.name}>
          <span className="rp-price-diff-label">{tier.title}</span>
          <span className="rp-price-delta">
            {tier.removed ? ma.tierRemoved : ma.tierNew}
          </span>
        </li>
      ))}
    </ul>
  );
}

function PriceRow({
  item,
  importMode,
  selected,
  onSelection,
  disabled,
  expanded,
  onToggle,
  onSetRates,
}: {
  item: PricePreviewItem;
  importMode: boolean;
  selected: string[];
  onSelection?: (ids: string[]) => void;
  disabled: boolean;
  expanded: boolean;
  onToggle: () => void;
  onSetRates?: (model: Model) => void;
}) {
  const available = item.status !== "unmatched";
  const unchanged = !available && isPriced(item.before);
  const prices = pricesOf(item.after);
  const sourceURL = safeReferenceURL(item.source_url);
  // DeepSeek's standard rates are its peak prices; off-peak is half,
  // and cache writes bill as cache-miss input.
  const deepSeek = isDeepSeekModel(item.after);
  const writeAsInput = deepSeek && item.after.cache_write_rate === item.after.input_rate;
  const name = item.name || item.id;
  const checked = selected.includes(item.id);
  const showBody = available && (importMode || expanded);
  const noCurrentSales = currentMissing(item, prices.rates, importMode);
  const noCurrentCosts = currentMissing(item, prices.costs, importMode);
  return (
    <section
      className="rp-management-price-item rp-price-row"
      data-selected={checked || undefined}
      data-changed={changed(item) || undefined}
      data-checkable={onSelection ? true : undefined}
    >
      <div className="rp-price-row-head">
        {onSelection && (
          <Checkbox
            aria-label={name}
            isSelected={checked}
            isDisabled={disabled || unchanged}
            classNames={{ base: "m-0 min-h-10 min-w-8 p-1", label: "sr-only" }}
            onValueChange={(next) =>
              onSelection(next ? [...selected, item.id] : selected.filter((id) => id !== item.id))
            }
          >
            {name}
          </Checkbox>
        )}
        <div className="rp-price-row-title">
          <h3>{name}</h3>
          <code>{item.id}</code>
        </div>
        <Chip
          radius="sm"
          size="sm"
          variant="flat"
          color={available ? "default" : "warning"}
          className="rp-management-price-badge"
        >
          {item.status === "manual"
            ? p.manual
            : available
              ? p.matched
              : unchanged
                ? p.unchanged
                : importMode
                  ? p.disabled
                  : p.disableAction}
        </Chip>
        {available && !importMode && (
          <Button
            size="sm"
            variant="light"
            className="rp-price-details"
            aria-expanded={expanded}
            aria-label={`${expanded ? ma.hideDetails : ma.showDetails}: ${name}`}
            endContent={<ChevronDown size={13} aria-hidden="true" />}
            onPress={onToggle}
          >
            {expanded ? ma.hideDetails : ma.showDetails}
          </Button>
        )}
      </div>
      {!importMode && (
        <div className="rp-price-row-diff">
          {applicable(item) ? (
            <DiffList item={item} prices={prices} />
          ) : (
            <span className="rp-price-same">
              {unchanged ? p.unchangedHelp : item.reason || p.noPriceHelp}
            </span>
          )}
        </div>
      )}
      {!available && (
        <p className="rp-price-reason">
          {unchanged ? p.unchangedHelp : item.reason || p.noPriceHelp}
        </p>
      )}
      {importMode && !available && onSetRates && (
        <Button
          size="sm"
          variant="bordered"
          className="rp-price-set-rates"
          aria-label={ma.importAndSetRatesFor.replace("{model}", name)}
          endContent={<ArrowRight size={13} aria-hidden="true" />}
          isDisabled={disabled}
          onPress={() => onSetRates(item.after)}
        >
          {ma.importAndSetRates}
        </Button>
      )}
      {showBody && (
        <div className="rp-price-row-body">
          {available && deepSeek && (
            <p className="rp-price-deepseek">
              {ds.peakBasis}
              <ScheduleInfo />
            </p>
          )}
          {noCurrentSales && <p className="rp-price-tier-note">{ma.noCurrentRates}</p>}
          {noCurrentCosts && <p className="rp-price-tier-note">{ma.noCurrentCosts}</p>}
          <div className="rp-management-price-grid">
            {prices.rates.map((field, index) => (
              <div key={field} className="rp-management-price-cell">
                <span className="rp-management-price-label">{prices.labels[index]}</span>
                <strong className="rp-management-new-price">{moneyExact(rateOf(item.after, field))}</strong>
                {writeAsInput && field === "cache_write_rate" && (
                  <span className="rp-management-old-price">{ds.cacheWriteEqualsInput}</span>
                )}
                {!importMode && (
                  <span className="rp-management-old-price">
                    {p.before}:{" "}
                    {item.before.billing_mode === "usage_only"
                      ? p.noPrice
                      : noCurrentSales
                        ? none(ma.noRateSet)
                        : moneyExact(rateOf(item.before, field))}
                  </span>
                )}
                {!importMode && (
                  <span className="rp-management-old-price">
                    {p.currentCost}:{" "}
                    {item.before.billing_mode === "usage_only"
                      ? p.noPrice
                      : noCurrentCosts
                        ? none(ma.noRateSet)
                        : moneyExact(rateOf(item.before, prices.costs[index]))}
                  </span>
                )}
              </div>
            ))}
          </div>
          {item.after.kind !== "image" && (
            <TextTierPrices after={item.after} before={item.before} importMode={importMode} labels={textPrices.labels} />
          )}
          {deepSeek && (
            <TierPrices title={ds.offPeakRates} after={item.after.off_peak} before={item.before.off_peak} importMode={importMode} labels={textPrices.labels} />
          )}
          {item.reason && <p className="rp-price-row-reason">{item.reason}</p>}
          <div className="rp-management-price-source">
            <span>{p.nextRates}</span>
            {sourceURL && (
              <Link href={sourceURL} target="_blank" rel="noopener noreferrer" size="sm" className="text-xs" color="foreground" underline="hover">
                {item.source_name || p.source}
                <ArrowUpRight size={12} aria-hidden="true" />
              </Link>
            )}
          </div>
        </div>
      )}
    </section>
  );
}

// A clock that ticks once a second while the preview is on screen.
function useNow() {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  return now;
}

export function ModelPricePreview({
  preview,
  selected,
  onSelection,
  disabled = false,
  onSetRates,
  onExpired,
}: {
  preview: PricePreview;
  selected: string[];
  onSelection?: (ids: string[]) => void;
  disabled?: boolean;
  onSetRates?: (model: Model) => void;
  onExpired?: () => void;
}) {
  const importMode = preview.kind === "import";
  const [search, setSearch] = useState("");
  const [changedOnly, setChangedOnly] = useState(false);
  const [expanded, setExpanded] = useState<string[]>([]);
  const now = useNow();
  const remaining = Date.parse(preview.expires_at) - now;
  const expiredRef = useRef<string | null>(null);
  // The preview is held for fifteen minutes; when it runs out the dialog
  // checks the prices again.
  useEffect(() => {
    if (remaining > 0 || expiredRef.current === preview.preview_id) return;
    expiredRef.current = preview.preview_id;
    onExpired?.();
  }, [remaining, preview.preview_id, onExpired]);
  const seconds = Math.max(0, Math.floor(remaining / 1000));
  const countdown = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;

  const query = search.trim().toLowerCase();
  const rows = useMemo(
    () =>
      [...preview.items]
        .filter((item) => !query || `${item.id} ${item.name}`.toLowerCase().includes(query))
        .filter((item) => !changedOnly || changed(item))
        .sort((a, b) => rank(a) - rank(b)),
    [preview, query, changedOnly],
  );
  const visibleMatched = rows
    .filter((item) => item.status === "matched")
    .map((item) => item.id);
  const selectedVisible = visibleMatched.filter((id) => selected.includes(id));
  const allMatched = visibleMatched.length > 0 && selectedVisible.length === visibleMatched.length;
  const setMatched = (checked: boolean) =>
    onSelection?.(
      checked
        ? [...new Set([...selected, ...visibleMatched])]
        : selected.filter((id) => !visibleMatched.includes(id)),
    );
  // The summary counts what the list shows: a search or the "Changed only"
  // switch narrows it, and the number must agree with the rows below it.
  const changedCount = rows.filter(changed).length;
  // The unit note belongs to the price grid: an import of models without a
  // verified price has none.
  const hasGrid = preview.items.some((item) => item.status !== "unmatched");

  return (
    <div className="rp-management-price-preview">
      <div className="rp-management-preview-meta">
        {hasGrid && <span>{p.perMillion}</span>}
        <span>
          <Clock3 size={12} aria-hidden="true" />
          {p.checked}:{" "}
          <time dateTime={preview.checked_at}>
            {dateTime(preview.checked_at)}
          </time>
        </span>
        <span
          className="rp-price-expiry"
          data-tone={remaining <= 120_000 ? "warning" : undefined}
        >
          {remaining > 0
            ? ma.expiresIn.replace("{time}", countdown)
            : ma.expired}
        </span>
      </div>
      {onSelection && (
        <div className="rp-price-toolbar">
          <div className="rp-price-toolbar-row">
            <SearchInput
              value={search}
              onChange={setSearch}
              placeholder={ma.priceSearch}
              label={ma.priceSearch}
              className="rp-price-search"
            />
            <Switch
              size="sm"
              isSelected={changedOnly}
              onValueChange={setChangedOnly}
              classNames={{ base: "m-0", label: "text-sm" }}
            >
              {ma.changedOnly}
            </Switch>
            <span className="rp-price-summary" role="status">
              {ma.changedSummary
                .replace("{changed}", count(changedCount))
                .replace("{total}", count(rows.length))}
            </span>
          </div>
          <div className="rp-price-selection">
            <Checkbox
              isSelected={allMatched}
              isIndeterminate={selectedVisible.length > 0 && !allMatched}
              isDisabled={disabled || !visibleMatched.length}
              onValueChange={setMatched}
              classNames={{ base: "m-0 min-h-11 p-0", label: "text-sm" }}
            >
              {ma.selectAllMatches}
            </Checkbox>
            <Button
              size="sm"
              variant="light"
              className="min-h-11"
              isDisabled={disabled || !selected.length}
              onPress={() => onSelection?.([])}
            >
              {ma.clearSelection}
            </Button>
            <strong role="status">
              {p.selected.replace("{count}", count(selected.length))}
            </strong>
          </div>
        </div>
      )}
      <div className="rp-management-price-items" role="group" aria-label={p.prices}>
        {rows.length ? (
          rows.map((item) => (
            <PriceRow
              key={item.id}
              item={item}
              importMode={importMode}
              selected={selected}
              onSelection={onSelection}
              disabled={disabled}
              expanded={expanded.includes(item.id)}
              onToggle={() =>
                setExpanded((current) =>
                  current.includes(item.id)
                    ? current.filter((id) => id !== item.id)
                    : [...current, item.id],
                )
              }
              onSetRates={onSetRates}
            />
          ))
        ) : (
          <p className="rp-price-empty">{ma.noRows}</p>
        )}
      </div>
      {preview.sources.some((source) => source.error) && (
        <p className="text-sm leading-6 text-warning-700">{p.sourcesUnavailable}</p>
      )}
      <div className="rp-management-pricing-note">
        <ShieldCheck size={17} aria-hidden="true" />
        <div>
          <strong>{p.financialNote}</strong>
          <p>{importMode ? p.importNote : p.reviewNote}</p>
          <p>{p.routeNote}</p>
        </div>
      </div>
    </div>
  );
}

"use client";
import { Suspense, useEffect, useMemo, useRef, useState } from "react";
import {
  Button,
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
  Select,
  SelectItem,
  addToast,
} from "@heroui/react";
import {
  AlertTriangle,
  ArrowDownToLine,
  CalendarClock,
  ChevronDown,
  Edit3,
  Plus,
  Power,
  RefreshCw,
} from "lucide-react";
import { t, p, im, lc, ds, ma, gw } from "@/i18n";

import { api, dollars, errorMessage, knownTime } from "@/lib/api";
import { count, dateShort, moneyExact, percent } from "@/lib/format";
import { isPriced } from "@/lib/images";
import { imageRateFields, needsPricing, requiredRates, routesImages } from "@/lib/model-rates";
import {
  longContextFormKeys,
  longContextRates,
  maxLongContextThreshold,
} from "@/lib/long-context";
import { isBackup } from "@/lib/backups";
import { upstreamRoutes } from "@/lib/upstream-routes";
import { resourceStatus } from "@/lib/status";
import {
  deepSeekModelID,
  deepSeekOutputLimit,
  isDeepSeekModel,
  vendorLabel,
  vendorOf,
} from "@/lib/vendors";
import type { Model, Snapshot } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  BusyButton,
  DataTable,
  Dialog,
  Empty,
  ErrorBox,
  FilterTabs,
  IconButton,
  ListPage,
  ListToolbar,
  PageHeader,
  SearchInput,
  Status,
  Truncated,
  useUrlState,
  type Column,
} from "../shared";
import {
  ResourceForm,
  type Field,
  type FormConfig,
  type FormValues,
} from "../resource-form";
import { ModelImport } from "../model-import";
import { ModelPriceUpdate } from "../model-price-update";
import {
  AdminCostRates,
  AdminModelCell,
  AdminSalesRates,
  ModelID,
  RateFigure,
  VendorCell,
  deepSeekFormKeys,
  deepSeekModelKeys,
  imageRateLabels,
  longRateLabels,
  modelProviders,
  rateDecimals,
  rateFields,
  rateLabels,
  standardRows,
} from "./models-shared";

// The status filter lives in the URL, so the Overview can link to the models
// that need pricing.
const adminFilters = { filter: "all" };

// Every rate field carries its unit, so no field depends on a note elsewhere.
// The long context and image cost labels are shortened here: with the unit
// the full ones wrap out of a half-width field.
const unitLabel = (label: string) => `${label} (${ma.rateUnit})`;
const shortLabels = (): Record<string, string> => ({
  cost_long_input_rate: ma.longInputCost,
  cost_long_output_rate: ma.longOutputCost,
  cost_long_cached_rate: ma.longCachedCost,
  cost_long_cache_write_rate: ma.longCacheWriteCost,
  cost_image_input_rate: ma.imageInputCost,
  cost_image_output_rate: ma.imageOutputCost,
});
const rateLabel = (key: string) =>
  unitLabel(shortLabels()[key] ?? rateLabels()[rateFields.indexOf(key)] ?? key);
const imageRateLabel = (key: string) =>
  unitLabel(
    shortLabels()[key] ?? imageRateLabels()[imageRateFields.findIndex((field) => field === key)] ?? key,
  );
const longRateLabel = (key: string) =>
  unitLabel(
    shortLabels()[key] ??
      longRateLabels()[longContextRates.findIndex((rate) => rate.field === key)] ??
      key,
  );

// Each category's customer rate sits beside its upstream cost.
const pairedRates = [
  "input_rate",
  "cost_input_rate",
  "output_rate",
  "cost_output_rate",
  "cached_rate",
  "cost_cached_rate",
  "cache_write_rate",
  "cost_cache_write_rate",
];
const pairedImageRates = [
  "image_input_rate",
  "cost_image_input_rate",
  "image_output_rate",
  "cost_image_output_rate",
];
const pairedLongRates = [
  "long_input_rate",
  "cost_long_input_rate",
  "long_output_rate",
  "cost_long_output_rate",
  "long_cached_rate",
  "cost_long_cached_rate",
  "long_cache_write_rate",
  "cost_long_cache_write_rate",
];
const salesKeyOf = (costKey: string) => costKey.replace(/^cost_/, "");

// Margin is (customer rate - upstream cost) / customer rate.
const marginOf = (sales: number, cost: number) =>
  sales > 0 ? (sales - cost) / sales : null;
const marginText = (values: FormValues, sales: string, cost: string) => {
  const margin = marginOf(dollars(values[sales]), dollars(values[cost]));
  return margin === null
    ? ma.marginUnknown
    : ma.marginLine.replace("{value}", percent(margin));
};

// The gateway's bounds for a rate, and what an enabled model needs.
const rateProblem = (value: string, values: FormValues, key: string) => {
  if (!Number.isFinite(Number(value))) return undefined;
  const amount = dollars(value);
  if (values.billing_mode === "usage_only")
    return amount === 0 ? undefined : ma.usageOnlyZero;
  if (amount > 1_000_000_000) return ma.rateRange;
  if (values.enabled && requiredRates(values).some((field) => field === key) && amount <= 0)
    return t.modelPositiveRate;
  return undefined;
};
const longRateProblem = (value: string, values: FormValues, field: string) => {
  if (!Number.isFinite(Number(value))) return undefined;
  const amount = dollars(value);
  if (amount > 1_000_000_000) return ma.rateRange;
  const entry = longContextRates.find((rate) => rate.field === field);
  if (!entry) return undefined;
  if ((entry.key === "input_rate" || entry.key === "output_rate") && amount <= 0)
    return lc.positiveRate;
  if (amount < dollars(values[entry.standard])) return lc.belowStandard;
  return undefined;
};

// The operator's margin cell: input and output, tinted when a margin is not
// positive. An image model's output margin is its image output rate.
function MarginCell({ model }: { model: Model }) {
  if (model.billing_mode === "usage_only" || needsPricing(model))
    return <span className="rp-rate-none">{im.notApplicable}</span>;
  const image = model.kind === "image";
  const input = marginOf(model.input_rate, model.cost_input_rate);
  const output = marginOf(
    image ? model.image_output_rate ?? 0 : model.output_rate,
    image ? model.cost_image_output_rate ?? 0 : model.cost_output_rate,
  );
  const low =
    (input !== null && input <= 0) || (output !== null && output <= 0);
  return (
    <span
      className="rp-margin"
      data-tone={low ? "warning" : undefined}
      title={ma.marginHelp}
    >
      <span>{input === null ? im.notApplicable : percent(input)}</span>
      <span aria-hidden="true">/</span>
      <span>{output === null ? im.notApplicable : percent(output)}</span>
    </span>
  );
}

interface CatalogActions {
  onEdit: (model: Model) => void;
  onToggle: (model: Model) => void;
  onSetRates: (model: Model) => void;
  busy: string;
}

function AdminCard({ model, actions }: { model: Model; actions: CatalogActions }) {
  const toggling = actions.busy === model.id;
  // The card's four figures share one precision, as a column does.
  const cardDecimals = rateDecimals(
    standardRows(model).map((row) => row.sales),
  );
  return (
    <>
      <div className="rp-card-head">
        <p className="rp-card-name">{model.name}</p>
        <Status {...resourceStatus(model.enabled)} />
      </div>
      <div className="rp-model-line">
        <ModelID model={model} />
        <span className="rp-model-vendor">
          <VendorCell provider={model.provider} />
        </span>
        <span>
          {model.billing_mode === "usage_only" ? t.modelUsageOnly : t.modelMetered}
        </span>
        {needsPricing(model) && (
          <span className="rp-model-tag" data-tone="warning">{p.needsPricing}</span>
        )}
        {model.kind === "image" && <span className="rp-model-tag">{im.imageModel}</span>}
      </div>
      {model.upstream_model !== model.id && (
        <p className="rp-model-upstream" title={model.upstream_model}>
          <Truncated text={model.upstream_model} className="rp-model-upstream-text" />
        </p>
      )}
      {model.billing_mode !== "usage_only" && !isPriced(model) ? (
        // The four cells would each read "Not charged": one line says what
        // the row actually needs instead.
        <p className="rp-card-none" title={ma.noRateSetHelp}>
          {ma.noRateSet}
        </p>
      ) : (
        <>
          {/* The same four prices the table's popover shows, so an image
              model reads its image rates here too. */}
          <dl className="rp-card-rates">
            {standardRows(model).map((row) => (
              <div key={row.label}>
                <dt>{row.label}</dt>
                <dd>
                  <RateFigure rate={row.sales} decimals={cardDecimals} />
                </dd>
              </div>
            ))}
          </dl>
          <p className="rp-card-unit">
            {ma.salesRates} · {t.perMillion}
          </p>
        </>
      )}
      <dl className="rp-card-rates">
        <div>
          {/* "Cost rates" wraps beside the two figures on a phone. */}
          <dt>{t.cost}</dt>
          <dd>
            <AdminCostRates model={model} />
          </dd>
        </div>
        <div>
          <dt>{ma.margin}</dt>
          <dd>
            <MarginCell model={model} />
          </dd>
        </div>
      </dl>
      <div className="rp-card-actions">
        {needsPricing(model) && (
          <button
            type="button"
            className="rp-model-action"
            aria-label={ma.setRatesFor.replace("{model}", model.name)}
            onClick={() => actions.onSetRates(model)}
          >
            {ma.setRates}
          </button>
        )}
        <button
          type="button"
          className="rp-model-action"
          aria-label={ma.editFor.replace("{model}", model.name)}
          onClick={() => actions.onEdit(model)}
        >
          {t.edit}
        </button>
        <button
          type="button"
          className="rp-model-action"
          aria-label={(model.enabled ? ma.disableFor : ma.enableFor).replace(
            "{model}",
            model.name,
          )}
          aria-busy={toggling || undefined}
          aria-disabled={toggling || undefined}
          onClick={() => {
            if (!toggling) actions.onToggle(model);
          }}
        >
          {model.enabled ? t.disable : t.enable}
        </button>
      </div>
    </>
  );
}

// The operator's catalog: the status tabs, the filters and the table with
// sales rates, upstream cost and margin.
function AdminCatalog({
  actions,
}: {
  actions: CatalogActions & { onImport: () => void };
}) {
  const { state } = useConsole();
  const [url, setUrl] = useUrlState(adminFilters);
  const [search, setSearch] = useState("");
  const [provider, setProvider] = useState("all");
  const models = state.models;
  const enabledCount = models.filter((model) => model.enabled).length;
  const { unrouted } = useMemo(() => upstreamRoutes(state), [state]);
  const tabs = [
    { key: "all", label: p.allModels, count: models.length },
    { key: "enabled", label: t.enabled, count: enabledCount },
    {
      key: "needs-pricing",
      label: p.needsPricing,
      count: models.filter(needsPricing).length,
    },
    { key: "no-primary", label: gw.unrouted, count: unrouted.size },
    { key: "disabled", label: p.inactiveModels, count: models.length - enabledCount },
  ];
  const filter = tabs.some((tab) => tab.key === url.filter) ? url.filter : "all";
  // Only the providers this catalog holds are offered.
  const vendors = (["openai", "anthropic", "deepseek"] as const).filter((vendor) =>
    models.some((model) => vendorOf(model.provider) === vendor),
  );
  const query = search.trim().toLowerCase();
  const visible = models.filter(
    (model) =>
      (provider === "all" || vendorOf(model.provider) === provider) &&
      (filter === "all" ||
        (filter === "enabled" && model.enabled) ||
        (filter === "disabled" && !model.enabled) ||
        (filter === "no-primary" && unrouted.has(model.id)) ||
        (filter === "needs-pricing" && needsPricing(model))) &&
      `${model.id} ${model.name} ${model.upstream_model} ${vendorLabel(model.provider)}`
        .toLowerCase()
        .includes(query),
  );
  const hasFilters = !!query || provider !== "all" || filter !== "all";
  const columns: Column[] = [
    { key: "model", label: t.model, className: "rp-col-model" },
    { key: "provider", label: t.provider, className: "rp-col-provider" },
    { key: "billing", label: t.modelBillingMode, className: "rp-col-billing" },
    { key: "sales", label: ma.salesRates, align: "right", className: "rp-col-rate" },
    { key: "cost", label: ma.costRates, align: "right", className: "rp-col-rate" },
    { key: "margin", label: ma.margin, align: "right", className: "rp-col-rate" },
    { key: "status", label: t.status, className: "rp-col-status" },
    { key: "actions", label: t.actions, className: "rp-col-actions" },
  ];
  return (
    <>
      {/* The area's toolbar rules key on this class: the tab labels stay on
          one line, the band re-orders below 1100px and tightens on a phone. */}
      <div className="rp-models-toolbar">
        <ListToolbar
          summary={
            <span className="rp-models-summary">
              <span>
                {p.results
                  .replace("{visible}", count(visible.length))
                  .replace("{total}", count(models.length))}
              </span>
              <span>{t.perMillion}</span>
            </span>
          }
        >
          <FilterTabs
            label={p.filterStatus}
            value={filter}
            onChange={(key) => setUrl({ filter: key })}
            options={tabs}
          />
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder={ma.searchPlaceholder}
            label={ma.searchLabel}
            className="rp-models-search"
          />
          <Select
            aria-label={p.filterProvider}
            className="rp-models-provider"
            variant="bordered"
            disallowEmptySelection
            selectedKeys={[provider]}
            onChange={(event) => setProvider(event.target.value)}
          >
            {[
              { key: "all", label: t.all },
              ...vendors.map((vendor) => ({ key: vendor, label: vendorLabel(vendor) })),
            ].map((option) => (
              <SelectItem key={option.key}>{option.label}</SelectItem>
            ))}
          </Select>
        </ListToolbar>
      </div>
      {filter === "no-primary" && unrouted.size > 0 && (
        <p className="mb-4 text-sm leading-6 text-default-600">{gw.unroutedHelp}</p>
      )}
      <DataTable
        caption={t.models}
        dense
        columns={columns}
        rows={visible.map((model) => [
          <AdminModelCell key="model" model={model} onSetRates={actions.onSetRates} />,
          <VendorCell
            key="provider"
            provider={model.provider}
            detail={isDeepSeekModel(model) ? ds.apisBoth : undefined}
          />,
          model.billing_mode === "usage_only" ? t.modelUsageOnly : t.modelMetered,
          <AdminSalesRates key="sales" model={model} />,
          <AdminCostRates key="cost" model={model} />,
          <MarginCell key="margin" model={model} />,
          <Status key="status" {...resourceStatus(model.enabled)} />,
          <div key="actions" className="rp-admin-actions">
            <IconButton
              label={ma.editFor.replace("{model}", model.name)}
              onPress={() => actions.onEdit(model)}
            >
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={(model.enabled ? ma.disableFor : ma.enableFor).replace(
                "{model}",
                model.name,
              )}
              busy={actions.busy === model.id}
              onPress={() => actions.onToggle(model)}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        rowKeys={visible.map((model) => model.id)}
        resetKey={`${filter}|${provider}|${query}`}
        mobileCard={(_, index) => (
          <AdminCard model={visible[index]} actions={actions} />
        )}
        empty={
          <Empty
            title={hasFilters ? p.catalogEmpty : t.noModels}
            body={
              hasFilters
                ? filter === "needs-pricing" && !query && provider === "all"
                  ? ma.noNeedsPricing
                  : ma.filteredBody
                : t.modelsEmptySetup
            }
            action={
              hasFilters ? (
                <Button
                  variant="bordered"
                  onPress={() => {
                    setSearch("");
                    setProvider("all");
                    setUrl({ filter: "all" });
                  }}
                >
                  {p.resetFilters}
                </Button>
              ) : (
                <Button color="primary" onPress={() => actions.onImport()}>
                  {t.modelImportTitle}
                </Button>
              )
            }
          />
        }
      />
    </>
  );
}

// The confirmation that disables a model, with its own error box. The shared
// Confirm cannot recover from a refused write in development (Strict Mode
// clears its "still mounted" flag), so it would neither close after a
// successful disable nor report a failure.
function DisableConfirm({
  model,
  onConfirm,
  onClose,
}: {
  model: Model;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const errorBlock = useRef<HTMLDivElement | null>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus();
    errorBlock.current?.scrollIntoView({
      block: "nearest",
      behavior: "instant",
    });
  }, [error]);
  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={`${t.disable} ${model.name}`}
      size="md"
      className="rp-modal max-h-[85dvh]"
      classNames={{ backdrop: "bg-[#080d16]/55" }}
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton
            color="danger"
            busy={busy}
            onPress={async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              try {
                await onConfirm();
                if (mounted.current) onClose();
              } catch (e) {
                // A dialog closed while its request was in flight reports
                // through a toast.
                if (mounted.current) setError(errorMessage(e));
                else addToast({ title: errorMessage(e), color: "danger" });
              } finally {
                if (mounted.current) setBusy(false);
              }
            }}
          >
            {`${t.disable} ${model.name}`}
          </BusyButton>
        </>
      }
    >
      <p className="text-sm leading-6 text-default-600">
        {ma.disableBody.replace("{model}", model.name)}
      </p>
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
    </Dialog>
  );
}

function ModelsAdminPage() {
  const { state, refresh } = useConsole();
  const [importing, setImporting] = useState(false);
  const [updatingPrices, setUpdatingPrices] = useState(false);
  const [form, setForm] = useState<FormConfig | null>(null);
  const [disable, setDisable] = useState<Model | null>(null);
  const [busy, setBusy] = useState("");
  // Which field the dialog that opens next must focus.
  const focusTarget = useRef<"rates" | null>(null);
  // A refused write must leave the dialog usable. The shared form cannot
  // recover from one in development (Strict Mode clears its "still mounted"
  // flag), so it would show no error box and keep Save busy: the dialog is
  // re-opened here with the values the operator submitted and the server's
  // message as its first field, and a failure that arrives after the dialog
  // was closed is reported with a toast.
  const [failure, setFailure] = useState<{
    message: string;
    values: FormValues;
  } | null>(null);
  const [formKey, setFormKey] = useState(0);
  const dialogOpen = useRef(false);
  const refused = useRef(false);
  useEffect(() => {
    if (!form) return;
    const timer = setTimeout(() => {
      if (failure) {
        // The server's message is the first field of the dialog.
        const note = document.querySelector<HTMLElement>(
          "[role='dialog'] .rp-management-form-note",
        );
        note?.setAttribute("tabindex", "-1");
        note?.focus();
      } else if (focusTarget.current === "rates") {
        // The first number field of the dialog is the input rate.
        document
          .querySelector<HTMLElement>("[role='dialog'] input[type='number']")
          ?.focus();
      }
      focusTarget.current = null;
    }, 80);
    return () => clearTimeout(timer);
  }, [form, formKey, failure]);

  async function submitForm(config: FormConfig, values: FormValues) {
    refused.current = false;
    setFailure(null);
    try {
      await config.onSubmit(values);
    } catch (e) {
      if (!dialogOpen.current) {
        addToast({ title: errorMessage(e), color: "danger" });
        return;
      }
      refused.current = true;
      setFailure({ message: errorMessage(e), values });
      setFormKey((key) => key + 1);
    }
  }

  function closeForm() {
    // The form closes itself after a submit that resolved: a refused write
    // resolves here on purpose, and its dialog must stay open.
    const keep = refused.current;
    refused.current = false;
    if (keep) return;
    dialogOpen.current = false;
    setForm(null);
    setFailure(null);
  }

  async function save(body: Model | Record<string, unknown>) {
    if (
      body.enabled &&
      body.billing_mode !== "usage_only" &&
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
      Object.fromEntries(
        Object.entries(body).filter(
          ([key]) => key !== "protocols" && key !== "off_peak",
        ),
      ),
    );
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }

  function open(
    model?: Model,
    options: { message?: string; focusRates?: boolean } = {},
  ) {
    dialogOpen.current = true;
    refused.current = false;
    setFailure(null);
    setFormKey((key) => key + 1);
    // Long context rates are edited with the other manual rates. A verified
    // reference keeps the provider's published long context price. DeepSeek
    // has no long context price, and a usage-only model has none at all.
    const deepSeek = (values: FormValues) => values.provider === "deepseek";
    const usageOnly = (values: FormValues) => values.billing_mode === "usage_only";
    const showsRates = (values: FormValues) =>
      !model?.pricing_reference || !!values.manual_pricing;
    const editsLongContext = (values: FormValues) =>
      !routesImages(values) &&
      !deepSeek(values) &&
      !usageOnly(values) &&
      showsRates(values);
    // DeepSeek may produce up to its output limit, never below 393,216, so a
    // DeepSeek model's cap may go that high.
    const outputCap = (values: FormValues) =>
      deepSeek(values)
        ? Math.max(Number(values.output_limit) || 0, deepSeekOutputLimit)
        : 65536;
    // A DeepSeek model must not carry another vendor's model name.
    const vendorNamed = (value: string, values: FormValues) =>
      deepSeek(values) && /^(claude|anthropic|gpt|chatgpt|codex|o[0-9])/i.test(value.trim())
        ? ds.vendorNamed
        : undefined;
    const offPeak = isDeepSeekModel(model) ? model?.off_peak : undefined;
    focusTarget.current = options.focusRates ? "rates" : null;
    setForm({
      title: model ? t.editModel : t.addModel,
      // An Add dialog names the action; an Edit dialog says "Save changes".
      submitLabel: model ? t.save : t.addModel,
      description: model ? ma.editDescription : ma.addDescription,
      fields: [
        {
          key: "id",
          label: t.modelID,
          required: true,
          readOnly: !!model,
          validate: (value, values) =>
            !model && state.models.some((existing) => existing.id === value.trim())
              ? t.modelIDExists
              : vendorNamed(value, values),
        },
        { key: "name", label: t.name, required: true, validate: vendorNamed },
        {
          key: "provider",
          label: t.provider,
          type: "select",
          options: modelProviders(),
          required: true,
          validate: (value, values) =>
            model?.pricing_reference && !values.manual_pricing && value !== model.provider
              ? p.manualRequired
              : undefined,
        },
        {
          key: "upstream_model",
          label: t.upstreamModel,
          required: true,
          description: (values) => (deepSeek(values) ? ds.upstreamHint : undefined),
          validate: (value, values) =>
            model?.pricing_reference && !values.manual_pricing && value !== model.upstream_model
              ? p.manualRequired
              : deepSeek(values) && !deepSeekModelID(value.trim())
                ? ds.upstreamInvalid
                : undefined,
        },
        {
          key: "manual_pricing",
          label: p.useManual,
          type: "switch",
          description: p.manualHelp,
          visibleWhen: () => !!model?.pricing_reference,
        },
        {
          key: "billing_mode",
          label: t.modelBillingMode,
          type: "select",
          required: true,
          // The console never creates a usage-only model; it only lets an
          // existing one become metered again.
          options:
            model?.billing_mode === "usage_only"
              ? [
                  { key: "metered", label: t.modelMetered },
                  { key: "usage_only", label: t.modelUsageOnly },
                ]
              : [{ key: "metered", label: t.modelMetered }],
          description: t.modelBillingHelp,
          visibleWhen: () => !!model,
        },
        {
          key: "usage_only_note",
          label: t.modelUsageOnly,
          type: "note",
          tone: "warning",
          description: ma.usageOnlyNote,
          visibleWhen: usageOnly,
        },
        {
          key: "rates_alert",
          // Why the dialog opened on the rates: enabling a model the
          // gateway cannot charge with, or a model imported without any.
          label: options.message ?? "",
          type: "note",
          tone: "warning",
          section: ma.ratesSection,
          visibleWhen: () => !!options.message,
        },
        {
          key: "rates_note",
          label: t.modelExplicitCacheRates,
          type: "note",
          section: options.message ? undefined : ma.ratesSection,
          description: ma.marginNote,
          visibleWhen: showsRates,
        },
        ...pairedRates.map(
          (key): Field => ({
            key,
            label: rateLabel(key),
            type: "number",
            required: true,
            visibleWhen: showsRates,
            description: key.startsWith("cost_")
              ? (values) => marginText(values, salesKeyOf(key), key)
              : undefined,
            validate: (value, values) => rateProblem(value, values, key),
          }),
        ),
        {
          key: "image_rates_note",
          label: im.imageRatesHelp,
          type: "note",
          section: ma.imageRatesSection,
          visibleWhen: (values) => showsRates(values) && routesImages(values),
        },
        ...pairedImageRates.map(
          (key): Field => ({
            key,
            label: imageRateLabel(key),
            type: "number",
            required: true,
            visibleWhen: (values) => showsRates(values) && routesImages(values),
            validate: (value, values) => rateProblem(value, values, key),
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
          visibleWhen: (values) =>
            !!model?.pricing_reference && isDeepSeekModel(model) && !!values.manual_pricing,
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
            value.trim() &&
            (!Number.isInteger(Number(value)) || Number(value) < 0 || Number(value) > 100_000_000)
              ? ds.contextWindowRange
              : undefined,
        },
        {
          key: "output_limit",
          label: ds.outputLimit,
          type: "number",
          half: true,
          visibleWhen: deepSeek,
          validate: (value) =>
            value.trim() &&
            (!Number.isInteger(Number(value)) || Number(value) < 0 || Number(value) > 1_000_000)
              ? ds.outputLimitRange
              : undefined,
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
          section: ma.longContextSection,
          visibleWhen: editsLongContext,
        },
        {
          key: "long_context_above",
          label: lc.longContextAbove,
          type: "number",
          min: 1,
          required: true,
          visibleWhen: (values) => editsLongContext(values) && !!values.long_context_enabled,
          validate: (value) =>
            !Number.isInteger(Number(value)) ||
            Number(value) < 1 ||
            Number(value) > maxLongContextThreshold
              ? lc.thresholdRange
              : undefined,
        },
        ...pairedLongRates.map(
          (key): Field => ({
            key,
            label: longRateLabel(key),
            type: "number",
            required: true,
            visibleWhen: (values) => editsLongContext(values) && !!values.long_context_enabled,
            validate: (value, values) => longRateProblem(value, values, key),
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
        {
          key: "enabled",
          label: t.enabled,
          type: "switch",
          validate: (value, values) =>
            value && usageOnly(values) ? ma.usageOnlyEnabled : undefined,
        },
      ],
      initial: model
        ? {
            id: model.id,
            name: model.name,
            provider: model.provider,
            upstream_model: model.upstream_model,
            enabled: model.enabled,
            billing_mode: model.billing_mode ?? "metered",
            manual_pricing: !model.pricing_reference,
            max_output_tokens: model.max_output_tokens,
            ...Object.fromEntries(
              rateFields.map((key) => [
                key,
                (model[key as keyof Model] as number) / 1e6,
              ]),
            ),
            ...Object.fromEntries(
              imageRateFields.map((key) => [
                key,
                ((model[key as keyof Model] as number | undefined) ?? 0) / 1e6,
              ]),
            ),
            long_context_enabled: !!model.long_context,
            long_context_above: model.long_context?.above_input_tokens ?? "",
            ...Object.fromEntries(
              longContextRates.map(({ field, key }) => [
                field,
                model.long_context ? model.long_context[key] / 1e6 : "",
              ]),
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
              max_output_tokens:
                Number(values.max_output_tokens) === 4096
                  ? deepSeekOutputLimit
                  : values.max_output_tokens,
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
        const formOnly = [
          ...longContextFormKeys,
          ...deepSeekFormKeys,
          ...(deepSeek(values) ? [] : deepSeekModelKeys),
        ];
        await save({
          ...Object.fromEntries(
            Object.entries(model ?? {}).filter(
              ([key]) => deepSeek(values) || !deepSeekModelKeys.includes(key),
            ),
          ),
          ...Object.fromEntries(
            Object.entries(values).filter(([key]) => !formOnly.includes(key)),
          ),
          ...deepSeekFields,
          // The billing mode is the model's own: saving never rewrites it.
          billing_mode: String(values.billing_mode || "metered"),
          manual_pricing: !!values.manual_pricing,
          ...(values.manual_pricing ? { pricing_reference: null, pricing_note: "" } : {}),
          id,
          ...(!model ? { create_only: true } : {}),
          ...Object.fromEntries(rateFields.map((key) => [key, dollars(values[key])])),
          ...Object.fromEntries(
            imageRateFields.map((key) => [
              key,
              routesImages(values) ? dollars(values[key]) : 0,
            ]),
          ),
          long_context:
            !routesImages(values) && !deepSeek(values) && values.long_context_enabled
              ? {
                  above_input_tokens: Number(values.long_context_above),
                  ...Object.fromEntries(
                    longContextRates.map(({ field, key }) => [key, dollars(values[field])]),
                  ),
                }
              : null,
          max_output_tokens: Number(values.max_output_tokens),
        });
      },
    });
  }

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
    // The gateway refuses to enable a model it cannot charge with: the
    // dialog says so and puts the cursor on the rates.
    if (model.billing_mode === "usage_only") {
      open(model, { message: ma.usageOnlyEnabled, focusRates: true });
      return;
    }
    if (needsPricing(model)) {
      open(model, { message: t.modelPositiveRates, focusRates: true });
      return;
    }
    setBusy(model.id);
    void save({ ...model, enabled: true })
      .catch((e) => addToast({ title: errorMessage(e), color: "danger" }))
      .finally(() => setBusy(""));
  }

  const actions: CatalogActions & { onImport: () => void } = {
    busy,
    onEdit: (model) => open(model),
    onToggle: toggle,
    onSetRates: (model) =>
      open(model, { message: t.modelPositiveRates, focusRates: true }),
    onImport: () => setImporting(true),
  };

  return (
    <ListPage>
      <PageHeader
        title={t.modelsAdminTitle}
        description={ma.description}
        action={
          <div className="rp-models-actions">
            <Button
              color="primary"
              startContent={<Plus size={15} />}
              onPress={() => open()}
            >
              {t.addModel}
            </Button>
            <Button
              variant="bordered"
              className="rp-models-secondary"
              startContent={<ArrowDownToLine size={15} />}
              onPress={() => setImporting(true)}
            >
              {t.modelImportTitle}
            </Button>
            <Button
              variant="bordered"
              className="rp-models-secondary"
              startContent={<RefreshCw size={15} />}
              isDisabled={!state.models.length}
              onPress={() => setUpdatingPrices(true)}
            >
              {p.update}
            </Button>
            <Dropdown>
              <DropdownTrigger>
                <Button
                  variant="bordered"
                  className="rp-models-more"
                  endContent={<ChevronDown size={14} />}
                >
                  {t.more}
                </Button>
              </DropdownTrigger>
              <DropdownMenu aria-label={ma.moreActions}>
                <DropdownItem
                  key="import"
                  startContent={<ArrowDownToLine size={15} />}
                  onPress={() => setImporting(true)}
                >
                  {t.modelImportTitle}
                </DropdownItem>
                <DropdownItem
                  key="prices"
                  startContent={<RefreshCw size={15} />}
                  onPress={() => setUpdatingPrices(true)}
                >
                  {p.update}
                </DropdownItem>
              </DropdownMenu>
            </Dropdown>
          </div>
        }
      />
      {offPeakState?.suspended && (
        <div className="rp-management-banner" role="status">
          <AlertTriangle size={17} aria-hidden="true" />
          <div>
            <h2>{ds.offPeakSuspended}</h2>
            <p>{ds.offPeakSuspendedBody}</p>
            {offPeakState.reason && (
              <p>{ds.offPeakReason.replace("{reason}", offPeakState.reason)}</p>
            )}
            {knownTime(offPeakState.checked_at) && (
              <p>{ds.offPeakChecked.replace("{time}", dateShort(offPeakState.checked_at))}</p>
            )}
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
      <AdminCatalog actions={actions} />
      {updatingPrices && (
        <ModelPriceUpdate
          onClose={() => setUpdatingPrices(false)}
          onUpdated={() => refresh({ throwOnError: true })}
        />
      )}
      {importing && (
        <ModelImport
          credentials={(state.credentials || []).filter(
            (credential) => {
              const endpoint = state.endpoints?.find((item) => item.id === credential.endpoint_id);
              return endpoint?.provider !== "bailian" && !isBackup(endpoint);
            },
          )}
          endpoints={(state.endpoints || []).filter((endpoint) => !isBackup(endpoint) && endpoint.provider !== "bailian")}
          models={state.models}
          onClose={() => setImporting(false)}
          onCredentialSaved={refresh}
          onImported={() => refresh({ throwOnError: true })}
          onSetRates={(model) => {
            setImporting(false);
            open(model, { message: t.modelPositiveRates, focusRates: true });
          }}
        />
      )}
      {form && (
        <ResourceForm
          key={formKey}
          {...form}
          initial={failure ? failure.values : form.initial}
          fields={
            failure
              ? [
                  {
                    key: "save_failed",
                    label: failure.message,
                    type: "note",
                    tone: "warning",
                  },
                  ...form.fields,
                ]
              : form.fields
          }
          onSubmit={(values) => submitForm(form, values)}
          onClose={closeForm}
        />
      )}
      {disable && (
        <DisableConfirm
          model={disable}
          onClose={() => setDisable(null)}
          onConfirm={() => save({ ...disable, enabled: false })}
        />
      )}
    </ListPage>
  );
}

// The operator's view of Models & rates: the catalog plus the actions that
// change it and the dialogs behind them.
export function ModelsAdmin() {
  return (
    <Suspense fallback={null}>
      <ModelsAdminPage />
    </Suspense>
  );
}

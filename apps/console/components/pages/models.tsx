"use client";
import { useMemo, useState } from "react";
import Link from "next/link";
import { Button, Tab, Tabs } from "@heroui/react";
import { KeyRound, Plus } from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { imageEn as im } from "@/i18n/image-en";
import { marketing as mk } from "@/i18n/marketing-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { modelsEn as m } from "@/i18n/areas/models-en";
import { count } from "@/lib/format";
import { offPeakPriced, protocolsOf, vendorLabel, vendorOf } from "@/lib/vendors";
import type { Model } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  CodeBlock,
  DataTable,
  Dialog,
  Empty,
  FilterTabs,
  InfoLine,
  InfoTip,
  ListPage,
  ListToolbar,
  PageHeader,
  SearchInput,
  type Column,
} from "../shared";
import {
  deepSeekAgentSnippets,
  modelCount,
  sdkCode,
  sdkModels,
  type SdkProvider,
} from "../marketing";
import { ScheduleInfo } from "../deepseek";
import {
  ModelID,
  PricingTiers,
  RateFigure,
  RateLine,
  ReferenceLine,
  TierRates,
  VendorCell,
  modelTiers,
  protocolLabel,
  rateCategories,
  rateDecimals,
} from "./models-shared";

const byName = (a: Model, b: Model) =>
  a.name.localeCompare(b.name) || a.id.localeCompare(b.id);

// The page sorts its own rows: by name, or by the standard input rate. A
// model with no standard input rate stays at the end in both directions.
function sortModels(
  models: Model[],
  sort: { key: string; direction: "asc" | "desc" },
) {
  const direction = sort.direction === "asc" ? 1 : -1;
  if (sort.key !== "input")
    return [...models].sort((a, b) => direction * byName(a, b));
  const rank = (model: Model) => (model.input_rate > 0 ? 0 : 1);
  return [...models].sort(
    (a, b) =>
      rank(a) - rank(b) ||
      direction * (a.input_rate - b.input_rate) ||
      byName(a, b),
  );
}

// The four rate cells of a row. An image model shows its text and image
// prices together; a zero rate reads "Not charged", never "$0.00".
function rateCells(model: Model, decimals: number[]) {
  if (model.kind === "image") {
    return [
      <span key="input" className="rp-rate-stack">
        <RateLine rate={model.input_rate} label={im.text} decimals={decimals[0]} />
        <RateLine rate={model.image_input_rate ?? 0} label={im.image} decimals={decimals[0]} />
      </span>,
      <span key="output" className="rp-rate-stack">
        {model.output_rate > 0 && (
          <RateLine rate={model.output_rate} label={im.text} decimals={decimals[1]} />
        )}
        <RateLine rate={model.image_output_rate ?? 0} label={im.image} decimals={decimals[1]} />
      </span>,
      <RateFigure key="cached" rate={model.cached_rate} decimals={decimals[2]} />,
      <RateFigure key="write" rate={model.cache_write_rate} decimals={decimals[3]} />,
    ];
  }
  return rateCategories.map(({ sales }, index) => (
    <RateFigure key={sales} rate={model[sales]} decimals={decimals[index]} />
  ));
}

// The API that serves the model and the limits the gateway enforces on it.
function ModelMeta({ model }: { model: Model }) {
  return (
    <>
      <span>{protocolLabel(model)}</span>
      {model.context_window ? (
        <span>{ds.discoveredContext.replace("{tokens}", count(model.context_window))}</span>
      ) : null}
      <span>{m.maxOutput.replace("{tokens}", count(model.max_output_tokens))}</span>
      {model.kind === "image" && <span className="rp-model-tag">{im.imageModel}</span>}
    </>
  );
}

function ModelCell({ model }: { model: Model }) {
  return (
    <div className="rp-model-cell">
      <div className="rp-model-head">
        <p className="rp-model-name">{model.name}</p>
        <VendorCell provider={model.provider} />
      </div>
      <div className="rp-model-line">
        <ModelID model={model} />
        <ModelMeta model={model} />
        <PricingTiers model={model} />
      </div>
    </div>
  );
}

// Two text actions, each named after the model it acts on.
function RowActions({ model, onCall }: { model: Model; onCall: (model: Model) => void }) {
  return (
    <div className="rp-model-actions">
      <Link
        className="rp-model-action"
        href={`/app/usage?model=${encodeURIComponent(model.id)}`}
        aria-label={m.viewUsageFor.replace("{model}", model.name)}
      >
        {m.viewUsage}
      </Link>
      <button
        type="button"
        className="rp-model-action"
        aria-label={m.callModelFor.replace("{model}", model.name)}
        onClick={() => onCall(model)}
      >
        {m.callModel}
      </button>
    </div>
  );
}

// Below 720px a row becomes a card: the identifier, a 2x2 price grid with
// its unit, every tier price and the two actions.
function ModelCard({
  model,
  decimals,
  onCall,
}: {
  model: Model;
  decimals: number[];
  onCall: (model: Model) => void;
}) {
  const tiers = modelTiers(model);
  const cells = rateCells(model, decimals);
  return (
    <>
      <div className="rp-card-head">
        <p className="rp-card-name">{model.name}</p>
        <VendorCell provider={model.provider} />
      </div>
      <div className="rp-model-line">
        <ModelID model={model} />
        <ModelMeta model={model} />
      </div>
      <dl className="rp-card-rates">
        {rateCategories.map(({ sales, label }, index) => (
          <div key={sales}>
            <dt>{label}</dt>
            <dd>{cells[index]}</dd>
          </div>
        ))}
      </dl>
      <p className="rp-card-unit">{t.perMillion}</p>
      {tiers.map((tier) => (
        <section key={tier.key} className="rp-card-tier">
          <h3>
            {tier.title}
            <InfoTip
              label={m.tierHelp
                .replace("{tier}", tier.title)
                .replace("{model}", model.name)}
              title={tier.title}
            >
              {tier.help}
            </InfoTip>
          </h3>
          <TierRates sales={tier.sales} decimals={decimals} />
        </section>
      ))}
      {!tiers.length && <ReferenceLine model={model} />}
      <RowActions model={model} onCall={onCall} />
    </>
  );
}

// The integration snippet for one model, on the API that serves it. The
// shared Integration dialog names the first model of the API it opens on and
// keeps a tab for an API the workspace has no models on, so it can neither
// open on a chosen model nor hide an empty tab: this one opens on the model's
// own API with its ID in the example, and offers only the APIs that have
// models.
function CallModelDialog({
  model,
  models,
  appURL,
  onClose,
}: {
  model: Model;
  models: Model[];
  appURL: string;
  onClose: () => void;
}) {
  const available = useMemo(() => sdkModels(models), [models]);
  const own: SdkProvider =
    protocolsOf(model)[0] === "anthropic" ? "anthropic" : "openai";
  // The model's own API first, then the other APIs this workspace can call.
  const order = useMemo(
    () => [
      own,
      ...(["openai", "anthropic"] as const).filter(
        (api) => api !== own && available[api].length > 0,
      ),
    ],
    [available, own],
  );
  const [provider, setProvider] = useState<SdkProvider>(own);
  const listed = useMemo(() => {
    const items = available[provider];
    // The dialog exists for this model, so its own API always lists it.
    return provider === own && !items.some((item) => item.id === model.id)
      ? [model, ...items]
      : items;
  }, [available, provider, own, model]);
  // The example calls a text endpoint: on the model's own API it names that
  // model, elsewhere the first text model of the API.
  const example =
    provider === own
      ? model.id
      : (listed.find((item) => item.kind !== "image") ?? listed[0])?.id;
  // The agent settings belong to the model that was called, as before.
  const agents = useMemo(
    () => deepSeekAgentSnippets(appURL, [model]),
    [appURL, model],
  );
  return (
    <Dialog
      isOpen
      onClose={onClose}
      size="2xl"
      title={t.integrationTitle}
      description={example ? t.integrationBodyModels : t.integrationBody}
      className="rp-modal max-h-[85dvh]"
      classNames={{
        backdrop: "bg-black/40",
        header: "pt-7",
        body: "gap-4 pb-6",
      }}
    >
      <Tabs
        role="group"
        aria-label={t.provider}
        selectedKey={provider}
        onSelectionChange={(key) => setProvider(key as SdkProvider)}
        variant="underlined"
        color="primary"
      >
        {order.map((api) => (
          <Tab key={api} title={api === "openai" ? t.openai : t.anthropic} />
        ))}
      </Tabs>
      <p className="text-sm text-default-500">
        {listed.length
          ? t.integrationModels.replace("{models}", modelCount(listed.length))
          : t.integrationNoModels}
      </p>
      <CodeBlock
        label={mk.codeFile}
        code={sdkCode(provider, example, appURL)}
        tone="ink"
      />
      {agents && (
        <section
          className="rp-integration-agents"
          aria-labelledby="deepseek-agents-title"
        >
          <h3 id="deepseek-agents-title">{ds.agentsTitle}</h3>
          <p className="text-sm leading-6 text-default-500">{ds.servedBy}</p>
          <p className="text-sm leading-6 text-default-500">
            {ds.agentBodyLimit}
          </p>
          <CodeBlock label={ds.claudeCodeTitle} code={agents.claudeCode} />
          {agents.claudeCodeNote && (
            <p className="text-sm leading-6 text-default-500">
              {agents.claudeCodeNote}
            </p>
          )}
          <p className="text-sm leading-6 text-default-500">
            {ds.claudeCodeWebSearch}
          </p>
          <CodeBlock
            label="settings.json"
            code={agents.claudeCodeSettings}
          />
          <CodeBlock label={ds.codexTitle} code={agents.codex} />
          <p className="text-sm leading-6 text-default-500">
            {ds.codexWebSearch}
          </p>
          {agents.codexNote && (
            <p className="text-sm leading-6 text-default-500">
              {agents.codexNote}
            </p>
          )}
        </section>
      )}
    </Dialog>
  );
}

// A workspace with no API key gets the next step, not only the price list.
function NoKeysBanner() {
  return (
    <div className="rp-models-banner">
      <KeyRound size={18} aria-hidden="true" />
      <div>
        <h2>{m.noKeysTitle}</h2>
        <p>{m.noKeysBody}</p>
      </div>
      <Button
        as={Link}
        href="/app/keys"
        color="primary"
        startContent={<Plus size={16} />}
      >
        {t.createKey}
      </Button>
    </div>
  );
}

// The notes under the catalog, in the customer's own words.
function CatalogNotes({ models }: { models: Model[] }) {
  const hasDeepSeek = models.some((model) => model.provider === "deepseek");
  return (
    <div className="rp-models-notes">
      <InfoLine>
        {m.footer} <Link href="/app/billing">{t.billing}</Link>
      </InfoLine>
      {hasDeepSeek && (
        <InfoLine>
          {ds.servedBy}
          {/* Without off-peak prices, as while the off-peak check is
              suspended, every DeepSeek request bills at peak. */}
          {offPeakPriced(models) && <ScheduleInfo />}
        </InfoLine>
      )}
    </div>
  );
}

// The customer's view of Models & rates: what the workspace can call and
// what each call costs, with no operator controls.
export function Models() {
  const { state } = useConsole();
  const [search, setSearch] = useState("");
  const [provider, setProvider] = useState("all");
  const [sort, setSort] = useState<{ key: string; direction: "asc" | "desc" }>({
    key: "name",
    direction: "asc",
  });
  const [call, setCall] = useState<Model | null>(null);
  const models = state.models;
  // Only the providers this catalog actually holds are offered.
  const vendors = useMemo(() => {
    const counts = new Map<string, number>();
    for (const model of models) {
      const vendor = vendorOf(model.provider);
      counts.set(vendor, (counts.get(vendor) ?? 0) + 1);
    }
    return (["openai", "anthropic", "deepseek"] as const)
      .filter((vendor) => counts.has(vendor))
      .map((vendor) => ({
        key: vendor,
        label: vendorLabel(vendor),
        count: counts.get(vendor) ?? 0,
      }));
  }, [models]);
  const query = search.trim().toLowerCase();
  const visible = sortModels(
    models.filter(
      (model) =>
        (provider === "all" || vendorOf(model.provider) === provider) &&
        `${model.id} ${model.name} ${vendorLabel(model.provider)}`
          .toLowerCase()
          .includes(query),
    ),
    sort,
  );
  // Each rate column is padded to its own decimals, so its figures line up.
  const decimals = rateCategories.map(({ sales }) =>
    rateDecimals(
      visible.flatMap((model) =>
        model.kind === "image" && sales === "input_rate"
          ? [model.input_rate, model.image_input_rate ?? 0]
          : model.kind === "image" && sales === "output_rate"
            ? [model.output_rate, model.image_output_rate ?? 0]
            : [model[sales]],
      ),
    ),
  );
  const hasFilters = !!query || provider !== "all";
  const columns: Column[] = [
    { key: "model", label: t.model, sortKey: "name", className: "rp-col-model" },
    { key: "input", label: t.input, align: "right", sortKey: "input", className: "rp-col-rate" },
    { key: "output", label: t.output, align: "right", className: "rp-col-rate" },
    { key: "cached", label: t.cached, align: "right", className: "rp-col-rate" },
    { key: "write", label: t.cacheWrite, align: "right", className: "rp-col-rate" },
    { key: "actions", label: t.actions, className: "rp-col-actions" },
  ];
  return (
    <ListPage>
      <PageHeader title={t.models} description={m.description} />
      {state.keys.length === 0 && <NoKeysBanner />}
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
              <InfoTip label={m.ratesHelpTitle} title={m.ratesHelpTitle}>
                <p>{t.ratesHelp}</p>
                <p>{m.maxOutputHelp}</p>
                <p>{m.tiersNote}</p>
              </InfoTip>
            </span>
          }
        >
          <FilterTabs
            label={p.filterProvider}
            value={provider}
            onChange={setProvider}
            options={[
              { key: "all", label: t.all, count: models.length },
              ...vendors,
            ]}
          />
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder={m.searchPlaceholder}
            label={m.searchPlaceholder}
            className="rp-models-search"
          />
        </ListToolbar>
      </div>
      <DataTable
        caption={t.models}
        dense
        columns={columns}
        rows={visible.map((model) => [
          <ModelCell key="model" model={model} />,
          ...rateCells(model, decimals),
          <RowActions key="actions" model={model} onCall={setCall} />,
        ])}
        rowKeys={visible.map((model) => model.id)}
        resetKey={`${provider}|${query}|${sort.key}|${sort.direction}`}
        sort={sort}
        onSortChange={(key) =>
          setSort((current) =>
            current.key === key
              ? { key, direction: current.direction === "asc" ? "desc" : "asc" }
              : { key, direction: "asc" },
          )
        }
        mobileCard={(_, index) => (
          <ModelCard model={visible[index]} decimals={decimals} onCall={setCall} />
        )}
        empty={
          <Empty
            title={hasFilters ? p.catalogEmpty : t.noModels}
            body={hasFilters ? m.filteredBody : m.emptyBody}
            action={
              hasFilters ? (
                <Button
                  variant="bordered"
                  onPress={() => {
                    setSearch("");
                    setProvider("all");
                  }}
                >
                  {p.resetFilters}
                </Button>
              ) : (
                // An empty catalog still offers the next step: the key that
                // calls the models once they are enabled, or the requests
                // the workspace has made so far.
                <Button
                  as={Link}
                  href={state.keys.length ? "/app/usage" : "/app/keys"}
                  color="primary"
                  startContent={
                    state.keys.length ? undefined : <Plus size={16} />
                  }
                >
                  {state.keys.length ? m.viewUsage : t.createKey}
                </Button>
              )
            }
          />
        }
        footer={<CatalogNotes models={models} />}
      />
      {call && (
        <CallModelDialog
          model={call}
          models={models}
          appURL={state.app_url.replace(/\/$/, "")}
          onClose={() => setCall(null)}
        />
      )}
    </ListPage>
  );
}

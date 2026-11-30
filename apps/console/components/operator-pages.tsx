"use client";
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  Button,
  Input,
  Select,
  SelectItem,
  RadioGroup,
  Radio,
  Chip,
  Skeleton,
  addToast,
} from "@heroui/react";
import {
  AlertTriangle,
  ArrowDown,
  ArrowUpRight,
  ArrowDownToLine,
  CalendarClock,
  Check,
  Edit3,
  GitBranch,
  LifeBuoy,
  Network,
  Power,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  SlidersHorizontal,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { safeReferenceURL } from "@/lib/pricing";
import { ModelPriceUpdate } from "./model-price-update";
import { consoleEn as c } from "@/i18n/console-en";
import { backupEn as b } from "@/i18n/backup-en";
import { imageEn as im } from "@/i18n/image-en";
import { longContextEn as lc } from "@/i18n/long-context-en";
import { flexEn as fx } from "@/i18n/flex-en";
import { limitsEn as lm } from "@/i18n/limits-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { isImageUpstream, isPriced } from "@/lib/images";
import { compactTokens, longContextFormKeys, longContextRates, maxLongContextThreshold } from "@/lib/long-context";
import { ApiError, api, count, date, dollars, errorMessage, knownTime, money } from "@/lib/api";
import { backupRoutes, isBackup, type BackupRoute } from "@/lib/backups";
import {
  deepSeekAddresses,
  deepSeekHost,
  deepSeekModelID,
  deepSeekOutputLimit,
  hostNameAfterPreset,
  isDeepSeekEndpoint,
  isDeepSeekModel,
  isLegacyDeepSeekHost,
  offPeakPriced,
  routable,
  vendorGlyph,
  vendorLabel,
} from "@/lib/vendors";
import type { BackupBalance, Credential, Endpoint, Model, Proxy, ReportedLimit, Snapshot, UpstreamBalance } from "@/lib/types";
import { useConsole } from "./console-provider";
import { BackupForm } from "./backup-form";
import { ScheduleInfo, UpstreamBalanceCell } from "./deepseek";
import { CredentialForm } from "./credential-form";
import { ModelImport } from "./model-import";
import {
  PageHeader,
  DataTable,
  Empty,
  IconButton,
  Status,
  Confirm,
  ErrorBox,
} from "./shared";
import { ResourceForm, type Field, type FormValues } from "./resource-form";
const hostProviders = [
  { key: "openai", label: t.openai },
  { key: "anthropic", label: t.anthropic },
  { key: "deepseek", label: ds.hostPreset },
];
const modelProviders = [
  { key: "openai", label: t.openai },
  { key: "anthropic", label: t.anthropic },
  { key: "deepseek", label: ds.vendor },
];
// The official address and authentication each provider choice starts with.
const hostPresets: Record<string, { base_url: string; auth_mode: string }> = {
  openai: { base_url: "https://api.openai.com", auth_mode: "bearer" },
  anthropic: { base_url: "https://api.anthropic.com", auth_mode: "x-api-key" },
  deepseek: { base_url: deepSeekAddresses.openai, auth_mode: "bearer" },
};
// Errors whose text the console words itself.
function hostError(error: unknown) {
  if (error instanceof ApiError && error.code === "deepseek_host_requires_preset") return new Error(ds.hostRequiresPreset);
  if (error instanceof ApiError && error.code === "endpoint_provider_locked") return new Error(ds.providerLocked);
  return error;
}
// A vendor glyph and label; DeepSeek adds the APIs it serves.
function VendorCell({ provider, detail }: { provider: string; detail?: string }) {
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
const modelList = (value: unknown) =>
  String(value ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
const enabledField: Field = {
  key: "enabled",
  label: t.enabled,
  type: "switch",
};
interface FormConfig {
  title: string;
  description?: string;
  fields: Field[];
  initial: FormValues;
  onSubmit: (values: FormValues) => Promise<void>;
  onChange?: (key: string, value: string, values: FormValues, previous: FormValues) => FormValues;
}
// A list of limits, "a · b · c", that wraps between its items only.
function LimitItems({ text }: { text: string }) {
  const items = text.split(" · ");
  return items.map((item, index) => (
    <span key={index}>
      {index > 0 && " "}
      <span className="whitespace-nowrap">{index < items.length - 1 ? `${item} ·` : item}</span>
    </span>
  ));
}
// A key's local limits, with the limits its provider last reported for the
// models it served, so the operator can match them to the key's real tier.
function CredentialLimits({ credential, reported }: { credential: Credential; reported: ReportedLimit[] }) {
  const shown = [...reported].sort((a, b) => (b.tokens ?? b.input_tokens ?? 0) - (a.tokens ?? a.input_tokens ?? 0)).slice(0, 3);
  return (
    <div className="rp-management-wrap tabular-nums">
      <p>
        <LimitItems
          text={lm.local
            .replace("{rpm}", count(credential.rpm))
            .replace("{tpm}", compactTokens(credential.tpm))
            .replace("{concurrency}", count(credential.max_concurrency))}
        />
      </p>
      {shown.map((limit) => {
        const line = (limit.input_tokens || limit.output_tokens ? lm.reportedSplit : lm.reported)
          .replace("{model}", limit.model)
          .replace("{rpm}", limit.requests ? count(limit.requests) : "—")
          .replace("{tpm}", limit.tokens ? compactTokens(limit.tokens) : "—")
          .replace("{input}", limit.input_tokens ? compactTokens(limit.input_tokens) : "—")
          .replace("{output}", limit.output_tokens ? compactTokens(limit.output_tokens) : "—");
        // Long model IDs ("gpt-6.1-terra-2026-10-14: …") would otherwise widen
        // the table: the model and its colon wrap on their own, and the limits
        // after them wrap between items only.
        const labelEnd = line.startsWith(limit.model) ? limit.model.length + 1 : 0;
        return (
          <p key={limit.model} className="mt-1 text-xs text-default-500" title={lm.reportedTitle.replace("{date}", date(limit.observed_at))}>
            {labelEnd > 0 && <span className="break-all">{line.slice(0, labelEnd)}</span>}
            {labelEnd > 0 && " "}
            <LimitItems text={line.slice(labelEnd).trimStart()} />
          </p>
        );
      })}
      {reported.length > shown.length && (
        <p className="mt-1 text-xs text-default-400">{lm.reportedMore.replace("{count}", count(reported.length - shown.length))}</p>
      )}
    </div>
  );
}
export function Upstreams() {
  const { state, refresh } = useConsole();
  const [form, setForm] = useState<FormConfig | null>(null);
  const [credentialDialog, setCredentialDialog] = useState<{
    credential?: Credential;
  } | null>(null);
  const [disable, setDisable] = useState<{
    name: string;
    run: () => Promise<void>;
  } | null>(null);
  const [busy, setBusy] = useState("");
  const [backupDialog, setBackupDialog] = useState<{
    backup?: BackupRoute;
  } | null>(null);
  // Backups have their own section; the generic tables list primary routes.
  const backups = backupRoutes(state.endpoints, state.credentials);
  const backupEndpointIDs = new Set(backups.map((route) => route.endpoint.id));
  const endpoints = (state.endpoints ?? []).filter((endpoint) => !isBackup(endpoint));
  const credentials = (state.credentials ?? []).filter(
    (credential) => !backupEndpointIDs.has(credential.endpoint_id),
  );
  const [balances, setBalances] = useState<Record<string, BackupBalance>>({});
  const [loadedSignature, setLoadedSignature] = useState("");
  const [refreshingBalances, setRefreshingBalances] = useState(false);
  const fetchBalances = useCallback(
    (refresh: boolean) =>
      api<{ balances: BackupBalance[] }>("/api/admin/backups/balances", { refresh }).then((data) =>
        setBalances(Object.fromEntries(data.balances.map((balance) => [balance.vendor, balance]))),
      ),
    [],
  );
  // Read balances whenever a backup is added, removed or reconfigured.
  const backupSignature = backups
    .map((route) => `${route.vendor}:${route.credential?.masked_key}:${route.credential?.proxy_id}:${route.endpoint.management_key}`)
    .join("|");
  useEffect(() => {
    if (!backupSignature) return;
    let active = true;
    fetchBalances(false)
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoadedSignature(backupSignature);
      });
    return () => {
      active = false;
    };
  }, [backupSignature, fetchBalances]);
  const balancesLoading = refreshingBalances || (!!backupSignature && loadedSignature !== backupSignature);
  async function refreshBalances() {
    setRefreshingBalances(true);
    try {
      await fetchBalances(true);
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setRefreshingBalances(false);
    }
  }
  // DeepSeek account balances, read through each key's own proxy.
  const deepSeekEndpointIDs = new Set(endpoints.filter(isDeepSeekEndpoint).map((endpoint) => endpoint.id));
  const deepSeekCredentials = credentials.filter((credential) => deepSeekEndpointIDs.has(credential.endpoint_id));
  const [upstreamBalances, setUpstreamBalances] = useState<Record<string, UpstreamBalance>>({});
  const [loadedUpstreamSignature, setLoadedUpstreamSignature] = useState("");
  const [refreshingUpstream, setRefreshingUpstream] = useState(false);
  const fetchUpstreamBalances = useCallback(
    (refresh: boolean) =>
      api<{ balances: UpstreamBalance[] }>("/api/admin/credentials/balances", { refresh }).then((data) =>
        setUpstreamBalances(
          Object.fromEntries((data.balances ?? []).filter((balance) => balance.credential_id).map((balance) => [balance.credential_id!, balance])),
        ),
      ),
    [],
  );
  // Read them whenever a DeepSeek key is added, removed, rotated or rerouted.
  const upstreamSignature = deepSeekCredentials
    .map((credential) => `${credential.id}:${credential.endpoint_id}:${credential.masked_key}:${credential.proxy_id}`)
    .join("|");
  useEffect(() => {
    if (!upstreamSignature) return;
    let active = true;
    fetchUpstreamBalances(false)
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoadedUpstreamSignature(upstreamSignature);
      });
    return () => {
      active = false;
    };
  }, [upstreamSignature, fetchUpstreamBalances]);
  const upstreamLoading = refreshingUpstream || (!!upstreamSignature && loadedUpstreamSignature !== upstreamSignature);
  async function refreshUpstreamBalances() {
    setRefreshingUpstream(true);
    try {
      await fetchUpstreamBalances(true);
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setRefreshingUpstream(false);
    }
  }
  // An enabled key whose host can route no enabled model needs models.
  const needsModels = credentials.some((credential) => {
    const endpoint = state.endpoints?.find(
      (host) => host.id === credential.endpoint_id,
    );
    return (
      credential.enabled &&
      !!endpoint?.enabled &&
      !state.models.some((model) => model.enabled && routable(model, endpoint))
    );
  });
  async function save(path: string, body: unknown) {
    await api(`/api/admin/${path}`, body);
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }
  async function toggleBackup(route: BackupRoute) {
    const enabled = !!route.credential?.enabled && route.endpoint.enabled;
    // proxy_id is authoritative on the backup API, so resend the saved exit.
    const run = () =>
      save("backups", { vendor: route.vendor, enabled: !enabled, proxy_id: route.credential?.proxy_id ?? "" });
    if (enabled) {
      setDisable({ name: route.name, run });
      return;
    }
    setBusy(route.endpoint.id);
    try {
      await run();
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setBusy("");
    }
  }
  function hostForm(endpoint?: Endpoint) {
    // DeepSeek's addresses are fixed, and a saved host keeps its provider.
    const deepSeek = (values: FormValues) => values.provider === "deepseek";
    const legacy = (values: FormValues) =>
      (values.provider === "openai" || values.provider === "anthropic") && deepSeekHost(String(values.base_url));
    setForm({
      title: endpoint ? t.editHost : t.addHost,
      description: t.apiHostHelp,
      fields: [
        { key: "name", label: t.name, required: true },
        {
          key: "provider",
          label: t.provider,
          type: "select",
          options: hostProviders,
          required: true,
          readOnly: !!endpoint,
          description: endpoint ? ds.providerLocked : undefined,
        },
        {
          key: "base_url",
          label: t.baseURL,
          required: true,
          readOnly: deepSeek,
          description: (values) => (deepSeek(values) ? ds.hostLocked : legacy(values) ? ds.legacyHostHelp : undefined),
        },
        {
          key: "auth_mode",
          label: t.authMode,
          type: "select",
          readOnly: deepSeek,
          options: [
            { key: "bearer", label: t.bearer },
            { key: "x-api-key", label: t.apiKeyHeader },
          ],
        },
        {
          key: "models",
          label: t.allowedModels,
          description: (values) => (deepSeek(values) ? ds.hostAllowlistHelp : t.endpointModelsHelp),
        },
        enabledField,
      ],
      initial: endpoint
        ? { ...endpoint, models: endpoint.models.join(", ") }
        : {
            name: "",
            provider: "openai",
            ...hostPresets.openai,
            models: "",
            enabled: true,
          },
      // A preset brings its address and authentication, and its name
      // replaces only the previous preset's.
      onChange: (key, value, values, previous) =>
        key === "provider" && hostPresets[value]
          ? {
              ...values,
              ...hostPresets[value],
              name: hostNameAfterPreset(String(values.name ?? ""), String(previous.provider ?? ""), value),
            }
          : values,
      onSubmit: async (values) => {
        try {
          const url = new URL(String(values.base_url));
          if (!["https:", "http:"].includes(url.protocol)) throw new Error();
        } catch {
          throw new Error(t.urlRequired);
        }
        try {
          await save("endpoints", {
            // official is computed by the gateway and never saved.
            ...Object.fromEntries(Object.entries(values).filter(([key]) => key !== "official")),
            ...(deepSeek(values) ? hostPresets.deepseek : {}),
            id: endpoint?.id,
            models: modelList(values.models),
          });
        } catch (e) {
          throw hostError(e);
        }
      },
    });
  }
  function credentialForm(credential?: Credential) {
    setCredentialDialog({ credential });
  }
  async function toggle(kind: string, row: Endpoint | Credential) {
    const run = async () => {
      try {
        await save(kind, Object.fromEntries(Object.entries({ ...row, enabled: !row.enabled }).filter(([key]) => key !== "official")));
      } catch (e) {
        throw hostError(e);
      }
    };
    if (row.enabled) {
      setDisable({ name: row.name, run });
      return;
    }
    setBusy(row.id);
    try {
      await run();
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      setBusy("");
    }
  }
  return (
    <>
      <PageHeader
        title={t.upstreams}
        description={t.upstreamsDescription}
        action={
          <div className="rp-management-actions">
            <Button variant="bordered" startContent={<Plus size={15} />} onPress={() => hostForm()}>{t.addHost}</Button>
            <Button color="primary" startContent={<Plus size={15} />} onPress={() => credentialForm()}>{t.addCredential}</Button>
          </div>
        }
      />
      <div className="rp-console-resource-summary">
        {[
          { label: c.hostCount, value: endpoints.length },
          { label: c.credentialCount, value: credentials.length },
          { label: c.proxyCount, value: state.proxies?.length ?? 0 },
        ].map((resource) => (
          <div key={resource.label}>
            <span>{resource.label}</span>
            <strong>
              {count(resource.value)} <small>{c.resourceCount}</small>
            </strong>
          </div>
        ))}
      </div>
      {needsModels && (
        <div className="mb-6 flex flex-wrap items-center justify-between gap-4 rounded-[3px] border border-default-200 p-5">
          <div>
            <h2 className="text-sm font-medium">{t.modelsNextStepTitle}</h2>
            <p className="mt-2 max-w-2xl text-sm leading-6 text-default-500">
              {t.modelsNextStepBody}
            </p>
          </div>
          <Button as={Link} href="/app/models" variant="bordered">
            {t.configureModels}
          </Button>
        </div>
      )}
      <div className="rp-management-section-heading"><h2>{t.hosts}<span>{count(endpoints.length)}</span></h2></div>
      <DataTable
        caption={t.hosts}
        columns={[t.name, t.provider, t.baseURL, t.status, t.actions]}
        rows={endpoints.map((endpoint) => [
          endpoint.name,
          <div key="provider">
            <VendorCell provider={endpoint.provider} detail={isDeepSeekEndpoint(endpoint) ? ds.hostFormats : undefined} />
            {isLegacyDeepSeekHost(endpoint) && (
              <div className="mt-2">
                <Chip radius="sm" size="sm" variant="flat" color="warning">
                  {ds.legacyHost}
                </Chip>
              </div>
            )}
          </div>,
          <code key="url" className="text-xs">
            {isDeepSeekEndpoint(endpoint) ? (
              <>
                {deepSeekAddresses.openai}
                <br />
                {deepSeekAddresses.anthropic}
              </>
            ) : (
              endpoint.base_url
            )}
          </code>,
          <Status key="enabled" enabled={endpoint.enabled} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => hostForm(endpoint)}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={endpoint.enabled ? t.disable : t.enable}
              isLoading={busy === endpoint.id}
              onPress={() => void toggle("endpoints", endpoint)}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        empty={
          <Empty
            title={t.noHosts}
            body={t.noHostsBody}
            action={
              <Button color="primary" onPress={() => hostForm()}>
                {t.addHost}
              </Button>
            }
          />
        }
      />
      <div className="rp-management-section-heading rp-management-section-spaced">
        <h2>{t.credentials}<span>{count(credentials.length)}</span></h2>
        <div className="flex">
          {deepSeekCredentials.length > 0 && (
            <IconButton label={ds.balanceRefresh} isLoading={refreshingUpstream} onPress={() => void refreshUpstreamBalances()}>
              <RefreshCw size={16} />
            </IconButton>
          )}
          <IconButton label={t.addCredential} onPress={() => credentialForm()}>
            <Plus size={18} />
          </IconButton>
        </div>
      </div>
      <DataTable
        caption={t.credentials}
        dense
        columns={[
          t.name,
          t.endpoint,
          t.key,
          t.budgetAvailable,
          ...(deepSeekCredentials.length ? [ds.balanceLabel] : []),
          lm.limits,
          t.proxy,
          t.status,
          t.actions,
        ]}
        // Text columns wrap, so the table fits beside a provider balance.
        rows={credentials.map((credential) => [
          <div key="name" className="rp-management-wrap">
            <p>{credential.name}</p>
            <p className="mt-1 text-xs text-default-500">
              {credential.quota_group || t.emptyValue}
            </p>
          </div>,
          <div key="endpoint" className="rp-management-wrap">
            <p>
              {state.endpoints?.find((e) => e.id === credential.endpoint_id)
                ?.name || credential.endpoint_id}
            </p>
            {credential.workspace_id && (
              <p className="mt-1 max-w-48 break-all font-mono text-xs text-default-500">
                {credential.workspace_id}
              </p>
            )}
          </div>,
          <code key="secret" className="text-xs">
            {credential.masked_key}
          </code>,
          <div key="budget" className="tabular-nums">
            <p>
              {credential.budget_micros
                ? money(
                    Math.max(
                      0,
                      credential.budget_micros -
                        credential.spent_micros -
                        credential.held_micros,
                    ),
                  )
                : t.unlimited}
            </p>
            <p className="mt-1 text-xs text-default-500">
              {t.spent}: {money(credential.spent_micros, true)}
            </p>
          </div>,
          ...(deepSeekCredentials.length
            ? [
                deepSeekEndpointIDs.has(credential.endpoint_id) ? (
                  <UpstreamBalanceCell
                    key="balance"
                    balance={upstreamBalances[credential.id]}
                    loading={upstreamLoading && !upstreamBalances[credential.id]}
                  />
                ) : (
                  <span key="balance" className="text-default-400">{im.notApplicable}</span>
                ),
              ]
            : []),
          <CredentialLimits key="limits" credential={credential} reported={state.reported_limits?.[credential.id] ?? []} />,
          <p key="proxy" className="rp-management-wrap">
            {state.proxies?.find((p) => p.id === credential.proxy_id)?.name || t.direct}
          </p>,
          <Status key="enabled" enabled={credential.enabled} />,
          <div key="actions" className="flex">
            <IconButton
              label={t.edit}
              onPress={() => credentialForm(credential)}
            >
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={credential.enabled ? t.disable : t.enable}
              isLoading={busy === credential.id}
              onPress={() => void toggle("credentials", credential)}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        empty={
          <Empty
            title={t.noCredentials}
            body={t.noCredentialsBody}
            action={
              <Button variant="flat" onPress={() => credentialForm()}>
                {t.addCredential}
              </Button>
            }
          />
        }
      />
      <div className="rp-management-section-heading rp-management-section-spaced">
        <h2>{b.section}<span>{count(backups.length)}</span></h2>
        <div className="flex">
          {backups.length > 0 && (
            <IconButton label={b.refreshBalances} isLoading={refreshingBalances} onPress={() => void refreshBalances()}>
              <RefreshCw size={16} />
            </IconButton>
          )}
          {backups.length < 2 && (
            <IconButton label={b.add} onPress={() => setBackupDialog({})}>
              <Plus size={18} />
            </IconButton>
          )}
        </div>
      </div>
      <p className="mb-4 max-w-3xl text-xs leading-6 text-default-500">{b.sectionHelp}</p>
      <DataTable
        caption={b.section}
        columns={[t.provider, t.key, b.balance, b.order, t.rpm, t.proxy, t.status, t.actions]}
        rows={backups.map((route, index) => [
          <span key="vendor" className="font-medium">{route.name}</span>,
          <code key="secret" className="text-xs">
            {route.credential?.masked_key || t.emptyValue}
          </code>,
          <BackupBalanceCell key="balance" balance={balances[route.vendor]} loading={balancesLoading && !balances[route.vendor]} />,
          <span key="order" className="tabular-nums">{index + 1}</span>,
          count(route.credential?.rpm ?? 0),
          state.proxies?.find((p) => p.id === route.credential?.proxy_id)?.name || t.direct,
          <Status key="enabled" enabled={!!route.credential?.enabled && route.endpoint.enabled} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => setBackupDialog({ backup: route })}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={route.credential?.enabled && route.endpoint.enabled ? t.disable : t.enable}
              isLoading={busy === route.endpoint.id}
              onPress={() => void toggleBackup(route)}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        empty={
          <Empty
            title={b.emptyTitle}
            body={b.emptyBody}
            action={
              <Button variant="flat" onPress={() => setBackupDialog({})}>
                {b.add}
              </Button>
            }
          />
        }
      />
      <div className="rp-console-inline-note">
        <LifeBuoy size={19} strokeWidth={1.6} />
        <div>
          <h2>{b.noteTitle}</h2>
          <p>{b.scopeNote} {b.spendNote}</p>
        </div>
      </div>
      {backupDialog && (
        <BackupForm
          backup={backupDialog.backup}
          configured={backups.map((route) => route.vendor)}
          proxies={state.proxies || []}
          onClose={() => setBackupDialog(null)}
          onSave={async (body) => {
            await api("/api/admin/backups", body);
            await refresh();
            void fetchBalances(false).catch(() => undefined);
            addToast({ title: b.savedToast, color: "success" });
          }}
        />
      )}
      {credentialDialog && (
        <CredentialForm
          credential={credentialDialog.credential}
          credentials={credentials}
          endpoints={endpoints}
          proxies={state.proxies || []}
          onClose={() => setCredentialDialog(null)}
          onSave={(body) => save("credentials", body)}
          onAddHost={() => {
            setCredentialDialog(null);
            hostForm();
          }}
        />
      )}
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}{" "}
      {disable && (
        <Confirm
          title={t.disabledConfirmTitle}
          body={`${disable.name}: ${t.disabledConfirmBody}`}
          action={t.disable}
          onClose={() => setDisable(null)}
          onConfirm={disable.run}
        />
      )}
    </>
  );
}
// The latest vendor balance of one backup: the account balance when a
// management key is saved, and an OpenRouter key's own remaining cap.
function BackupBalanceCell({ balance, loading }: { balance?: BackupBalance; loading: boolean }) {
  if (loading) return <Skeleton className="h-4 w-20 rounded-sm" />;
  if (!balance) return <span className="text-default-400">{t.emptyValue}</span>;
  const updated = b.balanceUpdated.replace(
    "{time}",
    new Date(balance.checked_at).toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit" }),
  );
  const keyLimit =
    balance.key_limit_remaining_micros !== undefined
      ? b.keyLimitLeft.replace("{amount}", money(balance.key_limit_remaining_micros))
      : "";
  if (balance.error)
    return <p className="w-56 whitespace-normal text-xs leading-5 text-warning-700 dark:text-warning-400">{balance.error}</p>;
  if (balance.balance_micros === undefined)
    return (
      <div className="w-56 whitespace-normal text-xs leading-5 text-default-500">
        {keyLimit && <p className="text-sm text-foreground tabular-nums">{keyLimit}</p>}
        <p>{b.balanceNeedsKey}</p>
      </div>
    );
  return (
    <div className="tabular-nums">
      <p>{money(balance.balance_micros)}</p>
      <p className="mt-1 text-xs text-default-500">{keyLimit || updated}</p>
    </div>
  );
}
export function Proxies() {
  const { state, refresh } = useConsole();
  const [form, setForm] = useState<FormConfig | null>(null);
  const [disable, setDisable] = useState<Proxy | null>(null);
  const [busy, setBusy] = useState("");
  async function save(body: unknown) {
    await api("/api/admin/proxies", body);
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }
  function open(proxy?: Proxy) {
    setForm({
      title: proxy ? t.editProxy : t.addProxy,
      fields: [
        { key: "name", label: t.name, required: true },
        {
          key: "url",
          label: t.proxyURL,
          type: "password",
          required: !proxy,
          description: proxy ? t.preserveProxy : t.proxyHelp,
        },
        enabledField,
      ],
      initial: {
        name: proxy?.name ?? "",
        url: "",
        enabled: proxy?.enabled ?? true,
      },
      onSubmit: async (values) => {
        if (values.url) {
          try {
            const url = new URL(String(values.url));
            if (
              !["socks5:", "socks5h:"].includes(url.protocol) ||
              !url.hostname ||
              !url.port
            )
              throw new Error();
          } catch {
            throw new Error(t.proxyURLInvalid);
          }
        }
        await save({ ...values, id: proxy?.id });
      },
    });
  }
  return (
    <>
      <PageHeader
        title={t.proxies}
        description={t.proxiesDescription}
        action={
          <Button color="primary" onPress={() => open()}>
            {t.addProxy}
          </Button>
        }
      />
      <DataTable
        caption={t.proxies}
        columns={[t.name, t.connection, t.status, t.actions]}
        rows={(state.proxies ?? []).map((proxy) => [
          proxy.name,
          <code key="url" className="text-xs">
            {proxy.masked_url}
          </code>,
          <Status key="enabled" enabled={proxy.enabled} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => open(proxy)}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={proxy.enabled ? t.disable : t.enable}
              isLoading={busy === proxy.id}
              onPress={() => {
                if (proxy.enabled) setDisable(proxy);
                else {
                  setBusy(proxy.id);
                  void save({
                    id: proxy.id,
                    name: proxy.name,
                    url: "",
                    enabled: true,
                  })
                    .catch((e) =>
                      addToast({ title: errorMessage(e), color: "danger" }),
                    )
                    .finally(() => setBusy(""));
                }
              }}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        empty={
          <Empty
            title={t.noProxies}
            body={t.noProxiesBody}
            action={
              <Button color="primary" onPress={() => open()}>
                {t.addProxy}
              </Button>
            }
          />
        }
      />
      <div className="rp-console-inline-note">
        <ShieldCheck size={19} strokeWidth={1.6} />
        <div>
          <h2>{c.proxySafety}</h2>
          <p>{t.proxyPolicy}</p>
        </div>
      </div>
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}{" "}
      {disable && (
        <Confirm
          title={t.disabledConfirmTitle}
          body={`${disable.name}: ${t.disabledConfirmBody}`}
          action={t.disable}
          onClose={() => setDisable(null)}
          onConfirm={() =>
            save({
              id: disable.id,
              name: disable.name,
              url: "",
              enabled: false,
            })
          }
        />
      )}
    </>
  );
}
const rateFields = [
  "input_rate",
  "output_rate",
  "cached_rate",
  "cache_write_rate",
  "cost_input_rate",
  "cost_output_rate",
  "cost_cached_rate",
  "cost_cache_write_rate",
];
const rateLabels = [
  t.inputRate,
  t.outputRate,
  t.cachedRate,
  t.cacheWriteRate,
  t.costInputRate,
  t.costOutputRate,
  t.costCachedRate,
  t.costCacheWriteRate,
];
const imageRateFields = ["image_input_rate", "image_output_rate", "cost_image_input_rate", "cost_image_output_rate"];
// Model fields only DeepSeek models have, and the form fields behind them.
const deepSeekModelKeys = ["context_window", "output_limit", "input_modalities", "default_thinking"];
const deepSeekFormKeys = ["accepts_images", "default_thinking_disabled", "off_peak_rates", "margin_warning"];
const imageRateLabels = [im.imageInputRate, im.imageOutputRate, im.costImageInputRate, im.costImageOutputRate];
const routesImages = (values: Record<string, unknown>) =>
  isImageUpstream(String(values.provider ?? ""), String(values.upstream_model ?? ""));
// The rates an enabled model needs. Image models publish no text output price.
const requiredRates = (values: Record<string, unknown>) =>
  routesImages(values)
    ? ["input_rate", "cost_input_rate", ...imageRateFields]
    : ["input_rate", "output_rate", "cost_input_rate", "cost_output_rate"];

const longRateLabels = [
  lc.longInputRate,
  lc.longOutputRate,
  lc.longCachedRate,
  lc.longCacheWriteRate,
  lc.costLongInputRate,
  lc.costLongOutputRate,
  lc.costLongCachedRate,
  lc.costLongCacheWriteRate,
];

// The models table keeps one set of columns. An image model shows its text and
// image prices together: input, output, cached input, and no cache writes. A
// text model with a long context or Flex price shows it under each standard
// rate.
function modelRateCells(model: Model) {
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
          <span>{money(rate, true)}</span>
          {long && (
            <small>
              {lc.over.replace("{tokens}", compactTokens(long.above_input_tokens))}: <span>{money(longRates[i], true)}</span>
            </small>
          )}
          {flex && (
            <small>
              {fx.flex}: <span>{money(flexRates[i], true)}</span>
            </small>
          )}
          {offPeak && (
            <small>
              {ds.offPeakPrice}: <span>{money(offPeakRates[i], true)}</span>
              {i === 0 && <ScheduleInfo />}
            </small>
          )}
          {writeAsInput && i === 3 && <small>{ds.cacheWriteEqualsInput}</small>}
        </span>
      ) : (
        <span key={i} className="rp-management-rate">{money(rate, true)}</span>
      ),
    );
  }
  const line = (rate: number, label: string) => (
    <span key={label} className="flex items-baseline gap-1.5">
      <span>{money(rate, true)}</span>
      <small className="text-xs text-default-500">{label}</small>
    </span>
  );
  return [
    <span key="input" className="rp-management-rate flex flex-col gap-0.5">{line(model.input_rate, im.text)}{line(model.image_input_rate ?? 0, im.image)}</span>,
    <span key="output" className="rp-management-rate flex flex-col gap-0.5">{model.output_rate > 0 && line(model.output_rate, im.text)}{line(model.image_output_rate ?? 0, im.image)}</span>,
    <span key="cached" className="rp-management-rate">{money(model.cached_rate, true)}</span>,
    <span key="write" className="rp-management-rate text-default-400">{im.notApplicable}</span>,
  ];
}
export function Models() {
  const { state, refresh } = useConsole();
  const operator = state.surface === "admin" && state.user.operator;
  const [importing, setImporting] = useState(false);
  const [updatingPrices, setUpdatingPrices] = useState(false);
  const [form, setForm] = useState<FormConfig | null>(null);
  const [disable, setDisable] = useState<Model | null>(null);
  const [busy, setBusy] = useState("");
  const [search, setSearch] = useState("");
  const [provider, setProvider] = useState("all");
  const [status, setStatus] = useState("all");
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
                .replace("{input}", money(offPeak.input_rate, true))
                .replace("{output}", money(offPeak.output_rate, true))
                .replace("{cached}", money(offPeak.cached_rate, true))
                .replace("{write}", money(offPeak.cache_write_rate, true))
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
          description: ds.defaultThinkingHelp,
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
  const models = state.models.filter(
    (model) =>
      (provider === "all" || model.provider === provider) &&
      (status === "all" || (status === "enabled" ? model.enabled : !model.enabled)) &&
      `${model.id} ${model.name}`.toLowerCase().includes(search.toLowerCase()),
  );
  const enabledCount = state.models.filter((model) => model.enabled).length;
  const referenceCount = state.models.filter((model) => !!model.pricing_reference).length;
  const missingPriceCount = state.models.filter((model) => !isPriced(model)).length;
  const hasFilters = !!search || provider !== "all" || status !== "all";
  const hasDeepSeek = state.models.some(isDeepSeekModel);
  // The off-peak check's verdict. The reason says why prices are suspended: a
  // verified difference, or a verdict the gateway could not read, which comes
  // without a check time (Go's zero time), so none is shown.
  const offPeakState = operator && hasDeepSeek ? state.deepseek_offpeak : undefined;
  // Holiday data that ends within 30 days, or is missing, leaves later lunar
  // holidays at peak prices.
  const [opened] = useState(() => Date.now());
  const calendarThrough = state.deepseek_calendar_through;
  const calendarNotice =
    operator && hasDeepSeek
      ? !calendarThrough
        ? ds.calendarMissing
        : Date.parse(`${calendarThrough}T23:59:59Z`) - opened < 30 * 86_400_000
          ? ds.calendarWarning.replace("{date}", calendarThrough)
          : ""
      : "";
  return (
    <div className="rp-management-models">
      <PageHeader
        title={t.models}
        description={t.modelsDescription}
        action={
          operator ? (
            <div className="rp-management-actions">
              <Button variant="light" startContent={<Plus size={15} />} onPress={() => open()}>
                {t.addModel}
              </Button>
              <Button variant="bordered" startContent={<RefreshCw size={15} />} isDisabled={!state.models.length} onPress={() => setUpdatingPrices(true)}>{p.update}</Button>
              <Button color="primary" startContent={<ArrowDownToLine size={16} />} onPress={() => setImporting(true)}>
                {t.modelImportTitle}
              </Button>
            </div>
          ) : undefined
        }
      />
      {offPeakState?.suspended && (
        <div className="rp-management-banner" role="status">
          <AlertTriangle size={17} aria-hidden="true" />
          <div>
            <h2>{ds.offPeakSuspended}</h2>
            <p>{ds.offPeakSuspendedBody}</p>
            {offPeakState.reason && <p>{ds.offPeakReason.replace("{reason}", offPeakState.reason)}</p>}
            {knownTime(offPeakState.checked_at) && <p>{ds.offPeakChecked.replace("{time}", date(offPeakState.checked_at))}</p>}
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
      {operator && <div className="rp-management-metrics" role="group" aria-label={p.catalog}>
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
      </div>}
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
          <Status key="enabled" enabled={model.enabled} />,
          ...(operator
            ? [
                <div key="actions" className="flex">
                  <IconButton label={t.edit} onPress={() => open(model)}>
                    <Edit3 size={16} />
                  </IconButton>
                  <IconButton
                    label={model.enabled ? t.disable : t.enable}
                    isLoading={busy === model.id}
                    onPress={() => {
                      if (model.enabled) setDisable(model);
                      else {
                        setBusy(model.id);
                        void save({ ...model, enabled: true })
                          .catch((e) =>
                            addToast({
                              title: errorMessage(e),
                              color: "danger",
                            }),
                          )
                          .finally(() => setBusy(""));
                      }
                    }}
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
              hasFilters ? <Button variant="bordered" onPress={() => { setSearch(""); setProvider("all"); setStatus("all"); }}>{p.resetFilters}</Button> : operator ? (
                <Button color="primary" onPress={() => setImporting(true)}>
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
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}{" "}
      {disable && (
        <Confirm
          title={t.disabledConfirmTitle}
          body={`${disable.name}: ${t.disabledConfirmBody}`}
          action={t.disable}
          onClose={() => setDisable(null)}
          onConfirm={() => save({ ...disable, enabled: false })}
        />
      )}
    </div>
  );
}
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
          <Button type="submit" color="primary" isLoading={busy}>
            {t.save}
          </Button>
        </div>
      </form>
    </>
  );
}

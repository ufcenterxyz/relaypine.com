"use client";
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { Button, Chip, Skeleton, addToast } from "@heroui/react";
import {
  Edit3,
  LifeBuoy,
  Plus,
  Power,
  RefreshCw,
} from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { backupEn as b } from "@/i18n/backup-en";
import { imageEn as im } from "@/i18n/image-en";
import { limitsEn as lm } from "@/i18n/limits-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { ApiError, api, errorMessage } from "@/lib/api";
import { count, dateShort, money, moneyExact, timeShort } from "@/lib/format";
import { compactTokens } from "@/lib/long-context";
import { resourceStatus } from "@/lib/status";
import { backupRoutes, isBackup, type BackupRoute } from "@/lib/backups";
import {
  deepSeekAddresses,
  deepSeekHost,
  hostNameAfterPreset,
  isDeepSeekEndpoint,
  isLegacyDeepSeekHost,
  routable,
} from "@/lib/vendors";
import type { BackupBalance, Credential, Endpoint, ReportedLimit, UpstreamBalance } from "@/lib/types";
import { useConsole } from "../console-provider";
import { BackupForm } from "../backup-form";
import { UpstreamBalanceCell } from "../deepseek";
import { CredentialForm } from "../credential-form";
import {
  Confirm,
  DataTable,
  Empty,
  IconButton,
  PageHeader,
  Status,
} from "../shared";
import {
  ResourceForm,
  enabledField,
  type FormConfig,
  type FormValues,
} from "../resource-form";
import { VendorCell, modelList } from "./models-shared";

const hostProviders = [
  { key: "openai", label: t.openai },
  { key: "anthropic", label: t.anthropic },
  { key: "deepseek", label: ds.hostPreset },
];
// The official address and authentication each provider choice starts with.
const hostPresets: Record<string, { base_url: string; auth_mode: string }> = {
  openai: { base_url: "https://api.openai.com", auth_mode: "bearer" },
  anthropic: { base_url: "https://api.anthropic.com", auth_mode: "x-api-key" },
  deepseek: { base_url: deepSeekAddresses.openai, auth_mode: "bearer" },
};
// Errors whose text the console words itself.
export function hostError(error: unknown) {
  if (error instanceof ApiError && error.code === "deepseek_host_requires_preset") return new Error(ds.hostRequiresPreset);
  if (error instanceof ApiError && error.code === "endpoint_provider_locked") return new Error(ds.providerLocked);
  return error;
}
// A list of limits, "a · b · c", that wraps between its items only.
export function LimitItems({ text }: { text: string }) {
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
export function CredentialLimits({ credential, reported }: { credential: Credential; reported: ReportedLimit[] }) {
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
          <p key={limit.model} className="mt-1 text-xs text-default-500" title={lm.reportedTitle.replace("{date}", dateShort(limit.observed_at))}>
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
      // An Add dialog names the action; an Edit dialog says "Save changes".
      submitLabel: endpoint ? t.save : t.addHost,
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
      // A preset brings its address and authentication, and its default
      // name, if any, replaces only an empty name or a preset's default name.
      onChange: (key, value, values) =>
        key === "provider" && hostPresets[value]
          ? {
              ...values,
              ...hostPresets[value],
              name: hostNameAfterPreset(String(values.name ?? ""), value),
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
          <Status key="enabled" {...resourceStatus(endpoint.enabled)} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => hostForm(endpoint)}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={endpoint.enabled ? t.disable : t.enable}
              busy={busy === endpoint.id}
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
            <IconButton label={ds.balanceRefresh} busy={refreshingUpstream} onPress={() => void refreshUpstreamBalances()}>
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
              {t.spent}: {moneyExact(credential.spent_micros)}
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
          <Status key="enabled" {...resourceStatus(credential.enabled)} />,
          <div key="actions" className="flex">
            <IconButton
              label={t.edit}
              onPress={() => credentialForm(credential)}
            >
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={credential.enabled ? t.disable : t.enable}
              busy={busy === credential.id}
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
            <IconButton label={b.refreshBalances} busy={refreshingBalances} onPress={() => void refreshBalances()}>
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
          <Status key="enabled" {...resourceStatus(!!route.credential?.enabled && route.endpoint.enabled)} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => setBackupDialog({ backup: route })}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={route.credential?.enabled && route.endpoint.enabled ? t.disable : t.enable}
              busy={busy === route.endpoint.id}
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
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}
      {disable && (
        <Confirm
          title={`${t.disabledConfirmTitle}: ${disable.name}`}
          body={t.disabledConfirmBody}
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
export function BackupBalanceCell({ balance, loading }: { balance?: BackupBalance; loading: boolean }) {
  if (loading) return <Skeleton className="h-4 w-20 rounded-sm" />;
  if (!balance) return <span className="text-default-400">{t.emptyValue}</span>;
  const updated = b.balanceUpdated.replace("{time}", timeShort(balance.checked_at));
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

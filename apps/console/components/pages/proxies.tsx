"use client";
import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  Button,
  Input,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Switch,
  addToast,
} from "@heroui/react";
import { Edit3, Eye, EyeOff, Network, Plus, Power, Unlink, Waypoints } from "lucide-react";
import { t, c, px } from "@/i18n";

import { api, errorMessage } from "@/lib/api";
import { count } from "@/lib/format";
import { resourceStatus } from "@/lib/status";
import type { Credential, Proxy } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  BusyButton,
  DataTable,
  Dialog,
  Empty,
  ErrorBox,
  FilterTabs,
  IconButton,
  InfoLine,
  ListPage,
  ListToolbar,
  Metric,
  MetricStrip,
  PageHeader,
  SearchInput,
  Status,
  Truncated,
  useUrlState,
  type Column,
} from "../shared";

// The filters of this page, as they live in the address bar. No other page
// links here with a filter, so ?filter=disabled is reached by typing it.
const FILTERS = { filter: "all", q: "" };

// A function, not a constant: the column headers follow the active locale.
const columns = (): Column[] => [
  { key: "name", label: t.name },
  { key: "connection", label: t.connection, className: "rp-proxies-connection-cell" },
  { key: "usedBy", label: px.usedBy },
  { key: "status", label: t.status },
  { key: "actions", label: t.actions },
];

// The gateway masks the credentials with U+2022 and stores url.String(), which
// percent-encodes them, so the bullets reach the console as %E2%80%A2. Decode
// for display; a malformed escape must never take the table down.
function decodeMaskedURL(value: string) {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

// A SOCKS5 URL is one token: it breaks after the credentials, and inside the
// host as well when the column is still too narrow (styles/pages/proxies.css),
// so a long hostname shrinks the column instead of scrolling the table sideways.
function Connection({ value }: { value: string }) {
  const at = value.lastIndexOf("@");
  return (
    <code className="rp-proxies-connection">
      {at > 0 ? (
        <>
          <span className="rp-proxies-connection-auth">{value.slice(0, at + 1)}</span>
          <wbr />
          {value.slice(at + 1)}
        </>
      ) : (
        value
      )}
    </code>
  );
}

const nameOf = (credential: Credential) =>
  credential.enabled ? credential.name : `${credential.name} (${px.alreadyDisabled})`;

// The credentials that route through a proxy, by proxy id.
function credentialsByProxy(credentials: Credential[]) {
  const map = new Map<string, Credential[]>();
  for (const credential of credentials) {
    if (!credential.proxy_id) continue;
    const list = map.get(credential.proxy_id);
    if (list) list.push(credential);
    else map.set(credential.proxy_id, [credential]);
  }
  return map;
}

// The primary button of a confirmation names the action. The dialog title
// already carries the whole name, so the button caps it and keeps the full
// label in its tooltip.
const ACTION_NAME_MAX = 24;
function actionName(name: string) {
  const trimmed = name.trim();
  return trimmed.length <= ACTION_NAME_MAX
    ? trimmed
    : `${trimmed.slice(0, ACTION_NAME_MAX - 1).trimEnd()}…`;
}

// Only a credential that is enabled can serve traffic, so the impact of
// disabling a proxy is counted in those; the ones already off are named and
// tagged in the list instead of being promised a new outage.
function disableProxyBody(proxy: Proxy, credentials: Credential[]) {
  const assigned = credentials.filter(
    (credential) => credential.proxy_id === proxy.id,
  );
  if (!assigned.length) return px.disableBodyNone;
  const live = assigned.filter((credential) => credential.enabled).length;
  const body =
    live === 0
      ? assigned.length === 1
        ? px.disableBodyAllOffOne
        : px.disableBodyAllOffMany.replace("{count}", count(assigned.length))
      : live === 1
        ? px.disableBodyOne
        : px.disableBodyMany.replace("{count}", count(live));
  // Two names keep the dialog short; the rest is counted.
  const names = assigned.slice(0, 2).map(nameOf);
  const rest = assigned.length - names.length;
  const list =
    rest > 0
      ? `${names.join(", ")} ${px.andMore.replace("{count}", count(rest))}`
      : names.join(", ");
  return `${body} ${px.affectedLabel} ${list}.`;
}

// An empty result says which filter emptied it: the sentence about clearing a
// search is only true when there is a search to clear.
function emptyBody(filter: string, query: string) {
  if (query) return t.resetSearch;
  if (filter === "disabled") return `${px.noDisabledProxies} ${px.clearFiltersBody}`;
  if (filter === "enabled") return `${px.noEnabledProxies} ${px.clearFiltersBody}`;
  return px.clearFiltersBody;
}

function UsedBy({ proxy, credentials }: { proxy: Proxy; credentials: Credential[] }) {
  if (!credentials.length)
    return <span className="rp-proxies-unassigned">{px.notAssigned}</span>;
  const label =
    credentials.length === 1
      ? px.usedByOne
      : px.usedByMany.replace("{count}", count(credentials.length));
  return (
    <Popover placement="bottom" showArrow>
      <PopoverTrigger>
        <Button
          variant="light"
          size="sm"
          className="rp-proxies-usedby"
          aria-label={`${label} · ${proxy.name}`}
        >
          {label}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="rp-proxies-usedby-popover">
        <p className="rp-proxies-usedby-title">{px.usedByTitle}</p>
        <ul className="rp-proxies-usedby-list">
          {credentials.map((credential) => (
            <li key={credential.id}>
              <span>{credential.name}</span>
              {!credential.enabled && (
                <span className="rp-proxies-usedby-tag">{t.disabled}</span>
              )}
            </li>
          ))}
        </ul>
        <p className="rp-proxies-usedby-note">
          {px.usedByNote} <Link href="/app/upstreams?tab=keys">{px.usedByLink}</Link>
        </p>
      </PopoverContent>
    </Popover>
  );
}

// The proxy dialog is its own form: the generic one has no reveal toggle for a
// write-only field.
function ProxyForm({
  proxy,
  onClose,
  onSave,
}: {
  proxy?: Proxy;
  onClose: () => void;
  onSave: (body: unknown) => Promise<void>;
}) {
  const [name, setName] = useState(proxy?.name ?? "");
  const [url, setUrl] = useState("");
  const [enabled, setEnabled] = useState(proxy?.enabled ?? true);
  const [reveal, setReveal] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const errorBlock = useRef<HTMLDivElement>(null);
  const fieldsElement = useRef<HTMLDivElement>(null);
  // A dialog closed while its request is in flight still reports a failure.
  // The flag is set in the effect body as well: StrictMode mounts, unmounts
  // and mounts again in development, and a flag that is only ever cleared
  // would leave every later reply on the toast branch, with the dialog stuck
  // busy and no error in it.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (!Object.keys(errors).length) return;
    const invalid = fieldsElement.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    invalid?.focus({ preventScroll: true });
    invalid?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus({ preventScroll: true });
    errorBlock.current?.scrollIntoView({ block: "nearest", behavior: "instant" });
  }, [error]);

  function validate() {
    const next: Record<string, string> = {};
    if (!name.trim()) next.name = t.required;
    const value = url.trim();
    // An empty URL on edit keeps the stored one.
    if (!value) {
      if (!proxy) next.url = t.required;
    } else {
      try {
        const parsed = new URL(value);
        if (
          !["socks5:", "socks5h:"].includes(parsed.protocol) ||
          !parsed.hostname ||
          !parsed.port
        )
          throw new Error();
      } catch {
        next.url = t.proxyURLInvalid;
      }
    }
    return next;
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const next = validate();
    setErrors(next);
    if (Object.keys(next).length) return;
    setBusy(true);
    setError("");
    try {
      await onSave({ id: proxy?.id, name: name.trim(), url: url.trim(), enabled });
      onClose();
    } catch (e) {
      if (mounted.current) setError(errorMessage(e));
      else addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={proxy ? t.editProxy : t.addProxy}
      eyebrow={
        <span className="rp-management-modal-icon">
          <Network size={18} />
        </span>
      }
      description={proxy ? px.editProxyDescription : px.addProxyDescription}
      size="md"
      className="rp-management-modal max-h-[88dvh]"
      classNames={{
        body: "rp-management-modal-body gap-4",
        footer: "rp-management-modal-footer",
      }}
      onSubmit={submit}
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton type="submit" color="primary" busy={busy}>
            {proxy ? t.save : t.addProxy}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
      {!!Object.keys(errors).length && (
        <p role="alert" className="rp-form-errors">
          {t.formErrors}
        </p>
      )}
      <p className="rp-form-legend">
        <span aria-hidden="true">*</span>
        {t.requiredLegend}
      </p>
      <div className="rp-management-fields rp-proxy-form" ref={fieldsElement}>
        <div className="rp-management-full-field">
          <Input
            variant="bordered"
            autoFocus
            label={t.name}
            isRequired
            isReadOnly={busy}
            value={name}
            onValueChange={setName}
            placeholder={t.namePlaceholder}
            isInvalid={!!errors.name}
            errorMessage={errors.name}
          />
        </div>
        {proxy && (
          <div className="rp-management-full-field">
            <Input
              variant="bordered"
              isReadOnly
              label={px.currentConnection}
              value={decodeMaskedURL(proxy.masked_url)}
              classNames={{
                inputWrapper: "rp-proxy-current",
                input: "rp-proxy-current-input",
              }}
            />
          </div>
        )}
        <div className="rp-management-full-field">
          <Input
            variant="bordered"
            label={t.proxyURL}
            isRequired={!proxy}
            isReadOnly={busy}
            type={reveal ? "text" : "password"}
            autoComplete="new-password"
            value={url}
            onValueChange={setUrl}
            placeholder={px.urlPlaceholder}
            description={
              proxy
                ? `${t.preserveProxy} ${px.proxyDNSNote}`
                : `${t.proxyHelp} ${px.proxyDNSNote}`
            }
            isInvalid={!!errors.url}
            errorMessage={errors.url}
            endContent={
              <button
                type="button"
                className="rp-proxy-reveal"
                aria-label={reveal ? px.hideURL : px.showURL}
                aria-pressed={reveal}
                onClick={() => setReveal((shown) => !shown)}
              >
                {reveal ? <EyeOff size={16} /> : <Eye size={16} />}
              </button>
            }
          />
        </div>
        <div className="rp-management-full-field">
          <Switch isSelected={enabled} onValueChange={setEnabled}>
            {t.enabled}
          </Switch>
          <p className="mt-2 text-xs leading-5 text-default-500">{px.enabledHelp}</p>
        </div>
      </div>
    </Dialog>
  );
}

// The disable confirmation is this page's own, on the shared Dialog: the
// shared Confirm cannot carry the capped action label with its tooltip, and
// its mounted flag is only ever cleared, so in development a failed write
// leaves it busy for ever with the error in a toast (see the report's shared
// change request). Everything else about it is the shared confirmation: the
// title names the proxy, the request keeps running when the dialog is closed,
// and a failure that arrives after it was closed is reported with a toast.
function DisableConfirm({
  proxy,
  credentials,
  onClose,
  onConfirm,
}: {
  proxy: Proxy;
  credentials: Credential[];
  onClose: () => void;
  onConfirm: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const errorBlock = useRef<HTMLDivElement>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus({ preventScroll: true });
    errorBlock.current?.scrollIntoView({ block: "nearest", behavior: "instant" });
  }, [error]);
  const fullAction = px.disableAction.replace("{name}", proxy.name);
  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={px.disableTitle.replace("{name}", proxy.name)}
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
            title={fullAction}
            onPress={async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              try {
                await onConfirm();
                if (mounted.current) onClose();
              } catch (e) {
                if (mounted.current) setError(errorMessage(e));
                else addToast({ title: errorMessage(e), color: "danger" });
              } finally {
                if (mounted.current) setBusy(false);
              }
            }}
          >
            {px.disableAction.replace("{name}", actionName(proxy.name))}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
      <p className="text-sm leading-6 text-default-600">
        {disableProxyBody(proxy, credentials)}
      </p>
    </Dialog>
  );
}

export function Proxies() {
  const { state, refresh } = useConsole();
  const [filters, setFilters] = useUrlState(FILTERS);
  const [form, setForm] = useState<{ proxy?: Proxy } | null>(null);
  const [disable, setDisable] = useState<Proxy | null>(null);
  const [busy, setBusy] = useState("");
  const proxies = state.proxies ?? [];
  const credentials = state.credentials ?? [];
  // A snapshot holds a handful of credentials: the map is cheap to rebuild.
  const assigned = credentialsByProxy(credentials);
  const filter =
    filters.filter === "enabled" || filters.filter === "disabled"
      ? filters.filter
      : "all";
  const query = filters.q.trim().toLowerCase();
  const rows = proxies.filter((proxy) => {
    if (filter === "enabled" && !proxy.enabled) return false;
    if (filter === "disabled" && proxy.enabled) return false;
    if (!query) return true;
    return (
      proxy.name.toLowerCase().includes(query) ||
      decodeMaskedURL(proxy.masked_url).toLowerCase().includes(query)
    );
  });
  // A credential that is already disabled cannot serve traffic, so it does not
  // make its proxy "in use": the tile answers whether anything can be routed.
  const inUse = proxies.filter((proxy) =>
    assigned.get(proxy.id)?.some((credential) => credential.enabled),
  ).length;

  async function save(body: unknown) {
    await api("/api/admin/proxies", body);
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }

  return (
    <ListPage>
      <PageHeader
        title={t.proxiesTitle}
        description={t.proxiesDescription}
        action={
          <Button
            color="primary"
            startContent={<Plus size={16} />}
            onPress={() => setForm({})}
          >
            {t.addProxy}
          </Button>
        }
      />
      <div className="rp-proxies-metrics">
        <MetricStrip>
          <Metric
            label={c.proxyCount}
            value={count(proxies.length)}
            caption={c.resourceCount}
            icon={Network}
          />
          <Metric
            label={px.assignedProxies}
            value={count(inUse)}
            caption={px.assignedCaption}
            icon={Waypoints}
          />
          <Metric
            label={px.unassignedProxies}
            value={count(proxies.length - inUse)}
            caption={px.unassignedCaption}
            icon={Unlink}
          />
        </MetricStrip>
      </div>
      <ListToolbar
        summary={t.showingOf
          .replace("{shown}", count(rows.length))
          .replace("{total}", count(proxies.length))}
      >
        <FilterTabs
          label={px.filterLabel}
          value={filter}
          onChange={(key) => setFilters({ filter: key })}
          options={[
            { key: "all", label: t.all, count: proxies.length },
            {
              key: "enabled",
              label: t.enabled,
              count: proxies.filter((proxy) => proxy.enabled).length,
            },
            {
              key: "disabled",
              label: t.disabled,
              count: proxies.filter((proxy) => !proxy.enabled).length,
            },
          ]}
        />
        <SearchInput
          className="rp-proxies-search"
          value={filters.q}
          onChange={(value) => setFilters({ q: value })}
          label={px.searchLabel}
          placeholder={px.searchPlaceholder}
        />
      </ListToolbar>
      <div className="rp-proxies-policy">
        <InfoLine>{px.policyNote}</InfoLine>
      </div>
      <DataTable
        caption={t.proxies}
        columns={columns()}
        resetKey={`${filter} ${query}`}
        rowKeys={rows.map((proxy) => proxy.id)}
        rows={rows.map((proxy) => [
          <Truncated key="name" text={proxy.name} className="rp-proxies-name" />,
          <Connection key="url" value={decodeMaskedURL(proxy.masked_url)} />,
          <UsedBy
            key="usedBy"
            proxy={proxy}
            credentials={assigned.get(proxy.id) ?? []}
          />,
          <Status key="status" {...resourceStatus(proxy.enabled)} />,
          <div key="actions" className="rp-proxies-actions">
            <IconButton
              label={`${t.edit} ${proxy.name}`}
              onPress={() => setForm({ proxy })}
            >
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={`${proxy.enabled ? t.disable : t.enable} ${proxy.name}`}
              busy={busy === proxy.id}
              onPress={() => {
                if (proxy.enabled) {
                  setDisable(proxy);
                  return;
                }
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
                  .finally(() =>
                    setBusy((current) => (current === proxy.id ? "" : current)),
                  );
              }}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        mobileCard={(row) => (
          <div className="rp-proxies-card">
            <div className="rp-proxies-card-head">
              {row[0]}
              {row[3]}
            </div>
            <div className="rp-proxies-card-connection">{row[1]}</div>
            <div className="rp-proxies-card-foot">
              {row[2]}
              {row[4]}
            </div>
          </div>
        )}
        empty={
          proxies.length ? (
            <Empty
              title={t.noResults}
              body={emptyBody(filter, query)}
              action={
                <Button
                  variant="bordered"
                  onPress={() => setFilters({ filter: "all", q: "" })}
                >
                  {px.clearFilters}
                </Button>
              }
            />
          ) : (
            <Empty
              title={t.noProxies}
              body={t.noProxiesBody}
              action={
                <div className="rp-proxies-empty-actions">
                  <Button
                    color="primary"
                    startContent={<Plus size={16} />}
                    onPress={() => setForm({})}
                  >
                    {t.addProxy}
                  </Button>
                  <Link className="rp-proxies-empty-link" href="/app/upstreams?tab=keys">
                    {px.assignInUpstreams}
                  </Link>
                </div>
              }
            />
          )
        }
      />
      {form && (
        <ProxyForm
          proxy={form.proxy}
          onClose={() => setForm(null)}
          onSave={save}
        />
      )}
      {disable && (
        <DisableConfirm
          proxy={disable}
          credentials={credentials}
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
    </ListPage>
  );
}

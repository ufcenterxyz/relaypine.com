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
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { proxiesEn as p } from "@/i18n/areas/proxies-en";
import { api, errorMessage } from "@/lib/api";
import { count } from "@/lib/format";
import { resourceStatus } from "@/lib/status";
import type { Credential, Proxy } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  BusyButton,
  Confirm,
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

// The filters of this page, as they live in the address bar: the admin
// Overview links to /app/proxies?filter=disabled.
const FILTERS = { filter: "all", q: "" };

const COLUMNS: Column[] = [
  { key: "name", label: t.name },
  { key: "connection", label: t.connection, className: "rp-proxies-connection-cell" },
  { key: "usedBy", label: p.usedBy },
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

// A SOCKS5 URL is one token. It may break after the credentials, nowhere else,
// so a narrow table wraps there instead of scrolling sideways.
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
  credential.enabled ? credential.name : `${credential.name} (${p.alreadyDisabled})`;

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

// The warning the credential dialog shows when a disabled proxy is assigned.
// Upstreams imports this; the integration is listed in the report.
export function disabledProxyWarning(proxy: Proxy | undefined) {
  if (!proxy || proxy.enabled) return undefined;
  return p.disabledProxyWarning.replace("{name}", proxy.name);
}

// The option label of a proxy in the credential dialog's picker.
export function proxyOptionLabel(proxy: Proxy) {
  return proxy.enabled
    ? proxy.name
    : p.disabledProxyOption.replace("{name}", proxy.name);
}

function disableProxyBody(proxy: Proxy, credentials: Credential[]) {
  const assigned = credentials.filter(
    (credential) => credential.proxy_id === proxy.id,
  );
  if (!assigned.length) return p.disableBodyNone;
  const body =
    assigned.length === 1
      ? p.disableBodyOne
      : p.disableBodyMany.replace("{count}", count(assigned.length));
  // Two names keep the dialog short; the rest is counted.
  const names = assigned.slice(0, 2).map(nameOf);
  const rest = assigned.length - names.length;
  const list =
    rest > 0
      ? `${names.join(", ")} ${p.andMore.replace("{count}", count(rest))}`
      : names.join(", ");
  return `${body} ${p.affectedLabel} ${list}.`;
}

function UsedBy({ proxy, credentials }: { proxy: Proxy; credentials: Credential[] }) {
  if (!credentials.length)
    return <span className="rp-proxies-unassigned">{p.notAssigned}</span>;
  const label =
    credentials.length === 1
      ? p.usedByOne
      : p.usedByMany.replace("{count}", count(credentials.length));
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
        <p className="rp-proxies-usedby-title">{p.usedByTitle}</p>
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
          {p.usedByNote} <Link href="/app/upstreams">{p.usedByLink}</Link>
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
  const mounted = useRef(true);
  useEffect(
    () => () => {
      mounted.current = false;
    },
    [],
  );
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
      description={proxy ? p.editProxyDescription : p.addProxyDescription}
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
              label={p.currentConnection}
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
            placeholder="socks5://user:password@host:1080"
            description={
              proxy
                ? `${t.preserveProxy} ${p.proxyDNSNote}`
                : `${t.proxyHelp} ${p.proxyDNSNote}`
            }
            isInvalid={!!errors.url}
            errorMessage={errors.url}
            endContent={
              <button
                type="button"
                className="rp-proxy-reveal"
                aria-label={reveal ? p.hideURL : p.showURL}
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
          <p className="mt-2 text-xs leading-5 text-default-500">{p.enabledHelp}</p>
        </div>
      </div>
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
  const inUse = proxies.filter((proxy) => assigned.has(proxy.id)).length;

  async function save(body: unknown) {
    await api("/api/admin/proxies", body);
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }

  return (
    <ListPage>
      <PageHeader
        title={t.proxies}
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
            label={p.assignedProxies}
            value={count(inUse)}
            caption={p.assignedCaption}
            icon={Waypoints}
          />
          <Metric
            label={p.unassignedProxies}
            value={count(proxies.length - inUse)}
            caption={p.unassignedCaption}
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
          label={p.filterLabel}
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
          label={p.searchLabel}
          placeholder={p.searchPlaceholder}
        />
      </ListToolbar>
      <div className="rp-proxies-policy">
        <InfoLine>{p.policyNote}</InfoLine>
      </div>
      <DataTable
        caption={t.proxies}
        columns={COLUMNS}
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
              body={t.resetSearch}
              action={
                <Button
                  variant="bordered"
                  onPress={() => setFilters({ filter: "all", q: "" })}
                >
                  {p.clearFilters}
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
                  <Link className="rp-proxies-empty-link" href="/app/upstreams">
                    {p.assignInUpstreams}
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
        <Confirm
          title={p.disableTitle.replace("{name}", disable.name)}
          body={disableProxyBody(disable, credentials)}
          action={p.disableAction.replace("{name}", disable.name)}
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

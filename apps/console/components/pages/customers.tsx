"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { Button, Input, addToast } from "@heroui/react";
import { Check, Copy, Wallet } from "lucide-react";
import { en as t } from "@/i18n/en";
import { customersEn as p } from "@/i18n/areas/customers-en";
import { api, dollars, errorMessage } from "@/lib/api";
import { count, money, moneyExact } from "@/lib/format";
import { tenantStatus } from "@/lib/status";
import type { RequestLog, Tenant } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  BusyButton,
  DataTable,
  DateText,
  Dialog,
  Empty,
  ErrorBox,
  FilterTabs,
  InfoLine,
  ListPage,
  ListToolbar,
  PageHeader,
  SearchInput,
  Status,
  Truncated,
  useUrlState,
  type Column,
} from "../shared";

// The filter that lives in the address bar. Its values name what they filter.
// Nothing links here, and the admin Overview's row for "no balance in the
// loaded history" cannot use it: a balance is not in the snapshot (plan
// section 8, item 2).
const urlDefaults = { filter: "all" };
// The snapshot returns at most this many workspaces.
const workspaceCap = 500;

// What the loaded requests say about one workspace.
interface Activity {
  requests: number;
  spend: number;
  last: string;
}
type Sort = { key: string; direction: "asc" | "desc" };

function activityOf(requests: RequestLog[]) {
  const map = new Map<string, Activity>();
  for (const request of requests) {
    const entry = map.get(request.tenant_id) ?? { requests: 0, spend: 0, last: "" };
    entry.requests += 1;
    entry.spend += request.charge_micros || 0;
    if (!entry.last || Date.parse(request.created_at) > Date.parse(entry.last))
      entry.last = request.created_at;
    map.set(request.tenant_id, entry);
  }
  return map;
}

function sortRows(rows: Tenant[], sort: Sort | undefined, activity: Map<string, Activity>) {
  if (!sort) return rows;
  const direction = sort.direction === "asc" ? 1 : -1;
  const value = (customer: Tenant): string | number => {
    const entry = activity.get(customer.id);
    switch (sort.key) {
      case "name":
        return customer.name.toLowerCase();
      case "requests":
        return entry?.requests ?? 0;
      case "spend":
        return entry?.spend ?? 0;
      default:
        return entry?.last ? Date.parse(entry.last) : 0;
    }
  };
  return [...rows].sort((left, right) => {
    const a = value(left);
    const b = value(right);
    if (typeof a === "string" && typeof b === "string")
      return direction * a.localeCompare(b);
    return direction * (Number(a) - Number(b));
  });
}

// The amount is typed as text, so neither the browser's number spinner nor
// its scroll wheel can change it. Digits, thousands separators and at most
// two decimals are accepted; everything else is refused here.
function parseAmount(raw: string): number | null {
  const text = raw.trim();
  if (!/^\d{1,3}(,\d{3})*(\.\d{1,2})?$|^\d+(\.\d{1,2})?$/.test(text)) return null;
  return Number(text.replace(/,/g, ""));
}

export function Customers() {
  const { state, refresh, refreshing } = useConsole();
  const [url, setUrl] = useUrlState(urlDefaults);
  const [search, setSearch] = useState("");
  const [sort, setSort] = useState<Sort>();
  const [credit, setCredit] = useState<{ customer: Tenant; idempotency: string } | null>(null);
  // One idempotency key per workspace until its credit succeeds, so a retry
  // after a lost reply cannot credit the same workspace twice.
  const keys = useRef<Record<string, string>>({});

  const customers = useMemo(() => state.customers ?? [], [state.customers]);
  const activity = useMemo(() => activityOf(state.requests), [state.requests]);
  const filter =
    url.filter === "with-requests" || url.filter === "no-requests"
      ? url.filter
      : "all";
  const query = search.trim().toLowerCase();
  // The search comes first, so a tab's count is the number of rows that tab
  // would show: a count never promises rows a search has already removed.
  const searched = useMemo(
    () =>
      customers.filter(
        (customer) =>
          !query ||
          `${customer.name} ${customer.email || ""} ${customer.id}`
            .toLowerCase()
            .includes(query),
      ),
    [customers, query],
  );
  const rows = useMemo(
    () =>
      searched.filter((customer) => {
        const hasRequests = activity.has(customer.id);
        if (filter === "with-requests" && !hasRequests) return false;
        if (filter === "no-requests" && hasRequests) return false;
        return true;
      }),
    [searched, activity, filter],
  );
  const sorted = useMemo(() => sortRows(rows, sort, activity), [rows, sort, activity]);
  const withRequests = searched.filter((customer) => activity.has(customer.id)).length;
  const atCap = customers.length >= workspaceCap;
  const filtered = !!query || filter !== "all";

  const openCredit = (customer: Tenant) => {
    keys.current[customer.id] ??= crypto.randomUUID();
    setCredit({ customer, idempotency: keys.current[customer.id] });
  };
  const clearFilters = () => {
    setSearch("");
    setUrl({ filter: "all" });
  };
  const onSort = (key: string) =>
    setSort((current) =>
      current?.key === key
        ? { key, direction: current.direction === "asc" ? "desc" : "asc" }
        : { key, direction: key === "name" ? "asc" : "desc" },
    );

  // The three activity columns say what their figures are made of in the
  // footer line, which every reader reaches. A tooltip on the header would be
  // pointer-only while the header is a sort button. (Shared change request:
  // Column.hint, so the shared InfoTip can sit beside a sortable label.)
  const columns: Column[] = [
    { key: "name", label: t.name, sortKey: "name", className: "rp-customers-cell" },
    { key: "status", label: t.status, className: "rp-customers-cell" },
    {
      key: "requests",
      label: t.requests,
      align: "right",
      sortKey: "requests",
      className: "rp-customers-cell",
    },
    {
      key: "spend",
      label: p.spend,
      align: "right",
      sortKey: "spend",
      className: "rp-customers-cell",
    },
    {
      key: "last",
      label: p.lastActivity,
      sortKey: "last",
      className: "rp-customers-cell",
    },
    {
      key: "actions",
      label: t.actions,
      className: "rp-customers-cell rp-customers-actions",
    },
  ];

  const creditButton = (customer: Tenant) => (
    <Button
      key="credit"
      variant="light"
      color="primary"
      size="sm"
      className="rp-customers-credit"
      aria-label={`${t.credit}: ${customer.name}`}
      onPress={() => openCredit(customer)}
    >
      {t.credit}
    </Button>
  );

  // The request count opens that workspace's requests in Usage. A workspace
  // with none in the loaded history has nothing to show there.
  const requestsCell = (customer: Tenant) => {
    const requests = activity.get(customer.id)?.requests ?? 0;
    return requests > 0 ? (
      <Link
        key="requests"
        href={`/app/usage?workspace=${encodeURIComponent(customer.id)}`}
        className="rp-customers-requests-link"
        aria-label={`${t.requests}: ${customer.name}`}
      >
        {count(requests)}
      </Link>
    ) : (
      <span key="requests">{count(requests)}</span>
    );
  };

  const cells = (customer: Tenant) => {
    const entry = activity.get(customer.id);
    const spend = entry?.spend ?? 0;
    return [
      <div className="rp-customers-identity" key="name">
        <Truncated text={customer.name} className="rp-customers-name" />
        <Truncated
          text={customer.email || t.emptyValue}
          className="rp-customers-email"
        />
      </div>,
      <Status key="status" {...tenantStatus(customer.status)} />,
      requestsCell(customer),
      // The exact amount matters only when cents were rounded away.
      <span key="spend" title={spend % 10000 ? moneyExact(spend) : undefined}>
        {money(spend)}
      </span>,
      entry?.last ? (
        <DateText key="last" value={entry.last} />
      ) : (
        <span key="last">{t.never}</span>
      ),
      creditButton(customer),
    ];
  };

  return (
    <ListPage>
      <PageHeader title={t.customers} description={t.customersDescription} />
      <ListToolbar
        summary={
          <span className="rp-customers-summary">
            {t.showingOf
              .replace("{shown}", count(sorted.length))
              .replace("{total}", count(customers.length))}
            {atCap && <span>{p.capNote}</span>}
          </span>
        }
      >
        <FilterTabs
          label={p.filterLabel}
          value={filter}
          onChange={(key) => setUrl({ filter: key })}
          options={[
            { key: "all", label: t.all, count: searched.length },
            { key: "with-requests", label: p.withRequests, count: withRequests },
            {
              key: "no-requests",
              label: p.withoutRequests,
              count: searched.length - withRequests,
            },
          ]}
        />
        <SearchInput
          value={search}
          onChange={setSearch}
          label={p.searchLabel}
          placeholder={p.searchPlaceholder}
          className="rp-customers-search"
        />
      </ListToolbar>
      <DataTable
        caption={t.customers}
        dense
        pageSize={25}
        resetKey={`${filter}|${query}|${sort?.key ?? ""}|${sort?.direction ?? ""}`}
        sort={sort}
        onSortChange={onSort}
        columns={columns}
        rows={sorted.map(cells)}
        rowKeys={sorted.map((customer) => customer.id)}
        // Below 720px a row is a card: the workspace with its ID, the two
        // figures that matter most, the status and the row action.
        mobileCard={(_row, index) => {
          const customer = sorted[index];
          const entry = activity.get(customer.id);
          return (
            <>
              <div className="rp-customers-identity">
                <Truncated text={customer.name} className="rp-customers-name" />
                <Truncated
                  text={customer.email || t.emptyValue}
                  className="rp-customers-email"
                />
              </div>
              <code className="rp-customers-card-id">{customer.id}</code>
              <dl className="rp-customers-card-figures">
                <div>
                  <dt>{t.requests}</dt>
                  <dd>{count(entry?.requests ?? 0)}</dd>
                </div>
                <div>
                  <dt>{p.spend}</dt>
                  <dd>{money(entry?.spend ?? 0)}</dd>
                </div>
              </dl>
              <div className="rp-customers-card-foot">
                <Status {...tenantStatus(customer.status)} />
                {creditButton(customer)}
              </div>
            </>
          );
        }}
        empty={
          <Empty
            title={filtered ? t.noResults : t.noCustomers}
            body={
              filtered
                ? query && atCap
                  ? p.noResultsLoaded
                  : filter !== "all" && !query
                    ? p.noFilterMatch
                    : p.noFilteredMatch
                : p.noCustomersBody
            }
            action={
              filtered ? (
                <Button variant="bordered" onPress={clearFilters}>
                  {p.clearFilters}
                </Button>
              ) : (
                // Nothing in the console creates a workspace, so the one
                // action re-reads the snapshot.
                <BusyButton
                  color="primary"
                  busy={refreshing}
                  onPress={() => {
                    void refresh();
                  }}
                >
                  {t.refresh}
                </BusyButton>
              )
            }
          />
        }
        footer={<InfoLine>{p.activityScope}</InfoLine>}
      />
      {credit && (
        <CreditDialog
          customer={credit.customer}
          idempotency={credit.idempotency}
          onDone={() => {
            delete keys.current[credit.customer.id];
          }}
          onClose={() => setCredit(null)}
        />
      )}
    </ListPage>
  );
}

// The shared CopyButton wraps its button in a Tooltip, and an open tooltip
// takes Escape for itself before the dialog can see it: Escape could not close
// the credit dialog while focus was on this control. This one has no tooltip.
// (Shared change request: Dialog closes on Escape from any control inside it.)
function CopyId({ value }: { value: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <Button
      aria-label={t.copy}
      isIconOnly
      variant="light"
      size="sm"
      className="min-h-11 min-w-11"
      onPress={async () => {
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
      {copied ? (
        <Check size={16} aria-hidden="true" />
      ) : (
        <Copy size={16} aria-hidden="true" />
      )}
    </Button>
  );
}

// The credit dialog: the workspace it credits in the header, an amount the
// gateway's own rules are checked against before the request is sent, and a
// reason with a counter. It is a form of its own because no generic form has a
// text amount without a spinner or a live counter.
function CreditDialog({
  customer,
  idempotency,
  onDone,
  onClose,
}: {
  customer: Tenant;
  idempotency: string;
  onDone: () => void;
  onClose: () => void;
}) {
  const { refresh } = useConsole();
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const [errors, setErrors] = useState<{ amount?: string; reason?: string }>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const errorBlock = useRef<HTMLDivElement>(null);
  const fields = useRef<HTMLDivElement>(null);
  // A dialog closed while its request is in flight still reports the result.
  // The flag is set on every mount: React's strict mode mounts an effect twice
  // in development, and a flag only cleared on unmount would stay false.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // A failed submit moves focus to the first field that is wrong.
  useEffect(() => {
    if (!errors.amount && !errors.reason) return;
    const invalid = fields.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    invalid?.focus({ preventScroll: true });
    invalid?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);
  // A failed request moves focus to the error box, and keeps what was typed.
  useEffect(() => {
    if (error) errorBlock.current?.focus();
  }, [error]);

  const parsed = parseAmount(amount);
  const micros = parsed === null ? 0 : dollars(parsed);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const next: { amount?: string; reason?: string } = {};
    if (!amount.trim()) next.amount = t.required;
    else if (parsed === null) next.amount = p.amountDecimals;
    else if (micros < 10000) next.amount = p.amountMin;
    else if (micros > 1000000000) next.amount = p.amountMax;
    const trimmed = reason.trim();
    if (!trimmed) next.reason = t.required;
    else if (trimmed.length < 5) next.reason = p.reasonShort;
    else if (reason.length > 300) next.reason = p.reasonLong;
    setErrors(next);
    if (next.amount || next.reason) return;
    setBusy(true);
    setError("");
    try {
      await api("/api/admin/credits", {
        tenant_id: customer.id,
        amount_micros: micros,
        reason: trimmed,
        idempotency_key: idempotency,
      });
      onDone();
      await refresh();
      addToast({
        title: p.creditDone
          .replace("{amount}", money(micros))
          .replace("{workspace}", customer.name),
        color: "success",
      });
      onClose();
    } catch (e) {
      if (mounted.current) {
        setError(errorMessage(e));
        setBusy(false);
      } else {
        addToast({ title: errorMessage(e), color: "danger" });
      }
    }
  }

  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={t.credit}
      eyebrow={
        <>
          <span className="rp-customers-dialog-icon">
            <Wallet size={15} aria-hidden="true" />
          </span>
          {p.creditEyebrow}
        </>
      }
      headerExtra={
        <div className="rp-customers-dialog-identity">
          <p className="rp-customers-dialog-name">{customer.name}</p>
          {customer.email && (
            <p className="rp-customers-dialog-email">{customer.email}</p>
          )}
          <div className="rp-customers-dialog-id">
            <code>{customer.id}</code>
            <CopyId value={customer.id} />
          </div>
        </div>
      }
      description={t.creditDescription}
      size="md"
      className="rp-management-modal"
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
            {micros > 0
              ? p.creditSubmit.replace("{amount}", money(micros))
              : t.credit}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
      <p className="rp-form-legend">
        <span aria-hidden="true">*</span>
        {t.requiredLegend}
      </p>
      <div className="rp-customers-dialog-fields" ref={fields}>
        <Input
          variant="bordered"
          autoFocus
          label={t.creditAmount}
          isRequired
          type="text"
          inputMode="decimal"
          autoComplete="off"
          value={amount}
          onValueChange={setAmount}
          description={p.amountHelp}
          isInvalid={!!errors.amount}
          errorMessage={errors.amount}
        />
        <Input
          variant="bordered"
          label={t.creditReason}
          isRequired
          maxLength={300}
          autoComplete="off"
          placeholder={t.creditReasonPlaceholder}
          value={reason}
          onValueChange={setReason}
          description={p.reasonHelp.replace("{count}", String(reason.length))}
          isInvalid={!!errors.reason}
          errorMessage={errors.reason}
        />
      </div>
    </Dialog>
  );
}

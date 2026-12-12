"use client";
import Link from "next/link";
import { Button, Tooltip } from "@heroui/react";
import { AlertTriangle, Download } from "lucide-react";
import { bl, t } from "@/i18n";

import { count, money, moneyExact } from "@/lib/format";
import type { LedgerEntry } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  type Column,
  DataTable,
  DateText,
  Empty,
  FilterTabs,
  InfoTip,
  ListPage,
  ListToolbar,
  Metric,
  MetricStrip,
  PageHeader,
  PagerFooter,
  SearchInput,
  Status,
  Truncated,
  usePager,
  useUrlState,
} from "../shared";

// The snapshot carries the newest entries of the ledger and nothing older.
const LEDGER_CAP = 100;
const PAGE_SIZE = 20;

const ledgerFilters = { kind: "all", q: "" };
const filterKinds = ["all", "charge", "credit"] as const;
type FilterKind = (typeof filterKinds)[number];
const isFilterKind = (value: string): value is FilterKind =>
  (filterKinds as readonly string[]).includes(value);

// A credit is stored as "Operator <user id>: <reason>". The id is the audit
// trail; what follows it is the sentence the operator typed.
const operatorPrefix = /^Operator (usr_[0-9a-z]+): /;

function readReason(reason: string) {
  const match = operatorPrefix.exec(reason);
  return match
    ? { text: reason.slice(match[0].length), operator: match[1] }
    : { text: reason, operator: "" };
}

const shortId = (id: string) =>
  id.length > 16 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id;

// The gateway writes two kinds. A kind it adds later is an adjustment, never
// a raw value on the screen.
// A reference is long and shares its head with every other one, so the head
// and the tail are kept and two references can be told apart.
function shortReference(value: string) {
  return value.length > 24 ? `${value.slice(0, 14)}…${value.slice(-6)}` : value;
}

function entryKind(entry: LedgerEntry): "charge" | "credit" | "adjustment" {
  if (entry.kind === "charge" || entry.kind === "credit") return entry.kind;
  return "adjustment";
}

function kindLabel(entry: LedgerEntry) {
  const kind = entryKind(entry);
  if (kind === "charge")
    return entry.amount_micros === 0 ? bl.noCharge : t.charge;
  return kind === "credit" ? bl.credit : bl.adjustment;
}

// One precision per strip: a tile prints cents, so the three figures of the
// balance can be read against each other. A tile whose exact amount is finer
// than cents carries that amount in its tooltip.
function StripValue({
  micros,
  className,
}: {
  micros: number;
  className?: string;
}) {
  const shown = money(Math.round(micros / 10_000) * 10_000);
  const exact = moneyExact(micros);
  return (
    <span className={className} title={shown === exact ? undefined : exact}>
      {shown}
    </span>
  );
}

const csvField = (value: string) =>
  /[",\r\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;

function downloadCsv(name: string, rows: string[][]) {
  const csv = rows.map((row) => row.map(csvField).join(",")).join("\r\n");
  // The byte order mark is what tells a spreadsheet the file is UTF-8.
  const url = URL.createObjectURL(
    new Blob(["\uFEFF" + csv + "\r\n"], { type: "text/csv;charset=utf-8" }),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function Billing() {
  const { state } = useConsole();
  const isAdmin = state.surface === "admin";
  const available = state.wallet.balance_micros - state.wallet.held_micros;
  const loaded = state.ledger;
  const capped = loaded.length >= LEDGER_CAP;

  const [filters, setFilters] = useUrlState(ledgerFilters);
  const kind: FilterKind = isFilterKind(filters.kind) ? filters.kind : "all";
  const query = filters.q.trim().toLowerCase();

  const counts = { all: loaded.length, charge: 0, credit: 0 };
  for (const entry of loaded) {
    if (entry.kind === "charge") counts.charge += 1;
    else if (entry.kind === "credit") counts.credit += 1;
  }
  // A per-tab count is a total only while the whole ledger is loaded. At the
  // cap it would read "Credits 0" for a workspace whose balance came from
  // credits older than the window, so the tabs then carry no count at all.
  const tabCount = (value: number) => (capped ? undefined : value);
  const matching = loaded.filter(
    (entry) =>
      (kind === "all" || entry.kind === kind) &&
      (!query ||
        `${entry.reference} ${entry.reason}`.toLowerCase().includes(query)),
  );
  const resetKey = `${kind}|${query}`;
  const pager = usePager(matching, PAGE_SIZE, resetKey);

  const columns: Column[] = [
    {
      key: "date",
      label: t.date,
      width: "var(--rp-billing-date)",
      className: "rp-billing-date",
    },
    { key: "type", label: t.entryType, width: "var(--rp-billing-type)" },
    {
      key: "reference",
      label: t.reference,
      width: "var(--rp-billing-reference)",
    },
    { key: "reason", label: t.reason },
    {
      key: "amount",
      label: t.amount,
      align: "right",
      width: "var(--rp-billing-amount)",
    },
  ];

  // The request a charge settled, from its "request:<id>" reference.
  const requestId = (entry: LedgerEntry) =>
    entry.kind === "charge" && entry.reference.startsWith("request:")
      ? entry.reference.slice("request:".length)
      : null;

  const rows = pager.items.map((entry) => {
    const type = entryKind(entry);
    const reason = readReason(entry.reason);
    return [
      <DateText key="date" value={entry.created_at} />,
      <Status
        key="type"
        tone={type === "credit" ? "positive" : "neutral"}
        label={kindLabel(entry)}
      />,
      // A charge names the request it settled and opens it in Usage.
      requestId(entry) ? (
        <Link
          key="reference"
          href={`/app/usage?request=${encodeURIComponent(requestId(entry) ?? "")}`}
          className="rp-billing-reference rp-billing-reference-link"
          title={entry.reference}
        >
          {shortReference(requestId(entry) ?? entry.reference)}
        </Link>
      ) : (
        <Truncated
          key="reference"
          text={entry.reference || t.emptyValue}
          className="rp-billing-reference"
        />
      ),
      // The cell holds the reason on up to two lines and, for a credit, the
      // operator under it; the whole stored reason is the cell's tooltip.
      <span
        key="reason"
        className="rp-billing-reason"
        title={entry.reason || undefined}
      >
        <span className="rp-billing-reason-text">
          {reason.text || t.emptyValue}
        </span>
        {reason.operator && (
          <span className="rp-billing-reason-by">
            {bl.creditedBy.replace("{operator}", shortId(reason.operator))}
          </span>
        )}
      </span>,
      <span
        key="amount"
        className={`rp-billing-amount${
          type === "credit"
            ? " is-credit"
            : entry.amount_micros === 0
              ? " is-zero"
              : ""
        }`}
      >
        {type === "credit"
          ? `+${money(entry.amount_micros)}`
          : money(entry.amount_micros)}
      </span>,
    ];
  });

  const scope = capped
    ? bl.ledgerScopeCapped.replace("{count}", count(LEDGER_CAP))
    : loaded.length === 1
      ? bl.ledgerScopeOne
      : bl.ledgerScopeAll.replace("{count}", count(loaded.length));

  const exportHelp = capped
    ? bl.exportCsvHelpCapped
        .replace("{shown}", count(matching.length))
        .replace("{loaded}", count(loaded.length))
    : bl.exportCsvHelp.replace("{shown}", count(matching.length));

  // The export covers what the page holds, and its name says so. The type
  // column carries the kind, not the chip's label: a label changes with the
  // language of the screen and "No charge" hides a settled charge.
  function exportCsv() {
    if (!matching.length) return;
    const day = (iso: string) => new Date(iso).toISOString().slice(0, 10);
    const from = day(matching[matching.length - 1].created_at);
    const to = day(matching[0].created_at);
    const range = from === to ? from : `${from}_to_${to}`;
    const scopeName = capped
      ? `${matching.length}-of-${LEDGER_CAP}-most-recent`
      : `${matching.length}-of-${loaded.length}`;
    downloadCsv(`relaypine-ledger-${range}-${scopeName}.csv`, [
      ["date", "type", "amount_usd", "reference", "reason"],
      ...matching.map((entry) => [
        entry.created_at,
        entryKind(entry),
        (entry.amount_micros / 1e6).toFixed(6),
        entry.reference,
        entry.reason,
      ]),
    ]);
  }

  const [zeroBefore, zeroAfter = ""] = bl.zeroBalanceAdmin.split("{workspaces}");

  return (
    <ListPage>
      <div className="rp-billing-page">
        <PageHeader title={t.billingTitle} description={t.billingDescription} />
        <div className="rp-billing-balance">
          <MetricStrip>
            <Metric
              label={bl.available}
              value={
                <StripValue
                  micros={available}
                  className={`rp-billing-value${
                    available <= 0 ? " is-empty" : ""
                  }`}
                />
              }
              caption={
                <>
                  {bl.availableCaption}
                  <InfoTip label={bl.balanceHelpLabel} title={bl.balanceHelpTitle}>
                    <p>{t.walletBalanceHelp}</p>
                    <p>{t.billingHold}</p>
                    <p>{bl.balanceHelpLedger}</p>
                    <p>{isAdmin ? bl.fundingAdmin : bl.fundingCustomer}</p>
                  </InfoTip>
                </>
              }
            />
            <Metric
              label={t.held}
              value={<StripValue micros={state.wallet.held_micros} />}
              caption={bl.reservedCaption}
            />
            <Metric
              label={bl.total}
              value={<StripValue micros={state.wallet.balance_micros} />}
              caption={bl.totalCaption}
            />
          </MetricStrip>
        </div>
        {available <= 0 && (
          <div className="rp-billing-zero">
            <AlertTriangle size={16} strokeWidth={1.7} aria-hidden="true" />
            <p>
              {isAdmin ? (
                <>
                  {zeroBefore}
                  <Link href="/app/customers">{t.customers}</Link>
                  {zeroAfter}
                </>
              ) : (
                bl.zeroBalance
              )}
            </p>
          </div>
        )}
        {loaded.length > 0 && (
          <ListToolbar
            summary={t.showingOf
              .replace("{shown}", count(matching.length))
              .replace("{total}", count(loaded.length))}
          >
            <FilterTabs
              label={bl.entryType}
              value={kind}
              onChange={(next) => setFilters({ kind: next })}
              options={[
                { key: "all", label: t.all, count: tabCount(counts.all) },
                { key: "charge", label: bl.charges, count: tabCount(counts.charge) },
                { key: "credit", label: bl.credits, count: tabCount(counts.credit) },
              ]}
            />
            <SearchInput
              value={filters.q}
              onChange={(q) => setFilters({ q })}
              label={bl.searchLedger}
              className="rp-billing-search"
            />
            {matching.length > 0 && (
              <Tooltip content={exportHelp}>
                <Button
                  variant="bordered"
                  className="rp-billing-export"
                  startContent={<Download size={15} strokeWidth={1.7} />}
                  onPress={exportCsv}
                >
                  {bl.exportCsv}
                </Button>
              </Tooltip>
            )}
          </ListToolbar>
        )}
      </div>
      <DataTable
        caption={bl.ledger}
        dense
        // The ledger pages outside the table, so the page is part of the key
        // that sends the rows back to the top.
        resetKey={`${resetKey}|${pager.page}`}
        columns={columns}
        rows={rows}
        rowKeys={pager.items.map((entry) => entry.id)}
        empty={
          loaded.length === 0 ? (
            <Empty
              title={bl.noLedger}
              body={bl.noLedgerBody}
              action={
                <Button as={Link} href="/app/usage" color="primary">
                  {bl.viewUsage}
                </Button>
              }
            />
          ) : (
            <Empty
              title={t.noResults}
              body={
                capped
                  ? bl.noLedgerMatchCapped.replace("{count}", count(LEDGER_CAP))
                  : bl.noLedgerMatch
              }
              action={
                <Button
                  variant="bordered"
                  onPress={() => setFilters({ kind: "all", q: "" })}
                >
                  {bl.resetFilters}
                </Button>
              }
            />
          )
        }
        mobileCard={(row, index) => {
          // A phone has no tooltip, so the card prints the operator id in
          // full: it is the audit handle of a credit.
          const reason = readReason(pager.items[index].reason);
          return (
            <div className="rp-billing-card">
              <div className="rp-billing-card-head">
                {row[1]}
                {row[4]}
              </div>
              <p className="rp-billing-card-date">{row[0]}</p>
              <p className="rp-billing-reason">
                {reason.text || t.emptyValue}
                {reason.operator && (
                  <span className="rp-billing-reason-by">
                    {bl.creditedBy.replace("{operator}", reason.operator)}
                  </span>
                )}
              </p>
              <div className="rp-billing-card-reference">{row[2]}</div>
            </div>
          );
        }}
        footer={
          <div className="rp-billing-ledger-footer">
            <p className="rp-billing-scope">{scope}</p>
            {pager.total > PAGE_SIZE && (
              <PagerFooter
                page={pager.page}
                pageSize={pager.pageSize}
                total={pager.total}
                onPage={pager.setPage}
                onPageSize={pager.setPageSize}
              />
            )}
          </div>
        }
      />
    </ListPage>
  );
}

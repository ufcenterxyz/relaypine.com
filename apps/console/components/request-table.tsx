"use client";
import { memo, type ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { t, u, s, d } from "@/i18n";
import { count, dateTime, getFormatLocale } from "@/lib/format";
import { chipExplainsUsage } from "@/lib/status";
import type { RequestLog } from "@/lib/types";
import { totalTokens } from "@/lib/images";
import { useConsole } from "./console-provider";
import { DataTable, Empty, Truncated, type Column } from "./shared";
import {
  RequestStatus,
  requestChargeShort,
  requestTier,
} from "./request-detail";
import { RouteHint } from "./route-trail";
import { VendorMark } from "./vendor-mark";

function column(key: string, label: string, align?: "left" | "right"): Column {
  return { key, label, align, className: `rp-usage-col rp-usage-col-${key}` };
}

function Model({ row }: { row: RequestLog }) {
  return (
    <span className="rp-usage-model">
      <VendorMark provider={row.vendor || row.provider} />
      <Truncated text={row.model} />
    </span>
  );
}

function Hints({ row }: { row: RequestLog }) {
  const searches = row.usage.web_search_calls;
  const hints = [
    row.billing_mode === "usage_only" && t.modelUsageOnly,
    requestTier(row),
    searches &&
      (searches === 1
        ? d.webSearchOne
        : d.webSearchCount.replace("{count}", count(searches))),
  ].filter(Boolean);
  return (
    <>
      {hints.length > 0 && (
        <span className="rp-usage-hint">{hints.join(" · ")}</span>
      )}
      <RouteHint request={row} />
    </>
  );
}

export const RequestTable = memo(function RequestTable({
  requests,
  short,
  resetKey,
  selectedId,
  onOpen,
  empty,
}: {
  requests: RequestLog[];
  short: boolean;
  resetKey: string;
  selectedId?: string;
  onOpen: (id: string) => void;
  empty?: ReactNode;
}) {
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  const detailsLabel = (row: RequestLog) =>
    u.detailsFor.replace("{model}", row.model).replace("{id}", row.id);
  const columns: Column[] = [
    column("time", u.time),
    column("model", t.model),
    ...(!short && isOperator ? [column("workspace", t.tenant)] : []),
    ...(!short ? [column("key", t.key)] : []),
    column("status", t.status),
    column("tokens", t.tokens, "right"),
    column("latency", t.latency, "right"),
    column("charge", t.charge, "right"),
    column("details", ""),
  ];
  const dates = requests.map((row) => new Date(row.created_at));
  const multiDay = dates.some(
    (date) => date.toDateString() !== dates[0].toDateString(),
  );
  const formatter = new Intl.DateTimeFormat(getFormatLocale(), {
    ...(multiDay && { month: "numeric", day: "numeric" }),
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  const time = (row: RequestLog, index: number) => (
    <time dateTime={row.created_at} aria-label={dateTime(row.created_at)}>
      {formatter.format(dates[index])}
    </time>
  );
  return (
    <DataTable
      caption={t.requests}
      className="rp-request-table"
      resetKey={resetKey}
      rowKeys={requests.map((row) => row.id)}
      columns={columns}
      onRowClick={(index) => onOpen(requests[index].id)}
      rowClassName={(index) =>
        requests[index].id === selectedId ? "rp-usage-selected" : undefined
      }
      rows={requests.map((row, index) => [
        <span key="time">{time(row, index)}</span>,
        <div key="model">
          <Model row={row} />
          {!short && <Hints row={row} />}
        </div>,
        ...(!short && isOperator
          ? [
              <Truncated
                key="workspace"
                text={
                  state.customers?.find((item) => item.id === row.tenant_id)
                    ?.name || row.tenant_id
                }
              />,
            ]
          : []),
        ...(!short
          ? [
              <Truncated
                key="key"
                text={
                  state.keys.find((item) => item.id === row.access_key_id)
                    ?.name || row.access_key_id
                }
              />,
            ]
          : []),
        <RequestStatus key="status" request={row} />,
        <span
          key="tokens"
          aria-label={!row.usage.known ? u.usageNotReported : undefined}
        >
          {row.usage.known
            ? count(totalTokens(row.usage))
            : chipExplainsUsage(row)
              ? "—"
              : s.usageUnknown}
        </span>,
        <span key="latency">
          {row.latency_ms > 0 ? count(row.latency_ms) + " ms" : "—"}
        </span>,
        <span key="charge">{requestChargeShort(row)}</span>,
        <button
          key="open"
          type="button"
          className="rp-usage-details"
          aria-label={detailsLabel(row)}
          aria-current={row.id === selectedId || undefined}
          onClick={(event) => {
            event.stopPropagation();
            onOpen(row.id);
          }}
        >
          <ChevronRight size={14} />
        </button>,
      ])}
      mobileCard={(_, index) => {
        const row = requests[index];
        return (
          <button
            type="button"
            className="rp-usage-card"
            onClick={() => onOpen(row.id)}
            aria-current={row.id === selectedId || undefined}
          >
            <Model row={row} />
            <RequestStatus request={row} />
            <span className="rp-usage-card-meta">
              {time(row, index)}
              <span>
                {row.latency_ms > 0 ? count(row.latency_ms) + " ms" : "—"}
              </span>
            </span>
            <span>{requestChargeShort(row)}</span>
          </button>
        );
      }}
      empty={empty ?? <Empty title={t.noRequests} body={t.noRequestsBody} />}
    />
  );
});

"use client";
import type { ReactNode } from "react";
import { useState } from "react";
import Link from "next/link";
import { Button } from "@heroui/react";
import { Eye, Plus } from "lucide-react";
import { en as t } from "@/i18n/en";
import { requestDetailEn as rd } from "@/i18n/request-detail-en";
import { usageEn as u } from "@/i18n/areas/usage-en";
import { statusEn } from "@/i18n/status-en";
import { count } from "@/lib/format";
import { chipExplainsUsage } from "@/lib/status";
import type { RequestLog } from "@/lib/types";
import { useConsole } from "./console-provider";
import {
  DataTable,
  DateText,
  Empty,
  IconButton,
  Truncated,
  type Column,
} from "./shared";
import {
  RequestDetailModal,
  RequestStatus,
  requestChargeShort,
  requestChargeTitle,
  requestTier,
} from "./request-detail";
import { RouteHint } from "./route-trail";
import { totalTokens as requestTokens } from "@/lib/images";

// One column of the request table. The class carries the column's key, so
// that a page can style or hide a column by its name.
function column(
  key: string,
  label: string,
  align?: "left" | "right",
): Column {
  return { key, label, align, className: `rp-usage-col rp-usage-col-${key}` };
}

// What a request carries beside its model: how it was billed and routed.
function Hints({ row }: { row: RequestLog }) {  return (
    <>
      {row.billing_mode === "usage_only" && (
        <span className="rp-usage-hint">{t.modelUsageOnly}</span>
      )}
      {!!row.usage.web_search_calls && (
        <span className="rp-usage-hint">
          {row.usage.web_search_calls === 1
            ? rd.webSearchOne
            : rd.webSearchCount.replace(
                "{count}",
                count(row.usage.web_search_calls),
              )}
        </span>
      )}
      {requestTier(row) && (
        <span className="rp-usage-hint">{requestTier(row)}</span>
      )}
      <RouteHint request={row} />
    </>
  );
}

// The request list of Usage. A pointer can click the row; the
// row's own Details button is the keyboard control. With `onOpen` the page
// owns the open request, so that it can live in the URL.
export function RequestTable({
  requests,
  short = false,
  resetKey,
  pageSize,
  footer,
  empty,
  onOpen,
}: {
  requests: RequestLog[];
  short?: boolean;
  // Returns the list to its top, and its pager to page 1, when the filter or
  // search changes.
  resetKey?: string;
  pageSize?: number;
  // A line under the rows, such as the scope of the list.
  footer?: ReactNode;
  // What the table shows when it has no rows; the empty workspace by default.
  empty?: ReactNode;
  onOpen?: (request: RequestLog) => void;
}) {
  const [detail, setDetail] = useState<RequestLog | null>(null);
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  const open = (request: RequestLog) =>
    onOpen ? onOpen(request) : setDetail(request);
  // A key or workspace that is no longer in the snapshot is shown by its ID.
  const keyName = (id: string) =>
    state.keys.find((key) => key.id === id)?.name ?? id;
  const workspaceName = (id: string) =>
    state.customers?.find((customer) => customer.id === id)?.name || id;
  const detailsLabel = (row: RequestLog) =>
    u.detailsFor.replace("{model}", row.model).replace("{id}", row.id.slice(0, 14));
  const columns: Column[] = [
    column("time", u.time),
    column("model", t.model),
    ...(!short && isOperator ? [column("workspace", t.tenant)] : []),
    ...(!short ? [column("key", t.key)] : []),
    column("status", t.status),
    column("tokens", t.tokens, "right"),
    ...(!short ? [column("latency", t.latency, "right")] : []),
    column("charge", t.charge, "right"),
    column("details", t.details),
  ];
  return (
    <>
      <DataTable
        caption={t.requests}
        dense
        resetKey={resetKey}
        rowKeys={requests.map((row) => row.id)}
        columns={columns}
        pageSize={pageSize}
        footer={footer}
        onRowClick={(index) => open(requests[index])}
        rows={requests.map((row) => [
          <DateText key="time" value={row.created_at} />,
          <div key="model" className="rp-usage-model">
            <Truncated text={row.model} className="rp-usage-model-name" />
            <Truncated text={row.id} className="rp-usage-id" />
            {/* The workspace takes the place of its column on a narrow table. */}
            {isOperator && !short && (
              <span className="rp-usage-model-workspace">
                {workspaceName(row.tenant_id)}
              </span>
            )}
            <Hints row={row} />
          </div>,
          ...(!short && isOperator
            ? [
                <Truncated
                  key="workspace"
                  text={workspaceName(row.tenant_id)}
                  className="rp-usage-name rp-usage-name-workspace"
                />,
              ]
            : []),
          ...(!short
            ? [
                <Truncated
                  key="key"
                  text={keyName(row.access_key_id)}
                  className={
                    state.keys.some((key) => key.id === row.access_key_id)
                      ? "rp-usage-name"
                      : "rp-usage-name is-id"
                  }
                />,
              ]
            : []),
          <div key="status" className="rp-usage-status">
            <RequestStatus request={row} />
            {row.error_code && (
              <code className="rp-usage-error-code">{row.error_code}</code>
            )}
          </div>,
          // The status chip says that usage is unknown whenever it can; the
          // cell says it only when the chip does not, and otherwise shows
          // that it has no number.
          <span
            key="tokens"
            title={row.usage.known ? undefined : u.usageNotReported}
          >
            {row.usage.known
              ? count(requestTokens(row.usage))
              : chipExplainsUsage(row)
                ? "—"
                : statusEn.usageUnknown}
          </span>,
          ...(!short
            ? [
                <span key="latency">{count(row.latency_ms)} ms</span>,
              ]
            : []),
          <span
            key="charge"
            className="rp-usage-charge"
            title={requestChargeTitle(row)}
          >
            {requestChargeShort(row)}
          </span>,
          <IconButton
            key="details"
            label={detailsLabel(row)}
            onPress={() => open(row)}
          >
            <Eye size={16} />
          </IconButton>,
        ])}
        mobileCard={(_row, index) => {
          const row = requests[index];
          return (
            <div className="rp-usage-card">
              <div className="rp-usage-card-head">
                <button
                  type="button"
                  className="rp-usage-card-title"
                  onClick={() => open(row)}
                >
                  <span className="rp-usage-model-name">{row.model}</span>
                  <Truncated text={row.id} className="rp-usage-id" />
                </button>
                <IconButton
                  label={detailsLabel(row)}
                  onPress={() => open(row)}
                >
                  <Eye size={16} />
                </IconButton>
              </div>
              <div className="rp-usage-status">
                <RequestStatus request={row} />
                {row.error_code && (
                  <code className="rp-usage-error-code">{row.error_code}</code>
                )}
              </div>
              <p className="rp-usage-card-meta">
                <DateText value={row.created_at} />
                <span>
                  {row.usage.known
                    ? u.tokensCount.replace(
                        "{count}",
                        count(requestTokens(row.usage)),
                      )
                    : chipExplainsUsage(row)
                      ? u.usageNotReported
                      : statusEn.usageUnknown}
                </span>
                <span title={requestChargeTitle(row)}>
                  {requestChargeShort(row)}
                </span>
              </p>
              {!short && (
                <dl className="rp-usage-card-facts">
                  {isOperator && (
                    <div>
                      <dt>{t.tenant}</dt>
                      <dd>{workspaceName(row.tenant_id)}</dd>
                    </div>
                  )}
                  <div>
                    <dt>{t.key}</dt>
                    {/* A key that is not in the snapshot is printed as the
                        id it is, like the table's cell. */}
                    <dd
                      className={
                        state.keys.some((key) => key.id === row.access_key_id)
                          ? undefined
                          : "is-id"
                      }
                    >
                      {keyName(row.access_key_id)}
                    </dd>
                  </div>
                </dl>
              )}
              <Hints row={row} />
            </div>
          );
        }}
        empty={
          empty ?? (
            <Empty
              title={t.noRequests}
              body={t.noRequestsBody}
              action={
                <Button
                  as={Link}
                  href="/app/keys"
                  color="primary"
                  startContent={<Plus size={16} />}
                >
                  {t.createKey}
                </Button>
              }
            />
          )
        }
      />
      {detail && (
        <RequestDetailModal
          key={detail.id}
          request={detail}
          onClose={() => setDetail(null)}
        />
      )}
    </>
  );
}

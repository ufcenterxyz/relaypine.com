"use client";
import { useState } from "react";
import Link from "next/link";
import { Button } from "@heroui/react";
import { Eye } from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { requestDetailEn as rd } from "@/i18n/request-detail-en";
import { count, dateShort } from "@/lib/format";
import type { RequestLog } from "@/lib/types";
import { useConsole } from "./console-provider";
import { DataTable, Empty, IconButton } from "./shared";
import {
  RequestDetailModal,
  RequestStatus,
  requestCharge,
  requestTier,
} from "./request-detail";
import { RouteHint } from "./route-trail";
import { totalTokens as requestTokens } from "@/lib/images";

// The request list of Overview and Usage. The row's own Details button opens
// the request; the row itself is not a control.
export function RequestTable({
  requests,
  short = false,
  resetKey,
}: {
  requests: RequestLog[];
  short?: boolean;
  // Returns the list to its top when the filter or search changes.
  resetKey?: string;
}) {
  const [detail, setDetail] = useState<RequestLog | null>(null);
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  return (
    <>
      <DataTable
        caption={t.requests}
        resetKey={resetKey}
        columns={[
          t.model,
          ...(isOperator && !short ? [t.tenant] : []),
          t.status,
          t.tokens,
          t.charge,
          ...(short ? [] : [t.latency]),
          t.date,
          t.actions,
        ]}
        rows={requests.map((row) => [
          <div key="model">
            <p className="font-mono text-xs">{row.model}</p>
            <p className="mt-1 text-xs text-default-400">
              {row.id.slice(0, 14)}
            </p>
            {row.billing_mode === "usage_only" && (
              <p className="mt-1 text-xs text-default-500">
                {t.modelUsageOnly}
              </p>
            )}
            {!!row.usage.web_search_calls && (
              <p className="mt-1 text-xs text-default-500">
                {row.usage.web_search_calls === 1
                  ? rd.webSearchOne
                  : rd.webSearchCount.replace(
                      "{count}",
                      count(row.usage.web_search_calls),
                    )}
              </p>
            )}
            {requestTier(row) && (
              <p className="mt-1 text-xs text-default-500">
                {requestTier(row)}
              </p>
            )}
            <RouteHint request={row} />
          </div>,
          ...(isOperator && !short
            ? [
                state.customers?.find(
                  (customer) => customer.id === row.tenant_id,
                )?.name || row.tenant_id,
              ]
            : []),
          <RequestStatus key="status" request={row} />,
          <span key="tokens" className="tabular-nums">
            {row.usage.known
              ? count(requestTokens(row.usage))
              : c.unknownUsage}
          </span>,
          <span key="charge" className="font-mono text-xs">
            {requestCharge(row)}
          </span>,
          ...(short
            ? []
            : [
                <span key="latency" className="tabular-nums">
                  {count(row.latency_ms)} ms
                </span>,
              ]),
          dateShort(row.created_at),
          <IconButton
            key="details"
            label={t.details}
            onPress={() => setDetail(row)}
          >
            <Eye size={16} />
          </IconButton>,
        ])}
        empty={
          <Empty
            title={t.noRequests}
            body={t.noRequestsBody}
            action={
              <Button as={Link} href="/app/keys" variant="flat">
                {t.createKey}
              </Button>
            }
          />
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

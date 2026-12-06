"use client";
import { useState } from "react";
import { Input, addToast } from "@heroui/react";
import { Plus, Search } from "lucide-react";
import { en as t } from "@/i18n/en";
import { api, dollars } from "@/lib/api";
import { dateShort } from "@/lib/format";
import { tenantStatus } from "@/lib/status";
import { useConsole } from "../console-provider";
import {
  DataTable,
  Empty,
  IconButton,
  ListPage,
  PageHeader,
  Status,
  Truncated,
} from "../shared";
import { ResourceForm } from "../resource-form";

export function Customers() {
  const { state, refresh } = useConsole();
  const [credit, setCredit] = useState<{
    id: string;
    name: string;
    idempotency: string;
  } | null>(null);
  const [search, setSearch] = useState("");
  const customers = (state.customers ?? []).filter((c) =>
    `${c.name} ${c.email || ""} ${c.id}`
      .toLowerCase()
      .includes(search.toLowerCase()),
  );
  return (
    <ListPage>
      <PageHeader title={t.customers} description={t.customersDescription} />
      <Input
        aria-label={t.search}
        placeholder={t.search}
        value={search}
        onValueChange={setSearch}
        startContent={<Search size={16} />}
        className="rp-console-search max-w-md"
      />
      <DataTable
        caption={t.customers}
        resetKey={search}
        columns={[
          t.name,
          t.email,
          t.customerID,
          t.status,
          t.createdAt,
          t.actions,
        ]}
        rows={customers.map((customer) => [
          <Truncated key="name" text={customer.name} className="max-w-56" />,
          customer.email || t.emptyValue,
          // The whole identifier stays in the tooltip; a 36-character id
          // would otherwise push the row's own action off the table.
          <code key="id" className="text-xs">
            <Truncated text={customer.id} className="max-w-36" />
          </code>,
          <Status key="status" {...tenantStatus(customer.status)} />,
          dateShort(customer.created_at),
          <IconButton
            key="credit"
            label={t.credit}
            onPress={() =>
              setCredit({
                id: customer.id,
                name: customer.email
                  ? `${customer.name} (${customer.email})`
                  : customer.name,
                idempotency: crypto.randomUUID(),
              })
            }
          >
            <Plus size={16} />
          </IconButton>,
        ])}
        empty={
          <Empty
            title={search ? t.noResults : t.noCustomers}
            body={search ? t.resetSearch : t.noCustomersBody}
          />
        }
      />
      {credit && (
        <ResourceForm
          title={`${t.creditTitle}: ${credit.name}`}
          description={t.creditDescription}
          fields={[
            {
              key: "amount",
              label: t.creditAmount,
              type: "number",
              min: 0.01,
              required: true,
            },
            {
              key: "reason",
              label: t.creditReason,
              placeholder: t.creditReasonPlaceholder,
              required: true,
            },
          ]}
          initial={{ amount: 20, reason: "" }}
          submitLabel={t.credit}
          onClose={() => setCredit(null)}
          onSubmit={async (values) => {
            if (Number(values.amount) <= 0) throw new Error(t.amountPositive);
            await api("/api/admin/credits", {
              tenant_id: credit.id,
              amount_micros: dollars(values.amount),
              reason: String(values.reason).trim(),
              idempotency_key: credit.idempotency,
            });
            await refresh();
            addToast({ title: t.creditDone, color: "success" });
          }}
        />
      )}
    </ListPage>
  );
}

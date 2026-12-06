"use client";
import Link from "next/link";
import { Button } from "@heroui/react";
import { ArrowRight, ReceiptText } from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { count, dateShort, money, moneyExact } from "@/lib/format";
import { useConsole } from "../console-provider";
import { DataTable, Empty, PageHeader } from "../shared";

export function Billing() {
  const { state } = useConsole();
  return (
    <>
      <PageHeader title={t.billing} description={t.billingDescription} />
      <div className="rp-console-billing-summary">
        <section className="rp-console-wallet">
          <div className="rp-console-wallet-heading">
            <span className="rp-console-eyebrow">{c.billingEyebrow}</span>
            <span className="rp-console-currency">{c.currency}</span>
          </div>
          <p className="rp-console-wallet-label">{c.availableToSpend}</p>
          <p className="rp-console-wallet-value">
            {money(state.wallet.balance_micros - state.wallet.held_micros)}
          </p>
          <div className="rp-console-wallet-reserved">
            <div>
              <span>{t.held}</span>
              <strong>{money(state.wallet.held_micros)}</strong>
            </div>
            <p>{t.billingHold}</p>
          </div>
        </section>
        <section className="rp-console-accounting-note">
          <div className="rp-console-accounting-icon">
            <ReceiptText size={22} strokeWidth={1.5} />
          </div>
          <p className="rp-console-eyebrow">{c.usageBalanceLabel}</p>
          <h2>{c.balanceLedger}</h2>
          <p>{c.balanceLedgerBody}</p>
          <Button
            as={Link}
            href="/app/usage"
            variant="bordered"
            endContent={<ArrowRight size={15} />}
          >
            {t.usage}
          </Button>
        </section>
      </div>
      <div className="rp-console-section-heading">
        <div>
          <p className="rp-console-eyebrow">{c.usageBalanceLabel}</p>
          <h2>{t.ledger}</h2>
        </div>
        <span className="text-xs text-default-500">
          {count(state.ledger.length)} {t.totalRecords}
        </span>
      </div>
      <DataTable
        caption={t.ledger}
        columns={[t.entryType, t.amount, t.reason, t.reference, t.date]}
        rows={state.ledger.map((entry) => [
          entry.kind,
          <span key="amount" className="font-mono text-xs">
            {moneyExact(entry.amount_micros)}
          </span>,
          <span key="reason" className="inline-block max-w-xs truncate">
            {entry.reason || t.emptyValue}
          </span>,
          <code key="reference" className="text-xs">
            {entry.reference || t.emptyValue}
          </code>,
          dateShort(entry.created_at),
        ])}
        empty={<Empty title={t.noLedger} body={t.noLedgerBody} />}
      />
    </>
  );
}

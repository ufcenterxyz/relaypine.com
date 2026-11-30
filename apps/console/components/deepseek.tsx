"use client";
import { Chip, Skeleton } from "@heroui/react";
import { en as t } from "@/i18n/en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { currencyAmount } from "@/lib/api";
import type { UpstreamBalance } from "@/lib/types";
import { InfoTip } from "./shared";

// DeepSeek's schedule of peak and off-peak prices.
export function ScheduleInfo() {
  return (
    <InfoTip label={ds.scheduleOpen} title={ds.scheduleTitle}>
      <p>{ds.scheduleHelp}</p>
      <p>{ds.boundaryHelp}</p>
    </InfoTip>
  );
}

// A DeepSeek account's balance in each currency it holds, as DeepSeek states
// it. A CNY-funded account pays DeepSeek's CNY prices, while cost is recorded
// at its USD prices.
export function UpstreamBalanceCell({ balance, loading }: { balance?: UpstreamBalance; loading: boolean }) {
  if (loading) return <Skeleton className="h-4 w-20 rounded-sm" />;
  if (!balance) return <span className="text-default-400">{t.emptyValue}</span>;
  if (balance.error)
    return <p className="w-56 whitespace-normal text-xs leading-5 text-warning-700 dark:text-warning-400">{balance.error}</p>;
  const total = (currency: string) => Number(balance.currencies.find((item) => item.currency === currency)?.total_balance ?? 0);
  return (
    <div className="rp-management-balance">
      {balance.currencies.length ? (
        balance.currencies.map((item) => <p key={item.currency}>{currencyAmount(item.total_balance, item.currency)}</p>)
      ) : (
        <p className="text-default-400">{ds.balanceUnavailable}</p>
      )}
      {balance.available === false && (
        <span className="rp-management-balance-note text-warning-700 dark:text-warning-400">
          <Chip radius="sm" size="sm" variant="flat" color="warning">{ds.balanceExhaustedShort}</Chip>
          <InfoTip label={ds.balanceExhaustedShort}>
            <p>{ds.balanceExhausted}</p>
          </InfoTip>
        </span>
      )}
      {total("CNY") > 0 && total("USD") === 0 && (
        <span className="rp-management-balance-note text-default-500">
          {ds.balanceCNYShort}
          <InfoTip label={ds.balanceCNYShort}>
            <p>{ds.balanceCNY}</p>
          </InfoTip>
        </span>
      )}
      <p className="text-xs text-default-500">
        {ds.balanceUpdated.replace(
          "{time}",
          new Date(balance.checked_at).toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit" }),
        )}
      </p>
    </div>
  );
}

import type { Credential, UpstreamAccount } from "./types";

export interface UsageTotals {
  completed: number;
  successful: number;
  unknown_usage: number;
  tokens: number;
  cost_micros: number;
  bounded_micros: number;
  pending_cost: number;
  untracked: number;
  failed_over: number;
}

export type UsageItem = UsageTotals & { credential_id: string };

type UsageRow = {
  id: string;
  keyCount: number;
  missing: number;
  item?: UsageTotals;
} & (
  | { key: Credential; account?: UpstreamAccount }
  | { key?: undefined; account: UpstreamAccount }
);

// Reports are per credential. Walk the current keys once so neither repeated
// memberships nor stale cached reports can add a request twice.
export function usageRows(
  credentials: Credential[],
  accounts: UpstreamAccount[],
  items: UsageItem[],
  group: "account" | "key",
  accountId: string,
): UsageRow[] {
  const owners = new Map<string, UpstreamAccount>();
  for (const account of accounts) {
    for (const member of account.members ?? []) owners.set(member.credential_id, account);
  }
  const reports = new Map(items.map((item) => [item.credential_id, item]));
  const rows = new Map<string, UsageRow>();
  for (const key of credentials) {
    const account = owners.get(key.id);
    if (accountId && account?.id !== accountId) continue;

    // Unlinked keys are independent, even if they share a host or a plan.
    const owner = group === "account" ? account : undefined;
    const id = owner ? `account:${owner.id}` : `key:${key.id}`;
    let row = rows.get(id);
    if (!row) {
      row = {
        id, keyCount: 0, missing: 0,
        ...(owner ? { account: owner } : { key, account }),
      };
      rows.set(id, row);
    }
    row.keyCount++;
    const item = reports.get(key.id);
    if (!item) {
      row.missing++;
      continue;
    }
    const prev = row.item;
    row.item = {
      completed: (prev?.completed ?? 0) + item.completed,
      successful: (prev?.successful ?? 0) + item.successful,
      unknown_usage: (prev?.unknown_usage ?? 0) + item.unknown_usage,
      tokens: (prev?.tokens ?? 0) + item.tokens,
      cost_micros: (prev?.cost_micros ?? 0) + item.cost_micros,
      bounded_micros: (prev?.bounded_micros ?? 0) + item.bounded_micros,
      pending_cost: (prev?.pending_cost ?? 0) + item.pending_cost,
      untracked: (prev?.untracked ?? 0) + item.untracked,
      failed_over: (prev?.failed_over ?? 0) + item.failed_over,
    };
  }
  return Array.from(rows.values()).sort(
    (a, b) => (b.item?.completed ?? -1) - (a.item?.completed ?? -1),
  );
}

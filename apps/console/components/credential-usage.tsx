"use client";

import { useEffect, useState } from "react";
import { Button } from "@heroui/react";
import { RefreshCw } from "lucide-react";
import { t, up } from "@/i18n";
import { api } from "@/lib/api";
import { usageRows, type UsageItem, type UsageTotals } from "@/lib/credential-usage";
import { count, moneyExact, percent } from "@/lib/format";
import type { Credential, Endpoint, UpstreamAccount } from "@/lib/types";
import { DataTable, DateText, ErrorBox, FilterTabs, ListToolbar, Status, useUrlState } from "./shared";
import { accountProviders } from "./upstream-accounts";

const defaults = { group: "account", account: "" };

type Report = { from: string; until: string; items: UsageItem[] };

// Keep high-volume keys with occasional failures distinct from perfect runs.
function successRate(item: UsageTotals) {
  const ratio = item.successful / item.completed;
  if (ratio < 0.001) return "<" + percent(0.001);
  if (ratio > 0.999 && ratio < 1) return ">" + percent(0.999);
  return percent(ratio);
}

export function CredentialUsage({
  credentials,
  endpoints,
  accounts = [],
}: {
  credentials: Credential[];
  endpoints: Endpoint[];
  accounts?: UpstreamAccount[];
}) {
  const copy = up.usageUi;
  const [filters, setFilters] = useUrlState(defaults);
  const group = filters.group === "key" ? "key" : "account";
  const [report, setReport] = useState<Report | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const retry = () => {
    setReport(null);
    setFailed(false);
    setAttempt((value) => value + 1);
  };
  useEffect(() => {
    const controller = new AbortController();
    api<Report>("/api/admin/credentials/usage", {}, "POST", controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (Array.isArray(result.items)) setReport(result);
        else setFailed(true);
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [attempt]);

  if (failed) return <ErrorBox message={copy.unavailable} retry={retry} />;
  if (!report) return <p role="status">{copy.loading}</p>;

  const selected = accounts.find((account) => account.id === filters.account);
  const hosts = new Map(endpoints.map((endpoint) => [endpoint.id, endpoint.name]));
  const providers = accountProviders(endpoints);
  const rows = usageRows(credentials, accounts, report.items, group, filters.account);
  const max = Math.max(1, ...rows.map(({ item }) => item?.tokens ?? 0));
  const empty = !filters.account ? t.noCredentials : selected ? up.accountsUi.noKeys : copy.accountUnavailable;

  return (
    <section className="rp-key-usage" aria-label={copy.title}>
      <div className="rp-usage-heading">
        <h2>{copy.title}</h2>
        <span>{copy.updated} <DateText value={report.until} /></span>
        <Button variant="light" size="sm" onPress={retry} startContent={<RefreshCw size={14} />}>
          {t.refresh}
        </Button>
      </div>
      <p>{(group === "account" || filters.account) && copy.history + " "}{copy.note}</p>
      <ListToolbar>
        <FilterTabs
          label={copy.groupBy}
          value={group}
          onChange={(group) => setFilters({ group })}
          options={[
            { key: "account", label: copy.byAccount },
            { key: "key", label: copy.byKey },
          ]}
        />
        {filters.account && (
          <div className="rp-usage-account-filter">
            {selected && <span>{copy.account} · {selected.name}</span>}
            <button type="button" className="rp-funding-link" onClick={() => setFilters({ account: "" })}>
              {up.clearFilters}
            </button>
          </div>
        )}
      </ListToolbar>
      <DataTable
        dense
        caption={copy.title}
        pageSize={20}
        resetKey={group + ":" + filters.account}
        rowKeys={rows.map(({ id }) => id)}
        columns={[group === "account" ? copy.account : copy.key, copy.completed, copy.success, copy.tokens, copy.cost, copy.switched]}
        rows={rows.map(({ key, account, keyCount, missing, item }) => {
          const name = key ? (
            <div className="rp-key-usage-cell" key="name">
              <strong>{key.name}</strong>
              <small>
                {hosts.get(key.endpoint_id)} · {key.id.length > 16 ? key.id.slice(0, 13) + "…" : key.id}
                {!key.enabled && " · " + t.disabled}
              </small>
              {!selected && <small>{account?.name ?? up.accountsUi.unassigned}</small>}
            </div>
          ) : (
            <div className="rp-key-usage-cell" key="name">
              <button
                type="button"
                className="rp-funding-link"
                aria-label={copy.viewKeys.replace("{name}", account.name)}
                onClick={() => setFilters({ account: account.id, group: "key" })}
              >
                <strong>{account.name}</strong>
              </button>
              <small>
                {providers.get(account.vendor) ?? up.accountsUi.custom} ·{" "}
                {keyCount === 1 ? up.credentialCountOne : up.credentialCount.replace("{count}", count(keyCount))}
              </small>
              {item && missing > 0 && <small>{copy.partial.replace("{n}", count(missing))}</small>}
            </div>
          );
          if (!item) return [name, copy.missing, "—", "—", "—", "—"];
          const known = item.completed > item.unknown_usage;
          // Never turn missing usage or untracked costs into a measured zero.
          const noCost = item.completed <= item.pending_cost + item.untracked ||
            (!item.cost_micros && item.bounded_micros > 0);
          return [
            name,
            <div className="rp-key-usage-cell" key="completed">{count(item.completed)}</div>,
            <div className="rp-key-usage-cell" key="rate">
              {!item.completed ? <small>{copy.idle}</small> : !item.successful ? (
                <Status tone="danger" label={copy.zero} />
              ) : (
                <>
                  {successRate(item)}
                  <small>{copy.passed.replace("{n}", count(item.successful))}</small>
                </>
              )}
            </div>,
            <div className="rp-key-usage-cell" key="tokens">
              {known ? count(item.tokens) : "—"}
              {item.tokens > 0 && (
                <span className="rp-plan-meter" aria-hidden>
                  <i style={{ width: (100 * item.tokens) / max + "%" }} />
                </span>
              )}
              {item.unknown_usage > 0 && <small>{copy.unknown.replace("{n}", count(item.unknown_usage))}</small>}
            </div>,
            <div className="rp-key-usage-cell" key="cost">
              {noCost ? "—" : moneyExact(item.cost_micros)}
              {item.bounded_micros > 0 && <small>{copy.bounded.replace("{amount}", moneyExact(item.bounded_micros))}</small>}
              {item.pending_cost > 0 && <small>{copy.pending.replace("{n}", count(item.pending_cost))}</small>}
              {item.untracked > 0 && <small>{copy.untracked.replace("{n}", count(item.untracked))}</small>}
            </div>,
            <div className="rp-key-usage-cell" key="failover">{count(item.failed_over)}</div>,
          ];
        })}
        empty={<p>{empty}</p>}
      />
      <p>{copy.foot}</p>
    </section>
  );
}

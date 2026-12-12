"use client";

import { useState, type KeyboardEvent } from "react";
import { o, t, u } from "@/i18n";
import {
  count,
  dateTime,
  getFormatLocale,
  moneyExact,
  percent,
} from "@/lib/format";
import { requestStatus, isErrorRequest } from "@/lib/status";
import { usageTokens, totalTokens } from "@/lib/images";
import type { RequestLog } from "@/lib/types";
import { FilterTabs } from "../shared";
import { chargePending } from "../request-detail";
import { useRequestSelection } from "../request-workbench";

type Metric = "tokens" | "latency" | "cost";
function measure(row: RequestLog, metric: Metric) {
  if (metric === "tokens")
    return row.usage.known ? totalTokens(row.usage) : null;
  if (metric === "latency") return row.latency_ms > 0 ? row.latency_ms : null;
  return chargePending(row) ? null : row.charge_micros;
}

function describe(row: RequestLog, metric: Metric) {
  const value = measure(row, metric);
  if (value === null) {
    if (metric === "cost") return t.costPending;
    return metric === "tokens" ? o.unreported : "—";
  }
  if (metric === "cost") return moneyExact(value);
  if (metric === "latency") return count(value) + " ms";
  const { input, output } = usageTokens(row.usage);
  return (
    count(value) +
    " " +
    t.tokens +
    " · " +
    o.tokenLegend +
    " " +
    count(input) +
    " / " +
    count(output)
  );
}

// Four equal divisions. Token and latency ticks stay on whole units.
function ceiling(peak: number) {
  if (peak <= 4) return 4;
  const scale = 10 ** Math.floor(Math.log10(peak / 4));
  return 4 * Math.ceil(peak / (4 * scale)) * scale;
}

function axisLabel(n: number, metric: Metric) {
  if (metric === "cost") return moneyExact(n);
  if (n >= 1e6) return count(n / 1e6) + "M";
  return n >= 1000 ? count(n / 1000) + "k" : count(n);
}

export function RequestTimeline({ rows }: { rows: RequestLog[] }) {
  const [metric, setMetric] = useState<Metric>("tokens");
  const { requestId, openRequest } = useRequestSelection();
  const [hovered, setHovered] = useState("");
  const [focus, setFocus] = useState(false);
  const ordered = rows.slice().reverse();
  const values = ordered.map((row) => measure(row, metric));
  const known = values.filter((value) => value !== null);
  const peak = Math.max(0, ...known);
  const top = ceiling(peak);
  const done = rows.filter(
    (row) => requestStatus(row).tone === "positive",
  ).length;
  const finished = rows.filter((row) => row.status !== "in_progress").length;
  const errors = rows.filter(isErrorRequest).length;
  const other = rows.length - done - errors;
  const tokenRows = rows.filter((row) => row.usage.known);
  const latencyRows = rows.filter((row) => row.latency_ms > 0);
  const settled = rows.filter((row) => !chargePending(row));
  const charges = settled.reduce((total, r) => total + r.charge_micros, 0);
  const average = latencyRows.length
    ? Math.round(
        latencyRows.reduce((sum, row) => sum + row.latency_ms, 0) /
          latencyRows.length,
      )
    : null;
  const stats = [
    [o.traffic, count(rows.length)],
    [
      tokenRows.length === rows.length ? o.tokens : o.confirmed,
      tokenRows.length
        ? count(tokenRows.reduce((sum, row) => sum + totalTokens(row.usage), 0))
        : "—",
    ],
    [o.costs, settled.length ? moneyExact(charges) : "—"],
    [o.average, average !== null ? count(average) + " ms" : "—"],
    [o.success, finished ? percent(done / finished) : "—"],
  ];
  // A refresh may push an explicit selection out of the current sample.
  // Keep its inspector open without pointing to an unrelated bar.
  const index = requestId
    ? ordered.findIndex((r) => r.id === requestId)
    : ordered.length - 1;
  const active = ordered[index];
  const point = ordered.find((r) => r.id === hovered);
  const preview = point ?? (focus ? active : undefined);
  const formatter = new Intl.DateTimeFormat(getFormatLocale(), {
    hourCycle: "h23",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
  const labels = [
    ...new Set(
      [0, 0.25, 0.5, 0.75, 1].map((ratio) =>
        Math.round((rows.length - 1) * ratio),
      ),
    ),
  ];
  function move(event: KeyboardEvent<HTMLDivElement>) {
    const target = (
      {
        ArrowRight: index + 1,
        ArrowUp: index + 1,
        ArrowLeft: index < 0 ? ordered.length - 1 : index - 1,
        ArrowDown: index < 0 ? ordered.length - 1 : index - 1,
        Home: 0,
        End: ordered.length - 1,
      } as Record<string, number>
    )[event.key];
    if (target === undefined) return;
    event.preventDefault();
    setHovered("");
    if (ordered[target]) openRequest(ordered[target].id);
  }
  return (
    <>
      <dl className="rp-traffic-metrics" aria-label={o.activity}>
        {stats.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <section className="rp-timeline" aria-label={o.timeline}>
        <div className="rp-timeline-header">
          <div className="rp-series-title">
            <h2>{o.timeline}</h2>
            <div className="rp-series-key">
              <span>
                {o.completed} {count(done)}
              </span>
              <span>
                {o.errors} {count(errors)}
              </span>
              {other > 0 && (
                <span>
                  {o.other} {count(other)}
                </span>
              )}
            </div>
          </div>
          <FilterTabs
            label={o.activity}
            value={metric}
            onChange={(value) => setMetric(value as Metric)}
            options={[
              { key: "tokens", label: t.tokens },
              { key: "latency", label: t.latency },
              { key: "cost", label: t.charge },
            ]}
          />
        </div>
        <div className="rp-plot">
          <div className="rp-plot-y" aria-hidden>
            {[1, 0.75, 0.5, 0.25, 0].map((f) => (
              <span key={f}>
                {peak > 0 || f === 0 ? axisLabel(f * top, metric) : ""}
              </span>
            ))}
          </div>
          <div className="rp-plot-chart">
            <div
              role="slider"
              aria-label={o.timeline}
              aria-valuemin={active ? 1 : 0}
              aria-valuemax={ordered.length}
              aria-valuenow={index + 1}
              aria-valuetext={
                active
                  ? [
                      dateTime(active.created_at),
                      active.model,
                      requestStatus(active).label,
                      describe(active, metric),
                    ].join(" · ")
                  : u.outsideSample
              }
              tabIndex={0}
              onKeyDown={move}
              onFocus={() => setFocus(true)}
              onBlur={() => setFocus(false)}
              onPointerLeave={() => setHovered("")}
              className="rp-bars"
            >
              {ordered.map((row, i) => {
                const total = values[i];
                const portion =
                  metric === "tokens" && total
                    ? (100 * usageTokens(row.usage).output) / total
                    : 0;
                return (
                  <span
                    key={row.id}
                    className="rp-bar"
                    data-state={
                      isErrorRequest(row)
                        ? "error"
                        : requestStatus(row).tone === "positive"
                          ? "success"
                          : "other"
                    }
                    data-empty={total === null}
                    data-current={active?.id === row.id}
                    aria-hidden
                    onPointerEnter={() => setHovered(row.id)}
                    onClick={() => openRequest(row.id)}
                  >
                    <span style={{ height: ((total ?? 0) / top) * 100 + "%" }}>
                      {portion > 0 && <i style={{ height: portion + "%" }} />}
                    </span>
                  </span>
                );
              })}
              {preview && (
                <div
                  className="rp-point-note"
                  aria-hidden
                  style={{
                    left:
                      "clamp(0px, " +
                      (100 * (ordered.indexOf(preview) + 0.5)) /
                        ordered.length +
                      "% - 110px, 100% - 220px)",
                  }}
                >
                  <strong>{preview.model}</strong>
                  <span>
                    {formatter.format(new Date(preview.created_at))} ·{" "}
                    {requestStatus(preview).label}
                  </span>
                  <span>{describe(preview, metric)}</span>
                </div>
              )}
            </div>
            <div className="rp-plot-x" aria-hidden>
              {labels.map((i) => (
                <time key={i} dateTime={ordered[i].created_at}>
                  {formatter.format(new Date(ordered[i].created_at))}
                </time>
              ))}
            </div>
          </div>
        </div>
      </section>
    </>
  );
}

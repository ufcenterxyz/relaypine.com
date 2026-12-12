"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button, Checkbox, Input, Select, SelectItem, addToast } from "@heroui/react";
import { ArrowRight, Edit3, Layers, Plus } from "lucide-react";
import { t, up } from "@/i18n";
import { errorMessage } from "@/lib/api";
import { count, moneyExact } from "@/lib/format";
import { planDateStatus, planStatus } from "@/lib/plan-status";
import type { Credential, UpstreamAccount, UpstreamPlan } from "@/lib/types";
import { BusyButton, DataTable, DateText, Dialog, Empty, ErrorBox, IconButton, Status, Truncated } from "./shared";

type SavePlan = (plan: UpstreamPlan) => Promise<void>;
const kinds = ["monthly", "pack"] as const;
const units = ["requests", "tokens", "usd", "credits"] as const;
const priority = { expired: 0, empty: 1, soon: 2, normal: 3 };

function amount(value: number, unit: UpstreamPlan["unit"]) {
  return unit === "usd" ? moneyExact(Math.round(value * 1e6)) : count(value);
}

function Balance({ plan }: { plan: UpstreamPlan }) {
  const copy = up.plansUi;
  const { remaining, allowance, unit } = plan;
  return (
    <div className="rp-plan-cell">
      <div className="rp-plan-amount" data-empty={remaining === 0}>
        <strong>{remaining === undefined ? copy.unknown : amount(remaining, unit)}</strong>
        {allowance > 0 && <span> / {amount(allowance, unit)}</span>}
        {" "}{copy[unit]}
      </div>
      {remaining !== undefined && allowance > 0 && (
        <span className="rp-plan-meter" data-empty={remaining === 0} aria-hidden>
          <i style={{ width: Math.min(100, remaining / allowance * 100) + "%" }} />
        </span>
      )}
      {!plan.archived && remaining === 0 && <Status tone="danger" label={copy.depleted} />}
    </div>
  );
}

function PlanDate({ plan }: { plan: UpstreamPlan }) {
  const copy = up.plansUi;
  const status = planDateStatus(plan);
  const monthly = plan.kind === "monthly";
  return (
    <div className="rp-plan-cell">
      {plan.next_date ? <time dateTime={plan.next_date}>{plan.next_date}</time> : "—"}
      {plan.archived ? <Status tone="neutral" label={copy.archived} /> : status === "expired" ? (
        <Status tone={monthly ? "warning" : "danger"} label={monthly ? copy.verify : copy.expired} />
      ) : status === "soon" ? (
        <Status tone="warning" label={monthly ? copy.renewalSoon : copy.soon} />
      ) : plan.next_date && <small>{monthly ? copy.renew : copy.expires}</small>}
    </div>
  );
}

export function UpstreamPlans({
  plans, accounts, credentials, onSelect, onSave,
}: {
  plans: UpstreamPlan[];
  credentials: Credential[];
  accounts: UpstreamAccount[];
  onSelect: (id: string) => void;
  onSave: SavePlan;
}) {
  const copy = up.plansUi;
  const [editing, setEditing] = useState<{ plan?: UpstreamPlan } | null>(null);
  const linked = new Map<string, number>();
  const byKey = new Map<string, string[]>();
  for (const account of accounts)
    for (const member of account.members) byKey.set(member.credential_id, account.plan_ids);
  for (const key of credentials) {
    const ids = byKey.get(key.id) ?? (key.plan_id ? [key.plan_id] : []);
    for (const id of ids) linked.set(id, (linked.get(id) ?? 0) + 1);
  }
  const rows = plans.map((plan) => ({ plan, status: planStatus(plan), keys: linked.get(plan.id) ?? 0 }))
    .sort((a, b) => Number(!!a.plan.archived) - Number(!!b.plan.archived) ||
      priority[a.status] - priority[b.status] ||
      (a.plan.next_date || "z").localeCompare(b.plan.next_date || "z"));
  const review = rows.filter(({ status }) => status !== "normal").length;
  const add = (
    <Button color="primary" startContent={<Plus size={15} />} onPress={() => setEditing({})}>
      {copy.add}
    </Button>
  );
  return (
    <section className="rp-upstream-plans" aria-label={copy.title}>
      {rows.length ? (
        <>
          <div className="rp-plans-header">
            <h2>{copy.title} <span>{count(rows.length)}</span></h2>
            {review > 0 && <Status tone="warning" label={copy.review.replace("{count}", count(review))} />}
            {add}
          </div>
          <p className="rp-plans-help">{copy.help}</p>
          <DataTable
            caption={copy.title}
            dense
            pageSize={20}
            rowKeys={rows.map(({ plan }) => plan.id)}
            columns={[copy.name, copy.balance, copy.date, copy.updated, copy.keys, t.actions]}
            rows={rows.map(({ plan, keys }) => [
              <div key="name" className="rp-plan-cell rp-plan-name">
                <Truncated text={plan.name} />
                <small>{copy[plan.kind]}</small>
              </div>,
              <Balance key="quota" plan={plan} />,
              <PlanDate key="date" plan={plan} />,
              plan.checked_at ? <DateText key="checked" value={plan.checked_at} /> : "—",
              keys ? (
                <button key="link" type="button" className="rp-plan-keys"
                  aria-label={copy.view.replace("{name}", plan.name) + " · " + count(keys)}
                  onClick={() => onSelect(plan.id)}
                >
                  {count(keys)} <ArrowRight size={14} aria-hidden />
                </button>
              ) : <span key="none" className="rp-plan-muted">{copy.unlinked}</span>,
              <IconButton key="edit" label={t.edit + " " + plan.name} onPress={() => setEditing({ plan })}>
                <Edit3 size={16} />
              </IconButton>,
            ])}
            empty={<span />}
          />
        </>
      ) : (
        <Empty icon={<Layers size={23} />} title={copy.emptyList} body={copy.help} action={add} />
      )}
      {editing && <PlanDialog plan={editing.plan} onClose={() => setEditing(null)} onSave={onSave} />}
    </section>
  );
}

// Keep the text until validation so sub-micro amounts cannot round to zero.
function quantity(value: number | undefined) {
  return value === undefined ? "" : String(value);
}

export function PlanDialog({ plan, onClose, onSave }: {
  plan?: UpstreamPlan;
  onClose: () => void;
  onSave: SavePlan;
}) {
  const copy = up.plansUi;
  const [name, setName] = useState(plan?.name ?? "");
  const [archived, setArchived] = useState(!!plan?.archived);
  const [kind, setKind] = useState<UpstreamPlan["kind"]>(plan?.kind ?? "monthly");
  const [unit, setUnit] = useState<UpstreamPlan["unit"]>(plan?.unit ?? "requests");
  const [date, setDate] = useState(plan?.next_date ?? "");
  const [total, setTotal] = useState(quantity(plan?.allowance || undefined));
  const [left, setLeft] = useState(quantity(plan?.remaining));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [submitted, setSubmitted] = useState(0);
  const fields = useRef<HTMLDivElement>(null);
  const saving = useRef(false);
  const mounted = useRef(false);
  const errorRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => { if (error) errorRef.current?.focus(); }, [error]);
  useEffect(() => {
    if (submitted) fields.current?.querySelector<HTMLInputElement>('input[aria-invalid="true"]')?.focus();
  }, [submitted]);

  const nameError = !name.trim() ? t.required :
    new TextEncoder().encode(name.trim()).length > 100 ? copy.nameError : "";
  const usd = unit === "usd";
  const invalid = (raw: string) => {
    const value = raw.trim();
    if (!value) return "";
    if (usd)
      return /^(?:\d+(?:\.\d{0,6})?|\.\d{1,6})$/.test(value) && Number(value) <= 1e9 ? "" : copy.usdError;
    return /^\d+$/.test(value) && Number(value) <= 1e12 ? "" : copy.integerError;
  };
  const totalError = invalid(total);
  const leftError = invalid(left) || (!totalError && Number(total) > 0 && Number(left) > Number(total) ? copy.over : "");
  const dateError = date && (!/^\d{4}-\d\d-\d\d$/.test(date) || date.startsWith("0000")) ? copy.dateError : "";
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    event.stopPropagation();
    if (saving.current) return;
    setSubmitted((n) => n + 1);
    setError("");
    if (nameError || totalError || leftError || dateError || !event.currentTarget.reportValidity()) return;
    saving.current = true;
    setBusy(true);
    try {
      await onSave({
        id: plan?.id ?? "", name: name.trim(), kind, unit, next_date: date,
        archived,
        allowance: Number(total),
        ...(left.trim() ? { remaining: Number(left) } : {}),
      });
      if (mounted.current) onClose();
    } catch (e) {
      if (mounted.current) setError(errorMessage(e));
      else addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      saving.current = false;
      if (mounted.current) setBusy(false);
    }
  }
  const errors = (message: string) => ({
    isInvalid: submitted > 0 && !!message,
    errorMessage: submitted ? message : undefined,
  });
  return (
    <Dialog isOpen onClose={() => { if (!saving.current) onClose(); }} title={plan ? copy.edit : copy.add}
      description={copy.help} size="lg" className="rp-management-modal max-h-[88dvh]"
      classNames={{ body: "rp-management-modal-body", footer: "rp-management-modal-footer" }}
      onSubmit={submit}
      footer={<>
        <Button variant="light" isDisabled={busy} onPress={onClose}>{t.cancel}</Button>
        <BusyButton type="submit" busy={busy}>{plan ? t.save : copy.add}</BusyButton>
      </>}
    >
      {error && <ErrorBox tabIndex={-1} ref={errorRef} message={error} />}
      <div className="rp-plan-fields" ref={fields}>
        <Input variant="bordered" autoFocus isRequired label={copy.name} value={name}
          onValueChange={setName} {...errors(nameError)} />
        <Select variant="bordered" label={copy.kind} selectedKeys={[kind]} disallowEmptySelection
          onChange={(e) => setKind(e.target.value as UpstreamPlan["kind"])}>
          {kinds.map((v) => <SelectItem key={v}>{copy[v]}</SelectItem>)}
        </Select>
        <Input variant="bordered" type="date" label={kind === "monthly" ? copy.renew : copy.expires}
          value={date} onValueChange={setDate} {...errors(dateError)} />
        <Select variant="bordered" label={copy.unit} selectedKeys={[unit]} disallowEmptySelection
          onChange={(e) => setUnit(e.target.value as UpstreamPlan["unit"])}>
          {units.map((v) => <SelectItem key={v}>{copy[v]}</SelectItem>)}
        </Select>
        <Input variant="bordered" label={copy.allowance} inputMode={usd ? "decimal" : "numeric"}
          value={total} onValueChange={setTotal} {...errors(totalError)} />
        <Input variant="bordered" label={copy.remaining} inputMode={usd ? "decimal" : "numeric"}
          value={left} onValueChange={setLeft} {...errors(leftError)} />
      </div>
      <p className="rp-plans-help">{copy.note}</p>
      {plan && (
        <div className="mt-3 space-y-2">
          <Checkbox size="sm" isSelected={archived} onValueChange={setArchived}>
            {copy.archive}
          </Checkbox>
          {archived && <p className="rp-plans-help">{copy.archiveHelp}</p>}
        </div>
      )}
    </Dialog>
  );
}

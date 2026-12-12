"use client";

import Link from "next/link";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Button, Checkbox, Input, Select, SelectItem, addToast } from "@heroui/react";
import { ArrowLeftRight, ArrowRight, Edit3, Plus, Users } from "lucide-react";
import { t, up } from "@/i18n";
import { api, ApiError, errorMessage } from "@/lib/api";
import { backupVendors, isBackup } from "@/lib/backups";
import { count, moneyExact } from "@/lib/format";
import { planDateStatus } from "@/lib/plan-status";
import type { Credential, Endpoint, UpstreamAccount, UpstreamPlan } from "@/lib/types";
import { officialVendor, vendorLabels } from "@/lib/vendors";
import { useConsole } from "./console-provider";
import { BusyButton, DataTable, Dialog, Empty, ErrorBanner, ErrorBox, IconButton, Status, useUrlState } from "./shared";
import { VendorMark } from "./vendor-mark";

const accountsPath = "/api/admin/upstream-accounts";
const plansHref = "/app/upstreams?tab=plans";
const kinds = ["unknown", "personal", "organization"] as const;
const defaults = { key: "" };

// A compatible API protocol alone does not establish a billing provider.
function accountVendor(host: Endpoint) {
  return isBackup(host) ? host.vendor : officialVendor(host) ?? "custom:" + host.id;
}

export function accountProviders(endpoints: Endpoint[]) {
  const options = new Map(Object.entries(vendorLabels()));
  for (const { id, name } of backupVendors) options.set(id, name);
  for (const host of endpoints) {
    const vendor = accountVendor(host);
    if (vendor?.startsWith("custom:")) options.set(vendor, up.accountsUi.custom + " · " + host.name);
  }
  return options;
}

function PlanBalance({ plan }: { plan: UpstreamPlan }) {
  const copy = up.plansUi;
  const amount = (v: number) => plan.unit === "usd" ? moneyExact(Math.round(v * 1e6)) : count(v);
  const date = planDateStatus(plan);
  const monthly = plan.kind === "monthly";
  return (
    <div className="rp-account-plan">
      <strong>{plan.name}</strong>
      {plan.archived ? <small>{copy.archived}</small> : (
        <>
          <span className="rp-plan-amount" data-empty={plan.remaining === 0}>
            {copy.remaining}{" "}
            <strong>{plan.remaining == null ? copy.unknown : amount(plan.remaining)}</strong>
            {plan.allowance > 0 && " / " + amount(plan.allowance)}{" "}{copy[plan.unit]}
          </span>
          <small>
            {copy[plan.kind]}
            {plan.next_date && <> · {monthly ? copy.renew : copy.expires} <time dateTime={plan.next_date}>{plan.next_date}</time></>}
          </small>
          {date === "expired" ? (
            <Status tone={monthly ? "warning" : "danger"} label={monthly ? copy.verify : copy.expired} />
          ) : date === "soon" && <Status tone="warning" label={monthly ? copy.renewalSoon : copy.soon} />}
        </>
      )}
    </div>
  );
}

function KeyName({ credential, project, workspace }: { credential: Credential; project?: string; workspace?: boolean }) {
  return (
    <div className="rp-account-key">
      <strong>{credential.name}</strong>
      <small>
        <code>{credential.masked_key || credential.id}</code>
        {!credential.enabled && " · " + t.disabled}
      </small>
      {project && <small>{workspace ? up.accountsUi.workspace : up.accountsUi.project} <code>{project}</code></small>}
    </div>
  );
}

export function UpstreamAccounts() {
  const copy = up.accountsUi;
  const { state } = useConsole();
  const accounts = state.upstream_accounts ?? [];
  const credentials = state.credentials ?? [];
  const endpoints = state.endpoints ?? [];
  const plans = state.upstream_plans ?? [];
  const vendors = accountProviders(endpoints);
  const hosts = new Map(endpoints.map((host) => [host.id, host]));
  const keys = new Map(credentials.map((key) => [key.id, key]));
  const byPlan = new Map(plans.map((plan) => [plan.id, plan]));
  const keyOwners = new Map<string, UpstreamAccount>();
  const planOwners = new Map<string, UpstreamAccount>();
  for (const account of accounts) {
    for (const member of account.members ?? []) keyOwners.set(member.credential_id, account);
    for (const id of account.plan_ids ?? []) planOwners.set(id, account);
  }
  const unassigned = credentials.filter((key) => !keyOwners.has(key.id));
  const [query, setQuery] = useUrlState(defaults);
  const [editing, setEditing] = useState<{ account?: UpstreamAccount; forKey?: Credential } | null>(null);
  const [created, setCreated] = useState("");
  const selected = keys.get(query.key);
  const host = selected && hosts.get(selected.endpoint_id);
  const vendor = host && accountVendor(host);
  const assign = (key: string) => {
    setCreated("");
    setQuery({ key });
  };
  const add = (
    <Button color="primary" startContent={<Plus size={15} />} onPress={() => setEditing({})}>
      {copy.add}
    </Button>
  );
  const empty = !accounts.length && !unassigned.length;
  return (
    <section className="rp-accounts" aria-label={copy.title}>
      <div className="rp-accounts-heading">
        <h2>{copy.title} <span>{count(accounts.length)}</span></h2>
        <Link className="rp-account-link" href={plansHref}>{copy.managePlans} <ArrowRight size={14} aria-hidden /></Link>
        {!empty && add}
      </div>
      {!empty && <p className="rp-accounts-help">{copy.help}</p>}
      {query.key && !vendor && <ErrorBanner message={copy.missing} onDismiss={() => assign("")} />}
      {accounts.length ? (
        <DataTable
          dense caption={copy.title} pageSize={20}
          rowKeys={accounts.map((account) => account.id)}
          columns={[copy.account, up.billingSource, up.credentialsColumn, t.actions]}
          rows={accounts.map((account) => [
            <div key="account" className="rp-account-info">
              <strong>{account.name}</strong>
              <span><VendorMark provider={account.vendor} />{vendors.get(account.vendor) ?? account.vendor}</span>
              <small>{copy[account.kind]}{account.discovered && " · " + copy.discovered}</small>
            </div>,
            <div key="billing" className="rp-account-billing">
              {account.metered ? <Status tone="positive" label={copy.metered} /> : <small>{copy.unconfirmed}</small>}
              {/* A plan is shared by its keys. Keep different units and renewal periods separate. */}
              {Array.from(new Set(account.plan_ids)).map((id) => {
                const plan = byPlan.get(id);
                return plan ? <PlanBalance key={id} plan={plan} /> : <small key={id}>{up.planUnavailable}</small>;
              })}
            </div>,
            <div key="keys" className="rp-account-members">
              {!account.members?.length && <small>{copy.noKeys}</small>}
              {account.members?.map(({ credential_id: id, project_ref }) => {
                const credential = keys.get(id);
                return credential ? (
                  <div className="rp-account-member" key={id}>
                    <KeyName credential={credential} project={project_ref} workspace={account.vendor === "anthropic"} />
                    <IconButton label={copy.change} ariaLabel={copy.change + " · " + credential.name} onPress={() => assign(id)}>
                      <ArrowLeftRight size={15} />
                    </IconButton>
                  </div>
                ) : <small key={id}>{id}</small>;
              })}
            </div>,
            <div key="actions" className="rp-account-actions">
              <Link className="rp-account-link" href={"/app/upstreams?tab=usage&account=" + encodeURIComponent(account.id)}
                aria-label={up.usageTab + " · " + account.name}>
                {up.usageTab} <ArrowRight size={14} aria-hidden />
              </Link>
              <IconButton label={copy.edit} ariaLabel={copy.edit + " · " + account.name} onPress={() => setEditing({ account })}>
                <Edit3 size={16} />
              </IconButton>
            </div>,
          ])}
          empty={<span />}
        />
      ) : empty ? (
        <Empty icon={<Users size={22} />} title={copy.empty} body={copy.emptyHelp} action={add} />
      ) : null}
      {unassigned.length > 0 && (
        <>
          <div className="rp-accounts-heading">
            <h2>{copy.unassignedKeys} <span>{count(unassigned.length)}</span></h2>
          </div>
          <DataTable
            dense caption={copy.unassignedKeys} pageSize={20}
            rowKeys={unassigned.map((key) => key.id)}
            columns={[up.usageUi.key, t.endpoint, t.actions]}
            rows={unassigned.map((key) => [
              <KeyName key="name" credential={key} />,
              <div key="host" className="rp-account-host">{hosts.get(key.endpoint_id)?.name ?? t.emptyValue}</div>,
              <button key="assign" type="button" className="rp-account-link"
                aria-label={copy.assign + " · " + key.name} onClick={() => assign(key.id)}>
                {copy.assign} <ArrowRight size={14} aria-hidden />
              </button>,
            ])}
            empty={<span />}
          />
        </>
      )}
      {editing ? (
        <AccountEditor
          account={editing.account} vendors={vendors} plans={plans} owners={planOwners}
          forKey={editing.forKey}
          lockedVendor={editing.forKey ? vendor : undefined}
          onClose={() => setEditing(null)}
          onSaved={(id) => {
            if (editing.forKey) setCreated(id);
            setEditing(null);
          }}
        />
      ) : selected && vendor ? (
        <AssignmentDialog key={selected.id} credential={selected} current={keyOwners.get(selected.id)}
          accounts={accounts.filter((account) => account.vendor === vendor)}
          provider={vendors.get(vendor) ?? vendor} created={created}
          onAdd={() => setEditing({ forKey: selected })} onClose={() => assign("")} />
      ) : null}
    </section>
  );
}

function accountError(e: unknown) {
  if (e instanceof ApiError) {
    const copy = up.accountsUi;
    switch (e.code) {
      case "invalid_upstream_account": return copy.invalid;
      case "invalid_account_plan": return up.planUnavailable;
      case "account_vendor_mismatch": return copy.vendorMismatch;
      case "account_organization_conflict": return copy.organizationConflict;
      case "account_plan_conflict": return copy.planConflict;
      case "not_found": return copy.missing;
    }
  }
  return errorMessage(e);
}

function AccountDialog({
  title, action, disabled, children, onClose, save, onSaved,
}: {
  title: string;
  action: string;
  disabled: boolean;
  children: ReactNode;
  onClose: () => void;
  save: () => Promise<string>;
  onSaved: (id: string) => void;
}) {
  const { refresh } = useConsole();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const saving = useRef(false);
  const mounted = useRef(true);
  const errorRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => { if (error) errorRef.current?.focus(); }, [error]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled || saving.current) return;
    saving.current = true;
    setBusy(true);
    setError("");
    try {
      const id = await save();
      await refresh();
      addToast({ title: t.saved, color: "success", timeout: 2000, classNames: { base: "rp-upstream-saved" } });
      if (mounted.current) onSaved(id);
    } catch (e) {
      if (mounted.current) setError(accountError(e));
      else addToast({ title: accountError(e), color: "danger" });
    } finally {
      saving.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <Dialog isOpen title={title} onClose={() => { if (!saving.current) onClose(); }} onSubmit={submit}
      size="lg" className="rp-management-modal max-h-[88dvh]"
      classNames={{ body: "rp-management-modal-body", footer: "rp-management-modal-footer" }}
      footer={<>
        <Button variant="light" isDisabled={busy} onPress={onClose}>{t.cancel}</Button>
        <BusyButton type="submit" busy={busy} disabled={disabled}>{action}</BusyButton>
      </>}
    >
      {error && <ErrorBox tabIndex={-1} ref={errorRef} message={error} />}
      <fieldset disabled={busy} className="rp-account-fields">{children}</fieldset>
    </Dialog>
  );
}

function AccountEditor({
  account, vendors, plans, owners, forKey, lockedVendor, onClose, onSaved,
}: {
  account?: UpstreamAccount;
  vendors: Map<string, string>;
  plans: UpstreamPlan[];
  owners: Map<string, UpstreamAccount>;
  forKey?: Credential;
  lockedVendor?: string;
  onClose: () => void;
  onSaved: (id: string) => void;
}) {
  const copy = up.accountsUi;
  const [name, setName] = useState(account?.name ?? "");
  const [vendor, setVendor] = useState(account?.vendor ?? lockedVendor ?? "");
  const [kind, setKind] = useState<UpstreamAccount["kind"]>(account?.kind ?? "unknown");
  const [metered, setMetered] = useState(account?.metered ?? false);
  const [planIds, setPlanIds] = useState(() => new Set(account?.plan_ids));
  const [touched, setTouched] = useState(false);
  const nameError = !name.trim() ? t.required : new TextEncoder().encode(name.trim()).length > 120 ? copy.nameError : "";
  const options = plans.filter((plan) => !plan.archived || account?.plan_ids?.includes(plan.id));

  return (
    <AccountDialog title={account ? copy.edit : copy.add} action={account ? t.save : copy.add}
      disabled={!!nameError || !vendor} onClose={onClose} onSaved={onSaved}
      save={async () => {
        const result = await api<UpstreamAccount>(accountsPath, {
          id: account?.id, name: name.trim(), vendor, kind, metered, plan_ids: [...planIds],
        });
        return result.id;
      }}
    >
      <p className="rp-accounts-help">{forKey ? copy.next.replace("{name}", forKey.name) : copy.billingHelp}</p>
      <Input autoFocus isRequired variant="bordered" label={copy.name} value={name} onValueChange={setName}
        onBlur={() => setTouched(true)} isInvalid={touched && !!nameError} errorMessage={touched ? nameError : undefined} />
      <div className="rp-account-options">
        {account || lockedVendor ? (
          <Input variant="bordered" label={t.provider} isReadOnly value={vendors.get(vendor) ?? vendor} />
        ) : (
          <Select variant="bordered" isRequired disallowEmptySelection label={t.provider}
            selectedKeys={vendor ? [vendor] : []} onChange={(e) => setVendor(e.target.value)}>
            {[...vendors].map(([id, label]) => <SelectItem key={id}>{label}</SelectItem>)}
          </Select>
        )}
        <Select variant="bordered" label={copy.kind} selectedKeys={[kind]} disallowEmptySelection
          onChange={(e) => setKind(e.target.value as UpstreamAccount["kind"])}>
          {kinds.map((value) => <SelectItem key={value}>{copy[value]}</SelectItem>)}
        </Select>
      </div>
      <Checkbox size="sm" isSelected={metered} onValueChange={setMetered}>{copy.confirmMetered}</Checkbox>
      <div className="rp-account-plan-options">
        <div className="rp-accounts-heading">
          <h3>{up.subscriptionsTab}</h3>
          <Link href={plansHref} className="rp-account-link">{copy.managePlans} <ArrowRight size={14} aria-hidden /></Link>
        </div>
        <p className="rp-accounts-help">{options.length ? copy.planHelp : copy.noPlans}</p>
        {options.map((plan) => {
          const owner = owners.get(plan.id);
          const taken = owner && owner.id !== account?.id;
          return (
            <Checkbox key={plan.id} size="sm" isDisabled={taken} isSelected={planIds.has(plan.id)}
              onValueChange={(checked) => setPlanIds((previous) => {
                const next = new Set(previous);
                if (checked) next.add(plan.id);
                else next.delete(plan.id);
                return next;
              })}>
              {plan.name} · {up.plansUi[plan.kind]}
              {plan.archived && " · " + up.plansUi.archived}
              {taken && " · " + copy.ownedBy.replace("{name}", owner.name)}
            </Checkbox>
          );
        })}
      </div>
    </AccountDialog>
  );
}

function AssignmentDialog({
  credential, current, accounts, provider, created, onAdd, onClose,
}: {
  credential: Credential;
  current?: UpstreamAccount;
  accounts: UpstreamAccount[];
  provider: string;
  created: string;
  onAdd: () => void;
  onClose: () => void;
}) {
  const copy = up.accountsUi;
  const [target, setTarget] = useState(created);
  const candidates = accounts.filter((account) => account.id !== current?.id);
  const options = candidates.map((account) => ({
    id: account.id,
    label: account.name + " · " + copy[account.kind] + " · " + account.id.slice(-8),
  }));
  if (current) options.push({ id: "unlink", label: copy.unlink });
  const unlink = target === "unlink";
  const action = unlink ? copy.unlink : current ? copy.move : copy.assign;
  const selected = options.find((option) => option.id === target);

  return (
    <AccountDialog title={current ? copy.change : copy.assign} action={action} disabled={!selected}
      onClose={onClose} onSaved={onClose}
      save={async () => {
        const accountId = unlink ? "" : target;
        await api(accountsPath + "/link", { credential_id: credential.id, account_id: accountId });
        return accountId;
      }}
    >
      <div className="rp-account-assignment">
        <KeyName credential={credential} />
        <p>{provider} · {copy.current} · {current?.name ?? copy.unassigned}</p>
      </div>
      {options.length > 0 && (
        <Select variant="bordered" label={copy.target} selectedKeys={selected ? [selected.id] : []}
          disallowEmptySelection onChange={(e) => setTarget(e.target.value)}>
          {options.map(({ id, label }) => <SelectItem key={id}>{label}</SelectItem>)}
        </Select>
      )}
      {!candidates.length && <p className="rp-accounts-help">{copy.noTarget}</p>}
      <button type="button" className="rp-account-link" onClick={onAdd}>
        <Plus size={15} aria-hidden />{copy.add}
      </button>
      {selected && (
        <div className="rp-account-confirm" aria-live="polite">
          <p>{current?.name ?? copy.unassigned} <ArrowRight size={14} aria-hidden /> {unlink ? copy.unassigned : selected.label}</p>
          <p className="rp-accounts-help">{unlink ? copy.unlinkHelp : copy.moveHelp}</p>
        </div>
      )}
    </AccountDialog>
  );
}

"use client";

import { useEffect, useRef, useState } from "react";
import {
  Accordion,
  AccordionItem,
  Button,
  Chip,
  Input,
  Select,
  SelectItem,
  Switch,
  addToast,
} from "@heroui/react";
import {
  AlertTriangle,
  Check,
  Eye,
  EyeOff,
  Plus,
  RefreshCw,
  KeyRound,
} from "lucide-react";
import { t, lm, ds, up } from "@/i18n";

import { api, dollars, errorMessage } from "@/lib/api";
import { invalidUpstreamKey, sourceLabels } from "@/lib/upstream-keys";
import { count } from "@/lib/format";
import type {
  BillingSource,
  Credential,
  DiscoveredModel,
  Endpoint,
  Proxy,
  UpstreamBalance,
  UpstreamPlan,
} from "@/lib/types";
import {
  deepSeekHost,
  defaultKeyHost,
  isDeepSeekEndpoint,
  vendorLabel,
} from "@/lib/vendors";
import { BusyButton, Dialog, ErrorBox, InfoTip } from "./shared";
import { UpstreamBalanceCell } from "./deepseek";
import { PlanDialog } from "./upstream-plans";

interface CredentialDefaults {
  name: string;
  quota_group: string;
  rpm: number;
  tpm: number;
  max_concurrency: number;
  budget_micros: number;
  priority: number;
  enabled: boolean;
}
interface Discovery {
  status: "verified" | "workspace_required";
  models: DiscoveredModel[];
  workspaces: { id: string; name: string }[];
  workspace_id: string;
  organization_id: string;
  defaults: CredentialDefaults;
  limits_source: "provider" | "default";
  warnings: string[];
  // A DeepSeek key's account balance, when it could be read.
  balance?: UpstreamBalance;
  checked_at: string;
}
interface Values {
  endpoint_id: string;
  secret: string;
  workspace_id: string;
  proxy_id: string;
  name: string;
  quota_group: string;
  rpm: string;
  tpm: string;
  max_concurrency: string;
  budget: string;
  priority: string;
  enabled: boolean;
}
type AdvancedField = Exclude<
  keyof Values,
  "endpoint_id" | "secret" | "workspace_id" | "proxy_id"
>;
const advancedFields: AdvancedField[] = [
  "name",
  "quota_group",
  "rpm",
  "tpm",
  "max_concurrency",
  "budget",
  "priority",
  "enabled",
];
// The ranges the admin API accepts (services/gateway/internal/api/server.go),
// which are narrower than the ones the store stores. A function, not a
// constant: its labels are read in the active locale when the form is built.
const numericFields = () => [
  { key: "rpm", label: t.rpm, min: 1, max: 100000 },
  { key: "tpm", label: t.tpm, min: 1, max: 100000000 },
  { key: "max_concurrency", label: t.concurrency, min: 1, max: 1000 },
  { key: "budget", label: t.budget, min: 0, max: 1000000 },
  { key: "priority", label: t.priority, min: 0, max: 1000 },
] as const;

// Local defaults, as the gateway applies them. DeepSeek publishes no per-key
// limits and limits concurrency per account, so its keys get RPM and TPM
// limits that never throttle before DeepSeek does, 10 concurrent requests,
// which bound the gateway's memory, and no quota group: only the operator
// knows which keys share an account.
function fallback(endpoint?: Endpoint): CredentialDefaults {
  const name = Array.from(
    (endpoint?.name || endpoint?.provider || t.credential).trim(),
  );
  const suffix = ` ${t.credentialNameSuffix}`;
  while (new TextEncoder().encode(name.join("") + suffix).length > 120) name.pop();
  const deepSeek = isDeepSeekEndpoint(endpoint);
  return {
    name: name.join("") + suffix,
    quota_group: deepSeek ? "" : `auto:${endpoint?.id || ""}`,
    rpm: deepSeek ? 10000 : 60,
    tpm: deepSeek ? 100000000 : 100000,
    max_concurrency: 10,
    budget_micros: 0,
    priority: 0,
    enabled: true,
  };
}
function fromDefaults(
  defaults: CredentialDefaults,
): Pick<Values, AdvancedField> {
  return {
    name: defaults.name,
    quota_group: defaults.quota_group,
    rpm: String(defaults.rpm),
    tpm: String(defaults.tpm),
    max_concurrency: String(defaults.max_concurrency),
    budget: String(defaults.budget_micros / 1e6),
    priority: String(defaults.priority),
    enabled: defaults.enabled,
  };
}
// A host's label in the host list: its vendor, then its name, and a mark when
// the host cannot serve.
const hostLabel = (endpoint: Endpoint) =>
  `${vendorLabel(endpoint.provider)} · ${endpoint.name}${
    endpoint.enabled ? "" : ` · ${up.hostDisabledSuffix}`
  }`;

export function CredentialForm({
  credential,
  credentials = [],
  plans,
  initialPlanId,
  onSavePlan,
  endpoints,
  proxies,
  onSave,
  onClose,
  onAddHost,
}: {
  credential?: Credential;
  credentials?: Credential[];
  plans: UpstreamPlan[];
  initialPlanId?: string;
  onSavePlan: (plan: UpstreamPlan) => Promise<UpstreamPlan>;
  endpoints: Endpoint[];
  proxies: Proxy[];
  onSave: (body: unknown) => Promise<void>;
  onClose: () => void;
  onAddHost: () => void;
}) {
  const initialEndpoint =
    endpoints.find((endpoint) => endpoint.id === credential?.endpoint_id) ||
    defaultKeyHost(endpoints);
  const [values, setValues] = useState<Values>(() => ({
    ...fromDefaults(credential || fallback(initialEndpoint)),
    endpoint_id: credential?.endpoint_id || initialEndpoint?.id || "",
    secret: "",
    workspace_id: credential?.workspace_id || "",
    proxy_id: credential?.proxy_id || "direct",
  }));
  const [result, setResult] = useState<Discovery | null>(null);
  const [workspaces, setWorkspaces] = useState<Discovery["workspaces"]>([]);
  const [workspaceRequired, setWorkspaceRequired] = useState(false);
  const [phase, setPhase] = useState<"idle" | "verify" | "save">("idle");
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [reveal, setReveal] = useState(false);
  const sourceEdited = useRef(false);
  const [source, setSource] = useState<BillingSource>(
    credential?.billing_source ?? (!credential && initialPlanId ? "plan_credits" : "unclassified"),
  );
  const [planId, setPlanId] = useState((credential ? credential.plan_id : initialPlanId) ?? "");
  const [creatingPlan, setCreatingPlan] = useState(false);
  const [createdPlan, setCreatedPlan] = useState<UpstreamPlan | null>(null);
  const availablePlans = createdPlan && !plans.some((plan) => plan.id === createdPlan.id)
    ? [createdPlan, ...plans] : plans;
  const errorElement = useRef<HTMLDivElement | null>(null);
  const fieldsElement = useRef<HTMLDivElement | null>(null);
  const [errors, setErrors] = useState<Partial<Record<keyof Values, string>>>(
    {},
  );
  const [advanced, setAdvanced] = useState(false);
  const [imported, setImported] = useState(false);
  const [slow, setSlow] = useState(false);
  const touched = useRef(new Set<keyof Values>());
  const pending = useRef<AbortController | null>(null);
  const revision = useRef(0);
  const busy = useRef(false);
  const autoWorkspace = useRef(false);
  const mounted = useRef(true);
  const endpoint = endpoints.find((item) => item.id === values.endpoint_id);
  const savedHost = credential
    ? endpoints.find((item) => item.id === credential.endpoint_id)
    : undefined;
  const proxy = proxies.find((item) => item.id === values.proxy_id);
  // Enabled hosts first, so the disabled ones are a deliberate choice.
  const hostChoices = [...endpoints].sort(
    (a, b) => Number(b.enabled) - Number(a.enabled),
  );
  // Anthropic workspaces exist only on Anthropic's own API, never on
  // DeepSeek's Anthropic format.
  const anthropic = endpoint?.provider === "anthropic" && !deepSeekHost(endpoint.base_url);
  const deepSeek = isDeepSeekEndpoint(endpoint);
  // Keys of one DeepSeek account belong in one group, each account its own.
  const sharedGroup =
    deepSeek &&
    !!values.quota_group.trim() &&
    credentials.some(
      (other) =>
        other.id !== credential?.id &&
        other.quota_group === values.quota_group.trim() &&
        isDeepSeekEndpoint(endpoints.find((item) => item.id === other.endpoint_id)),
    );
  const verified = result?.status === "verified";
  const saving = phase === "save";
  const secretRequired =
    !credential || credential.endpoint_id !== values.endpoint_id;

  useEffect(() => {
    if (error) {
      errorElement.current?.scrollIntoView({ block: "nearest" });
      // A failed write says what failed and takes the focus (plan 6.2).
      errorElement.current?.focus({ preventScroll: true });
    }
  }, [error]);

  // A field that fails validation takes the focus, and a field inside a
  // collapsed section is mounted by the same commit that opens it.
  useEffect(() => {
    if (!Object.keys(errors).length) return;
    const invalid = fieldsElement.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    invalid?.focus({ preventScroll: true });
    invalid?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);

  // Strict Mode unmounts and remounts every component once in development, so
  // the flag has to be set again by the effect itself; otherwise it stays
  // false and neither the close nor the error ever happens.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      revision.current += 1;
      pending.current?.abort();
    };
  }, []);
  useEffect(() => {
    if (phase === "idle") return;
    const timer = setTimeout(() => setSlow(true), 10000);
    return () => clearTimeout(timer);
  }, [phase]);

  // Escape and Close stay available while a request is in flight: a check is
  // abandoned, and a save finishes in the background and reports by toast.
  function close() {
    pending.current?.abort();
    onClose();
  }
  function cancelRequest() {
    revision.current += 1;
    pending.current?.abort();
    pending.current = null;
    busy.current = false;
    setPhase("idle");
    setSlow(false);
    setError(t.credentialDiscoveryInterrupted);
  }
  function mergeUntouched(current: Values, defaults: CredentialDefaults) {
    const next = { ...current };
    const suggested = fromDefaults(defaults);
    for (const field of advancedFields) {
      if (!touched.current.has(field))
        Object.assign(next, { [field]: suggested[field] });
    }
    return next;
  }
  function update<K extends keyof Values>(key: K, value: Values[K]) {
    if (key === "endpoint_id" && value === values.endpoint_id) return;
    if (key === "endpoint_id") {
      setReveal(false);
      if (credential || values.secret.trim()) {
        sourceEdited.current = false;
        const original = value === credential?.endpoint_id;
        setSource(original ? credential?.billing_source ?? "unclassified" : "unclassified");
        setPlanId(original ? credential?.plan_id ?? "" : "");
      }
    }
    if (key === "secret" && !sourceEdited.current && credential && values.endpoint_id === credential.endpoint_id) {
      if (!values.secret.trim() && String(value).trim()) {
        setSource("unclassified");
        setPlanId("");
      }
      if (!String(value).trim()) {
        setSource(credential.billing_source ?? "unclassified");
        setPlanId(credential.plan_id ?? "");
      }
    }
    touched.current.add(key);
    const clearDiscoveredWorkspace = key === "secret" && autoWorkspace.current;
    if (
      key === "workspace_id" ||
      key === "endpoint_id" ||
      clearDiscoveredWorkspace
    )
      autoWorkspace.current = false;
    const identityChanged = [
      "endpoint_id",
      "secret",
      "workspace_id",
      "proxy_id",
    ].includes(key);
    if (identityChanged) {
      revision.current += 1;
      pending.current?.abort();
      pending.current = null;
      busy.current = false;
      setPhase("idle");
      setSlow(false);
      setResult(null);
      setImported(false);
      setStatus("");
      if (key !== "workspace_id") {
        setWorkspaces([]);
        setWorkspaceRequired(false);
      }
    }
    setError("");
    setErrors((current) => ({ ...current, [key]: undefined }));
    setValues((current) => {
      let next = { ...current, [key]: value };
      if (key === "endpoint_id") next.secret = "";
      if (key === "endpoint_id" || clearDiscoveredWorkspace)
        next.workspace_id = "";
      if (identityChanged && !credential)
        next = mergeUntouched(
          next,
          fallback(endpoints.find((item) => item.id === next.endpoint_id)),
        );
      return next;
    });
  }
  function validate(manual: boolean) {
    const next: Partial<Record<keyof Values, string>> = {};
    if (!endpoint) next.endpoint_id = t.required;
    if (invalidUpstreamKey(values.secret)) next.secret = up.invalidKey;
    if (secretRequired && !values.secret.trim())
      next.secret = credential
        ? t.credentialChangedHostSecret
        : t.secretRequired;
    const workspace = values.workspace_id.trim();
    if (
      anthropic &&
      workspace &&
      (workspace.length > 128 || !/^wrkspc_[A-Za-z0-9]+$/.test(workspace))
    )
      next.workspace_id = t.invalidAnthropicWorkspace;
    if (anthropic && workspaceRequired && !workspace)
      next.workspace_id = t.credentialWorkspaceSelect;
    if (manual) {
      if (!values.name.trim()) next.name = t.required;
      if (!deepSeek && !values.quota_group.trim()) next.quota_group = t.required;
      for (const field of numericFields()) {
        const value = Number(values[field.key]);
        if (
          !values[field.key].trim() ||
          !Number.isFinite(value) ||
          value < field.min ||
          value > field.max ||
          (field.key !== "budget" && !Number.isInteger(value))
        )
          next[field.key] = t.credentialInvalidLimit;
      }
      if (!next.budget && !/^(?:\d+(?:\.\d{0,6})?|\.\d{1,6})$/.test(values.budget.trim()))
        next.budget = up.budgetPrecision;
    }
    setErrors(next);
    if (
      Object.keys(next).some(
        (key) =>
          advancedFields.includes(key as AdvancedField) ||
          (key === "workspace_id" && !workspaceRequired),
      )
    )
      setAdvanced(true);
    return !Object.keys(next).length;
  }
  async function verify() {
    if (busy.current || !validate(false)) return;
    const version = ++revision.current;
    const controller = new AbortController();
    pending.current = controller;
    busy.current = true;
    setPhase("verify");
    setSlow(false);
    setError("");
    setStatus("");
    setResult(null);
    setImported(false);
    try {
      const data = await api<Discovery>(
        "/api/admin/credentials/discover",
        {
          ...(credential ? { id: credential.id } : {}),
          endpoint_id: values.endpoint_id,
          secret: values.secret.trim(),
          workspace_id: anthropic ? values.workspace_id.trim() : "",
          proxy_id: values.proxy_id === "direct" ? "" : values.proxy_id,
        },
        "POST",
        controller.signal,
      );
      if (version !== revision.current) return;
      if (data.status !== "verified" && data.status !== "workspace_required")
        throw new Error(t.credentialDiscoveryInvalid);
      setWorkspaces(data.workspaces || []);
      setWorkspaceRequired(data.status === "workspace_required");
      setResult(data);
      setStatus(
        data.status === "verified"
          ? up.verifiedStatus.replace("{count}", count(data.models.length))
          : up.verifiedStatusWorkspace,
      );
      if (data.status === "verified") {
        autoWorkspace.current = Boolean(
          anthropic &&
            data.workspace_id &&
            (autoWorkspace.current ||
              !values.workspace_id.trim() ||
              data.workspace_id !== values.workspace_id.trim()),
        );
        setValues((current) => ({
          ...(credential ? current : mergeUntouched(current, data.defaults)),
          workspace_id: anthropic ? data.workspace_id || "" : "",
        }));
      }
    } catch (failure) {
      if (version === revision.current)
        setError(
          controller.signal.aborted
            ? t.credentialDiscoveryInterrupted
            : errorMessage(failure),
        );
    } finally {
      if (version === revision.current) {
        busy.current = false;
        pending.current = null;
        setPhase("idle");
        setSlow(false);
      }
    }
  }
  async function save() {
    if (busy.current || !validate(true)) return;
    busy.current = true;
    setPhase("save");
    setSlow(false);
    setError("");
    try {
      await onSave({
        ...(credential || {}),
        billing_source: source,
        plan_id: source === "plan_credits" ? planId : "",
        name: values.name.trim(),
        endpoint_id: values.endpoint_id,
        secret: values.secret.trim(),
        workspace_id: anthropic ? values.workspace_id.trim() : "",
        proxy_id: values.proxy_id === "direct" ? "" : values.proxy_id,
        quota_group: values.quota_group.trim(),
        rpm: Number(values.rpm),
        tpm: Number(values.tpm),
        max_concurrency: Number(values.max_concurrency),
        budget_micros: dollars(values.budget),
        priority: Number(values.priority),
        enabled: values.enabled,
      });
      if (mounted.current) onClose();
    } catch (failure) {
      // A dialog closed while the save was in flight still reports.
      if (mounted.current) setError(errorMessage(failure));
      else addToast({ title: errorMessage(failure), color: "danger" });
    } finally {
      if (mounted.current) {
        busy.current = false;
        setPhase("idle");
        setSlow(false);
      }
    }
  }
  function importLimits() {
    if (!result || !verified) return;
    const fields = ["quota_group", "rpm", "tpm", "max_concurrency"] as const;
    const suggested = fromDefaults(result.defaults);
    fields.forEach((field) => touched.current.add(field));
    if (!result.defaults.enabled) touched.current.add("enabled");
    setValues((current) => ({
      ...current,
      ...Object.fromEntries(fields.map((field) => [field, suggested[field]])),
      enabled: result.defaults.enabled ? current.enabled : false,
    }));
    setImported(true);
  }
  const workspaceControl = workspaces.length ? (
    <Select
      label={t.anthropicWorkspaceID}
      selectedKeys={values.workspace_id ? [values.workspace_id] : []}
      onChange={(event) => update("workspace_id", event.target.value)}
      description={t.credentialWorkspaceSelect}
      disallowEmptySelection
      isInvalid={!!errors.workspace_id}
      errorMessage={errors.workspace_id}
    >
      {workspaces.map((workspace) => (
        <SelectItem
          key={workspace.id}
          textValue={workspace.name || workspace.id}
          description={workspace.id}
        >
          {workspace.name || workspace.id}
        </SelectItem>
      ))}
    </Select>
  ) : (
    <Input
      label={t.anthropicWorkspaceID}
      value={values.workspace_id}
      onValueChange={(value) => update("workspace_id", value)}
      placeholder="wrkspc_…"
      description={t.anthropicWorkspaceHelp}
      isReadOnly={saving}
      isInvalid={!!errors.workspace_id}
      errorMessage={errors.workspace_id}
    />
  );

  if (creatingPlan) {
    return (
      <PlanDialog
        onClose={() => setCreatingPlan(false)}
        onSave={async (plan) => {
          const item = await onSavePlan(plan);
          sourceEdited.current = true;
          setCreatedPlan(item);
          setSource("plan_credits");
          setPlanId(item.id);
        }}
      />
    );
  }
  return (
    <Dialog
      isOpen
      onClose={close}
      size="2xl"
      title={credential ? credential.name : up.credentialAddTitle}
      eyebrow={
        <>
          <KeyRound size={14} />
          {up.credentialEyebrow}
        </>
      }
      description={credential ? t.credentialEditIntro : up.credentialAddIntro}
      className="rp-upstream-dialog"
      classNames={{ body: "gap-4" }}
      onSubmit={(event) => {
        event.preventDefault();
        void (credential || verified ? save() : verify());
      }}
      footer={
        <>
          {!credential && !verified && !!endpoints.length && (
            <BusyButton
              type="button"
              variant="bordered"
              color="default"
              busy={saving || phase === "verify"}
              onPress={() => void save()}
            >
              {t.credentialSaveUnverified}
            </BusyButton>
          )}
          {credential && !verified && !!endpoints.length && (
            <BusyButton
              type="button"
              variant="bordered"
              color="default"
              busy={phase === "verify"}
              onPress={() => void verify()}
            >
              {t.credentialVerifyKey}
            </BusyButton>
          )}
          <Button variant="light" onPress={close}>
            {t.cancel}
          </Button>
          {!!endpoints.length && (
            <BusyButton
              type="submit"
              color="primary"
              busy={credential ? saving : phase !== "idle"}
            >
              {credential ? t.save : verified ? t.addCredential : t.credentialVerifyKey}
            </BusyButton>
          )}
        </>
      }
    >
      {/* One polite line says what the last check found; the model list below
          it is not a live region. */}
      <p role="status" aria-live="polite" className="sr-only">
        {status}
      </p>
      {error && (
        <div ref={errorElement} tabIndex={-1} className="rp-upstream-error">
          <ErrorBox message={error} />
        </div>
      )}
      <div ref={fieldsElement} className="flex flex-col gap-4">
        {!endpoints.length ? (
          <div className="rounded-[3px] border border-default-200 p-4">
            <p className="text-sm leading-6 text-default-500">
              {t.noHostsBody}
            </p>
            <Button className="mt-3" variant="flat" onPress={onAddHost}>
              {t.addHost}
            </Button>
          </div>
        ) : (
          <>
            {credential && (
              <dl className="rp-upstream-summary-list">
                <dt>{up.credentialSummaryHost}</dt>
                <dd>{savedHost ? hostLabel(savedHost) : credential.endpoint_id}</dd>
                <dt>{up.credentialSummarySecret}</dt>
                <dd>
                  <code className="text-xs">{credential.masked_key}</code>
                </dd>
                <dt>{up.credentialSummaryID}</dt>
                <dd>
                  <code className="text-xs">{credential.id}</code>
                </dd>
              </dl>
            )}
            <p className="rp-form-legend">
              <span aria-hidden="true">*</span>
              {t.requiredLegend}
            </p>
            <Select
              autoFocus
              label={t.credentialPlatformHost}
              variant="bordered"
              isRequired
              disallowEmptySelection
              selectedKeys={values.endpoint_id ? [values.endpoint_id] : []}
              onChange={(event) => update("endpoint_id", event.target.value)}
              description={
                endpoint && !endpoint.enabled
                  ? undefined
                  : deepSeek
                    ? ds.hostFormats
                    : endpoint?.base_url
              }
              isDisabled={saving}
              isInvalid={!!errors.endpoint_id}
              errorMessage={errors.endpoint_id}
            >
              {hostChoices.map((item) => (
                <SelectItem
                  key={item.id}
                  textValue={hostLabel(item)}
                  description={isDeepSeekEndpoint(item) ? ds.hostFormats : item.base_url}
                >
                  {hostLabel(item)}
                </SelectItem>
              ))}
            </Select>
            {endpoint && !endpoint.enabled && (
              <p className="rp-upstream-warning">
                <AlertTriangle size={14} strokeWidth={1.7} aria-hidden="true" />
                <span>{up.hostDisabledWarning}</span>
              </p>
            )}
            <Input
              label={credential ? t.rotateSecret : t.secret}
              variant="bordered"
              type={reveal ? "text" : "password"}
              autoComplete="new-password"
              isRequired={secretRequired}
              value={values.secret}
              onValueChange={(value) => update("secret", value)}
              description={
                credential
                  ? credential.endpoint_id !== values.endpoint_id
                    ? t.credentialChangedHostSecret
                    : t.preserveSecret
                  : `${t.protectedSecret} · ${up.apiKeyOnly}`
              }
              endContent={
                <button
                  type="button"
                  className="rp-upstream-reveal"
                  aria-label={reveal ? up.hideSecret : up.revealSecret}
                  aria-pressed={reveal}
                  onClick={() => setReveal((current) => !current)}
                >
                  {reveal ? <EyeOff size={15} /> : <Eye size={15} />}
                </button>
              }
              isDisabled={saving}
              isInvalid={!!errors.secret}
              errorMessage={errors.secret}
            />
            <Select
              label={up.billingSource}
              variant="bordered"
              isDisabled={saving}
              disallowEmptySelection
              selectedKeys={[source]}
              onChange={(event) => {
                sourceEdited.current = true;
                setSource(event.target.value as BillingSource);
                if (event.target.value !== "plan_credits") setPlanId("");
              }}
              description={source === "plan_credits" ? up.planSelectorHelp : up.sourceHelp}
            >
              {Object.entries(sourceLabels()).map(([key, label]) => (
                <SelectItem key={key}>{label}</SelectItem>
              ))}
            </Select>
            {source === "plan_credits" && (
              <div className="rp-plan-binding">
                <Select
                  label={up.planBinding}
                  variant="bordered"
                  isDisabled={saving}
                  disallowEmptySelection
                  selectedKeys={[planId || "none"]}
                  onChange={(event) => {
                    sourceEdited.current = true;
                    setPlanId(event.target.value === "none" ? "" : event.target.value);
                  }}
                  description={up.planBindingHelp}
                >
                  {[
                    { id: "none", name: up.noPlanBinding },
                    ...availablePlans.filter((plan) => !plan.archived || plan.id === planId).map((plan) => ({
                      id: plan.id,
                      name: [plan.name, up.plansUi[plan.kind], plan.archived ? up.plansUi.archived : plan.next_date].filter(Boolean).join(" · "),
                    })),
                  ].map((item) => <SelectItem key={item.id}>{item.name}</SelectItem>)}
                </Select>
                <Button
                  type="button"
                  variant="light"
                  size="sm"
                  isDisabled={phase !== "idle"}
                  startContent={<Plus size={14} />}
                  onPress={() => { setReveal(false); setCreatingPlan(true); }}
                >
                  {up.addPlanInline}
                </Button>
                {createdPlan?.id === planId && (
                  <p role="status" className="col-span-full text-xs text-success-700">{up.plansUi.added}</p>
                )}
              </div>
            )}
            {anthropic && workspaceRequired && (
              <div className="space-y-3 rounded-[3px] border border-warning-200 bg-warning-50 p-4">
                <p className="text-sm leading-6">
                  {t.credentialWorkspaceRequired}
                </p>
                {workspaceControl}
              </div>
            )}
            {verified && result && (
              <section className="rp-management-verified space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Chip radius="sm"
                    color="success"
                    variant="flat"
                    size="sm"
                    startContent={<Check size={14} />}
                  >
                    {t.credentialMetadataVerified}
                  </Chip>
                  <BusyButton
                    type="button"
                    variant="light"
                    size="sm"
                    color="default"
                    onPress={() => void verify()}
                    busy={phase === "verify" || saving}
                    startContent={<RefreshCw size={14} />}
                  >
                    {t.credentialRecheck}
                  </BusyButton>
                </div>
                <div className="rp-management-discovery-count">
                  <strong>{count(result.models.length)}</strong><span>{t.credentialModelsFound}</span>
                  <p className="mt-1 text-xs leading-5 text-default-500">
                    {t.credentialModelsMetadataOnly}
                  </p>
                </div>
                {!!result.models.length && (
                  <ul
                    aria-label={t.credentialAvailableModels}
                    className="rp-management-discovered-list"
                  >
                    {result.models.map((model) => (
                      <li
                        key={model.id}
                        className="flex flex-wrap justify-between gap-x-3 gap-y-1 text-xs"
                      >
                        <span>{model.name || model.id}</span>
                        <code className="break-all text-default-500">
                          {model.id}
                        </code>
                        {deepSeek && (
                          <span className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 text-default-500">
                            {!!model.max_output_tokens && (
                              <span>{ds.discoveredOutput.replace("{tokens}", count(model.max_output_tokens))}</span>
                            )}
                            {!!model.context_window && (
                              <span>{ds.discoveredContext.replace("{tokens}", count(model.context_window))}</span>
                            )}
                            {model.input_modalities?.includes("image") && (
                              <Chip radius="sm" size="sm" variant="flat">{ds.discoveredImages}</Chip>
                            )}
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                <div className="rp-management-discovered-limits">
                  <p className="text-xs font-medium">
                    {result.limits_source === "provider"
                      ? t.credentialProviderLimits
                      : t.credentialDefaultLimits}
                  </p>
                  <div className="rp-management-limit-values">
                    <div><strong>{count(result.defaults.rpm)}</strong><span>RPM</span></div>
                    <div><strong>{count(result.defaults.tpm)}</strong><span>TPM</span></div>
                    {deepSeek && <div><strong>{count(result.defaults.max_concurrency)}</strong><span>{t.concurrency}</span></div>}
                  </div>
                  {/* The gateway's warnings below say why a DeepSeek key
                      has local limits; Advanced settings say the rest. */}
                  <p className="mt-2 text-xs leading-5 text-default-500">
                    {credential
                      ? t.credentialEditPreserved
                      : t.credentialUntouchedDefaults}
                  </p>
                  {credential && (
                    <>
                      <Button
                        type="button"
                        className="mt-2"
                        variant="bordered"
                        size="sm"
                        onPress={importLimits}
                        isDisabled={saving}
                      >
                        {imported
                          ? t.credentialLimitsImported
                          : t.credentialImportLimits}
                      </Button>
                      <p className="mt-2 text-xs leading-5 text-default-500">
                        {t.credentialImportLimitsHelp}
                      </p>
                    </>
                  )}
                </div>
                {deepSeek && result.balance && (
                  <div className="rp-management-discovered-limits">
                    <p className="mb-2 text-xs font-medium">{ds.balanceLabel}</p>
                    <UpstreamBalanceCell balance={result.balance} loading={false} />
                  </div>
                )}
                {!!result.warnings?.length && (
                  <ul className="space-y-1 text-xs leading-5 text-default-500">
                    {result.warnings.map((warning, index) => (
                      <li key={index}>{warning}</li>
                    ))}
                  </ul>
                )}
                {!result.defaults.enabled && (
                  <p className="text-xs leading-5 text-warning-700 dark:text-warning-400">
                    {t.credentialCapacityDisabled}
                  </p>
                )}
                <p className="text-xs leading-5 text-default-500">
                  {deepSeek ? ds.verifyScope : t.credentialVerificationScope}
                </p>
              </section>
            )}
            <div className="rp-upstream-advanced-row">
              <Accordion
                variant="light"
                selectedKeys={advanced ? ["advanced"] : []}
                onSelectionChange={(keys) =>
                  setAdvanced(keys === "all" || keys.has("advanced"))
                }
                className="rp-management-advanced px-0"
                itemClasses={{
                  trigger: "py-3",
                  title: "text-sm font-medium",
                  content: "pb-2",
                }}
              >
                <AccordionItem
                  key="advanced"
                  aria-label={t.credentialAdvanced}
                  title={t.credentialAdvanced}
                >
                  <div className="space-y-4">
                    {anthropic && !workspaceRequired && workspaceControl}
                    <div className="rp-upstream-pair-grid">
                      <Input
                        label={t.name}
                        isRequired
                        value={values.name}
                        onValueChange={(value) => update("name", value)}
                        description={t.credentialAutoName}
                        isReadOnly={saving}
                        isInvalid={!!errors.name}
                        errorMessage={errors.name}
                      />
                      <Input
                        label={t.quotaGroup}
                        isRequired={!deepSeek}
                        value={values.quota_group}
                        onValueChange={(value) => update("quota_group", value)}
                        description={deepSeek ? ds.quotaGroupHelp : t.credentialAutoQuota}
                        isReadOnly={saving}
                        isInvalid={!!errors.quota_group}
                        errorMessage={errors.quota_group}
                      />
                    </div>
                    {sharedGroup && (
                      <p role="status" className="text-xs leading-5 text-default-500">
                        {ds.quotaGroupShared}
                      </p>
                    )}
                    {/* The group heading stays while its fields scroll past. */}
                    <h3 className="rp-upstream-limits-group">{up.limitsGroup}</h3>
                    <div className="rp-upstream-numeric-grid">
                      {/* The three fields without a description share a row, so
                          no cell leaves a gap under a taller neighbour. */}
                      {(["rpm", "max_concurrency"] as const).map((key) => {
                        const field = numericFields().find((item) => item.key === key)!;
                        return (
                          <Input
                            key={field.key}
                            type="number"
                            label={field.label}
                            isRequired
                            value={values[field.key]}
                            onValueChange={(value) => update(field.key, value)}
                            min={field.min}
                            max={field.max}
                            step={1}
                            isReadOnly={saving}
                            isInvalid={!!errors[field.key]}
                            errorMessage={errors[field.key]}
                          />
                        );
                      })}
                      <Select
                        label={t.proxy}
                        selectedKeys={[values.proxy_id]}
                        disallowEmptySelection
                        onChange={(event) =>
                          update("proxy_id", event.target.value || "direct")
                        }
                      >
                        {[{ id: "direct", name: t.direct }, ...proxies].map(
                          (item) => (
                            <SelectItem key={item.id}>
                              {"enabled" in item && !item.enabled
                                ? `${item.name} (${t.disabled})`
                                : item.name}
                            </SelectItem>
                          ),
                        )}
                      </Select>
                      {(["tpm", "budget", "priority"] as const).map((key) => {
                        const field = numericFields().find((item) => item.key === key)!;
                        return (
                          <Input
                            key={field.key}
                            type="number"
                            label={field.label}
                            isRequired
                            value={values[field.key]}
                            onValueChange={(value) => update(field.key, value)}
                            min={field.min}
                            max={field.max}
                            step={field.key === "budget" ? "any" : 1}
                            description={
                              field.key === "budget"
                                ? t.budgetHelp
                                : field.key === "priority"
                                  ? up.priorityHelp
                                  : anthropic
                                    ? lm.anthropicTPM
                                    : undefined
                            }
                            isDisabled={saving}
                            isInvalid={!!errors[field.key]}
                            errorMessage={errors[field.key]}
                          />
                        );
                      })}
                    </div>
                    {proxy && !proxy.enabled && (
                      <p className="rp-upstream-warning">
                        <AlertTriangle size={14} strokeWidth={1.7} aria-hidden="true" />
                        <span>{up.proxyDisabledWarning}</span>
                      </p>
                    )}
                    <Switch
                      isSelected={values.enabled}
                      onValueChange={(value) => update("enabled", value)}
                    >
                      {t.enabled}
                    </Switch>
                  </div>
                </AccordionItem>
              </Accordion>
              <InfoTip label={up.limitsCaveatLabel} title={up.limitsCaveatTitle}>
                <p>{deepSeek ? ds.limitsHelp : t.credentialLimitsCaveat}</p>
                <p>{t.credentialManualHelp}</p>
              </InfoTip>
            </div>
          </>
        )}
        {slow && (
          <p role="status" className="rp-upstream-status-line">
            {t.stillWorking}{" "}
            {phase === "verify" && (
              <button
                type="button"
                className="rp-upstream-summary-attention"
                onClick={cancelRequest}
              >
                {up.cancelRequest}
              </button>
            )}
          </p>
        )}
      </div>
    </Dialog>
  );
}

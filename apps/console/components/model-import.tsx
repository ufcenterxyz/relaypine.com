"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  Button,
  Input,
  Select,
  SelectItem,
  addToast,
} from "@heroui/react";
import { pricingEn as p } from "@/i18n/pricing-en";
import { ArrowRight, Check, Database, RefreshCw } from "lucide-react";
import { validPricePreview, type PricePreview } from "@/lib/pricing";
import { ModelPricePreview } from "./model-price-preview";
import { en as t } from "@/i18n/en";
import { modelsAdminEn as ma } from "@/i18n/areas/modelsAdmin-en";
import { api, errorMessage } from "@/lib/api";
import { count } from "@/lib/format";
import type { Credential, DiscoveredModel, Endpoint, Model } from "@/lib/types";
import { isDeepSeekEndpoint } from "@/lib/vendors";
import { BusyButton, Dialog, ErrorBox } from "./shared";
import { ModelImportSelection, type ModelImportOption } from "./model-import-selection";

interface Discovery {
  status: "verified" | "workspace_required";
  models: DiscoveredModel[];
  workspace_id: string;
  workspaces: { id: string; name: string }[];
}
function validDiscovery(value: unknown): value is Discovery {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  if (
    !["verified", "workspace_required"].includes(String(data.status)) ||
    typeof data.workspace_id !== "string" ||
    (data.workspace_id !== "" &&
      !/^wrkspc_[A-Za-z0-9]+$/.test(data.workspace_id))
  )
    return false;
  if (!Array.isArray(data.models) || !Array.isArray(data.workspaces))
    return false;
  const finiteOrAbsent = (value: unknown) => value === undefined || (typeof value === "number" && Number.isFinite(value));
  const stringsOrAbsent = (value: unknown) => value === undefined || (Array.isArray(value) && value.every((item) => typeof item === "string"));
  const validModels = data.models.every((model: unknown) => {
    if (!model || typeof model !== "object") return false;
    const item = model as Record<string, unknown>;
    return (
      typeof item.id === "string" &&
      item.id.trim().length > 0 &&
      typeof item.name === "string" &&
      finiteOrAbsent(item.max_output_tokens) &&
      finiteOrAbsent(item.context_window) &&
      stringsOrAbsent(item.input_modalities) &&
      stringsOrAbsent(item.reasoning_efforts)
    );
  });
  const validWorkspaces = data.workspaces.every((workspace: unknown) => {
    if (!workspace || typeof workspace !== "object") return false;
    const item = workspace as Record<string, unknown>;
    return (
      typeof item.id === "string" &&
      /^wrkspc_[A-Za-z0-9]+$/.test(item.id) &&
      typeof item.name === "string"
    );
  });
  return (
    validModels &&
    validWorkspaces &&
    new Set(data.models.map((model) => model.id)).size === data.models.length &&
    new Set(data.workspaces.map((workspace) => workspace.id)).size ===
      data.workspaces.length
  );
}

interface ImportReceipt {
  created_count: number;
  skipped_count: number;
  results: { id: string; status: "created" | "skipped"; reason?: string }[];
}
function validReceipt(value: unknown, ids: string[]): value is ImportReceipt {
  if (!value || typeof value !== "object") return false;
  const data = value as ImportReceipt;
  if (!Number.isInteger(data.created_count) || !Number.isInteger(data.skipped_count) ||
      data.created_count < 0 || data.skipped_count < 0 || !Array.isArray(data.results)) return false;
  const requested = new Set(ids);
  return data.results.length === requested.size &&
    data.results.every((item) => item && requested.has(item.id) &&
      (item.status === "created" || item.status === "skipped")) &&
    new Set(data.results.map((item) => item.id)).size === requested.size &&
    data.results.filter((item) => item.status === "created").length === data.created_count &&
    data.results.filter((item) => item.status === "skipped").length === data.skipped_count;
}
const byteLength = (value: string) => new TextEncoder().encode(value).length;
// What the import did, in words that agree in number: a model imported
// without a verified price is disabled until its rates are set.
function importSummary(receipt: ImportReceipt, disabledIDs: Set<string>) {
  const created = receipt.created_count;
  const skipped = receipt.skipped_count;
  const disabled = receipt.results.filter(
    (item) => item.status === "created" && disabledIDs.has(item.id),
  ).length;
  if (!created) return ma.importedNone.replace("{skipped}", count(skipped));
  const parts = [
    disabled === created
      ? disabled === 1
        ? ma.importedDisabledOne
        : ma.importedDisabledMany.replace("{count}", count(disabled))
      : disabled
        ? ma.importedMixed
            .replace("{enabled}", count(created - disabled))
            .replace("{disabled}", count(disabled))
        : created === 1
          ? ma.importedOne
          : ma.importedMany.replace("{count}", count(created)),
  ];
  if (skipped) parts.push(ma.importedSkipped.replace("{skipped}", count(skipped)));
  return parts.join(" ");
}

const stepLabels = [p.discoverStep, p.selectStep, p.reviewStep];

export function ModelImport({
  credentials,
  endpoints,
  models,
  onImported,
  onClose,
  onCredentialSaved,
  onSetRates,
}: {
  credentials: Credential[];
  endpoints: Endpoint[];
  models: Model[];
  onImported: () => Promise<void>;
  onClose: () => void;
  onCredentialSaved: () => Promise<void>;
  // Opens the model dialog for a model imported without rates.
  onSetRates?: (model: Model) => void;
}) {
  const eligible = credentials.filter(
    (credential) =>
      credential.enabled &&
      endpoints.some(
        (endpoint) =>
          endpoint.id === credential.endpoint_id && endpoint.enabled,
      ),
  );
  const [credentialID, setCredentialID] = useState(eligible[0]?.id || "");
  const [result, setResult] = useState<Discovery | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [dropped, setDropped] = useState(0);
  const [pricePreview, setPricePreview] = useState<PricePreview | null>(null);
  const [receipt, setReceipt] = useState<ImportReceipt | null>(null);
  const [importing, setImporting] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [slow, setSlow] = useState(false);
  const [workspace, setWorkspace] = useState(eligible[0]?.workspace_id || "");
  const [savedWorkspace, setSavedWorkspace] = useState<string | null>(null);
  const [savingWorkspace, setSavingWorkspace] = useState(false);
  const pending = useRef<AbortController | null>(null);
  const revision = useRef(0);
  const busy = useRef(false);
  const mounted = useRef(true);
  const errorBlock = useRef<HTMLDivElement | null>(null);
  const headingRef = useRef<HTMLHeadingElement | null>(null);
  const credential = eligible.find((item) => item.id === credentialID);
  const endpoint = endpoints.find(
    (item) => item.id === credential?.endpoint_id,
  );
  const existing = new Set(models.map((model) => model.id));
  const storedWorkspace = savedWorkspace ?? credential?.workspace_id ?? "";
  const scopeChanged =
    !!result &&
    (result.status === "workspace_required" ||
      (endpoint?.provider === "anthropic" &&
        (result.workspace_id || "") !== storedWorkspace));
  const canSaveScope =
    result?.status === "verified" && !!result.workspace_id && !storedWorkspace;
  const allowed = (model: DiscoveredModel) =>
    !existing.has(model.id) &&
    (!endpoint?.models.length ||
      endpoint.models.includes("*") ||
      endpoint.models.includes(model.id));
  const optionsFor = (discovery: Discovery | null): ModelImportOption[] =>
    (discovery?.models || []).map((model) => ({
      id: model.id,
      name: model.name.trim() || model.id,
      unavailable: existing.has(model.id) ? "configured" : !allowed(model) ? "restricted" :
        byteLength(model.id) > 64 ||
        byteLength(model.name.trim() || model.id) > 120 ? "alias_required" : undefined,
    }));
  const options = optionsFor(result);
  const selectedModels = (result?.models || []).filter((model) => selected.includes(model.id));
  // 0 Connect, 1 Select models, 2 Review & import.
  const step = pricePreview || receipt ? 2 : result?.status === "verified" && !scopeChanged ? 1 : 0;
  const stepRef = useRef(step);
  // The models the import created without a verified price: disabled drafts.
  const disabledIDs = new Set(
    (pricePreview?.items || [])
      .filter((item) => item.status === "unmatched")
      .map((item) => item.id),
  );

  // Strict Mode unmounts and remounts a component once in development, so the
  // flag has to be set again by the effect itself; otherwise it stays false
  // and a refused import reports only through a toast, with the primary
  // button busy for good.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      revision.current += 1;
      pending.current?.abort();
    };
  }, []);
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus();
    errorBlock.current?.scrollIntoView({
      block: "nearest",
      behavior: "instant",
    });
  }, [error]);
  // A step change moves focus to the new step's heading.
  useEffect(() => {
    if (stepRef.current === step) return;
    stepRef.current = step;
    headingRef.current?.focus();
  }, [step]);
  useEffect(() => {
    if (!loading) return;
    const timer = setTimeout(() => setSlow(true), 10000);
    return () => clearTimeout(timer);
  }, [loading]);
  function reset() {
    revision.current += 1;
    pending.current?.abort();
    pending.current = null;
    busy.current = false;
    setResult(null);
    setPricePreview(null);
    setSelected([]);
    setDropped(0);
    setError("");
    setLoading(false);
    setSlow(false);
  }
  function changeCredential(value: string) {
    if (
      !eligible.some((item) => item.id === value) ||
      (busy.current && !pending.current) || !!receipt
    )
      return;
    reset();
    setCredentialID(value);
    setWorkspace(
      eligible.find((item) => item.id === value)?.workspace_id || "",
    );
    setSavedWorkspace(null);
  }
  // Escape, Close and Cancel stay available while a request is in flight: a
  // read-only lookup is abandoned, and an import finishes in the background
  // and reports through a toast.
  function close() {
    onClose();
  }
  async function discover() {
    if (busy.current) return;
    if (!credential || !endpoint) {
      setError(t.modelImportChooseCredential);
      return;
    }
    if (result?.status === "workspace_required" && !workspace) {
      setError(t.credentialWorkspaceSelect);
      return;
    }
    const version = ++revision.current;
    const controller = new AbortController();
    pending.current = controller;
    busy.current = true;
    setLoading(true);
    setSlow(false);
    setError("");
    setDropped(0);
    // A re-check keeps the selection: only the models that are no longer
    // available are dropped.
    const previous = selected;
    try {
      const data = await api<unknown>(
        "/api/admin/credentials/discover",
        {
          id: credential.id,
          endpoint_id: credential.endpoint_id,
          secret: "",
          workspace_id: workspace,
          proxy_id: credential.proxy_id || "",
        },
        "POST",
        controller.signal,
      );
      if (version !== revision.current) return;
      if (!validDiscovery(data)) throw new Error(t.modelImportDiscoveryInvalid);
      const importable = new Set(
        optionsFor(data)
          .filter((option) => !option.unavailable)
          .map((option) => option.id),
      );
      const kept = previous.filter((id) => importable.has(id));
      setResult(data);
      setPricePreview(null);
      setSelected(kept);
      setDropped(previous.length - kept.length);
    } catch (failure) {
      if (version === revision.current)
        setError(controller.signal.aborted ? ma.requestInterrupted : errorMessage(failure));
    } finally {
      if (version === revision.current) {
        busy.current = false;
        pending.current = null;
        setLoading(false);
        setSlow(false);
      }
    }
  }
  async function saveScope() {
    if (busy.current || !credential || !canSaveScope || !result) return;
    busy.current = true;
    setLoading(true);
    setSavingWorkspace(true);
    setError("");
    try {
      await api("/api/admin/credentials", {
        ...credential,
        workspace_id: result.workspace_id,
        secret: "",
      });
      setSavedWorkspace(result.workspace_id);
      setWorkspace(result.workspace_id);
      await onCredentialSaved();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      busy.current = false;
      setLoading(false);
      setSavingWorkspace(false);
      setSlow(false);
    }
  }
  async function reloadImported(data: ImportReceipt, setRates?: Model) {
    await onImported();
    addToast({ title: importSummary(data, disabledIDs), color: "success" });
    if (setRates && onSetRates) onSetRates(setRates);
    onClose();
  }
  async function retryRefresh() {
    if (busy.current || !receipt) return;
    busy.current = true;
    setLoading(true);
    setError("");
    try {
      await reloadImported(receipt);
    } catch (failure) {
      setError(`${t.modelImportRefreshFailed} ${errorMessage(failure)}`);
    } finally {
      busy.current = false;
      setLoading(false);
    }
  }
  async function reviewPrices() {
    if (busy.current) return;
    if (!endpoint || !credential || !selectedModels.length || selectedModels.length > 400) {
      setError(t.modelImportChooseModels);
      return;
    }
    busy.current = true;
    setLoading(true);
    setSlow(false);
    setError("");
    const controller = new AbortController();
    pending.current = controller;
    try {
      // A DeepSeek model may be capped at DeepSeek's own output limit, and
      // carries its discovered limits and input types.
      const deepSeek = isDeepSeekEndpoint(endpoint);
      const discovered = (value?: number) => (value && value > 0 ? Math.floor(value) : 0);
      const drafts = selectedModels.map((model) => ({
        id: model.id, name: model.name.trim() || model.id, provider: endpoint.provider,
        upstream_model: model.id, enabled: true, billing_mode: "metered",
        input_rate: 0, output_rate: 0, cached_rate: 0, cache_write_rate: 0,
        cost_input_rate: 0, cost_output_rate: 0, cost_cached_rate: 0, cost_cache_write_rate: 0,
        max_output_tokens: discovered(model.max_output_tokens)
          ? Math.max(1, deepSeek ? Math.min(1_000_000, discovered(model.max_output_tokens)) : Math.min(65536, discovered(model.max_output_tokens)))
          : 4096,
        ...(deepSeek
          ? {
              output_limit: Math.min(1_000_000, discovered(model.max_output_tokens)),
              context_window: Math.min(100_000_000, discovered(model.context_window)),
              input_modalities: [...new Set(model.input_modalities ?? [])].filter((kind) => kind === "text" || kind === "image"),
            }
          : {}),
      }));
      const value = await api<unknown>("/api/admin/models/prices/preview", {
        credential_id: credential.id, models: drafts,
      }, "POST", controller.signal);
      if (!validPricePreview(value) || value.kind !== "import" || value.items.length !== selected.length ||
        value.items.some((item) => !selected.includes(item.id))) throw new Error(p.invalid);
      setPricePreview(value);
    } catch (failure) {
      if (!controller.signal.aborted) setError(errorMessage(failure));
    } finally {
      busy.current = false;
      pending.current = null;
      setLoading(false);
      setSlow(false);
    }
  }
  async function importModels(setRates?: Model) {
    if (busy.current) return;
    if (!selectedModels.length || !endpoint || !credential || result?.status !== "verified" || scopeChanged) {
      setError(t.modelImportChooseModels);
      return;
    }
    if (selectedModels.length > 400) {
      setError(t.modelImportBatchLimit);
      return;
    }
    if (selectedModels.some((model) => options.find((option) => option.id === model.id)?.unavailable)) {
      setError(t.modelImportUnavailable);
      return;
    }
    if (!pricePreview) {
      setError(p.expired);
      setPricePreview(null);
      return;
    }
    busy.current = true;
    setImporting(true);
    setLoading(true);
    setSlow(false);
    setError("");
    let imported: ImportReceipt | null = null;
    try {
      const data = await api<unknown>("/api/admin/models/import", { preview_id: pricePreview.preview_id, model_ids: selected });
      if (!validReceipt(data, selected)) throw new Error(t.modelImportResultInvalid);
      imported = data;
      if (mounted.current) setReceipt(data);
      await reloadImported(data, setRates);
    } catch (failure) {
      const message = `${imported ? t.modelImportRefreshFailed + " " : ""}${errorMessage(failure)}`;
      // A dialog closed while the import ran reports through a toast.
      if (mounted.current) setError(message);
      else addToast({ title: message, color: "danger" });
    } finally {
      busy.current = false;
      if (mounted.current) {
        setImporting(false);
        setLoading(false);
        setSlow(false);
      }
    }
  }

  return (
    <Dialog
      isOpen
      size="2xl"
      onClose={close}
      title={t.modelImportTitle}
      eyebrow={
        <>
          <Database size={14} />
          {p.catalog}
        </>
      }
      description={p.importIntro}
      headerExtra={
        <>
          <p className="sr-only" role="status" aria-live="polite">
            {ma.stepAnnouncement
              .replace("{step}", String(step + 1))
              .replace("{label}", stepLabels[step])}
          </p>
          <ol className="rp-management-steps rp-import-steps" aria-label={t.modelImportTitle}>
            {stepLabels.map((label, index) => (
              <li key={label} data-active={index === step} data-complete={index < step} aria-current={index === step ? "step" : undefined}><span>{index < step ? <Check size={13} /> : `0${index + 1}`}</span>{label}</li>
            ))}
          </ol>
        </>
      }
      className="rp-management-modal rp-management-import-modal max-h-[88dvh]"
      classNames={{
        header: "rp-management-modal-header",
        body: "rp-management-modal-body gap-4",
        footer: "rp-management-modal-footer flex-wrap",
      }}
      onSubmit={(event) => {
        event.preventDefault();
        if (receipt) void retryRefresh();
        else if (pricePreview) void importModels();
        else if (result?.status === "verified" && !scopeChanged) void reviewPrices();
        else void discover();
      }}
      footer={
        <>
          {pricePreview && !receipt && <Button variant="bordered" onPress={() => { setPricePreview(null); setError(""); }}>{p.back}</Button>}
          <Button variant="light" onPress={close}>
            {receipt ? t.close : t.cancel}
          </Button>
          {!!eligible.length && !scopeChanged && (
            <BusyButton
              color="primary"
              type="submit"
              busy={loading}
              endContent={<ArrowRight size={15} />}
              onPress={() => {
                // The form's submit event runs the same step; a press while
                // busy is ignored.
              }}
            >
              {receipt ? t.modelImportRefresh : pricePreview ? selected.length === 1 ? ma.importOne : ma.importMany.replace("{count}", count(selected.length)) : result?.status === "verified"
                ? p.importReview : t.modelImportDiscover}
            </BusyButton>
          )}
        </>
      }
    >
            {error && (
              <div ref={errorBlock} tabIndex={-1}>
                <ErrorBox message={error} />
              </div>
            )}
            {!eligible.length ? (
              <div className="space-y-3 rounded-[3px] border border-default-200 p-4">
                <p className="text-sm leading-6 text-default-500">
                  {t.modelImportNoCredentials}
                </p>
                <Button as={Link} href="/app/upstreams" variant="flat">
                  {t.upstreams}
                </Button>
              </div>
            ) : (
              <>
                {step === 0 ? (
                  <Select
                    autoFocus
                    label={t.credential}
                    variant="bordered"
                    selectedKeys={credentialID ? [credentialID] : []}
                    onChange={(event) => changeCredential(event.target.value)}
                    description={endpoint?.base_url}
                    isDisabled={loading || savingWorkspace || importing}
                  >
                    {eligible.map((item) => (
                      <SelectItem
                        key={item.id}
                        textValue={item.name}
                        description={
                          endpoints.find((host) => host.id === item.endpoint_id)
                            ?.name
                        }
                      >
                        {item.name}
                      </SelectItem>
                    ))}
                  </Select>
                ) : (
                  <p className="rp-import-credential">
                    <span>
                      {t.credential}: {credential?.name} · {endpoint?.name}
                    </span>
                    <code>{endpoint?.base_url}</code>
                    {step === 1 && !receipt && (
                      <Button size="sm" variant="light" onPress={reset}>
                        {ma.changeCredential}
                      </Button>
                    )}
                  </p>
                )}
                {receipt && (
                  <div role="status" className="rounded-[3px] border border-success-200 bg-success-50 p-4 text-sm leading-6">
                    {importSummary(receipt, disabledIDs)}
                  </div>
                )}
                {scopeChanged && !receipt && (
                  <div className="space-y-3 rounded-[3px] border border-warning-200 bg-warning-50 p-4">
                    <p className="text-sm font-medium">
                      {t.modelImportScopeTitle}
                    </p>
                    <p className="text-sm leading-6">
                      {canSaveScope
                        ? t.modelImportScopeSaveBody
                        : result?.status === "workspace_required"
                          ? t.modelImportSelectWorkspace
                          : t.modelImportScopeBody}
                    </p>
                    {result?.workspace_id && (
                      <code className="block break-all text-xs">
                        {result.workspace_id}
                      </code>
                    )}
                    {result?.status === "workspace_required" && (
                      <>
                        {result.workspaces?.length ? (
                          <Select
                            label={t.anthropicWorkspaceID}
                            selectedKeys={workspace ? [workspace] : []}
                            onChange={(event) => {
                              if (event.target.value)
                                setWorkspace(event.target.value);
                              setError("");
                            }}
                          >
                            {result.workspaces.map((item) => (
                              <SelectItem key={item.id} description={item.id}>
                                {item.name || item.id}
                              </SelectItem>
                            ))}
                          </Select>
                        ) : (
                          <Input
                            label={t.anthropicWorkspaceID}
                            value={workspace}
                            onValueChange={setWorkspace}
                            placeholder="wrkspc_…"
                          />
                        )}
                        <Button
                          variant="bordered"
                          onPress={() => void discover()}
                        >
                          {t.credentialVerifyKey}
                        </Button>
                      </>
                    )}
                    {canSaveScope ? (
                      <BusyButton
                        color="primary"
                        busy={savingWorkspace}
                        onPress={() => void saveScope()}
                      >
                        {t.modelImportSaveWorkspace}
                      </BusyButton>
                    ) : result?.status !== "workspace_required" ? (
                      <Button
                        as={Link}
                        href="/app/upstreams"
                        variant="bordered"
                      >
                        {t.modelImportConfigureWorkspace}
                      </Button>
                    ) : null}
                  </div>
                )}
                {pricePreview && !receipt && (
                  <section className="rp-import-review space-y-3">
                    <h2 ref={headingRef} tabIndex={-1} className="rp-import-heading">
                      {selected.length === 1
                        ? ma.reviewHeadingOne
                        : ma.reviewHeading.replace("{count}", count(selected.length))}
                    </h2>
                    <ModelPricePreview
                      preview={pricePreview}
                      selected={selected}
                      disabled={loading}
                      onSetRates={(model) => void importModels(model)}
                      onExpired={() => void reviewPrices()}
                    />
                  </section>
                )}
                {result?.status === "verified" && !scopeChanged && !receipt && !pricePreview && (
                  <section className="rp-management-import-list space-y-3">
                    <div className="rp-management-section-heading">
                      <h2 ref={headingRef} tabIndex={-1} className="rp-import-heading">
                        {ma.discovered.replace("{count}", count(result.models.length))}
                        <span>
                          {ma.alreadyConfigured.replace(
                            "{count}",
                            count(options.filter((option) => option.unavailable === "configured").length),
                          )}
                        </span>
                      </h2>
                      <Button
                        size="sm"
                        variant="light"
                        onPress={() => void discover()}
                        isDisabled={loading}
                        startContent={<RefreshCw size={13} />}
                      >
                        {t.credentialRecheck}
                      </Button>
                    </div>
                    {dropped > 0 && (
                      <p role="status" className="rp-import-dropped">
                        {ma.droppedSelections.replace("{count}", count(dropped))}
                      </p>
                    )}
                    <ModelImportSelection
                      models={options}
                      value={selected}
                      onValueChange={setSelected}
                      isDisabled={loading}
                    />
                    {selected.length > 400 && (
                      <p role="alert" className="text-sm text-danger">{t.modelImportBatchLimit}</p>
                    )}
                    {options.some((option) => option.unavailable === "alias_required") && (
                      <p className="text-xs leading-5 text-default-500">{t.modelImportAliasHelp}</p>
                    )}
                    <p className="text-xs leading-5 text-default-500">
                      {p.importNote}
                    </p>
                  </section>
                )}
                {!result && (
                  <p className="text-xs leading-5 text-default-500">
                    {t.modelImportDiscoveryNote}
                  </p>
                )}
              </>
            )}
            {slow && (
              <p role="status" className="text-xs text-default-500">
                {t.stillWorking}
              </p>
            )}
    </Dialog>
  );
}

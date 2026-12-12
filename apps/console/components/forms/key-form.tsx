"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Checkbox, Input, Switch, addToast } from "@heroui/react";
import { t, k } from "@/i18n";

import { errorMessage } from "@/lib/api";
import { count } from "@/lib/format";
import type { Model } from "@/lib/types";
import { BusyButton, Dialog, ErrorBox, InfoLine, SearchInput } from "../shared";

// The most model IDs the gateway accepts on one key.
const modelLimit = 100;
const rpmMin = 1;
const rpmMax = 10000;
const nameByteLimit = 100;

export interface KeyFormValues {
  name: string;
  rpm: number;
  // Empty means every enabled model.
  models: string[];
}

// The create-key dialog. The generic ResourceForm cannot express the model
// multi-select, so this form is built on the Dialog and BusyButton primitives.
export function KeyForm({
  models,
  onClose,
  onSubmit,
}: {
  models: Model[];
  onClose: () => void;
  onSubmit: (values: KeyFormValues) => Promise<void>;
}) {
  const [name, setName] = useState("");
  const [rpm, setRpm] = useState("60");
  const [allModels, setAllModels] = useState(true);
  const [selected, setSelected] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const fields = useRef<HTMLDivElement>(null);
  const modelsBlock = useRef<HTMLDivElement>(null);
  const errorBlock = useRef<HTMLDivElement>(null);
  const labelId = "rp-key-form-models-label";
  // A dialog closed while its request is in flight still reports a failure.
  // The flag is set again on every mount: React's strict mode runs the
  // cleanup of an effect once before the effect it belongs to.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // A failed submit moves focus to the first field that is wrong.
  useEffect(() => {
    if (!Object.keys(errors).length) return;
    const invalid = fields.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    const target = invalid ?? modelsBlock.current;
    target?.focus({ preventScroll: true });
    target?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);
  useEffect(() => {
    if (error) errorBlock.current?.focus({ preventScroll: true });
  }, [error]);

  const enabled = useMemo(
    () => models.filter((model) => model.enabled),
    [models],
  );
  const listed = useMemo(() => {
    const needle = search.trim().toLowerCase();
    if (!needle) return enabled;
    return enabled.filter((model) =>
      `${model.id} ${model.name}`.toLowerCase().includes(needle),
    );
  }, [enabled, search]);

  const toggle = (id: string, on: boolean) =>
    setSelected((current) =>
      on
        ? [...current, id]
        : current.filter((chosen) => chosen !== id),
    );

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const next: Record<string, string> = {};
    const trimmed = name.trim();
    if (!trimmed) next.name = t.required;
    else if (new TextEncoder().encode(trimmed).length > nameByteLimit)
      next.name = k.nameTooLong;
    const limit = Number(rpm);
    if (
      !rpm.trim() ||
      !Number.isInteger(limit) ||
      limit < rpmMin ||
      limit > rpmMax
    )
      next.rpm = k.rpmInvalid;
    const chosen = allModels ? [] : selected;
    if (!allModels && !chosen.length) next.models = k.modelsRequired;
    else if (chosen.length > modelLimit) next.models = k.modelsTooMany;
    setErrors(next);
    if (Object.keys(next).length) return;
    setBusy(true);
    setError("");
    try {
      // On success the parent switches directly to the secret dialog.
      await onSubmit({ name: trimmed, rpm: limit, models: chosen });
    } catch (e) {
      if (mounted.current) setError(errorMessage(e));
      else addToast({ title: errorMessage(e), color: "danger" });
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <Dialog
      isOpen
      onClose={onClose}
      eyebrow={k.createEyebrow}
      title={t.createKey}
      description={k.createDescription}
      size="lg"
      className="rp-modal rp-keys-dialog max-h-[88dvh]"
      onSubmit={submit}
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton type="submit" color="primary" busy={busy}>
            {t.createKey}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
      {!!Object.keys(errors).length && (
        <p role="alert" className="rp-form-errors">
          {t.formErrors}
        </p>
      )}
      <p className="rp-form-legend">
        <span aria-hidden="true">*</span>
        {t.requiredLegend}
      </p>
      <div className="rp-key-form-fields" ref={fields}>
        <Input
          variant="bordered"
          autoFocus
          label={t.name}
          isRequired
          isReadOnly={busy}
          value={name}
          onValueChange={setName}
          placeholder={t.keyNamePlaceholder}
          description={k.nameHelp}
          isInvalid={!!errors.name}
          errorMessage={errors.name}
        />
        <Input
          variant="bordered"
          label={t.rpm}
          type="number"
          isRequired
          isReadOnly={busy}
          min={rpmMin}
          max={rpmMax}
          step={1}
          value={rpm}
          onValueChange={setRpm}
          description={k.rpmHelp}
          isInvalid={!!errors.rpm}
          errorMessage={errors.rpm}
        />
        <div className="rp-key-form-models">
          <div className="rp-key-form-switch">
            <Switch
              isSelected={allModels}
              onValueChange={(value) => {
                setAllModels(value);
                setErrors((current) => {
                  if (!current.models) return current;
                  const next = { ...current };
                  delete next.models;
                  return next;
                });
              }}
            >
              {k.allModelsSwitch}
            </Switch>
            <p className="rp-key-form-help">{k.allModelsHelp}</p>
          </div>
          {!allModels && (
            <div
              className="rp-key-form-picker"
              ref={modelsBlock}
              tabIndex={-1}
              role="group"
              aria-labelledby={labelId}
            >
              <p id={labelId} className="rp-key-form-label">
                {k.chooseModels}
              </p>
              <SearchInput
                value={search}
                onChange={setSearch}
                label={k.modelsSearch}
                placeholder={k.modelsSearch}
              />
              {listed.length ? (
                <ul className="rp-key-form-list">
                  {listed.map((model) => (
                    <li key={model.id}>
                      <Checkbox
                        isSelected={selected.includes(model.id)}
                        onValueChange={(on) => toggle(model.id, on)}
                        aria-label={`${model.id} ${model.name}`}
                      >
                        <span className="rp-key-form-model">
                          <code>{model.id}</code>{" "}
                          <span>{model.name}</span>
                        </span>
                      </Checkbox>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="rp-key-form-help">{k.modelsEmpty}</p>
              )}
              <p className="rp-key-form-help">
                {k.modelsSelected
                  .replace("{count}", count(selected.length))
                  .replace("{total}", count(enabled.length))}
              </p>
              {errors.models && (
                <p role="alert" className="rp-key-form-error">
                  {errors.models}
                </p>
              )}
            </div>
          )}
        </div>
      </div>
      <InfoLine>{k.rotateNote}</InfoLine>
    </Dialog>
  );
}

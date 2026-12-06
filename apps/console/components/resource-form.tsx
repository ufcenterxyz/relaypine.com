"use client";
import { Fragment, useEffect, useRef, useState } from "react";
import { Button, Input, Select, SelectItem, Switch, addToast } from "@heroui/react";
import { t } from "@/i18n";
import { errorMessage } from "@/lib/api";
import { BusyButton, Dialog, ErrorBox } from "./shared";
import { SlidersHorizontal } from "lucide-react";
export interface Field {
  key: string;
  label: string;
  // "note" shows its label and description as text, with no value.
  type?: "text" | "number" | "password" | "select" | "switch" | "note";
  description?: string | ((values: FormValues) => string | undefined);
  placeholder?: string;
  required?: boolean;
  // A read-only select shows its chosen option as read-only text.
  readOnly?: boolean | ((values: FormValues) => boolean);
  min?: number;
  options?: { key: string; label: string }[];
  section?: string;
  // A half-width field shares its row with the next one.
  half?: boolean;
  // A warning note is styled and announced as one.
  tone?: "warning";
  visibleWhen?: (values: FormValues) => boolean;
  validate?: (value: string, values: FormValues) => string | undefined;
}
const resolve = <T,>(value: T | ((values: FormValues) => T), values: FormValues): T =>
  typeof value === "function" ? (value as (values: FormValues) => T)(values) : value;
export type FormValues = Record<string, string | number | boolean>;
// A form a page keeps in state and opens with <ResourceForm {...config} />.
export interface FormConfig {
  title: string;
  description?: string;
  fields: Field[];
  initial: FormValues;
  onSubmit: (values: FormValues) => Promise<void>;
  // An Add dialog names the action; an Edit dialog says "Save changes".
  submitLabel?: string;
  onChange?: (key: string, value: string, values: FormValues) => FormValues;
}
// The switch every resource form ends with. It is a function so that the
// label is read in the active locale when the form is built.
export const enabledField = (): Field => ({
  key: "enabled",
  label: t.enabled,
  type: "switch",
});
export function ResourceForm({
  title,
  description,
  fields,
  initial,
  onSubmit,
  onClose,
  submitLabel = t.save,
  onChange,
}: {
  title: string;
  description?: string;
  fields: Field[];
  initial: FormValues;
  onSubmit: (values: FormValues) => Promise<void>;
  onClose: () => void;
  // An Add dialog names the action ("Add proxy"); an Edit dialog says "Save changes".
  submitLabel?: string;
  onChange?: (key: string, value: string, values: FormValues) => FormValues;
}) {
  const [values, setValues] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const errorBlock = useRef<HTMLDivElement | null>(null);
  const fieldsElement = useRef<HTMLDivElement | null>(null);
  // A dialog closed while its request is in flight still reports a failure.
  const mounted = useRef(true);
  // Strict Mode runs a cleanup once before the effect it belongs to, so the
  // flag is set again on every mount.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (!Object.keys(errors).length) return;
    const invalid = fieldsElement.current?.querySelector<HTMLElement>(
      '[aria-invalid="true"]',
    );
    invalid?.focus({ preventScroll: true });
    invalid?.scrollIntoView({ block: "center", behavior: "instant" });
  }, [errors]);
  useEffect(() => {
    if (error)
      errorBlock.current?.scrollIntoView({
        block: "nearest",
        behavior: "instant",
      });
  }, [error]);
  const visibleFields = fields.filter(
    (field) => !field.visibleWhen || field.visibleWhen(values),
  );
  const hasRequired = visibleFields.some((field) => field.required);
  function update(key: string, value: string | boolean) {
    setValues((v) =>
      typeof value === "string" && onChange
        ? onChange(key, value, { ...v, [key]: value })
        : { ...v, [key]: value },
    );
  }
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    const next: Record<string, string> = {};
    for (const field of visibleFields) {
      if (field.type === "note") continue;
      const value = values[field.key];
      if (field.required && !String(value ?? "").trim())
        next[field.key] = t.required;
      if (
        field.type === "number" &&
        (!Number.isFinite(Number(value)) || Number(value) < (field.min ?? 0))
      )
        next[field.key] = t.invalidNumber;
      const message = field.validate?.(String(value ?? ""), values);
      if (message) next[field.key] = message;
    }
    setErrors(next);
    if (Object.keys(next).length) return;
    setBusy(true);
    setError("");
    try {
      await onSubmit(values);
      onClose();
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
      title={title}
      eyebrow={
        <span className="rp-management-modal-icon">
          <SlidersHorizontal size={18} />
        </span>
      }
      description={description}
      size={fields.length > 5 ? "lg" : "md"}
      className="rp-management-modal max-h-[88dvh]"
      classNames={{
        body: "rp-management-modal-body gap-4",
        footer: "rp-management-modal-footer",
      }}
      onSubmit={submit}
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton type="submit" color="primary" busy={busy}>
            {submitLabel}
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock}>
          <ErrorBox message={error} />
        </div>
      )}
      {!!Object.keys(errors).length && (
        <p role="alert" className="rp-form-errors">
          {t.formErrors}
        </p>
      )}
      {hasRequired && (
        <p className="rp-form-legend">
          <span aria-hidden="true">*</span>
          {t.requiredLegend}
        </p>
      )}
      <div className="rp-management-fields" ref={fieldsElement}>
        {visibleFields.map((field, index) => {
          const description = resolve(field.description, values);
          const readOnly = !!resolve(field.readOnly, values);
          return (
            <Fragment key={field.key}>
              {field.section && (
                <h3 className="rp-management-field-section">
                  {field.section}
                </h3>
              )}
              <div className={field.key.endsWith("_rate") || field.half ? "rp-management-rate-field" : "rp-management-full-field"}>
                {field.type === "note" ? (
                  <div
                    className="rp-management-form-note"
                    data-tone={field.tone}
                    role={field.tone === "warning" ? "status" : undefined}
                  >
                    <p className="text-sm font-medium">{field.label}</p>
                    {description && <p className="mt-1 text-xs leading-5">{description}</p>}
                  </div>
                ) : field.type === "switch" ? (
                  <div>
                    <Switch
                      isSelected={Boolean(values[field.key])}
                      onValueChange={(v) => update(field.key, v)}
                    >
                      {field.label}
                    </Switch>
                    {description && <p className="mt-2 text-xs leading-5 text-default-500">{description}</p>}
                  </div>
                ) : field.type === "select" && readOnly ? (
                  <Input
                    variant="bordered"
                    isReadOnly
                    label={field.label}
                    value={
                      field.options?.find((option) => option.key === String(values[field.key]))?.label ??
                      String(values[field.key] ?? "")
                    }
                    description={description}
                    isInvalid={!!errors[field.key]}
                    errorMessage={errors[field.key]}
                  />
                ) : field.type === "select" ? (
                  <Select
                    variant="bordered"
                    autoFocus={index === 0}
                    label={field.label}
                    isRequired={!!field.required}
                    // Escape on an open required select must not empty it:
                    // dependent fields are computed from its value.
                    disallowEmptySelection={!!field.required}
                    selectedKeys={
                      values[field.key] !== undefined
                        ? [String(values[field.key])]
                        : []
                    }
                    onChange={(e) => update(field.key, e.target.value)}
                    description={description}
                    isInvalid={!!errors[field.key]}
                    errorMessage={errors[field.key]}
                  >
                    {(field.options ?? []).map((option) => (
                      <SelectItem key={option.key}>{option.label}</SelectItem>
                    ))}
                  </Select>
                ) : (
                  <Input
                    variant="bordered"
                    isReadOnly={readOnly || busy}
                    autoFocus={index === 0}
                    label={field.label}
                    isRequired={!!field.required}
                    type={field.type ?? "text"}
                    autoComplete={
                      field.type === "password" ? "new-password" : "off"
                    }
                    value={String(values[field.key] ?? "")}
                    onValueChange={(v) => update(field.key, v)}
                    description={description}
                    placeholder={field.placeholder}
                    isInvalid={!!errors[field.key]}
                    errorMessage={errors[field.key]}
                    min={field.min ?? 0}
                    step={field.type === "number" ? "any" : undefined}
                  />
                )}
              </div>
            </Fragment>
          );
        })}
      </div>
    </Dialog>
  );
}

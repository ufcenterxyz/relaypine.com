"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Skeleton, addToast } from "@heroui/react";
import { pricingEn as p } from "@/i18n/pricing-en";
import { en as t } from "@/i18n/en";
import { modelsAdminEn as ma } from "@/i18n/areas/modelsAdmin-en";
import { api, errorMessage } from "@/lib/api";
import { count } from "@/lib/format";
import { validPricePreview, type PricePreview } from "@/lib/pricing";
import { ModelPricePreview } from "./model-price-preview";
import { BusyButton, Dialog, ErrorBox } from "./shared";
import { RefreshCw, ArrowRight } from "lucide-react";

export function ModelPriceUpdate({ onClose, onUpdated }: {
  onClose: () => void;
  onUpdated: () => Promise<void>;
}) {
  const [preview, setPreview] = useState<PricePreview | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [applying, setApplying] = useState(false);
  const [receipt, setReceipt] = useState<number | null>(null);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  const busy = useRef(false);
  const loaded = useRef(false);
  const mounted = useRef(true);
  // The selection is also kept in a ref, so a check that arrives after the
  // dialog re-rendered reads the operator's current choice.
  const selectedRef = useRef<string[]>([]);
  const select = useCallback((next: string[]) => {
    selectedRef.current = next;
    setSelected(next);
  }, []);
  const errorBlock = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!error) return;
    errorBlock.current?.focus();
    errorBlock.current?.scrollIntoView({ block: "nearest", behavior: "instant" });
  }, [error]);
  // Strict Mode unmounts and remounts a component once in development, so the
  // flag has to be set again by the effect itself; otherwise it stays false
  // and neither the error box, nor the receipt, nor the close ever happens.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  // The first check preselects the models the reference matched. A later
  // check keeps the operator's selection for the models it can still apply.
  const accept = useCallback((value: unknown) => {
    if (!validPricePreview(value) || value.kind !== "update") throw new Error(p.invalid);
    const applicable = new Set(
      value.items.filter((item) => item.status !== "unmatched").map((item) => item.id),
    );
    const matched = value.items.filter((item) => item.status === "matched").map((item) => item.id);
    setPreview(value);
    select(
      loaded.current
        ? selectedRef.current.filter((id) => applicable.has(id))
        : matched,
    );
    loaded.current = true;
  }, [select]);

  useEffect(() => {
    const controller = new AbortController();
    pending.current = controller;
    void api<unknown>("/api/admin/models/prices/preview", {}, "POST", controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) accept(value);
      })
      .catch((failure) => {
        if (!controller.signal.aborted) setError(errorMessage(failure));
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false);
          pending.current = null;
        }
      });
    return () => {
      controller.abort();
      pending.current?.abort();
    };
  }, [accept]);

  async function recheck() {
    if (busy.current) return;
    busy.current = true;
    setLoading(true);
    setError("");
    const controller = new AbortController();
    pending.current = controller;
    try {
      const value = await api<unknown>("/api/admin/models/prices/preview", {}, "POST", controller.signal);
      if (controller.signal.aborted) return;
      accept(value);
    } catch (failure) {
      if (!controller.signal.aborted) setError(errorMessage(failure));
    } finally {
      busy.current = false;
      if (!controller.signal.aborted) {
        setLoading(false);
        pending.current = null;
      }
    }
  }

  async function apply() {
    if (busy.current) return;
    if (receipt === null && (!preview || !selected.length)) { setError(p.noSelection); return; }
    if (receipt === null && preview && Date.parse(preview.expires_at) <= Date.now()) { setError(p.expired); return; }
    busy.current = true;
    setApplying(true);
    setError("");
    let updated = receipt;
    try {
      if (updated === null) {
        const result = await api<{ updated_count: number }>("/api/admin/models/prices/apply", {
          preview_id: preview!.preview_id, model_ids: selected,
        });
        if (!Number.isInteger(result.updated_count) || result.updated_count < 0) throw new Error(p.invalid);
        updated = result.updated_count;
        if (mounted.current) setReceipt(updated);
      }
      await onUpdated();
      addToast({
        title: updated === 1 ? ma.updatedOne : ma.updatedMany.replace("{count}", count(updated)),
        color: "success",
      });
      if (mounted.current) onClose();
    } catch (failure) {
      const message = `${updated !== null ? p.refreshFailed + " " : ""}${errorMessage(failure)}`;
      // A dialog closed while the update ran reports through a toast.
      if (mounted.current) setError(message);
      else addToast({ title: message, color: "danger" });
    } finally {
      busy.current = false;
      if (mounted.current) setApplying(false);
    }
  }
  // Escape and Close stay available while a request is in flight.
  function close() {
    pending.current?.abort();
    onClose();
  }
  return (
    <Dialog
      isOpen
      onClose={close}
      size="2xl"
      title={p.updateTitle}
      eyebrow={
        <>
          <RefreshCw size={14} />
          {p.referenceModels}
        </>
      }
      description={p.updateIntro}
      className="rp-management-modal max-h-[88dvh]"
      classNames={{
        header: "rp-management-modal-header",
        body: "rp-management-modal-body gap-4",
        footer: "rp-management-modal-footer flex-wrap",
      }}
      footer={
        <>
          {receipt === null && (
            <BusyButton
              variant="bordered"
              color="default"
              busy={loading || applying}
              startContent={<RefreshCw size={14} />}
              onPress={() => void recheck()}
            >
              {p.retry}
            </BusyButton>
          )}
          <Button variant="light" onPress={close}>{t.close}</Button>
          <BusyButton
            color="primary"
            busy={applying || loading || (receipt === null && !selected.length)}
            endContent={<ArrowRight size={15} />}
            onPress={() => void apply()}
          >
            {receipt !== null
              ? p.refresh
              : selected.length === 1
                ? ma.applyOne
                : ma.applyMany.replace("{count}", count(selected.length))}
          </BusyButton>
        </>
      }
    >
      {error && <div ref={errorBlock} tabIndex={-1}><ErrorBox message={error} /></div>}
      {receipt !== null && (
        <p role="status" className="text-sm">
          {receipt === 1 ? ma.updatedOne : ma.updatedMany.replace("{count}", count(receipt))}
        </p>
      )}
      {loading && !preview ? (
        <div role="status" aria-label={t.loading} className="space-y-3">
          {[0, 1, 2].map((n) => <Skeleton key={n} className="h-28 rounded-[3px]" />)}
        </div>
      ) : preview?.items.length ? (
        <>
          {preview.items.some((item) => item.status === "manual") && <p className="rp-management-notice">{p.manualNote}</p>}
          <ModelPricePreview
            preview={preview}
            selected={selected}
            onSelection={select}
            disabled={applying || loading || receipt !== null}
            onExpired={() => void recheck()}
          />
        </>
      ) : !error && <p className="py-6 text-sm text-default-500">{p.none}</p>}
    </Dialog>
  );
}

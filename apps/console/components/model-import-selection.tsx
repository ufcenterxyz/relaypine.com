"use client";

import { useState } from "react";
import { Button, Checkbox, CheckboxGroup, Chip, Input } from "@heroui/react";
import { ChevronDown, Search } from "lucide-react";
import { en as t } from "@/i18n/en";
import { pricingEn as p } from "@/i18n/pricing-en";
import { modelsAdminEn as ma } from "@/i18n/areas/modelsAdmin-en";
import { count } from "@/lib/format";

export interface ModelImportOption {
  id: string;
  name: string;
  unavailable?: "configured" | "restricted" | "unsupported" | "alias_required";
}

export function ModelImportSelection({
  models,
  value,
  onValueChange,
  isDisabled = false,
}: {
  models: ModelImportOption[];
  value: string[];
  onValueChange: (ids: string[]) => void;
  isDisabled?: boolean;
}) {
  const [search, setSearch] = useState("");
  const [showUnavailable, setShowUnavailable] = useState(false);
  const query = search.trim().toLowerCase();
  const matches = (model: ModelImportOption) =>
    `${model.id} ${model.name}`.toLowerCase().includes(query);
  // The models that can be imported come first, in discovery order.
  const available = models.filter((model) => !model.unavailable);
  const unavailable = models.filter((model) => !!model.unavailable);
  const visibleAvailable = available.filter(matches);
  const visibleUnavailable = unavailable.filter(matches);
  const availableIDs = new Set(available.map((model) => model.id));
  const selected = new Set(value.filter((id) => availableIDs.has(id)));
  const visibleIDs = new Set(visibleAvailable.map((model) => model.id));
  const selectedVisible = [...visibleIDs].filter((id) => selected.has(id));
  const allVisibleSelected =
    visibleIDs.size > 0 && selectedVisible.length === visibleIDs.size;
  const unavailableLabels = {
    configured: t.modelImportExists,
    restricted: t.modelImportRestricted,
    unsupported: t.modelImportUnsupported,
    alias_required: t.modelImportAliasRequired,
  };
  // A search shows every match, so a configured model can be found; without
  // one the unavailable rows sit behind a disclosure.
  const expanded = showUnavailable || !!query;
  const allConfigured = visibleUnavailable.every(
    (model) => model.unavailable === "configured",
  );
  const sectionLabel = (
    allConfigured ? ma.alreadyConfiguredSection : ma.unavailableSection
  ).replace("{count}", count(visibleUnavailable.length));

  function changeVisibleSelection(next: string[]) {
    if (isDisabled) return;
    const retained = [...selected].filter((id) => !visibleIDs.has(id));
    onValueChange([...retained, ...next.filter((id) => visibleIDs.has(id))]);
  }

  const row = (model: ModelImportOption) => (
    <Checkbox
      key={model.id}
      value={model.id}
      isDisabled={isDisabled || !!model.unavailable}
      classNames={{
        base: "rp-management-model-option",
        wrapper: "mt-0.5 shrink-0",
        label: "min-w-0 flex-1",
      }}
    >
      {model.name !== model.id ? (
        <>
          <span className="rp-import-option-name">
            <span>{model.name}</span>
            {model.unavailable && (
              <Chip radius="sm" size="sm" variant="flat">
                {unavailableLabels[model.unavailable]}
              </Chip>
            )}
          </span>
          <span className="rp-import-option-id">{model.id}</span>
        </>
      ) : (
        <span className="rp-import-option-name">
          <span className="rp-import-option-only">{model.id}</span>
          {model.unavailable && (
            <Chip radius="sm" size="sm" variant="flat">
              {unavailableLabels[model.unavailable]}
            </Chip>
          )}
        </span>
      )}
    </Checkbox>
  );

  return (
    <div className="rp-management-selection">
      <Input
        aria-label={t.modelImportSearch}
        placeholder={t.modelImportSearch}
        value={search}
        onValueChange={setSearch}
        isDisabled={isDisabled}
        variant="bordered"
        isClearable
        onClear={() => setSearch("")}
        startContent={<Search size={16} />}
      />
      <div className="rp-management-selection-tools">
        <Checkbox
          isSelected={allVisibleSelected}
          isIndeterminate={selectedVisible.length > 0 && !allVisibleSelected}
          isDisabled={isDisabled || !visibleIDs.size}
          onValueChange={(checked) =>
            changeVisibleSelection(checked ? [...visibleIDs] : [])
          }
          classNames={{ base: "m-0 min-h-11 p-0", label: "text-sm" }}
        >
          {query
            ? t.modelImportSelectMatching.replace("{count}", count(visibleIDs.size))
            : ma.selectAllImportable
                .replace("{available}", count(visibleIDs.size))
                .replace("{total}", count(models.length))}
        </Checkbox>
        <Button
          size="sm"
          variant="light"
          isDisabled={isDisabled || !selected.size}
          onPress={() => onValueChange([])}
          className="min-h-11"
        >
          {t.modelImportClearSelection}
        </Button>
      </div>
      {visibleAvailable.length ? (
        <CheckboxGroup
          aria-label={t.modelImportChooseModels}
          value={[...selected]}
          onValueChange={changeVisibleSelection}
          isDisabled={isDisabled}
          classNames={{
            wrapper: "rp-management-model-options",
          }}
        >
          {visibleAvailable.map(row)}
        </CheckboxGroup>
      ) : (
        <p className="rp-import-empty">
          {query
            ? t.noResults
            : models.length
              ? ma.noneAvailable
              : t.modelImportEmpty}
        </p>
      )}
      {visibleUnavailable.length > 0 && (
        <>
          <button
            type="button"
            className="rp-import-disclosure"
            aria-expanded={expanded}
            onClick={() => setShowUnavailable((open) => !open)}
          >
            {sectionLabel}
            <ChevronDown size={14} aria-hidden="true" />
          </button>
          {expanded && (
            <div
              className="rp-management-model-options rp-import-unavailable"
              role="group"
              aria-label={sectionLabel}
            >
              {visibleUnavailable.map(row)}
            </div>
          )}
        </>
      )}
      <p
        role="status"
        aria-live="polite"
        className="rp-management-selection-status"
      >
        <strong>
          {selected.size === 1
            ? ma.selectedOne
            : ma.selectedMany.replace("{count}", count(selected.size))}
        </strong>
        {!query && <span>{p.selectedHelp}</span>}
        {query && selected.size > selectedVisible.length && (
          <span className="ml-1">{t.modelImportSelectionRetained}</span>
        )}
      </p>
    </div>
  );
}

"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { Button, Select, SelectItem } from "@heroui/react";
import { FileSearch, Plus, SlidersHorizontal, X } from "lucide-react";
import { t, c, u } from "@/i18n";

import { count, getFormatLocale } from "@/lib/format";
import { isErrorRequest, requestStatus } from "@/lib/status";
import type { RequestLog } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  Empty,
  FilterTabs,
  ListPage,
  ListToolbar,
  SearchInput,
  useUrlState,
} from "../shared";
import { RequestWorkbench, useRequestSelection } from "../request-workbench";
import { ResourceForm } from "../resource-form";

// The filters of the page, as they live in the URL. A link from another page
// (/app/usage?model=<id>) opens the page with that filter, and a filter the
// user changes is written to the address bar without a navigation.
const urlFilters = { status: "all", key: "", model: "", workspace: "", q: "" };
const defaults = { ...urlFilters, request: "", page: "1" };
type StatusFilter = "all" | "completed" | "errors";
interface FilterChip {
  key: keyof typeof urlFilters;
  label: string;
  value: string;
}
// A request that finished without an error, the same set the Overview counts.
const isCompleted = (row: RequestLog) =>
  !isErrorRequest(row) &&
  (row.status === "completed" || row.status === "success");
const matchesStatus = (row: RequestLog, status: string) =>
  status === "all" ||
  (status === "completed" ? isCompleted(row) : isErrorRequest(row));
// A pasted link carries the ID in its request parameter.
const requestID = (value: string) =>
  /req_[0-9a-zA-Z]+/.exec(value)?.[0] ?? value.trim();

export function Usage() {
  const { state } = useConsole();
  const isOperator = state.surface === "admin" && state.user.operator;
  const [filters, update] = useUrlState(defaults);
  const setFilters = (next: Partial<typeof urlFilters>) =>
    update({ ...next, request: "", page: "1" });
  const { requestId, openRequest } = useRequestSelection();
  const [showOptions, setShowOptions] = useState(false);
  const [openById, setOpenById] = useState(false);
  // What was last typed into Open by ID, so that a mistyped ID can be fixed.
  const [typedId, setTypedId] = useState("");
  const openByIdButton = useRef<HTMLButtonElement>(null);
  const openedFromDialog = useRef(false);
  const chipButtons = useRef<Record<string, HTMLButtonElement | null>>({});
  // Built here, not at module scope: a constant would keep the language it
  // was imported with.
  const statusLabels: Record<StatusFilter, string> = {
    all: t.all,
    completed: c.successfulFilter,
    errors: c.errorsFilter,
  };
  const status: StatusFilter =
    filters.status in statusLabels ? (filters.status as StatusFilter) : "all";
  const { key, model, workspace, q } = filters;
  // A key or workspace that is not in the snapshot is shown by its ID.
  const keyNames = useMemo(
    () => new Map(state.keys.map((item) => [item.id, item.name])),
    [state.keys],
  );
  const workspaceNames = useMemo(
    () => new Map((state.customers ?? []).map((item) => [item.id, item.name])),
    [state.customers],
  );
  const keyName = (id: string) => keyNames.get(id) ?? id;
  const workspaceName = (id: string) => workspaceNames.get(id) || id;
  const haystack = (row: RequestLog) =>
    [
      row.model,
      row.id,
      row.status,
      requestStatus(row).label,
      row.error_code ?? "",
      keyName(row.access_key_id),
      row.access_key_id,
      ...(isOperator ? [workspaceName(row.tenant_id), row.tenant_id] : []),
    ]
      .join(" ")
      .toLowerCase();
  const query = q.trim().toLowerCase();
  const matches = (row: RequestLog, statusFilter: string) =>
    (!key || row.access_key_id === key) &&
    (!model || row.model === model) &&
    (!workspace || row.tenant_id === workspace) &&
    (!query || haystack(row).includes(query)) &&
    matchesStatus(row, statusFilter);
  const rows = state.requests.filter((row) => matches(row, status));
  // The counts of the tabs answer "what would this tab show?", so they follow
  // every other filter.
  const inScope = state.requests.filter((row) => matches(row, "all"));
  const tabs = (Object.keys(statusLabels) as StatusFilter[]).map((id) => ({
    key: id,
    label: statusLabels[id],
    count:
      id === "all"
        ? inScope.length
        : id === "completed"
          ? inScope.filter(isCompleted).length
          : inScope.filter(isErrorRequest).length,
  }));
  // The selects list what the loaded requests were made with; a filter that
  // came from the URL stays listed even when nothing matches it.
  const keyOptions = useMemo(() => {
    const scope = workspace
      ? state.requests.filter((row) => row.tenant_id === workspace)
      : state.requests;
    const ids = [...new Set(scope.map((row) => row.access_key_id))];
    if (key && !ids.includes(key)) ids.push(key);
    return ids
      .map((id) => ({ key: id, label: keyNames.get(id) ?? id }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [state.requests, keyNames, workspace, key]);
  const workspaceOptions = useMemo(() => {
    const ids = [...new Set(state.requests.map((row) => row.tenant_id))];
    if (workspace && !ids.includes(workspace)) ids.push(workspace);
    return ids
      .map((id) => ({ key: id, label: workspaceNames.get(id) || id }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [state.requests, workspaceNames, workspace]);
  const otherFilters = status !== "all" || !!key || !!model || !!workspace;
  // Status and text have direct clear controls. Exact filters get chips.
  const chips: FilterChip[] = [];
  if (key) chips.push({ key: "key", label: u.chipKey, value: keyName(key) });
  if (model) chips.push({ key: "model", label: u.chipModel, value: model });
  // The chip is the only control that removes a workspace filter, so it
  // exists whenever the filter does, on either surface.
  if (workspace)
    chips.push({
      key: "workspace",
      label: u.chipWorkspace,
      value: workspaceName(workspace),
    });

  // A chip leaves the page when it is used. Focus goes to the chip beside it,
  // or, when none is left, to the filters themselves.
  const focusAfterRemoval = (removed: string[]) => {
    requestAnimationFrame(() => {
      const next = chips.find((chip) => !removed.includes(chip.key));
      if (next) {
        chipButtons.current[next.key]?.focus();
        return;
      }
      const tabs = document.querySelector<HTMLButtonElement>(
        ".rp-usage-toolbar .rp-filter-tabs button",
      );
      (tabs ?? openByIdButton.current)?.focus();
    });
  };
  const clearAll = () => {
    setFilters({ ...urlFilters });
    focusAfterRemoval(chips.map((chip) => chip.key));
  };
  const loaded = count(state.requests.length);
  const hasRequests = state.requests.length > 0;
  const searchLabel = isOperator ? u.searchAdmin : u.search;
  const date = new Intl.DateTimeFormat(getFormatLocale(), {
    month: "short",
    day: "numeric",
    year: rows.some(
      (row) =>
        new Date(row.created_at).getFullYear() !== new Date().getFullYear(),
    )
      ? "numeric"
      : undefined,
  });
  const range = rows.length
    ? date.formatRange(
        new Date(rows[rows.length - 1].created_at),
        new Date(rows[0].created_at),
      )
    : "";
  useEffect(() => {
    if (!requestId && openedFromDialog.current) {
      openedFromDialog.current = false;
      openByIdButton.current?.focus();
    }
  }, [requestId]);
  return (
    <ListPage className="rp-usage-page">
      <div className="rp-usage-heading">
        <h1>{u.pageTitle}</h1>
        <span>{range}</span>
        {(hasRequests || q) && (
          <SearchInput
            value={q}
            onChange={(value) => setFilters({ q: value })}
            label={searchLabel}
            placeholder={u.placeholder}
            className="rp-usage-search"
          />
        )}
      </div>
      <div className="rp-usage-toolbar" data-options={showOptions}>
        <ListToolbar>
          {hasRequests && (
            <>
              <FilterTabs
                label={u.filterStatus}
                value={status}
                onChange={(next) => setFilters({ status: next })}
                options={tabs}
              />
              <button
                type="button"
                className="rp-usage-options"
                aria-expanded={showOptions}
                aria-label={u.filters}
                onClick={() => setShowOptions((value) => !value)}
              >
                <SlidersHorizontal size={17} />
              </button>
              <Select
                aria-label={u.filterKey}
                placeholder={u.allKeys}
                selectedKeys={key ? [key] : []}
                onChange={(event) => setFilters({ key: event.target.value })}
                className="rp-usage-select"
                classNames={{ trigger: "rp-usage-select-trigger" }}
                variant="bordered"
                size="sm"
              >
                {keyOptions.map((option) => (
                  <SelectItem key={option.key}>{option.label}</SelectItem>
                ))}
              </Select>
              {isOperator && (
                <Select
                  aria-label={u.filterWorkspace}
                  placeholder={u.allWorkspaces}
                  selectedKeys={workspace ? [workspace] : []}
                  onChange={(event) =>
                    setFilters({ workspace: event.target.value })
                  }
                  className="rp-usage-select"
                  classNames={{ trigger: "rp-usage-select-trigger" }}
                  variant="bordered"
                  size="sm"
                >
                  {workspaceOptions.map((option) => (
                    <SelectItem key={option.key}>{option.label}</SelectItem>
                  ))}
                </Select>
              )}
            </>
          )}
          <Button
            ref={openByIdButton}
            className="rp-usage-open"
            variant="bordered"
            size="sm"
            startContent={<FileSearch size={15} />}
            onPress={() => setOpenById(true)}
          >
            {u.openById}
          </Button>
          {/* Announce the scope of the loaded snapshot as filters change. */}
          {hasRequests && (
            <span className="sr-only" role="status">
              {t.showingOf
                .replace("{shown}", count(rows.length))
                .replace("{total}", loaded)}
              {status !== "all" &&
                `, ${u.filteredBy.replace("{filter}", statusLabels[status])}`}
            </span>
          )}
        </ListToolbar>
        {chips.length > 0 && (
          <div
            className="rp-usage-chips"
            role="group"
            aria-label={u.activeFilters}
          >
            {chips.map((chip) => (
              <button
                key={chip.key}
                ref={(node) => {
                  chipButtons.current[chip.key] = node;
                }}
                type="button"
                className="rp-usage-chip"
                aria-label={u.removeFilter.replace(
                  "{label}",
                  `${chip.label}: ${chip.value}`,
                )}
                onClick={() => {
                  setFilters({ [chip.key]: urlFilters[chip.key] });
                  focusAfterRemoval([chip.key]);
                }}
              >
                <span className="rp-usage-chip-label">{chip.label}:</span>
                <span className="rp-usage-chip-value">{chip.value}</span>
                <X size={12} strokeWidth={2} aria-hidden="true" />
              </button>
            ))}
            <button
              type="button"
              className="rp-usage-chip-clear"
              onClick={clearAll}
            >
              {u.clearFilters}
            </button>
          </div>
        )}
      </div>
      <RequestWorkbench
        requests={rows}
        resetKey={JSON.stringify([status, key, model, workspace, q])}
        empty={
          // Nothing was loaded, so there is nothing to search: the workspace
          // is empty whatever the URL asks for.
          hasRequests && (otherFilters || q) ? (
            <Empty
              title={u.noMatchTitle}
              body={(q
                ? otherFilters
                  ? u.noMatchSearchFiltered
                  : u.noMatchSearch
                : u.noMatchFiltered
              )
                .replace("{total}", loaded)
                .replace("{query}", q)}
              action={
                <Button variant="bordered" onPress={clearAll}>
                  {q && otherFilters
                    ? u.clearSearchAndFilters
                    : q
                      ? t.clearSearch
                      : u.clearFilters}
                </Button>
              }
            />
          ) : (
            <Empty
              title={t.noRequests}
              body={t.noRequestsBody}
              action={
                <Button
                  as={Link}
                  href="/app/keys"
                  color="primary"
                  startContent={<Plus size={16} />}
                >
                  {t.createKey}
                </Button>
              }
            />
          )
        }
      />
      {openById && (
        <ResourceForm
          title={u.openByIdTitle}
          description={u.openByIdBody}
          fields={[
            {
              key: "id",
              label: u.requestIdLabel,
              placeholder: u.requestIdPlaceholder,
              required: true,
              // A value that cannot be a request ID keeps the dialog open
              // with what was typed, instead of opening a request that is
              // certain not to exist.
              validate: (value) =>
                /^req_[0-9a-zA-Z]+$/.test(requestID(String(value)))
                  ? undefined
                  : u.requestIdInvalid,
            },
          ]}
          initial={{ id: typedId }}
          submitLabel={u.openRequest}
          onSubmit={async (values) => {
            // What was typed stays in the field, so that an ID that turns out
            // not to exist can be corrected instead of typed again.
            setTypedId(
              state.requests.some(
                (row) => row.id === requestID(String(values.id)),
              )
                ? ""
                : String(values.id),
            );
            openedFromDialog.current = true;
            openRequest(requestID(String(values.id)));
          }}
          onClose={() => setOpenById(false)}
        />
      )}
    </ListPage>
  );
}

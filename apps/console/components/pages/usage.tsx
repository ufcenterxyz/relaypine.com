"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Button, Select, SelectItem } from "@heroui/react";
import { FileSearch, Plus, X } from "lucide-react";
import { t, c, u } from "@/i18n";

import { count } from "@/lib/format";
import { isErrorRequest, requestStatus } from "@/lib/status";
import type { RequestLog } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  Empty,
  FilterTabs,
  ListPage,
  ListToolbar,
  PageHeader,
  SearchInput,
  useUrlState,
} from "../shared";
import { RequestTable } from "../request-table";
import { RequestByIdModal, RequestDetailModal } from "../request-detail";
import { ResourceForm } from "../resource-form";

// The filters of the page, as they live in the URL. A link from another page
// (/app/usage?model=<id>) opens the page with that filter, and a filter the
// user changes is written to the address bar without a navigation.
const urlFilters = { status: "all", key: "", model: "", workspace: "", q: "" };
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
  const [filters, setFilters] = useUrlState(urlFilters);
  const search = useSearchParams();
  const requestId = search.get("request") ?? "";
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
  // Every active filter, once, as a chip that removes it.
  const chips: FilterChip[] = [];
  if (status !== "all")
    chips.push({ key: "status", label: u.chipStatus, value: statusLabels[status] });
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
  if (q) chips.push({ key: "q", label: u.chipSearch, value: q });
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
  const opened = state.requests.find((row) => row.id === requestId);
  // Opening a request is a history entry, so Back closes the dialog; closing
  // it replaces that entry.
  const openRequest = (id: string) => {
    if (!id || id === requestId) return;
    const params = new URLSearchParams(window.location.search);
    params.set("request", id);
    window.history.pushState(null, "", `${window.location.pathname}?${params}`);
  };
  const closeRequest = () => {
    const params = new URLSearchParams(window.location.search);
    params.delete("request");
    const query = params.toString();
    window.history.replaceState(
      null,
      "",
      query ? `${window.location.pathname}?${query}` : window.location.pathname,
    );
    // A request that opened needs no correction, so the field of Open by ID
    // starts empty the next time; one that did not keeps what was typed.
    if (opened) setTypedId("");
    if (openedFromDialog.current) {
      openedFromDialog.current = false;
      // A request opened from the Open by ID dialog has no trigger of its own
      // once that dialog is gone, so focus goes back to its button as soon as
      // the request dialog has left the page.
      let frames = 0;
      const focusWhenClosed = () => {
        if (document.querySelector('[role="dialog"]') && frames++ < 120) {
          requestAnimationFrame(focusWhenClosed);
          return;
        }
        openByIdButton.current?.focus();
      };
      requestAnimationFrame(focusWhenClosed);
    }
  };
  // A dialog that Back or Forward closed had no trigger either.
  useEffect(() => {
    if (!requestId) openedFromDialog.current = false;
  }, [requestId]);
  return (
    <ListPage>
      <PageHeader title={t.usage} description={t.usageDescription} />
      <div className={isOperator ? "rp-usage-toolbar is-operator" : "rp-usage-toolbar"}>
        <ListToolbar>
          {hasRequests && (
            <>
              <FilterTabs
                label={u.filterStatus}
                value={status}
                onChange={(next) => setFilters({ status: next })}
                options={tabs}
              />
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
          {/* A search that came from the URL keeps its box, so that its chip
              always has the control it removes behind it. */}
          {(hasRequests || q) && (
            <SearchInput
              value={q}
              onChange={(value) => setFilters({ q: value })}
              label={searchLabel}
              placeholder={searchLabel}
              className="rp-usage-search"
            />
          )}
          {/* What the filters match, announced as it changes. The footer line
              under the rows says what the total is. */}
          {hasRequests && (
            <span className="rp-list-toolbar-summary rp-usage-summary" role="status">
              {t.showingOf
                .replace("{shown}", count(rows.length))
                .replace("{total}", loaded)}
              {status !== "all" &&
                `, ${u.filteredBy.replace("{filter}", statusLabels[status])}`}
            </span>
          )}
        </ListToolbar>
        {chips.length > 0 && (
          <div className="rp-usage-chips" role="group" aria-label={u.activeFilters}>
            {chips.map((chip) => (
              <button
                key={chip.key}
                ref={(node) => {
                  chipButtons.current[chip.key] = node;
                }}
                type="button"
                className="rp-usage-chip"
                // A long value is cut; its tooltip has all of it.
                title={`${chip.label}: ${chip.value}`}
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
      <RequestTable
        requests={rows}
        resetKey={`${status}|${key}|${model}|${workspace}|${q}`}
        pageSize={20}
        onOpen={(row) => openRequest(row.id)}
        footer={
          <span className="rp-usage-scope">
            {u.scopeNote
              .replace("{shown}", count(rows.length))
              .replace("{total}", loaded)}
          </span>
        }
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
      {requestId &&
        (opened ? (
          <RequestDetailModal
            key={requestId}
            request={opened}
            onClose={closeRequest}
          />
        ) : (
          <RequestByIdModal
            key={requestId}
            id={requestId}
            onClose={closeRequest}
          />
        ))}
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
            setTypedId(String(values.id));
            openedFromDialog.current = true;
            openRequest(requestID(String(values.id)));
          }}
          onClose={() => setOpenById(false)}
        />
      )}
    </ListPage>
  );
}

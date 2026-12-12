"use client";
import {
  useCallback,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import Link from "next/link";
import { Drawer, DrawerContent } from "@heroui/react";
import { ArrowRight, ChevronDown, ChevronUp, X } from "lucide-react";
import { u, t, d } from "@/i18n";
import type { RequestLog } from "@/lib/types";
import {
  CopyButton,
  PagerFooter,
  useReducedMotion,
  useUrlState,
} from "./shared";
import { RequestTable } from "./request-table";
import { RequestInspector, CopyLinkButton } from "./request-detail";
import { RequestDivider, useRequestLayout } from "./request-divider";

const pagingDefaults = { page: "1", size: "20", request: "" };

function revealSelection(list: HTMLDivElement) {
  const tableRow = list.querySelector(".rp-usage-selected");
  const row = tableRow?.clientHeight
    ? tableRow
    : list.querySelector(".rp-usage-card[aria-current]");
  const scroller = row?.closest(".rp-table-scroll, .rp-data-table-cards");
  if (!row || !scroller || !row.clientHeight) return;
  const bounds = scroller.getBoundingClientRect();
  const header = scroller.querySelector("thead")?.clientHeight ?? 0;
  const rect = row.getBoundingClientRect();
  if (rect.top < bounds.top + header)
    scroller.scrollTop += rect.top - bounds.top - header;
  else if (rect.bottom > bounds.bottom)
    scroller.scrollTop += rect.bottom - bounds.bottom;
}

// The first explicit selection creates a Back destination. Browsing adjacent
// items replaces it, keeping the original list a single Back gesture away.
export function useRequestSelection() {
  const [{ request: requestId }, replace] = useUrlState(pagingDefaults);
  const openRequest = useCallback(
    (id: string) => {
      if (!id || requestId === id) return;
      if (requestId) return replace({ request: id });
      const url = new URL(window.location.href);
      url.searchParams.set("request", id);
      window.history.pushState(null, "", url);
    },
    [requestId, replace],
  );
  return { requestId, openRequest };
}

export function RequestWorkbench({
  requests,
  compact = false,
  resetKey,
  empty,
}: {
  requests: RequestLog[];
  compact?: boolean;
  resetKey?: string;
  empty?: ReactNode;
}) {
  const { requestId, openRequest } = useRequestSelection();
  const [params, setParams] = useUrlState(pagingDefaults);
  const { container, ...layout } = useRequestLayout();
  const reduced = useReducedMotion();
  const list = useRef<HTMLDivElement>(null);
  const index = requests.findIndex((row) => row.id === requestId);
  // An explicit request link always reveals its page, including when a new
  // snapshot moved that request across a page boundary.
  const size = [50, 100].includes(Number(params.size))
    ? Number(params.size)
    : 20;
  const lastPage = Math.max(1, Math.ceil(requests.length / size));
  const page = compact
    ? 1
    : index >= 0
      ? Math.floor(index / size) + 1
      : Math.max(1, Math.min(lastPage, parseInt(params.page, 10) || 1));
  const first = (page - 1) * size;
  const closeRequest = () => setParams({ request: "", page: String(page) });
  const docked = layout.wide && layout.tall;
  const start = compact && !docked && index >= 8 ? index - 7 : first;
  // Keep the potentially long table stable while the split is being dragged.
  const visible = useMemo(
    () =>
      compact
        ? docked
          ? requests
          : requests.slice(start, start + 8)
        : requests.slice(first, first + size),
    [requests, compact, docked, start, first, size],
  );
  const selected = requestId ? requests[index] : visible[0];
  const active = requestId || selected?.id;
  const current = requestId ? index : first;
  const split = layout.wide && !!active;
  const [previous, setPrevious] = useState("");
  // Retain the inspector through the drawer exit animation.
  if (!layout.wide && requestId && requestId !== previous)
    setPrevious(requestId);

  // Pagination is external to DataTable. Keep its scroll reset and selection
  // together here so that a page change cannot undo the selected row's scroll.
  useLayoutEffect(() => {
    const el = list.current;
    el?.querySelector(".rp-table-scroll")?.scrollTo({ top: 0 });
    el?.querySelector(".rp-data-table-cards")?.scrollTo({ top: 0 });
  }, [page, size, resetKey]);
  useLayoutEffect(() => {
    const el = list.current;
    if (!el || !layout.ready || (!requestId && !split)) return;
    revealSelection(el);
    // Also follow an explicit selection when the viewport shrinks or the
    // list switches between table and cards during a resize.
    if (index < 0) return;
    const observer = new ResizeObserver(() => revealSelection(el));
    observer.observe(el);
    return () => observer.disconnect();
  }, [requestId, page, size, resetKey, layout.ready, split, docked, index]);

  const move = (i: number) => {
    if (requests[i]) openRequest(requests[i].id);
  };
  function inspector(id: string, drawer: boolean) {
    return (
      <div className="rp-request-inspector">
        <div className="rp-request-controls">
          <code>{id}</code>
          <CopyButton key={id} value={id} size="sm" label={u.copyId} />
          <CopyLinkButton key={`link-${id}`} id={id} />
          <div className="rp-request-step">
            <button
              type="button"
              aria-label={u.prevRequest}
              aria-disabled={current <= 0}
              onClick={() => move(current - 1)}
            >
              <ChevronUp size={15} />
            </button>
            <button
              type="button"
              aria-label={u.nextRequest}
              aria-disabled={current < 0 || current + 1 >= requests.length}
              onClick={() => current >= 0 && move(current + 1)}
            >
              <ChevronDown size={15} />
            </button>
            {(drawer || (requestId && index < 0)) && (
              <button type="button" aria-label={t.close} onClick={closeRequest}>
                <X size={17} />
              </button>
            )}
          </div>
        </div>
        {requestId && index < 0 && (
          <p role="status" className="rp-request-note rp-request-scope">
            {compact ? u.outsideSample : u.outsideList}
          </p>
        )}
        <RequestInspector
          key={id}
          id={id}
          initial={selected?.id === id ? selected : undefined}
        />
      </div>
    );
  }

  return (
    <>
      <div
        className={`rp-request-workbench${compact ? " is-compact" : ""}`}
        ref={container}
        data-docked={docked}
      >
        <div className="rp-request-list" ref={list}>
          {compact && (
            <div className="rp-request-stream-head">
              <h2>{u.streamTitle}</h2>
              <Link href="/app/usage">
                {u.allRequests}
                <ArrowRight size={14} />
              </Link>
            </div>
          )}
          <RequestTable
            requests={visible}
            short={compact}
            selectedId={split || compact ? active : requestId}
            onOpen={openRequest}
            empty={empty}
          />
        </div>
        {split && (
          <>
            <RequestDivider layout={layout} />
            <aside
              className="rp-request-side"
              aria-label={d.details}
              style={{ width: layout.width }}
            >
              {inspector(active, false)}
            </aside>
          </>
        )}
      </div>
      {!compact && !!requests.length && (
        <PagerFooter
          page={page}
          pageSize={size}
          total={requests.length}
          onPage={(next) => setParams({ page: String(next), request: "" })}
          onPageSize={(next) =>
            setParams({ size: String(next), page: "1", request: "" })
          }
        />
      )}
      {layout.ready && !layout.wide && (
        <Drawer
          placement="right"
          size="lg"
          isOpen={!!requestId}
          onClose={closeRequest}
          disableAnimation={reduced}
          hideCloseButton
          className="rp-request-drawer"
        >
          <DrawerContent aria-label={d.details}>
            {inspector(requestId || previous, true)}
          </DrawerContent>
        </Drawer>
      )}
    </>
  );
}

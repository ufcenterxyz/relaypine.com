"use client";
import type { ReactNode } from "react";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  Button,
  Chip,
  Modal,
  ModalContent,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Skeleton,
  Spinner,
  Tooltip,
  addToast,
} from "@heroui/react";
import {
  AlertTriangle,
  ArrowUpRight,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Inbox,
  Info,
  Moon,
  RefreshCw,
  Search,
  Sun,
  X,
} from "lucide-react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useTheme } from "next-themes";
import { t, c, sh } from "@/i18n";
import { useLocale } from "@/app/providers";
import { errorMessage } from "@/lib/api";
import { count, dateShort, dateTime, relativeTime } from "@/lib/format";
import type { StatusTone } from "@/lib/status";

export function BrandMark({ className = "" }: { className?: string }) {
  return (
    <span className={`rp-brand-mark ${className}`} aria-hidden="true">
      <svg viewBox="0 0 28 28" fill="none">
        <path d="M5 20h5L18 6h5M5 14h6l4 6h8M5 8h5" stroke="currentColor" strokeWidth="2.3" strokeLinecap="square" strokeLinejoin="miter" />
      </svg>
    </span>
  );
}
export function Brand() {
  return (
    <Link href="/" className="rp-brand" aria-label={t.brandHome}>
      <BrandMark />
      <span>{t.brand}</span>
    </Link>
  );
}
const subscribeToHydration = () => () => {};

// The language switch: it shows the language it switches to, so the visitor
// who cannot read the current one can still find it.
export function LanguageToggle() {
  const { locale, setLocale } = useLocale();
  const chinese = locale === "zh";
  const label = chinese ? t.switchToEnglish : t.switchToChinese;
  return (
    <Tooltip content={label}>
      <Button
        variant="light"
        aria-label={label}
        className="rp-language-toggle"
        onPress={() => setLocale(chinese ? "en" : "zh")}
      >
        {chinese ? "EN" : "中文"}
      </Button>
    </Tooltip>
  );
}

export function ThemeToggle() {
  const { resolvedTheme, setTheme } = useTheme();
  const hydrated = useSyncExternalStore(
    subscribeToHydration,
    () => true,
    () => false,
  );
  const label = hydrated && resolvedTheme === "dark" ? t.lightMode : t.darkMode;
  return (
    <Tooltip content={label}>
      <Button
        isIconOnly
        variant="light"
        aria-label={label}
        onPress={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
      >
        <Sun size={17} className="hidden dark:block" />
        <Moon size={17} className="dark:hidden" />
      </Button>
    </Tooltip>
  );
}

// The console's surfaces, for the parts that name themselves: the document
// title and the Admin badge. The provider sets it from the loaded snapshot.
const SurfaceContext = createContext<"admin" | "customer" | null>(null);

export function ConsoleSurfaceProvider({
  surface,
  children,
}: {
  surface: "admin" | "customer" | null;
  children: ReactNode;
}) {
  return (
    <SurfaceContext.Provider value={surface}>{children}</SurfaceContext.Provider>
  );
}

export function useConsoleSurface() {
  return useContext(SurfaceContext);
}

// "Usage · RelayPine Console" on the customer surface, "… · RelayPine Admin"
// on the admin one. Before the snapshot loads the host names the surface.
export function usePageTitle(title: string) {
  const surface = useConsoleSurface();
  const hostAdmin = useSyncExternalStore(
    subscribeToHydration,
    () => /^admin\./i.test(window.location.hostname),
    () => false,
  );
  const admin = surface ? surface === "admin" : hostAdmin;
  useEffect(() => {
    const next = `${title} · ${t.brand} ${admin ? c.adminBadge : c.consoleLabel}`;
    const apply = () => {
      if (document.title !== next) document.title = next;
    };
    apply();
    // After a client navigation the router writes the route's own metadata
    // title, which would replace the page title. Nothing else may own it.
    const observer = new MutationObserver(apply);
    observer.observe(document.head, {
      childList: true,
      subtree: true,
      characterData: true,
    });
    return () => observer.disconnect();
  }, [title, admin]);
}

const subscribeToMotion = (callback: () => void) => {
  const query = window.matchMedia("(prefers-reduced-motion: reduce)");
  query.addEventListener("change", callback);
  return () => query.removeEventListener("change", callback);
};
const readMotion = () =>
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;

// HeroUI's dialog and dropdown animations are switched off through its
// disableAnimation prop, so every wrapper asks here.
export function useReducedMotion() {
  return useSyncExternalStore(subscribeToMotion, readMotion, () => false);
}

// `label` names what is copied ("Copy base URL"); the tooltip stays "Copy".
export function CopyButton({
  value,
  label,
  className = "",
  size = "md",
}: {
  value: string;
  label?: string;
  className?: string;
  size?: "sm" | "md";
}) {
  const [copied, setCopied] = useState(false);
  const box = size === "sm" ? "min-h-8 min-w-8" : "min-h-11 min-w-11";
  return (
    <Tooltip content={t.copy}>
      <Button
        aria-label={label ?? t.copy}
        isIconOnly
        variant="light"
        size="sm"
        className={`${box} ${className}`}
        onPress={async () => {
          try {
            await navigator.clipboard.writeText(value);
            setCopied(true);
            setTimeout(() => setCopied(false), 1800);
            addToast({ title: t.copied, color: "success" });
          } catch {
            addToast({ title: t.copyFailed, color: "danger" });
          }
        }}
      >
        {copied ? <Check size={16} /> : <Copy size={16} />}
      </Button>
    </Tooltip>
  );
}

// A 32px box inside a 44px hit area, so a row action never sets the row
// height. `label` is the tooltip and the accessible name; `ariaLabel` names
// the row's resource for assistive technology ("Revoke Production app")
// when the tooltip should stay short.
export function IconButton({
  label,
  ariaLabel,
  children,
  onPress,
  busy = false,
  color = "default",
  className = "",
}: {
  label: string;
  ariaLabel?: string;
  children: ReactNode;
  onPress: () => void;
  busy?: boolean;
  color?: "default" | "danger" | "primary";
  className?: string;
}) {
  return (
    <Tooltip content={label}>
      <Button
        aria-label={ariaLabel ?? label}
        isIconOnly
        variant="light"
        size="sm"
        color={color}
        className={`rp-icon-button ${className}`}
        aria-busy={busy || undefined}
        aria-disabled={busy || undefined}
        onPress={() => {
          if (!busy) onPress();
        }}
      >
        {busy ? (
          <Spinner size="sm" color="current" aria-hidden="true" />
        ) : (
          children
        )}
      </Button>
    </Tooltip>
  );
}

// A submit or action button that never loses focus. HeroUI's isLoading
// disables the button, and a disabled button cannot keep focus, so a busy
// control here stays focusable, says it is busy, and ignores presses.
// `disabled` is the same without the spinner: a control that is unavailable
// for another reason, such as a form with nothing to save.
export function BusyButton({
  busy = false,
  disabled = false,
  children,
  onPress,
  onClick,
  type,
  color = "primary",
  variant,
  size,
  className,
  startContent,
  endContent,
  ...rest
}: {
  busy?: boolean;
  disabled?: boolean;
  children: ReactNode;
  onPress?: () => void;
  onClick?: React.ComponentProps<typeof Button>["onClick"];
  type?: "button" | "submit" | "reset";
  color?: "default" | "primary" | "secondary" | "success" | "warning" | "danger";
  variant?: "solid" | "bordered" | "light" | "flat" | "faded" | "shadow" | "ghost";
  size?: "sm" | "md" | "lg";
  className?: string;
  startContent?: ReactNode;
  endContent?: ReactNode;
} & Omit<React.ComponentProps<typeof Button>, "isLoading" | "isDisabled" | "onPress" | "onClick" | "children" | "color" | "variant" | "size" | "className" | "startContent" | "endContent" | "type">) {
  const off = busy || disabled;
  return (
    <Button
      {...rest}
      type={type}
      color={color}
      variant={variant}
      size={size}
      className={className}
      aria-busy={busy || undefined}
      aria-disabled={off || undefined}
      data-disabled={off || undefined}
      startContent={
        busy ? <Spinner size="sm" color="current" aria-hidden="true" /> : startContent
      }
      endContent={busy ? undefined : endContent}
      onPress={() => {
        if (!off) onPress?.();
      }}
      onClick={(event) => {
        // A submit button pressed while busy must not submit the form.
        if (off) event.preventDefault();
        onClick?.(event);
      }}
    >
      {children}
    </Button>
  );
}

// An info button that opens a short explanation. Unlike a tooltip it opens
// by keyboard and touch alike.
export function InfoTip({ label, title, children }: { label: string; title?: string; children: ReactNode }) {
  return (
    <Popover placement="bottom" showArrow>
      <PopoverTrigger>
        <Button isIconOnly variant="light" size="sm" aria-label={label} className="rp-info-tip h-7 min-h-7 w-7 min-w-7 align-middle text-default-500">
          <Info size={14} />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="max-w-[min(22rem,calc(100vw-2rem))] items-start px-4 py-3 text-left">
        {title && <p className="mb-1 text-sm font-medium">{title}</p>}
        <div className="space-y-2 text-xs leading-5 text-default-600">{children}</div>
      </PopoverContent>
    </Popover>
  );
}

// The one status chip: sentence case, a leading dot, four tones.
export function Status({ tone, label }: { tone: StatusTone; label: string }) {
  return (
    <Chip
      radius="sm"
      className="rp-status"
      data-tone={tone}
      variant="flat"
      size="sm"
      startContent={<span className="rp-status-indicator" aria-hidden="true" />}
    >
      {label}
    </Chip>
  );
}

// One bordered card: an icon, a title, one sentence and one primary action.
export function Empty({
  title,
  body,
  action,
  icon,
}: {
  title: string;
  body: ReactNode;
  action?: ReactNode;
  icon?: ReactNode;
}) {
  return (
    <div className="rp-empty flex min-h-60 flex-col items-center justify-center px-5 py-10 text-center">
      <div className="rp-empty-icon">
        {icon ?? <Inbox className="size-7" strokeWidth={1.25} />}
      </div>
      <h3 className="font-medium">{title}</h3>
      <p className="mt-2 max-w-md text-sm leading-6 text-default-500">{body}</p>
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

// A failed write moves focus here: pass tabIndex={-1} and a ref.
export function ErrorBox({
  message,
  retry,
  tabIndex,
  ref,
}: {
  message: string;
  retry?: () => void;
  tabIndex?: number;
  ref?: React.Ref<HTMLDivElement>;
}) {
  return (
    <div
      ref={ref}
      tabIndex={tabIndex}
      role="alert"
      className="rounded-[3px] border border-danger-200 bg-danger-50 p-4 text-sm text-danger-700"
    >
      <p>{message}</p>
      {retry && (
        <Button
          className="mt-3"
          size="sm"
          variant="flat"
          onPress={retry}
          startContent={<RefreshCw size={14} />}
        >
          {t.retry}
        </Button>
      )}
    </div>
  );
}

// A failed refresh: the stale data stays below it and the banner can go away.
export function ErrorBanner({
  message,
  retry,
  onDismiss,
}: {
  message: string;
  retry?: () => void;
  onDismiss?: () => void;
}) {
  return (
    <div className="rp-error-banner" role="alert">
      <AlertTriangle size={16} strokeWidth={1.7} aria-hidden="true" />
      <p>{message}</p>
      <div className="rp-error-banner-actions">
        {retry && (
          <Button
            size="sm"
            variant="bordered"
            onPress={retry}
            startContent={<RefreshCw size={14} />}
          >
            {t.retry}
          </Button>
        )}
        {onDismiss && (
          <Button
            isIconOnly
            size="sm"
            variant="light"
            aria-label={t.dismiss}
            onPress={onDismiss}
          >
            <X size={15} />
          </Button>
        )}
      </div>
    </div>
  );
}

// One small line of policy or scope, above or under a list.
export function InfoLine({ children }: { children: ReactNode }) {
  return (
    <p className="rp-info-line">
      <Info size={14} strokeWidth={1.7} aria-hidden="true" />
      <span>{children}</span>
    </p>
  );
}

// Text that is cut short: the full value stays readable in the tooltip.
export function Truncated({
  text,
  className = "",
}: {
  text: string;
  className?: string;
}) {
  return (
    <span className={`rp-truncated ${className}`} title={text}>
      {text}
    </span>
  );
}

// A time in a list: short by default, with the full timestamp (seconds and
// time zone) in the tooltip and the machine-readable value on the element.
export function DateText({
  value,
  relative = false,
}: {
  value: string;
  relative?: boolean;
}) {
  return (
    <time dateTime={value} title={dateTime(value)}>
      {relative ? relativeTime(value) : dateShort(value)}
    </time>
  );
}

// The filters of a page as state that also lives in the URL. A link from
// another page (for example /app/usage?model=<id>) opens the page with that
// filter, and a filter the user changes is written to the address bar without
// a navigation. Keys absent from `next` keep their value; a value equal to the
// default, or empty, is removed from the address bar. Pass a `defaults` object
// that is defined outside the component, so the returned functions are stable.
export function useUrlState<T extends Record<string, string>>(
  defaults: T,
): [T, (next: Partial<T>) => void] {
  const search = useSearchParams();
  const state = useMemo(() => {
    const value = { ...defaults };
    for (const key of Object.keys(defaults)) {
      const given = search.get(key);
      if (given !== null) value[key as keyof T] = given as T[keyof T];
    }
    return value;
  }, [search, defaults]);
  const set = useCallback(
    (next: Partial<T>) => {
      const params = new URLSearchParams(window.location.search);
      for (const [key, value] of Object.entries(next)) {
        if (value === undefined || value === "" || value === defaults[key])
          params.delete(key);
        else params.set(key, String(value));
      }
      const query = params.toString();
      window.history.replaceState(
        null,
        "",
        query ? `${window.location.pathname}?${query}` : window.location.pathname,
      );
    },
    [defaults],
  );
  return [state, set];
}

// The first tab stop of the console: a link to the content region.
export function SkipLink() {
  return (
    <a className="rp-skip-link" href="#rp-console-content">
      {t.skipToContent}
    </a>
  );
}

export function PageHeader({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="rp-page-header">
      <div>
        <h1>
          {title}
        </h1>
        <p className="mt-2 max-w-2xl text-sm leading-6 text-default-500">
          {description}
        </p>
      </div>
      {action && <div className="rp-page-actions">{action}</div>}
    </div>
  );
}
// A page whose main content is one list: the page itself does not scroll.
// Its header and toolbar stay in place, only the list scrolls, and anything
// after the list (such as a count) stays below it.
export function ListPage({
  children,
  className = "",
}: {
  children: ReactNode;
  className?: string;
}) {
  return <div className={`rp-list-page ${className}`}>{children}</div>;
}

// The bordered band above a list: filters and search on the left, the count
// of what is shown on the right.
export function ListToolbar({
  children,
  summary,
}: {
  children: ReactNode;
  summary?: ReactNode;
}) {
  return (
    <div className="rp-list-toolbar">
      <div className="rp-list-toolbar-filters">{children}</div>
      {summary && (
        <div className="rp-list-toolbar-summary" role="status">
          {summary}
        </div>
      )}
    </div>
  );
}

// A segmented filter. Each option says whether it is pressed, and may carry
// the number of rows it would show.
export function FilterTabs({
  label,
  value,
  onChange,
  options,
}: {
  label: string;
  value: string;
  onChange: (key: string) => void;
  // `title` says what the count counts when that is not the rows themselves.
  options: { key: string; label: string; count?: number; title?: string }[];
}) {
  return (
    <div className="rp-filter-tabs" role="group" aria-label={label}>
      {options.map((option) => (
        <button
          key={option.key}
          type="button"
          aria-pressed={value === option.key}
          title={option.title}
          onClick={() => onChange(option.key)}
        >
          {option.label}
          {option.count !== undefined && <span>{count(option.count)}</span>}
        </button>
      ))}
    </div>
  );
}

// A search box that says what it matches and can be emptied in one press.
export function SearchInput({
  value,
  onChange,
  placeholder,
  label,
  className = "",
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  label: string;
  className?: string;
}) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div className={`rp-search-input ${className}`}>
      <Search size={16} strokeWidth={1.7} aria-hidden="true" />
      <input
        ref={input}
        type="search"
        aria-label={label}
        placeholder={placeholder ?? label}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
      {value && (
        <button
          type="button"
          aria-label={t.clearSearch}
          onClick={() => {
            // The button leaves the page as it is pressed, so the focus goes
            // back to the input instead of falling to the document.
            onChange("");
            input.current?.focus();
          }}
        >
          <X size={14} strokeWidth={1.8} aria-hidden="true" />
        </button>
      )}
    </div>
  );
}

// The white band of tiles at the top of a page.
export function MetricStrip({ children }: { children: ReactNode }) {
  return <div className="rp-console-metrics rp-metric-strip">{children}</div>;
}

// One tile: a label, a tabular value, an optional caption and icon. A tile
// with an href is a link.
export function Metric({
  label,
  value,
  caption,
  icon: Icon,
  href,
}: {
  label: string;
  value: ReactNode;
  caption?: ReactNode;
  icon?: React.ComponentType<{ size?: number; strokeWidth?: number; className?: string }>;
  href?: string;
}) {
  const content = (
    <>
      <div className="rp-console-metric-label">
        <span>{label}</span>
        {Icon && <Icon size={16} strokeWidth={1.6} />}
      </div>
      <p className="rp-console-metric-value">{value}</p>
      {caption !== undefined && (
        <p className="rp-console-metric-help">
          {caption}
          {href && <ArrowUpRight size={14} />}
        </p>
      )}
    </>
  );
  return href ? (
    <Link href={href} className="rp-console-metric rp-metric">
      {content}
    </Link>
  ) : (
    <div className="rp-console-metric rp-metric">{content}</div>
  );
}

// A page that renders its own footer: the rows of one page of `items`, and
// the numbers a "1–25 of 66" line needs. `first` and `last` are the positions
// of the first and last item on the page, 0 when there are none.
export function usePager<T>(items: T[], initialSize = 20, resetKey?: string) {
  const [pageSize, changeSize] = useState(initialSize);
  // The page belongs to the key it was set under: a new filter starts at 1
  // without an effect that would render twice.
  const [state, setState] = useState({ page: 1, key: resetKey });
  const total = items.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const current = Math.min(state.key === resetKey ? state.page : 1, pageCount);
  const first = total ? (current - 1) * pageSize + 1 : 0;
  const last = Math.min(total, current * pageSize);
  return {
    page: current,
    pageSize,
    setPageSize: (next: number) => {
      changeSize(next);
      setState({ page: 1, key: resetKey });
    },
    total,
    items: items.slice(first ? first - 1 : 0, last),
    setPage: (page: number) => setState({ page, key: resetKey }),
    first,
    last,
  };
}

// "1–25 of 66" with Previous and Next. The buttons stay focusable when they
// have nothing to do: a disabled button would drop the focus that is on it.
export function PagerFooter({
  page,
  pageSize,
  total,
  onPage,
  onPageSize,
}: {
  page: number;
  pageSize: number;
  total: number;
  onPage: (page: number) => void;
  onPageSize?: (size: number) => void;
}) {
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const first = total ? (page - 1) * pageSize + 1 : 0;
  const last = Math.min(total, page * pageSize);
  const atStart = page <= 1;
  const atEnd = page >= pageCount;
  return (
    <div className="rp-pager">
      <span className="rp-pager-range">
        {t.pagerRange
          .replace("{from}", count(first))
          .replace("{to}", count(last))
          .replace("{total}", count(total))}
      </span>
      {onPageSize && (
        <div className="rp-pager-sizes" role="group" aria-label={sh.pageSize}>
          {[20, 50, 100].map((size) => (
            <button
              type="button"
              key={size}
              aria-pressed={pageSize === size}
              onClick={() => onPageSize(size)}
            >
              {size}
            </button>
          ))}
        </div>
      )}
      <div className="rp-pager-actions">
        <button
          type="button"
          className="rp-pager-button"
          aria-disabled={atStart || undefined}
          onClick={() => {
            if (!atStart) onPage(page - 1);
          }}
        >
          <ChevronLeft size={14} aria-hidden="true" />
          {t.previous}
        </button>
        <button
          type="button"
          className="rp-pager-button"
          aria-disabled={atEnd || undefined}
          onClick={() => {
            if (!atEnd) onPage(page + 1);
          }}
        >
          {t.next}
          <ChevronRight size={14} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}

export interface Column {
  key: string;
  label: string;
  align?: "left" | "right";
  width?: string;
  className?: string;
  sortKey?: string;
  // An explanation beside the header, such as an InfoTip. It is not part of
  // the sort button, so it can hold its own control.
  hint?: ReactNode;
}

const normalizeColumns = (columns: (string | Column)[]): Column[] =>
  columns.map((column, index) =>
    typeof column === "string"
      ? { key: `column-${index}`, label: column }
      : column,
  );

// The one table of the console. `rows` is a matrix of cells, so a page never
// has to describe a table twice; the first cell of a row is its row header.
export function DataTable({
  columns,
  rows,
  empty,
  caption,
  dense = false,
  resetKey,
  rowKeys,
  rowClassName,
  onRowClick,
  sort,
  onSortChange,
  mobileCard,
  pageSize: initialSize,
  footer,
  className = "",
}: {
  columns: (string | Column)[];
  rows: ReactNode[][];
  empty: ReactNode;
  caption: string;
  className?: string;
  // Narrower gutters between columns, for tables with many of them.
  dense?: boolean;
  // A list that scrolls on its own returns to its top when this changes,
  // such as when a filter or search changes its rows.
  resetKey?: string;
  rowKeys?: string[];
  rowClassName?: (index: number) => string | undefined;
  // Pointer only: the row gets a pointer cursor and is not focusable. The
  // row's own action stays the keyboard control.
  onRowClick?: (index: number) => void;
  sort?: { key: string; direction: "asc" | "desc" };
  // The page sorts its own data; the table only says which column was asked.
  onSortChange?: (key: string) => void;
  // The card that replaces the row below 720px. The default card lists every
  // cell as a label and its value.
  mobileCard?: (row: ReactNode[], index: number) => ReactNode;
  // A client-side pager: this many rows per page, with its own footer.
  pageSize?: number;
  // A line under the rows, such as the scope of the list.
  footer?: ReactNode;
}) {
  const [chosenSize, setChosenSize] = useState<number>();
  const pageSize = initialSize ? (chosenSize ?? initialSize) : undefined;
  const scroller = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ left: false, right: false });
  // The page belongs to the resetKey it was set under, so a new filter starts
  // at page 1 without an effect that would render twice.
  const [pageState, setPageState] = useState({ page: 1, key: resetKey });
  const setPage = (page: number) => setPageState({ page, key: resetKey });
  const normalized = normalizeColumns(columns);
  const total = rows.length;
  const pageCount = pageSize ? Math.max(1, Math.ceil(total / pageSize)) : 1;
  const current = Math.min(
    pageState.key === resetKey ? pageState.page : 1,
    pageCount,
  );
  const visible = pageSize
    ? rows.slice((current - 1) * pageSize, current * pageSize)
    : rows;
  const offset = pageSize ? (current - 1) * pageSize : 0;

  // A new filter, sort or page starts at the top of the rows: on a list page
  // the table is its own scroller, so it would otherwise open mid-list.
  useEffect(() => {
    scroller.current?.scrollTo({ top: 0 });
  }, [resetKey, current, pageSize]);

  // A shadow on the edge the table can scroll to. The width of the rows
  // changes with the data, so the table itself is observed as well.
  useEffect(() => {
    const element = scroller.current;
    if (!element) return;
    const update = () => {
      const room = element.scrollWidth - element.clientWidth;
      const next = {
        left: element.scrollLeft > 1,
        right: room - element.scrollLeft > 1,
      };
      setEdges((previous) =>
        previous.left === next.left && previous.right === next.right
          ? previous
          : next,
      );
    };
    update();
    element.addEventListener("scroll", update, { passive: true });
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(update);
    observer?.observe(element);
    const table = element.querySelector("table");
    if (table) observer?.observe(table);
    return () => {
      element.removeEventListener("scroll", update);
      observer?.disconnect();
    };
  }, [total, normalized.length, current]);

  const rowKey = (index: number) => rowKeys?.[index] ?? String(index);
  const cellClass = (column: Column | undefined, extra = "") =>
    [
      column?.align === "right" ? "rp-table-numeric" : "",
      column?.className ?? "",
      extra,
    ]
      .filter(Boolean)
      .join(" ");

  return (
    <div className={`rp-data-table ${dense ? "rp-data-table-dense " : ""}${className}`}>
      {total ? (
        <>
          <div className="rp-data-table-scroll">
            <div
              ref={scroller}
              className="rp-table-scroll"
              data-scroll-left={edges.left || undefined}
              data-scroll-right={edges.right || undefined}
              tabIndex={0}
              role="region"
              aria-label={caption}
            >
              <table className="route-table w-full text-sm">
                <caption className="sr-only">{caption}</caption>
                <thead className="text-xs text-default-500">
                  <tr>
                    {normalized.map((column) => {
                      const sortable = !!column.sortKey && !!onSortChange;
                      const direction =
                        sort && column.sortKey === sort.key
                          ? sort.direction
                          : undefined;
                      return (
                        <th
                          scope="col"
                          key={column.key}
                          className={cellClass(column)}
                          style={column.width ? { width: column.width } : undefined}
                          aria-sort={
                            sortable
                              ? direction === "asc"
                                ? "ascending"
                                : direction === "desc"
                                  ? "descending"
                                  : "none"
                              : undefined
                          }
                        >
                          {sortable ? (
                            <button
                              type="button"
                              className="rp-table-sort"
                              onClick={() => onSortChange?.(column.sortKey!)}
                            >
                              <span>{column.label}</span>
                              {direction && (
                                <span className="rp-table-sort-icon" aria-hidden="true">
                                  {direction === "asc" ? "↑" : "↓"}
                                </span>
                              )}
                            </button>
                          ) : (
                            column.label
                          )}
                          {column.hint}
                        </th>
                      );
                    })}
                  </tr>
                </thead>
                <tbody>
                  {visible.map((row, index) => (
                    <tr
                      key={rowKey(offset + index)}
                      className={[
                        "hover:bg-default-50/60",
                        onRowClick ? "rp-table-row-clickable" : "",
                        rowClassName?.(offset + index) ?? "",
                      ]
                        .filter(Boolean)
                        .join(" ")}
                      onClick={onRowClick ? () => onRowClick(offset + index) : undefined}
                    >
                      {row.map((cell, cellIndex) =>
                        cellIndex === 0 ? (
                          <th
                            scope="row"
                            key={cellIndex}
                            className={cellClass(normalized[cellIndex], "border-b border-default-100")}
                          >
                            {cell}
                          </th>
                        ) : (
                          <td
                            key={cellIndex}
                            className={cellClass(normalized[cellIndex], "border-b border-default-100")}
                          >
                            {cell}
                          </td>
                        ),
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <span
              className="rp-table-shadow is-left"
              data-visible={edges.left || undefined}
              aria-hidden="true"
            />
            <span
              className="rp-table-shadow is-right"
              data-visible={edges.right || undefined}
              aria-hidden="true"
            />
          </div>
          {/* Below 720px the table becomes a card list: nothing scrolls sideways. */}
          <div className="rp-data-table-cards">
            {visible.map((row, index) => (
              <div className="rp-data-card" key={rowKey(offset + index)}>
                {mobileCard ? (
                  mobileCard(row, offset + index)
                ) : (
                  normalized.map((column, cellIndex) => (
                    <div className="rp-data-card-row" key={column.key}>
                      <span className="rp-data-card-label">{column.label}</span>
                      <span className="rp-data-card-value">{row[cellIndex]}</span>
                    </div>
                  ))
                )}
              </div>
            ))}
          </div>
          {initialSize && pageSize && total > initialSize ? (
            <PagerFooter
              page={current}
              pageSize={pageSize}
              total={total}
              onPage={setPage}
              onPageSize={(size) => {
                setChosenSize(size);
                setPage(1);
              }}
            />
          ) : null}
          {footer ? <div className="rp-data-table-footer">{footer}</div> : null}
        </>
      ) : (
        empty
      )}
    </div>
  );
}

const focusableSelector = [
  "a[href]",
  "button",
  "input:not([type='hidden'])",
  "select",
  "textarea",
  "[tabindex]",
].join(",");

// The elements a Tab press would visit, in the browser's own order: what is
// disabled, hidden or taken out of the tab ring (tabindex="-1", as react-aria's
// dismiss buttons are) is not part of it.
const focusableElements = (root: HTMLElement) =>
  [...root.querySelectorAll<HTMLElement>(focusableSelector)].filter(
    (element) =>
      !element.hasAttribute("disabled") &&
      element.tabIndex >= 0 &&
      !element.closest("[aria-hidden='true']") &&
      element.getClientRects().length > 0 &&
      getComputedStyle(element).visibility !== "hidden",
  );

// Focus inside an overlay that belongs to this dialog but is portalled out of
// it (a Select listbox, a Popover, a Tooltip, a nested dialog) is not the
// dialog's own, and Tab there belongs to that overlay.
const overlaySelector =
  "[role='listbox'],[role='tooltip'],[role='menu'],[role='dialog'],[data-slot='popover-content'],[data-slot='select-popover'],[data-react-aria-top-layer]";
const inPortalledOverlay = (dialog: HTMLElement, element: Element | null) => {
  if (!element || dialog.contains(element)) return false;
  const overlay = element.closest(overlaySelector);
  return !!overlay && !dialog.contains(overlay);
};

// Whether an overlay is showing that belongs to this dialog but is not part
// of it: a tooltip, a select listbox, a menu, a popover, or a dialog stacked
// on top. It takes the first Escape.
const overlaySelectorForEscape =
  "[role='listbox'],[role='tooltip'],[role='menu'],[role='dialog'],[data-slot='popover-content'],[data-slot='select-popover']";
const overlayOpen = (dialog: HTMLElement) =>
  [...document.querySelectorAll<HTMLElement>(overlaySelectorForEscape)].some(
    (overlay) =>
      !dialog.contains(overlay) &&
      overlay.getAttribute("aria-hidden") !== "true" &&
      overlay.getClientRects().length > 0,
  );

// One dialog for the whole console: HeroUI's Modal with the accessible name
// and description, focus kept inside, Escape always available, and a header
// and footer that do not scroll.
export function Dialog({
  isOpen,
  onClose,
  title,
  eyebrow,
  description,
  footer,
  size = "md",
  placement = "center",
  className = "",
  classNames,
  headerExtra,
  onSubmit,
  disableAnimation: disableAnimationProp,
  children,
}: {
  isOpen: boolean;
  onClose: () => void;
  title: ReactNode;
  eyebrow?: ReactNode;
  description?: ReactNode;
  footer?: ReactNode;
  size?: "sm" | "md" | "lg" | "xl" | "2xl" | "3xl" | "4xl" | "5xl" | "full";
  placement?: "center" | "top" | "bottom" | "auto";
  // Extra classes for the dialog itself; classNames styles its parts.
  className?: string;
  classNames?: {
    base?: string;
    wrapper?: string;
    backdrop?: string;
    closeButton?: string;
    header?: string;
    body?: string;
    footer?: string;
  };
  // Content that belongs to the header without naming the dialog, such as a
  // request's status and id.
  headerExtra?: ReactNode;
  // When given, the dialog is a form: the header, body and footer are its
  // fields, so a submit button in the footer submits it.
  onSubmit?: (event: React.FormEvent<HTMLFormElement>) => void;
  // HeroUI's enter and exit animation is off under reduced motion; a drawer
  // that must not slide passes true.
  disableAnimation?: boolean;
  children?: ReactNode;
}) {
  const markerRef = useRef<HTMLSpanElement>(null);
  const titleId = useId();
  const descriptionId = useId();
  const reducedMotion = useReducedMotion();
  const disableAnimation = disableAnimationProp ?? reducedMotion;
  // HeroUI's ModalContent does not forward a ref, so the dialog element is
  // found from a marker rendered inside it.
  const dialogElement = () =>
    markerRef.current?.closest<HTMLElement>("[role='dialog']") ?? null;

  // HeroUI names the dialog by its whole header and describes it by its
  // whole body, and writes those attributes last. The title and the
  // description are named here instead, after every render.
  useLayoutEffect(() => {
    const dialog = dialogElement();
    if (!dialog) return;
    dialog.setAttribute("aria-labelledby", titleId);
    if (description) dialog.setAttribute("aria-describedby", descriptionId);
    else dialog.removeAttribute("aria-describedby");
  });

  // The listener is on window, in the capture phase, so it runs before
  // react-aria's own document listener: HeroUI asks for focus containment
  // outside the provider that grants it, so react-aria instead moves focus
  // out of the dialog on the Tab that leaves it. This handler keeps Tab
  // inside; every other key is left alone.
  useEffect(() => {
    if (!isOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      const dialog = dialogElement();
      if (!dialog || event.defaultPrevented) return;
      const active = document.activeElement;
      if (inPortalledOverlay(dialog, active)) return;
      if (event.key === "Escape") {
        if (overlayOpen(dialog)) return;
        // Otherwise the dialog closes here. react-aria's tooltip trigger stops
        // Escape while its tooltip state is open, which left a dialog
        // unclosable from any control that carries a tooltip.
        event.preventDefault();
        event.stopPropagation();
        onClose();
        return;
      }
      const inside = !!active && dialog.contains(active);
      if (event.key !== "Tab") return;
      const items = focusableElements(dialog);
      const take = (target?: HTMLElement) => {
        event.preventDefault();
        event.stopPropagation();
        target?.focus();
      };
      if (!items.length) {
        // Nothing inside can take focus: keep it where it is.
        take();
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      const inRing = !!active && items.includes(active as HTMLElement);
      if (!inside) take(event.shiftKey ? last : first);
      else if (event.shiftKey && (active === first || !inRing)) take(last);
      else if (!event.shiftKey && (active === last || !inRing)) take(first);
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [isOpen, onClose]);

  const content = (
    <>
      <span ref={markerRef} hidden />
      <header className={`rp-dialog-header ${classNames?.header ?? ""}`}>
        {eyebrow !== undefined && eyebrow !== null && (
          <p className="rp-dialog-eyebrow">{eyebrow}</p>
        )}
        <h2 id={titleId}>{title}</h2>
        {headerExtra}
      </header>
      <div className={`rp-dialog-body ${classNames?.body ?? ""}`}>
        {description !== undefined && description !== null && (
          <p id={descriptionId} className="rp-dialog-description">
            {description}
          </p>
        )}
        {children}
      </div>
      {footer !== undefined && footer !== null && (
        <footer className={`rp-dialog-footer ${classNames?.footer ?? ""}`}>
          {footer}
        </footer>
      )}
    </>
  );

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      size={size}
      placement={placement}
      scrollBehavior="inside"
      // A request in flight never takes Escape, Close or Cancel away.
      isDismissable
      isKeyboardDismissDisabled={false}
      disableAnimation={disableAnimation}
      classNames={{
        base: `rp-dialog ${className} ${classNames?.base ?? ""}`,
        wrapper: classNames?.wrapper,
        backdrop: classNames?.backdrop,
        closeButton: classNames?.closeButton,
      }}
    >
      <ModalContent>
        {onSubmit ? (
          <form
            noValidate
            className="rp-dialog-form"
            onSubmit={onSubmit}
          >
            {content}
          </form>
        ) : (
          content
        )}
      </ModalContent>
    </Modal>
  );
}

// A destructive confirmation. The title names the resource; the request keeps
// running when the dialog is closed, and a failure that arrives after it was
// closed is reported with a toast.
export function Confirm({
  title,
  body,
  action,
  onConfirm,
  onClose,
}: {
  title: string;
  body: string;
  action: string;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const mounted = useRef(true);
  // Strict Mode runs a cleanup once before the effect it belongs to, so the
  // flag is set again on every mount.
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  return (
    <Dialog
      isOpen
      onClose={onClose}
      title={title}
      size="md"
      className="rp-modal max-h-[85dvh]"
      classNames={{ backdrop: "bg-[#080d16]/55" }}
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton
            color="danger"
            busy={busy}
            onPress={async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              try {
                await onConfirm();
                if (mounted.current) onClose();
              } catch (e) {
                if (mounted.current) setError(errorMessage(e));
                else addToast({ title: errorMessage(e), color: "danger" });
              } finally {
                if (mounted.current) setBusy(false);
              }
            }}
          >
            {action}
          </BusyButton>
        </>
      }
    >
      <p className="text-sm leading-6 text-default-600">{body}</p>
      {error && <ErrorBox message={error} />}
    </Dialog>
  );
}

function HighlightLine({ line }: { line: string }) {
  const pieces = line.split(
    /("[^"\n]*"|'[^'\n]*'|\b(?:import|from|const|await|new|process|env)\b|\b\d+\b)/g,
  );
  return (
    <>
      {pieces.map((piece, i) => (
        <span
          key={i}
          className={
            /^["']/.test(piece)
              ? "rp-syntax-string"
              : /^(import|from|const|await|new)$/.test(piece)
                ? "rp-syntax-keyword"
                : /^(process|env)$/.test(piece)
                  ? "rp-syntax-variable"
                  : /^\d+$/.test(piece)
                    ? "rp-syntax-number"
                    : undefined
          }
        >
          {piece}
        </span>
      ))}
    </>
  );
}
export function CodeBlock({
  code,
  label,
  tone = "default",
}: {
  code: string;
  label: string;
  tone?: "default" | "ink";
}) {
  return (
    <div className={`rp-code ${tone === "ink" ? "rp-code-ink" : ""}`}>
      <div className="rp-code-toolbar">
        <span className="rp-code-file">
          <span aria-hidden="true">{"{ }"}</span>
          {label}
        </span>
        <CopyButton value={code} />
      </div>
      <pre
        className="rp-code-body"
        tabIndex={0}
        role="region"
        aria-label={label}
      >
        <code>
          {code.split("\n").map((line, i) => (
            <span className="rp-code-line" key={i}>
              <span className="rp-line-number" aria-hidden="true">
                {i + 1}
              </span>
              <span>
                <HighlightLine line={line} />
                {i < code.split("\n").length - 1 ? "\n" : ""}
              </span>
            </span>
          ))}
        </code>
      </pre>
    </div>
  );
}

// The content area while the workspace loads: a title, a toolbar band and a
// list. It is the same shape on every page, so it never promises a page.
export function ContentSkeleton() {
  return (
    <div className="rp-content-skeleton" role="status" aria-label={t.loading} aria-busy="true">
      <Skeleton className="h-9 w-56 max-w-full rounded-md" />
      <Skeleton className="h-4 w-72 max-w-full rounded-md" />
      <Skeleton className="rp-content-skeleton-band rounded-[3px]" />
      <div className="rp-content-skeleton-list">
        {[1, 2, 3, 4, 5, 6].map((row) => (
          <Skeleton key={row} className="h-12 w-full rounded-[3px]" />
        ))}
      </div>
    </div>
  );
}

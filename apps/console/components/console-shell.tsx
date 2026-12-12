"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Button,
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
  Tooltip,
  addToast,
} from "@heroui/react";
import {
  Activity,
  Boxes,
  Ellipsis,
  GitBranch,
  Github,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Moon,
  Network,
  RefreshCw,
  Server,
  ShieldCheck,
  SquareTerminal,
  Sun,
  Users,
  Wallet,
  type LucideIcon,
} from "lucide-react";
import { useTheme } from "next-themes";
import { t, c, sh } from "@/i18n";
import { useLocale } from "@/app/providers";
import { api, ApiError, errorMessage } from "@/lib/api";
import { timeShort } from "@/lib/format";
import {
  Brand,
  ContentSkeleton,
  ErrorBanner,
  ErrorBox,
  LanguageToggle,
  SkipLink,
} from "./shared";
import { Integration } from "./marketing";
import { useConsoleState } from "./console-provider";
import { GITHUB_REPOSITORY_URL } from "@/config/links";

type Destination = {
  id: string;
  label: string;
  short: string;
  icon: LucideIcon;
};

function destinations(operator: boolean) {
  const overview = {
    id: "",
    label: t.overview,
    short: t.overview,
    icon: LayoutDashboard,
  };
  const workspace: Destination[] = [
    { id: "usage", label: sh.requests, short: sh.log, icon: Activity },
    { id: "keys", label: t.keys, short: sh.keys, icon: KeyRound },
    { id: "models", label: t.models, short: sh.models, icon: Boxes },
    { id: "billing", label: t.billing, short: sh.billing, icon: Wallet },
  ];
  const operations: Destination[] = [
    { id: "upstreams", label: t.upstreams, short: sh.hosts, icon: Server },
    { id: "proxies", label: t.proxies, short: sh.proxies, icon: Network },
    { id: "routing", label: t.routing, short: sh.routing, icon: GitBranch },
    { id: "customers", label: t.customers, short: sh.customers, icon: Users },
  ];
  return operator
    ? { primary: [overview, ...operations], more: workspace }
    : { primary: [overview, ...workspace], more: [] };
}

const href = (id: string) => (id ? "/app/" + id : "/app");

function Navigation({
  operator,
  active,
}: {
  operator: boolean;
  active: string;
}) {
  const { primary, more } = destinations(operator);
  const selected = more.find((item) => item.id === active);
  return (
    <nav
      className="rp-pulse-nav"
      aria-label={operator ? t.operations : t.workspace}
    >
      {primary.map((item) => (
        <Link
          key={item.id}
          href={href(item.id)}
          aria-current={active === item.id ? "page" : undefined}
          aria-label={item.label}
        >
          <item.icon size={16} strokeWidth={1.7} aria-hidden />
          <span className="rp-nav-long">{item.label}</span>
          <span className="rp-nav-short">{item.short}</span>
        </Link>
      ))}
      {operator && (
        <Dropdown placement="bottom-end">
          <DropdownTrigger>
            <Button
              variant="light"
              className="rp-nav-more"
              data-current={!!selected}
              aria-label={selected?.label ?? sh.more}
            >
              <Ellipsis size={16} />
              <span>{selected?.short ?? sh.more}</span>
            </Button>
          </DropdownTrigger>
          <DropdownMenu aria-label={sh.more} items={more}>
            {(item) => (
              <DropdownItem
                key={item.id}
                href={href(item.id)}
                startContent={<item.icon size={16} />}
                className="min-h-11"
                aria-current={active === item.id ? "page" : undefined}
              >
                {item.label}
              </DropdownItem>
            )}
          </DropdownMenu>
        </Dropdown>
      )}
    </nav>
  );
}

function Account({ onSignedOut }: { onSignedOut: () => void }) {
  const { state, lastUpdated } = useConsoleState();
  const { resolvedTheme, setTheme } = useTheme();
  const [loggingOut, setLoggingOut] = useState(false);
  if (!state) return null;
  const username = state.user.email.split("@")[0];
  const initials = (state.user.name || username)
    .trim()
    .split(/\s+/)
    .map((word) => word[0])
    .slice(0, 2)
    .join("")
    .toUpperCase();
  const dark = resolvedTheme === "dark";
  async function signOut() {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await api("/api/auth/logout", {});
    } catch (e) {
      // An expired session or sign-out in another tab has already logged us out.
      if (!(e instanceof ApiError && e.status === 401)) {
        addToast({ title: errorMessage(e), color: "danger" });
        setLoggingOut(false);
        return;
      }
    }
    // Remove the current view even if the new document is slow to load.
    onSignedOut();
    // A full navigation also discards the client router's cached pages.
    window.location.replace("/");
  }
  return (
    <Dropdown placement="bottom-end">
      <DropdownTrigger>
        <Button
          isIconOnly
          variant="light"
          aria-label={c.account}
          className="rp-pulse-account"
        >
          <span>{initials}</span>
        </Button>
      </DropdownTrigger>
      <DropdownMenu
        aria-label={c.account}
        disabledKeys={loggingOut ? ["signout"] : []}
        itemClasses={{ base: "min-h-11" }}
        topContent={
          <div className="rp-account-summary">
            <strong>
              {"@"}
              {username}
            </strong>
            <p>
              {state.tenant.name} / {state.project.name}
            </p>
            {lastUpdated && (
              <p>
                {t.updated} {timeShort(lastUpdated)}
              </p>
            )}
          </div>
        }
      >
        <DropdownItem
          key="theme"
          startContent={dark ? <Sun size={16} /> : <Moon size={16} />}
          onPress={() => setTheme(dark ? "light" : "dark")}
        >
          {dark ? t.lightMode : t.darkMode}
        </DropdownItem>
        <DropdownItem
          key="github"
          href={GITHUB_REPOSITORY_URL}
          target="_blank"
          rel="noopener noreferrer"
          startContent={<Github size={16} />}
        >
          {t.githubSource}
        </DropdownItem>
        <DropdownItem
          key="signout"
          color="danger"
          startContent={<LogOut size={16} />}
          onPress={() => void signOut()}
        >
          {t.signOut}
        </DropdownItem>
      </DropdownMenu>
    </Dropdown>
  );
}

export function ConsoleShell({ children }: { children: React.ReactNode }) {
  useLocale();
  const { state, refresh, refreshing, loading, error, clearError } =
    useConsoleState();
  const active = usePathname().split("/")[2] ?? "";
  const operator = state?.surface === "admin" && state.user.operator;
  const { primary, more } = destinations(operator);
  const title =
    [...primary, ...more].find((item) => item.id === active)?.label ??
    t.overview;
  const [docs, setDocs] = useState(false);
  const [signedOut, setSignedOut] = useState(false);
  if (signedOut) return <ContentSkeleton />;
  return (
    <div className="rp-console-shell">
      <SkipLink />
      <header className="rp-pulse-bar">
        <div className="rp-pulse-bar-inner">
          <Brand />
          {state && <Navigation operator={operator} active={active} />}
          <div className="rp-pulse-tools">
            {operator ? (
              <span className="rp-pulse-admin">
                <ShieldCheck size={15} />
                {c.adminBadge}
              </span>
            ) : (
              state && (
                <Button
                  variant="bordered"
                  className="rp-pulse-guide"
                  onPress={() => setDocs(true)}
                  aria-label={sh.guide}
                >
                  <SquareTerminal size={16} />
                  <span>{sh.guide}</span>
                </Button>
              )
            )}
            <LanguageToggle />
            {state && (
              <Tooltip content={t.refresh}>
                <Button
                  isIconOnly
                  variant="light"
                  aria-label={t.refresh}
                  aria-busy={refreshing || undefined}
                  onPress={() => {
                    if (!refreshing) void refresh();
                  }}
                >
                  <RefreshCw
                    size={16}
                    className={refreshing ? "rp-spin" : undefined}
                  />
                </Button>
              </Tooltip>
            )}
            <Account onSignedOut={() => setSignedOut(true)} />
          </div>
        </div>
      </header>
      <main
        key={active}
        id="rp-console-content"
        className="rp-console-content"
        tabIndex={-1}
        aria-label={title}
      >
        <div className="rp-console-content-inner">
          {state ? (
            <>
              {error && (
                <ErrorBanner
                  message={error}
                  retry={() => void refresh()}
                  onDismiss={clearError}
                />
              )}
              {children}
            </>
          ) : error ? (
            <ErrorBox
              message={t.loadError + " · " + error}
              retry={() => void refresh()}
            />
          ) : loading ? (
            <ContentSkeleton />
          ) : null}
        </div>
      </main>
      {docs && state && (
        <Integration
          models={state.models}
          appURL={state.app_url}
          onClose={() => setDocs(false)}
        />
      )}
    </div>
  );
}

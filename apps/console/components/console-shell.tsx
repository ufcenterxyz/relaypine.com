"use client";
import { useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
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
  ArrowUpRight,
  ChevronRight,
  ChevronsUpDown,
  Coins,
  GitBranch,
  Github,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Network,
  RefreshCw,
  Server,
  ShieldCheck,
  Sun,
  Users,
  Waypoints,
} from "lucide-react";
import { useTheme } from "next-themes";
import { t, c } from "@/i18n";
import { useLocale } from "@/app/providers";
import { api, errorMessage } from "@/lib/api";
import { timeShort } from "@/lib/format";
import {
  Brand,
  ContentSkeleton,
  Dialog,
  ErrorBanner,
  ErrorBox,
  LanguageToggle,
  SkipLink,
} from "./shared";
import { useConsoleState } from "./console-provider";
import { GITHUB_REPOSITORY_URL } from "@/config/links";

type NavItem = {
  id: string;
  label: string;
  icon: React.ComponentType<{
    size?: number;
    strokeWidth?: number;
    className?: string;
  }>;
};

// The navigation is built when the shell renders, so its labels follow the
// active locale; a module-scope constant would keep the first language.
const customerNav = (): NavItem[] => [
  { id: "", label: t.overview, icon: LayoutDashboard },
  { id: "keys", label: t.keys, icon: KeyRound },
  { id: "models", label: t.models, icon: Waypoints },
  { id: "usage", label: t.usage, icon: Activity },
  { id: "billing", label: t.billing, icon: Coins },
];
const operatorNav = (): NavItem[] => [
  { id: "upstreams", label: t.upstreams, icon: Server },
  { id: "proxies", label: t.proxies, icon: Network },
  { id: "routing", label: t.routing, icon: GitBranch },
  { id: "customers", label: t.customers, icon: Users },
];

export function ConsoleShell({ children }: { children: React.ReactNode }) {
  // A root of the product: it has to re-render when the locale changes, or
  // nothing below it would read the new dictionary. See LocaleProvider.
  useLocale();
  const { state, refresh, refreshing, loading, error, lastUpdated, clearError } =
    useConsoleState();
  const path = usePathname();
  const router = useRouter();
  const { resolvedTheme, setTheme } = useTheme();
  const [menu, setMenu] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const isOperator = !!state && state.surface === "admin" && state.user.operator;
  const isAdmin = state?.surface === "admin";
  const isActive = (id: string) =>
    id ? path.startsWith(`/app/${id}`) : path === "/app";
  const customer = customerNav();
  const operator = operatorNav();
  const title =
    [...customer, ...operator].find((item) => isActive(item.id))?.label ||
    t.overview;
  const userName = state?.user.name ?? "";
  const userEmail = state?.user.email ?? "";
  const initials = userName
    .split(" ")
    .map((word) => word[0])
    .join("")
    .slice(0, 2)
    .toUpperCase();
  const themeLabel = resolvedTheme === "dark" ? t.lightMode : t.darkMode;
  async function signOut() {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await api("/api/auth/logout", {});
      router.replace("/");
    } catch (e) {
      addToast({ title: errorMessage(e), color: "danger" });
      setLoggingOut(false);
    }
  }
  const navItems = (items: NavItem[]) =>
    items.map((item) => (
      <Button
        key={item.id}
        as={Link}
        href={`/app${item.id ? `/${item.id}` : ""}`}
        onPress={() => setMenu(false)}
        variant="light"
        aria-current={isActive(item.id) ? "page" : undefined}
        className={`rp-console-nav-item ${isActive(item.id) ? "is-active" : ""}`}
        startContent={<item.icon size={17} strokeWidth={1.65} />}
      >
        <span>{item.label}</span>
        {isActive(item.id) && (
          <ChevronRight
            className="rp-console-nav-indicator"
            size={14}
            aria-hidden="true"
          />
        )}
      </Button>
    ));
  const nav = (
    <div className="rp-console-navigation">
      {state && (
        <div className="rp-console-workspace">
          <div className="rp-console-workspace-monogram" aria-hidden="true">
            {state.tenant.name.charAt(0).toUpperCase()}
          </div>
          <div className="min-w-0">
            <p title={state.tenant.name}>{state.tenant.name}</p>
            <span>{state.project.name}</span>
          </div>
        </div>
      )}
      <p className="rp-console-nav-label">{c.workspaceNavigation}</p>
      <nav aria-label={t.workspace}>{navItems(customer)}</nav>
      {isOperator && (
        <>
          <p className="rp-console-nav-label rp-console-operations-label">
            {t.operations}
          </p>
          <nav aria-label={t.operations}>{navItems(operator)}</nav>
        </>
      )}
      <div className="rp-console-account">
        <Button
          as="a"
          role="link"
          href={GITHUB_REPOSITORY_URL}
          target="_blank"
          rel="noopener noreferrer"
          variant="light"
          className="rp-console-nav-item rp-console-source"
          aria-label={t.githubSourceNewTab}
          startContent={<Github size={17} strokeWidth={1.65} />}
          endContent={<ArrowUpRight size={14} className="ml-auto" />}
        >
          {t.githubSource}
        </Button>
        <Dropdown
          disableAnimation
          placement="top-start"
          offset={8}
          radius="sm"
          classNames={{ content: "rp-console-user-menu" }}
        >
          <DropdownTrigger>
            <Button
              className="rp-console-user-row"
              variant="light"
              aria-label={userEmail ? `${c.account}: ${userEmail}` : c.account}
              aria-busy={loggingOut || undefined}
            >
              <span className="rp-console-avatar" aria-hidden="true">
                {initials}
              </span>
              {userName && (
                <span className="rp-console-user-copy">
                  <strong>{userName}</strong>
                  <span>{userEmail}</span>
                </span>
              )}
              <ChevronsUpDown size={15} className="rp-console-user-chevron" aria-hidden="true" />
            </Button>
          </DropdownTrigger>
          <DropdownMenu
            disabledKeys={loggingOut ? ["signout"] : []}
            onAction={(key) => {
              if (key === "signout") void signOut();
              if (key === "theme")
                setTheme(resolvedTheme === "dark" ? "light" : "dark");
            }}
            itemClasses={{ base: "min-h-11 rounded-[2px]" }}
            topContent={
              userEmail ? (
                <p className="rp-console-user-menu-address">{userEmail}</p>
              ) : undefined
            }
          >
            <DropdownItem
              key="theme"
              startContent={
                resolvedTheme === "dark" ? (
                  <Sun size={16} strokeWidth={1.7} />
                ) : (
                  <Moon size={16} strokeWidth={1.7} />
                )
              }
            >
              {themeLabel}
            </DropdownItem>
            <DropdownItem key="signout" color="danger" startContent={<LogOut size={16} strokeWidth={1.7} />}>
              {t.signOut}
            </DropdownItem>
          </DropdownMenu>
        </Dropdown>
      </div>
    </div>
  );
  return (
    <div className="rp-console-shell">
      <SkipLink />
      <aside className="rp-console-sidebar">
        <div className="rp-console-brand">
          <Brand />
          <span className="rp-console-edition">
            {c.consoleLabel}
            {isAdmin && (
              <>
                <span aria-hidden="true"> · </span>
                <span className="rp-console-admin-badge">{c.adminBadge}</span>
              </>
            )}
          </span>
        </div>
        <div className="rp-console-sidebar-inner">{nav}</div>
      </aside>
      <div className="rp-console-main">
        <header className="rp-console-topbar">
          <div className="rp-console-breadcrumb">
            <Button
              isIconOnly
              className="lg:hidden"
              variant="light"
              aria-label={t.menu}
              onPress={() => setMenu(true)}
            >
              <Menu size={20} />
            </Button>
            <span className="rp-console-mobile-brand">
              <Brand />
            </span>
            <Link href="/app" className="rp-console-project">
              {state?.tenant.name ?? c.workspaceNavigation}
            </Link>
            <ChevronRight
              className="rp-console-breadcrumb-divider"
              size={13}
              strokeWidth={1.6}
              aria-hidden="true"
            />
            <span className="rp-console-current-page">{title}</span>
          </div>
          <div className="rp-console-topbar-actions">
            {lastUpdated && (
              <span className="rp-console-updated">
                {t.updated} <time dateTime={lastUpdated.toISOString()}>{timeShort(lastUpdated)}</time>
              </span>
            )}
            <LanguageToggle />
            <Tooltip content={t.refresh}>
              <Button
                isIconOnly
                variant="light"
                aria-label={t.refresh}
                aria-busy={refreshing || undefined}
                onPress={() => {
                  // Never isLoading: a disabled button cannot keep the focus
                  // that is on it.
                  if (!refreshing) void refresh();
                }}
              >
                <RefreshCw
                  size={16}
                  className={refreshing ? "rp-spin" : undefined}
                />
              </Button>
            </Tooltip>
          </div>
        </header>
        <main
          className="rp-console-content"
          id="rp-console-content"
          tabIndex={0}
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
                message={`${t.loadError}: ${error}`}
                retry={() => void refresh()}
              />
            ) : loading ? (
              <ContentSkeleton />
            ) : null}
          </div>
        </main>
        <footer className="rp-console-footer">
          <span>
            <ShieldCheck size={13} strokeWidth={1.65} />
            {t.privacyNote}
          </span>
          <span className="rp-console-footer-brand">
            {t.brand}
            <span>/</span>
            {c.consoleLabel}
          </span>
        </footer>
      </div>
      {menu && (
        <Dialog
          isOpen
          onClose={() => setMenu(false)}
          title={<Brand />}
          size="sm"
          placement="top"
          disableAnimation
          className="rp-console-drawer max-h-[100dvh]"
          classNames={{
            wrapper: "rp-console-drawer-wrapper",
            header: "rp-console-drawer-header",
            body: "rp-console-mobile-menu",
          }}
        >
          {nav}
        </Dialog>
      )}
    </div>
  );
}

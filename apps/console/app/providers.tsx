"use client";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useSyncExternalStore,
} from "react";
import { HeroUIProvider, ToastProvider } from "@heroui/react";
import { ThemeProvider } from "next-themes";
import { useRouter } from "next/navigation";
import { setLocale, type Locale } from "@/i18n";
import { setFormatLocale } from "@/lib/format";

const STORAGE_KEY = "relaypine_locale";

// The choice lives in localStorage, which is an external store: it is read
// through useSyncExternalStore, so the server render and the first client
// render both see "en" and the stored choice arrives in the render after
// hydration. `resolved` keeps the answer once it is known, so a later write
// to localStorage can never change what the store reports.
let resolved: Locale | undefined;
const listeners = new Set<() => void>();

function readChoice(): Locale {
  if (resolved) return resolved;
  let next: Locale = "en";
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored === "zh" || stored === "en") next = stored;
    else if (navigator.language?.toLowerCase().startsWith("zh")) next = "zh";
  } catch {
    // Storage can be unavailable (private mode); the browser's language is
    // still a good default.
  }
  resolved = next;
  return next;
}

function store(next: Locale): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, next);
  } catch {
    // The choice still applies to this visit.
  }
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

// The server has no localStorage and no navigator: it always renders English.
const serverChoice = (): Locale => "en";

interface LocaleContextValue {
  locale: Locale;
  setLocale: (next: Locale) => void;
}

const LocaleContext = createContext<LocaleContextValue | null>(null);

// The language of the product, and the one place that switches it.
//
// A component re-renders on a locale change only when it consumes this
// context or a parent re-renders it, so every root of the product calls
// useLocale(): ConsolePage (components/console-pages.tsx), ConsoleShell
// (components/console-shell.tsx) and Marketing (components/marketing.tsx).
// A new root that forgets would keep rendering the language it first mounted
// with.
export function useLocale(): LocaleContextValue {
  const context = useContext(LocaleContext);
  if (!context) throw new Error("Locale provider missing");
  return context;
}

export function LocaleProvider({ children }: { children: React.ReactNode }) {
  const locale = useSyncExternalStore(subscribe, readChoice, serverChoice);

  // Before the children render, so every dictionary read and every formatted
  // number in this pass already sees the new locale.
  setLocale(locale);
  setFormatLocale(locale === "zh" ? "zh-CN" : "en-US");

  useEffect(() => {
    // The choice is stored even when the visitor never touches the switch.
    store(readChoice());
  }, []);

  useEffect(() => {
    document.documentElement.lang = locale === "zh" ? "zh-Hans" : "en";
  }, [locale]);

  const choose = useCallback((next: Locale) => {
    resolved = next;
    store(next);
    listeners.forEach((listener) => listener());
  }, []);

  return (
    <LocaleContext.Provider value={{ locale, setLocale: choose }}>
      {children}
    </LocaleContext.Provider>
  );
}

export function Providers({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  return (
    <HeroUIProvider navigate={router.push}>
      <ThemeProvider attribute="class" defaultTheme="dark" enableSystem disableTransitionOnChange>
        <ToastProvider placement="bottom-right" toastProps={{ radius: "md" }} />
        <LocaleProvider>{children}</LocaleProvider>
      </ThemeProvider>
    </HeroUIProvider>
  );
}

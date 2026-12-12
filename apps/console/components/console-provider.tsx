"use client";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useRouter } from "next/navigation";
import { api, ApiError, errorMessage } from "@/lib/api";
import type { Snapshot } from "@/lib/types";
import { ConsoleSurfaceProvider } from "./shared";

export interface ConsoleContextValue {
  // Null until the first load succeeds. The shell renders without it.
  state: Snapshot | null;
  refresh: (options?: { throwOnError?: boolean }) => Promise<void>;
  refreshing: boolean;
  // The first load has not succeeded yet.
  loading: boolean;
  // The last load or refresh failure, or "" when there is none.
  error: string;
  // When the last successful load happened.
  lastUpdated: Date | null;
  // Drops the banner of a failed refresh.
  clearError: () => void;
}

const StateContext = createContext<ConsoleContextValue | null>(null);

// The raw context: the shell and the load states read this, because they must
// render before there is a snapshot.
export function useConsoleState(): ConsoleContextValue {
  const context = useContext(StateContext);
  if (!context) throw new Error("Console provider missing");
  return context;
}

// For pages: there is always a snapshot here.
export function useConsole(): ConsoleContextValue & { state: Snapshot } {
  const context = useConsoleState();
  if (!context.state) throw new Error("Console state is not loaded");
  return context as ConsoleContextValue & { state: Snapshot };
}

export function ConsoleProvider({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const [state, setState] = useState<Snapshot | null>(null);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const revision = useRef(0);
  const refresh = useCallback(
    async (options?: { throwOnError?: boolean }) => {
      const current = ++revision.current;
      setRefreshing(true);
      try {
        const data = await api<Snapshot>("/api/state");
        if (current !== revision.current) return;
        setState(data);
        setError("");
        setLastUpdated(new Date());
      } catch (e) {
        if (current !== revision.current) {
          if (options?.throwOnError) throw e;
          return;
        }
        if (e instanceof ApiError && e.status === 401) {
          setState(null);
          router.replace("/?auth=login");
        } else {
          setError(errorMessage(e));
        }
        if (options?.throwOnError) throw e;
      } finally {
        if (current === revision.current) setRefreshing(false);
      }
    },
    [router],
  );
  useEffect(() => {
    let cancelled = false;
    void api<Snapshot>("/api/state")
      .then((data) => {
        if (!cancelled) {
          setState(data);
          setError("");
          setLastUpdated(new Date());
        }
      })
      .catch((e) => {
        if (cancelled) return;
        if (e instanceof ApiError && e.status === 401)
          router.replace("/?auth=login");
        else setError(errorMessage(e));
      });
    return () => {
      cancelled = true;
    };
  }, [router]);
  const value = useMemo<ConsoleContextValue>(
    () => ({
      state,
      refresh,
      refreshing,
      // Only the first load counts as loading: a refresh keeps the data.
      loading: !state && !error,
      error,
      lastUpdated,
      clearError: () => setError(""),
    }),
    [state, refresh, refreshing, error, lastUpdated],
  );
  // A different session can replace the cookie in another tab. Never carry
  // request bodies, form drafts or revealed secrets into a different scope.
  const scope = state
    ? JSON.stringify([
        state.surface,
        state.user.id,
        state.user.operator,
        state.tenant.id,
        state.project.id,
      ])
    : "loading";
  return (
    <StateContext.Provider key={scope} value={value}>
      <ConsoleSurfaceProvider surface={state?.surface ?? null}>
        {children}
      </ConsoleSurfaceProvider>
    </StateContext.Provider>
  );
}

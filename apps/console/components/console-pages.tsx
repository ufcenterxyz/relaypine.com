"use client";
import Link from "next/link";
import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { Button } from "@heroui/react";
import { useConsole } from "./console-provider";
import { Overview } from "./pages/overview";
import { Keys } from "./pages/keys";
import { Usage } from "./pages/usage";
import { Billing } from "./pages/billing";
import { Customers } from "./pages/customers";
import { Models } from "./pages/models";
import { ModelsAdmin } from "./pages/models-admin";
import { Upstreams } from "./pages/upstreams";
import { Proxies } from "./pages/proxies";
import { Routing } from "./pages/routing";
import { Empty, usePageTitle } from "./shared";
import { t } from "@/i18n";
import { useLocale } from "@/app/providers";

const forbiddenSections = ["upstreams", "proxies", "routing", "customers"];

export function ConsolePage({ section }: { section: string }) {
  // A root of the product: it has to re-render when the locale changes, or
  // the page below it would keep reading the old dictionary. See LocaleProvider.
  useLocale();
  const { state } = useConsole();
  const router = useRouter();
  const isOperator = state.surface === "admin" && state.user.operator;
  const forbidden = forbiddenSections.includes(section) && !isOperator;
  // Built here, not at module scope: a constant would keep the language it
  // was imported with.
  const titles: Record<string, string> = {
    "": t.overview,
    keys: t.keys,
    models: t.models,
    usage: t.usage,
    billing: t.billing,
    upstreams: t.upstreams,
    proxies: t.proxies,
    routing: t.routing,
    customers: t.customers,
  };
  usePageTitle(titles[section] ?? t.notFound);
  useEffect(() => {
    if (forbidden) router.replace("/app");
  }, [forbidden, router]);
  // A section this surface may not see is replaced at once: nothing is
  // rendered while the redirect runs, so no empty state flashes.
  if (forbidden) return null;
  switch (section) {
    case "":
      return <Overview />;
    case "keys":
      return <Keys />;
    case "models":
      return isOperator ? <ModelsAdmin /> : <Models />;
    case "usage":
      return <Usage />;
    case "billing":
      return <Billing />;
    case "upstreams":
      return <Upstreams />;
    case "proxies":
      return <Proxies />;
    case "routing":
      return <Routing />;
    case "customers":
      return <Customers />;
    default:
      return (
        <Empty
          title={t.notFound}
          body={t.notFoundBody}
          action={
            <Button as={Link} href="/app" color="primary">
              {t.returnOverview}
            </Button>
          }
        />
      );
  }
}

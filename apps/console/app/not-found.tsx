"use client";
import Link from "next/link";
import { Button } from "@heroui/react";
import { t } from "@/i18n";
import { Brand, ThemeToggle } from "@/components/shared";
import { useLocale } from "./providers";

// A route that does not exist, in the same style as the error page.
export default function NotFound() {
  // A root of its own: it has to re-render when the locale changes. See LocaleProvider.
  useLocale();
  return (
    <main className="rp-route-error">
      <div className="rp-route-error-top">
        <Brand />
        <ThemeToggle />
      </div>
      <h1>{t.notFound}</h1>
      <p>{t.notFoundBody}</p>
      <div className="rp-route-error-actions">
        <Button as={Link} href="/app" color="primary">
          {t.console}
        </Button>
        <Button as={Link} href="/" variant="light">
          {t.home}
        </Button>
      </div>
    </main>
  );
}

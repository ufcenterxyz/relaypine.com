"use client";
import Link from "next/link";
import { Button } from "@heroui/react";
import { t } from "@/i18n";
import { Brand, ThemeToggle } from "@/components/shared";
import { useLocale } from "./providers";

// A route-level failure: the brand, the theme toggle, what happened, a way to
// try again, and the two places the visitor can go.
export default function ErrorPage({
  error,
  reset,
}: {
  error?: Error & { digest?: string };
  reset: () => void;
}) {
  // A root of its own: it has to re-render when the locale changes. See LocaleProvider.
  useLocale();
  return (
    <main className="rp-route-error">
      <div className="rp-route-error-top">
        <Brand />
        <ThemeToggle />
      </div>
      <h1>{t.error}</h1>
      <p role="alert">
        {error?.message ? error.message : t.errorBody}
      </p>
      <div className="rp-route-error-actions">
        <Button color="primary" onPress={reset}>
          {t.retry}
        </Button>
        <Button as={Link} href="/app" variant="bordered">
          {t.console}
        </Button>
        <Button as={Link} href="/" variant="light">
          {t.home}
        </Button>
      </div>
    </main>
  );
}

"use client";
import Link from "next/link";
import { Button } from "@heroui/react";
import { en as t } from "@/i18n/en";
import { Brand, ThemeToggle } from "@/components/shared";

// A route-level failure: the brand, the theme toggle, what happened, a way to
// try again, and the two places the visitor can go.
export default function ErrorPage({
  error,
  reset,
}: {
  error?: Error & { digest?: string };
  reset: () => void;
}) {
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

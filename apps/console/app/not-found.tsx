"use client";
import Link from "next/link";
import { Button } from "@heroui/react";
import { en as t } from "@/i18n/en";
import { Brand, ThemeToggle } from "@/components/shared";

// A route that does not exist, in the same style as the error page.
export default function NotFound() {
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

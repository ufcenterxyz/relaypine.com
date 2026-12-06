"use client";
import { useState } from "react";
import { Button, Input } from "@heroui/react";
import { Search } from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { count } from "@/lib/format";
import { useConsole } from "../console-provider";
import { Empty, ListPage, PageHeader } from "../shared";
import { RequestTable } from "../request-table";

export function Usage() {
  const { state } = useConsole();
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<"all" | "completed" | "errors">("all");
  const rows = state.requests.filter((row) => {
    const matchesSearch =
      `${row.model} ${row.id} ${row.status} ${row.error_code ?? ""}`
        .toLowerCase()
        .includes(search.toLowerCase());
    const matchesStatus =
      filter === "all" ||
      (filter === "completed"
        ? row.status === "completed" || row.status === "succeeded"
        : !!row.error_code);
    return matchesSearch && matchesStatus;
  });
  return (
    <ListPage>
      <PageHeader title={t.usage} description={t.usageDescription} />
      <div className="rp-console-usage-toolbar">
        <div className="rp-console-segmented" aria-label={t.status}>
          {(
            [
              { id: "all", label: c.allRequestsFilter },
              { id: "completed", label: c.successfulFilter },
              { id: "errors", label: c.errorsFilter },
            ] as const
          ).map((item) => (
            <Button
              key={item.id}
              variant="light"
              aria-pressed={filter === item.id}
              onPress={() => setFilter(item.id)}
            >
              {item.label}
            </Button>
          ))}
        </div>
        <Input
          aria-label={t.searchRequests}
          placeholder={t.searchRequests}
          value={search}
          onValueChange={setSearch}
          isClearable
          onClear={() => setSearch("")}
          startContent={<Search size={16} className="text-default-400" />}
          className="rp-console-search"
        />
      </div>
      {(search || filter !== "all") && !rows.length ? (
        <Empty
          title={t.noResults}
          body={t.resetSearch}
          action={
            <Button
              variant="flat"
              onPress={() => {
                setSearch("");
                setFilter("all");
              }}
            >
              {t.all}
            </Button>
          }
        />
      ) : (
        <RequestTable requests={rows} resetKey={`${filter}|${search}`} />
      )}
      <div className="rp-console-table-meta">
        <span>
          {count(rows.length)} {c.matchingRequests}
        </span>
        <span>{c.usageScopeNote}</span>
      </div>
    </ListPage>
  );
}

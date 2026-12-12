"use client";
import { useId, useMemo, useRef, useState, useEffect } from "react";
import { Button, Popover, PopoverContent, PopoverTrigger, addToast } from "@heroui/react";
import { AlertTriangle, Check, Copy, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { t, k } from "@/i18n";

import { api, errorMessage } from "@/lib/api";
import { count, dateTime } from "@/lib/format";
import { resourceStatus } from "@/lib/status";
import type { AccessKey } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  BusyButton,
  CopyButton,
  DataTable,
  DateText,
  Dialog,
  Empty,
  ErrorBox,
  FilterTabs,
  IconButton,
  InfoLine,
  ListPage,
  ListToolbar,
  PageHeader,
  SearchInput,
  Status,
  type Column,
} from "../shared";
import { Integration, modelCount, sdkBaseURL, sdkLabel } from "../marketing";
import { KeyForm, type KeyFormValues } from "../forms/key-form";

// The snapshot returns at most this many keys.
const keyCap = 500;
const pageSize = 20;

// A name is cut for a dialog title, at a word when there is one; the whole
// name stays in the tooltip.
const shorten = (value: string, max = 40) => {
  if (value.length <= max) return value;
  const cut = value.slice(0, max - 1);
  const space = cut.lastIndexOf(" ");
  return `${(space > max / 2 ? cut.slice(0, space) : cut).trimEnd()}…`;
};

// The models a key may call: the count, with every ID in a popover. The list
// scrolls inside the popover, so a key with 100 models stays readable.
function ModelAccess({ models }: { models: string[] }) {
  const titleId = useId();
  if (!models.length) return <span className="rp-keys-all">{t.allModels}</span>;
  return (
    <Popover placement="bottom" showArrow>
      <PopoverTrigger>
        <button type="button" className="rp-keys-models">
          {modelCount(models.length)}
        </button>
      </PopoverTrigger>
      <PopoverContent
        role="dialog"
        aria-label={k.modelsListTitle}
        className="max-w-[min(22rem,calc(100vw-2rem))] items-start px-4 py-3 text-left"
      >
        <p id={titleId} className="mb-2 text-sm font-medium">
          {k.modelsListTitle}
        </p>
        <ul className="rp-keys-models-list" aria-labelledby={titleId}>
          {models.map((id) => (
            <li key={id}>
              <code>{id}</code>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

// The secret of a new key. It is shown once: closing without copying asks
// for a confirmation first.
function SecretDialog({
  name,
  secret,
  models,
  rpm,
  baseURL,
  onClose,
}: {
  name: string;
  secret: string;
  models: string[];
  rpm: number;
  baseURL: string;
  onClose: () => void;
}) {
  const [copied, setCopied] = useState(false);
  const [warning, setWarning] = useState(false);
  const warningRef = useRef<HTMLDivElement>(null);
  const copyRef = useRef<HTMLButtonElement>(null);
  const secretId = "rp-keys-secret-label";
  // The warning takes focus when it appears, so the reason the dialog is
  // still open is where the keyboard is.
  useEffect(() => {
    if (warning) warningRef.current?.focus({ preventScroll: true });
  }, [warning]);
  const close = () => {
    if (copied || warning) onClose();
    else setWarning(true);
  };
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(secret);
      setCopied(true);
      setWarning(false);
      addToast({ title: k.keyCopied, color: "success" });
    } catch {
      addToast({ title: t.copyFailed, color: "danger" });
    }
  };
  return (
    <Dialog
      isOpen
      onClose={close}
      eyebrow={k.secretEyebrow}
      title={t.secretTitle}
      description={t.secretBody}
      size="lg"
      className="rp-modal rp-keys-dialog max-h-[85dvh]"
      footer={
        <Button variant="bordered" onPress={onClose}>
          {k.savedIt}
        </Button>
      }
    >
      <p className="rp-keys-secret-name">{name}</p>
      <div className="rp-keys-secret">
        <p id={secretId} className="rp-keys-label">
          {k.secretLabel}
        </p>
        <div className="rp-keys-secret-row">
          <code aria-describedby={secretId} className="rp-keys-secret-value">
            {secret}
          </code>
          <Button
            ref={copyRef}
            color="primary"
            className="rp-keys-copy"
            startContent={
              copied ? <Check size={16} aria-hidden="true" /> : <Copy size={16} aria-hidden="true" />
            }
            onPress={copy}
          >
            {k.copyKey}
          </Button>
        </div>
        {warning && (
          <div
            className="rp-keys-warning"
            role="alert"
            tabIndex={-1}
            ref={warningRef}
          >
            <AlertTriangle size={16} strokeWidth={1.7} aria-hidden="true" />
            <div>
              <p>{k.closeConfirmBody}</p>
              <div className="rp-keys-warning-actions">
                <Button color="danger" size="sm" onPress={onClose}>
                  {k.closeWithoutCopying}
                </Button>
                <Button
                  variant="light"
                  size="sm"
                  onPress={() => {
                    setWarning(false);
                    // The alert the keyboard was on goes away with the warning,
                    // so focus moves to the action it was steering toward.
                    copyRef.current?.focus({ preventScroll: true });
                  }}
                >
                  {k.back}
                </Button>
              </div>
            </div>
          </div>
        )}
      </div>
      <div className="rp-keys-endpoints">
        <p className="rp-keys-label">{t.integrationBase}</p>
        <p className="rp-keys-help">{k.baseURLsHelp}</p>
        {(["openai", "anthropic"] as const).map((provider) => (
          <div className="rp-keys-endpoint" key={provider}>
            <span className="rp-keys-endpoint-label">{sdkLabel(provider)}</span>
            <code>{sdkBaseURL(baseURL, provider)}</code>
            <CopyButton value={sdkBaseURL(baseURL, provider)} />
          </div>
        ))}
      </div>
      <div className="rp-keys-scope">
        <p className="rp-keys-label">{k.scopeTitle}</p>
        <dl>
          <div>
            <dt>{t.keyModels}</dt>
            <dd>
              {models.length ? (
                <>
                  {modelCount(models.length)}
                  <span className="rp-keys-scope-models">{models.join(", ")}</span>
                </>
              ) : (
                t.allModels
              )}
            </dd>
          </div>
          <div>
            <dt>{t.rpm}</dt>
            <dd>{count(rpm)}</dd>
          </div>
        </dl>
      </div>
    </Dialog>
  );
}

// Revoking is irreversible, so the dialog names the key and says what it is.
function RevokeDialog({
  target,
  onClose,
  onRevoke,
}: {
  target: AccessKey;
  onClose: () => void;
  onRevoke: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const errorBlock = useRef<HTMLDivElement>(null);
  // A failed revoke keeps the dialog open and moves focus to the message.
  useEffect(() => {
    if (error) errorBlock.current?.focus({ preventScroll: true });
  }, [error]);
  // The flag is set again on every mount: React's strict mode runs the
  // cleanup of an effect once before the effect it belongs to.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  return (
    <Dialog
      isOpen
      onClose={onClose}
      eyebrow={k.revokeEyebrow}
      title={
        <span title={target.name}>
          {k.revokeName.replace("{name}", shorten(target.name))}
        </span>
      }
      size="md"
      className="rp-modal rp-keys-dialog max-h-[85dvh]"
      footer={
        <>
          <Button variant="light" onPress={onClose}>
            {t.cancel}
          </Button>
          <BusyButton
            color="danger"
            busy={busy}
            onPress={async () => {
              if (busy) return;
              setBusy(true);
              setError("");
              try {
                await onRevoke();
                if (mounted.current) onClose();
              } catch (e) {
                if (mounted.current) setError(errorMessage(e));
                else addToast({ title: errorMessage(e), color: "danger" });
              } finally {
                if (mounted.current) setBusy(false);
              }
            }}
          >
            <span title={target.name}>
              {k.revokeName.replace("{name}", shorten(target.name))}
            </span>
          </BusyButton>
        </>
      }
    >
      {error && (
        <div ref={errorBlock} tabIndex={-1}>
          <ErrorBox message={error} />
        </div>
      )}
      <dl className="rp-keys-facts">
        <div>
          <dt>{k.revokeDetailPrefix}</dt>
          <dd>
            <code>{target.prefix}••••</code>
          </dd>
        </div>
        <div>
          <dt>{k.revokeDetailModels}</dt>
          <dd>
            {target.models.length ? (
              <>
                {modelCount(target.models.length)}
                <span className="rp-keys-scope-models">
                  {target.models.join(", ")}
                </span>
              </>
            ) : (
              t.allModels
            )}
          </dd>
        </div>
        <div>
          <dt>{k.revokeDetailRpm}</dt>
          <dd>{count(target.rpm)}</dd>
        </div>
        <div>
          <dt>{k.revokeDetailCreated}</dt>
          <dd>
            <time dateTime={target.created_at}>
              {dateTime(target.created_at)}
            </time>
          </dd>
        </div>
      </dl>
      <p className="rp-keys-warning">
        <AlertTriangle size={16} strokeWidth={1.7} aria-hidden="true" />
        <span>{t.revokeBody}</span>
      </p>
      <InfoLine>{k.rotateNote}</InfoLine>
    </Dialog>
  );
}

export function Keys() {
  const { state, refresh } = useConsole();
  const [docs, setDocs] = useState(false);
  const [revoke, setRevoke] = useState<AccessKey | null>(null);
  const [keyDialog, setKeyDialog] = useState<
    "create" | (KeyFormValues & { secret: string }) | null
  >(null);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<"all" | "active" | "revoked">("all");
  const baseURL = state.app_url.replace(/\/$/, "");
  const isAdmin = state.surface === "admin" && state.user.operator;

  // The newest request of every key, from the requests this snapshot loaded.
  const lastUsed = useMemo(() => {
    const newest = new Map<string, string>();
    for (const request of state.requests) {
      const current = newest.get(request.access_key_id);
      if (!current || Date.parse(request.created_at) > Date.parse(current))
        newest.set(request.access_key_id, request.created_at);
    }
    return newest;
  }, [state.requests]);

  // Active keys first; inside a group the snapshot's newest-first order stays.
  const ordered = useMemo(
    () =>
      [...state.keys].sort(
        (a, b) => Number(b.enabled) - Number(a.enabled),
      ),
    [state.keys],
  );
  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return ordered.filter((key) => {
      const matchesStatus =
        status === "all" ||
        (status === "active" ? key.enabled : !key.enabled);
      const matchesSearch =
        !needle ||
        `${key.name} ${key.prefix}`.toLowerCase().includes(needle);
      return matchesStatus && matchesSearch;
    });
  }, [ordered, search, status]);

  const activeCount = state.keys.filter((key) => key.enabled).length;
  const revokedCount = state.keys.length - activeCount;
  const noKeys = state.keys.length === 0;

  const columns: Column[] = [
    { key: "name", label: t.name },
    { key: "models", label: t.keyModels },
    { key: "rpm", label: t.rpm, align: "right", className: "rp-keys-col-rpm" },
    { key: "status", label: t.status },
    { key: "lastUsed", label: k.lastUsed },
    { key: "created", label: t.createdAt, className: "rp-keys-col-created" },
    { key: "actions", label: t.actions, className: "rp-keys-col-actions" },
  ];

  const action = (key: AccessKey) =>
    key.enabled ? (
      <IconButton
        label={`${t.revoke}: ${key.name}`}
        color="danger"
        onPress={() => setRevoke(key)}
      >
        <Trash2 size={16} />
      </IconButton>
    ) : null;

  // The newest request of a key in the loaded history. It opens that key's
  // requests in Usage.
  const lastUsedCell = (key: AccessKey) => {
    const last = lastUsed.get(key.id);
    return last ? (
      <Link
        href={`/app/usage?key=${encodeURIComponent(key.id)}`}
        className="rp-keys-last-used"
        aria-label={`${k.lastUsed}: ${key.name}`}
      >
        <DateText value={last} />
      </Link>
    ) : (
      <span className="rp-keys-never">{k.noRequestsLoaded}</span>
    );
  };

  // After a successful revoke the row's action button is gone, so focus moves
  // to the list: the row that took its place, the card that took its place on
  // a phone, or the table's own scroll region when no row is left.
  const restoreFocus = useRef(false);
  useEffect(() => {
    if (revoke || !restoreFocus.current) return;
    restoreFocus.current = false;
    const targets = [
      ".route-table tbody th[scope='row'] .rp-keys-name",
      ".rp-data-table-cards .rp-keys-card .rp-keys-name",
      ".rp-table-scroll",
      ".rp-data-table button",
    ];
    for (const selector of targets) {
      const element = document.querySelector<HTMLElement>(selector);
      if (element && element.getClientRects().length) {
        element.focus({ preventScroll: true });
        return;
      }
    }
  }, [revoke]);

  return (
    <ListPage>
      <PageHeader
        title={t.keysTitle}
        description={
          isAdmin
            ? k.adminDescription.replace("{project}", state.project.name)
            : t.keysDescription
        }
        action={
          (isAdmin || !noKeys) && <div className="rp-keys-header-actions">
            {isAdmin && (
              <Button variant="bordered" onPress={() => setDocs(true)}>
                {t.integration}
              </Button>
            )}
            {!noKeys && (
              <Button
                color="primary"
                startContent={<Plus size={16} />}
                onPress={() => setKeyDialog("create")}
              >
                {t.createKey}
              </Button>
            )}
          </div>
        }
      />
      {isAdmin && (
        <div className="rp-keys-admin-note">
          <InfoLine>
            {k.adminScope}{" "}
            <Link href="/app/customers" className="rp-keys-link">
              {k.reviewWorkspaces}
            </Link>
          </InfoLine>
        </div>
      )}
      {!noKeys && (
        <ListToolbar
          summary={t.showingOf
            .replace("{shown}", count(filtered.length))
            .replace("{total}", count(state.keys.length))}
        >
          <FilterTabs
            label={k.filterKeys}
            value={status}
            onChange={(next) => setStatus(next as "all" | "active" | "revoked")}
            options={[
              { key: "all", label: t.all, count: state.keys.length },
              { key: "active", label: k.filterActive, count: activeCount },
              { key: "revoked", label: k.filterRevoked, count: revokedCount },
            ]}
          />
          <SearchInput
            value={search}
            onChange={setSearch}
            label={k.searchKeys}
            placeholder={k.searchKeys}
            className="rp-keys-search"
          />
        </ListToolbar>
      )}
      <DataTable
        caption={t.keys}
        columns={columns}
        dense
        resetKey={`${status}|${search}`}
        rowKeys={filtered.map((key) => key.id)}
        rowClassName={(index) =>
          filtered[index] && !filtered[index].enabled
            ? "rp-keys-row-revoked"
            : undefined
        }
        rows={filtered.map((key) => [
          <div className="rp-keys-name" key="name" tabIndex={-1}>
            <span className="rp-keys-name-text" title={key.name}>
              {key.name}
            </span>
            <span className="rp-keys-meta">
              <code className="rp-keys-prefix">{key.prefix}••••</code>
              <span className="rp-keys-created-meta">
                <DateText value={key.created_at} />
              </span>
            </span>
          </div>,
          <ModelAccess key="models" models={key.models} />,
          count(key.rpm),
          <Status key="status" {...resourceStatus(key.enabled, "key")} />,
          <div className="rp-keys-last" key="last">
            {lastUsedCell(key)}
          </div>,
          <DateText key="created" value={key.created_at} />,
          action(key),
        ])}
        mobileCard={(_row, index) => {
          const key = filtered[index];
          if (!key) return null;
          return (
            <div className="rp-keys-card">
              <div className="rp-keys-card-head">
                <div className="rp-keys-name" tabIndex={-1}>
                  <span className="rp-keys-name-text" title={key.name}>
                    {key.name}
                  </span>
                  <span className="rp-keys-meta">
                    <code className="rp-keys-prefix">{key.prefix}••••</code>
                    <span className="rp-keys-created-meta">
                      <DateText value={key.created_at} />
                    </span>
                  </span>
                </div>
                <Status {...resourceStatus(key.enabled, "key")} />
              </div>
              <p className="rp-keys-card-meta">
                <ModelAccess models={key.models} />
                <span aria-hidden="true">·</span>
                <span>
                  {count(key.rpm)} {t.rpm.toLowerCase()}
                </span>
              </p>
              <div className="rp-keys-card-foot">
                <span className="rp-keys-card-last">{lastUsedCell(key)}</span>
                {action(key)}
              </div>
            </div>
          );
        }}
        pageSize={pageSize}
        footer={
          <span>
            {k.lastUsedScope}{" "}
            {state.keys.length >= keyCap
              ? k.keysCap
              : k.keysScope.replace("{count}", count(state.keys.length))}
          </span>
        }
        empty={
          noKeys ? (
            <Empty
              title={t.noKeys}
              body={t.noKeysBody}
              action={
                <Button
                  color="primary"
                  startContent={<Plus size={16} />}
                  onPress={() => setKeyDialog("create")}
                >
                  {t.createKey}
                </Button>
              }
            />
          ) : (
            <Empty
              title={t.noResults}
              body={`${t.resetSearch} ${k.searchScope}`}
              action={
                <Button
                  variant="bordered"
                  onPress={() => {
                    setSearch("");
                    setStatus("all");
                  }}
                >
                  {k.clearFilters}
                </Button>
              }
            />
          )
        }
      />
      {keyDialog === "create" && (
        <KeyForm
          models={state.models}
          onClose={() => setKeyDialog(null)}
          onSubmit={async (values) => {
            const result = await api<{ key?: AccessKey; secret: string }>(
              "/api/keys",
              values,
            );
            // Replace the form with the one-time secret before refreshing.
            // The two dialogs must never compete for focus on a slow network.
            setKeyDialog({
              name: result.key?.name ?? values.name,
              secret: result.secret,
              models: result.key?.models ?? values.models,
              rpm: result.key?.rpm ?? values.rpm,
            });
            void refresh();
          }}
        />
      )}
      {keyDialog && keyDialog !== "create" && (
        <SecretDialog
          name={keyDialog.name}
          secret={keyDialog.secret}
          models={keyDialog.models}
          rpm={keyDialog.rpm}
          baseURL={baseURL}
          onClose={() => setKeyDialog(null)}
        />
      )}
      {revoke && (
        <RevokeDialog
          target={revoke}
          onClose={() => setRevoke(null)}
          onRevoke={async () => {
            await api(`/api/keys/${revoke.id}`, undefined, "DELETE");
            await refresh();
            // The row's action is gone once the dialog closes, so the effect
            // above moves focus into the list when it does.
            restoreFocus.current = true;
            addToast({ title: t.keyRevoked, color: "success" });
          }}
        />
      )}
      {docs && (
        <Integration
          models={state.models}
          appURL={baseURL}
          onClose={() => setDocs(false)}
        />
      )}
    </ListPage>
  );
}

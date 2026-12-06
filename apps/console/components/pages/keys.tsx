"use client";
import { useState } from "react";
import { Button, addToast } from "@heroui/react";
import { Plus, Trash2 } from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { api } from "@/lib/api";
import { count, dateShort } from "@/lib/format";
import { resourceStatus } from "@/lib/status";
import type { AccessKey } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  CodeBlock,
  Confirm,
  CopyButton,
  DataTable,
  Dialog,
  Empty,
  IconButton,
  PageHeader,
  Status,
  Truncated,
} from "../shared";
import { ResourceForm, type Field } from "../resource-form";
import {
  Integration,
  modelCount,
  sdkBaseURL,
  sdkLabel,
  sdkModels,
  sdkOrder,
} from "../marketing";

export function Keys() {
  const { state, refresh } = useConsole();
  const [adding, setAdding] = useState(false);
  const [secret, setSecret] = useState("");
  const [revoke, setRevoke] = useState<AccessKey | null>(null);
  const [docs, setDocs] = useState(false);
  const baseURL = state.app_url.replace(/\/$/, "");
  const byApi = sdkModels(state.models);
  const fields: Field[] = [
    {
      key: "name",
      label: t.name,
      placeholder: t.keyNamePlaceholder,
      required: true,
    },
    { key: "rpm", label: t.rpm, type: "number", min: 1, required: true },
    { key: "models", label: t.allowedModels, description: t.modelAccessHelp },
  ];
  return (
    <>
      <PageHeader
        title={t.keys}
        description={t.keysDescription}
        action={
          <Button
            color="primary"
            startContent={<Plus size={16} />}
            onPress={() => setAdding(true)}
          >
            {t.createKey}
          </Button>
        }
      />
      <div className="rp-console-resource-summary">
        <div>
          <span>{c.keysConfigured}</span>
          <strong>{count(state.keys.length)}</strong>
        </div>
        <div>
          <span>{c.activeKeys}</span>
          <strong>
            {count(state.keys.filter((key) => key.enabled).length)}
          </strong>
        </div>
        <div>
          <span>{c.keyRevokedCount}</span>
          <strong>
            {count(state.keys.filter((key) => !key.enabled).length)}
          </strong>
        </div>
      </div>
      <DataTable
        caption={t.keys}
        columns={[
          t.name,
          t.prefix,
          t.model,
          t.rpm,
          t.status,
          t.createdAt,
          t.actions,
        ]}
        rows={state.keys.map((key) => [
          <Truncated key="name" text={key.name} className="max-w-52" />,
          <code key="prefix" className="text-xs">
            {key.prefix}••••
          </code>,
          // The full list stays readable in the tooltip; a long list of model
          // IDs would otherwise push every other column off the table.
          <Truncated
            key="models"
            text={key.models.length ? key.models.join(", ") : t.allModels}
            className="max-w-40"
          />,
          count(key.rpm),
          <Status key="enabled" {...resourceStatus(key.enabled, "key")} />,
          dateShort(key.created_at),
          key.enabled ? (
            <IconButton
              key="revoke"
              label={t.revoke}
              color="danger"
              onPress={() => setRevoke(key)}
            >
              <Trash2 size={16} />
            </IconButton>
          ) : (
            t.emptyValue
          ),
        ])}
        empty={
          <Empty
            title={t.noKeys}
            body={t.noKeysBody}
            action={
              <Button
                color="primary"
                startContent={<Plus size={16} />}
                onPress={() => setAdding(true)}
              >
                {t.createKey}
              </Button>
            }
          />
        }
      />
      <section className="rp-console-key-guide">
        <div className="rp-console-section-heading">
          <div>
            <p className="rp-console-eyebrow">{c.developerResources}</p>
            <h2>{t.integrationBase}</h2>
          </div>
          <Button variant="light" size="sm" onPress={() => setDocs(true)}>
            {t.integration}
          </Button>
        </div>
        <div className="grid gap-4 lg:grid-cols-2">
          {sdkOrder(byApi).map((provider) => (
            <CodeBlock
              key={provider}
              label={`${sdkLabel(provider)} · ${modelCount(byApi[provider].length)}`}
              code={sdkBaseURL(baseURL, provider)}
            />
          ))}
        </div>
      </section>
      {adding && (
        <ResourceForm
          title={t.createKey}
          fields={fields}
          initial={{ name: "", rpm: 60, models: "" }}
          submitLabel={t.createKey}
          onClose={() => setAdding(false)}
          onSubmit={async (values) => {
            const result = await api<{ secret: string }>("/api/keys", {
              name: values.name,
              rpm: Number(values.rpm),
              models: String(values.models)
                .split(",")
                .map((s) => s.trim())
                .filter(Boolean),
            });
            setSecret(result.secret);
            await refresh();
          }}
        />
      )}
      {secret && (
        <Dialog
          isOpen
          onClose={() => setSecret("")}
          title={t.secretTitle}
          size="lg"
          className="rp-modal max-h-[85dvh]"
          footer={
            <Button color="primary" onPress={() => setSecret("")}>
              {t.close}
            </Button>
          }
        >
          <p className="text-sm leading-6 text-default-500">{t.secretBody}</p>
          <div className="mt-3 flex items-center gap-3 rounded-[3px] border border-default-200 p-3">
            <code
              aria-label={t.keySecretLabel}
              className="min-w-0 flex-1 break-all text-xs"
            >
              {secret}
            </code>
            <CopyButton value={secret} />
          </div>
        </Dialog>
      )}
      {revoke && (
        <Confirm
          title={`${t.revokeTitle}: ${revoke.name}`}
          body={t.revokeBody}
          action={t.revoke}
          onClose={() => setRevoke(null)}
          onConfirm={async () => {
            await api(`/api/keys/${revoke.id}`, undefined, "DELETE");
            await refresh();
            addToast({ title: t.keyRevoked, color: "success" });
          }}
        />
      )}
      {docs && (
        <Integration models={state.models} appURL={baseURL} onClose={() => setDocs(false)} />
      )}
    </>
  );
}

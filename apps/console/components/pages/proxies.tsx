"use client";
import { useState } from "react";
import { Button, addToast } from "@heroui/react";
import { Edit3, Power, ShieldCheck } from "lucide-react";
import { en as t } from "@/i18n/en";
import { consoleEn as c } from "@/i18n/console-en";
import { api, errorMessage } from "@/lib/api";
import { resourceStatus } from "@/lib/status";
import type { Proxy } from "@/lib/types";
import { useConsole } from "../console-provider";
import {
  Confirm,
  DataTable,
  Empty,
  IconButton,
  ListPage,
  PageHeader,
  Status,
} from "../shared";
import {
  ResourceForm,
  enabledField,
  type FormConfig,
} from "../resource-form";

export function Proxies() {
  const { state, refresh } = useConsole();
  const [form, setForm] = useState<FormConfig | null>(null);
  const [disable, setDisable] = useState<Proxy | null>(null);
  const [busy, setBusy] = useState("");
  async function save(body: unknown) {
    await api("/api/admin/proxies", body);
    await refresh();
    addToast({ title: t.saved, color: "success" });
  }
  function open(proxy?: Proxy) {
    setForm({
      title: proxy ? t.editProxy : t.addProxy,
      // An Add dialog names the action; an Edit dialog says "Save changes".
      submitLabel: proxy ? t.save : t.addProxy,
      fields: [
        { key: "name", label: t.name, required: true },
        {
          key: "url",
          label: t.proxyURL,
          type: "password",
          required: !proxy,
          description: proxy ? t.preserveProxy : t.proxyHelp,
        },
        enabledField,
      ],
      initial: {
        name: proxy?.name ?? "",
        url: "",
        enabled: proxy?.enabled ?? true,
      },
      onSubmit: async (values) => {
        if (values.url) {
          try {
            const url = new URL(String(values.url));
            if (
              !["socks5:", "socks5h:"].includes(url.protocol) ||
              !url.hostname ||
              !url.port
            )
              throw new Error();
          } catch {
            throw new Error(t.proxyURLInvalid);
          }
        }
        await save({ ...values, id: proxy?.id });
      },
    });
  }
  return (
    <ListPage>
      <PageHeader
        title={t.proxies}
        description={t.proxiesDescription}
        action={
          <Button color="primary" onPress={() => open()}>
            {t.addProxy}
          </Button>
        }
      />
      <DataTable
        caption={t.proxies}
        columns={[t.name, t.connection, t.status, t.actions]}
        rows={(state.proxies ?? []).map((proxy) => [
          proxy.name,
          <code key="url" className="text-xs">
            {proxy.masked_url}
          </code>,
          <Status key="enabled" {...resourceStatus(proxy.enabled)} />,
          <div key="actions" className="flex">
            <IconButton label={t.edit} onPress={() => open(proxy)}>
              <Edit3 size={16} />
            </IconButton>
            <IconButton
              label={proxy.enabled ? t.disable : t.enable}
              busy={busy === proxy.id}
              onPress={() => {
                if (proxy.enabled) setDisable(proxy);
                else {
                  setBusy(proxy.id);
                  void save({
                    id: proxy.id,
                    name: proxy.name,
                    url: "",
                    enabled: true,
                  })
                    .catch((e) =>
                      addToast({ title: errorMessage(e), color: "danger" }),
                    )
                    .finally(() => setBusy(""));
                }
              }}
            >
              <Power size={16} />
            </IconButton>
          </div>,
        ])}
        empty={
          <Empty
            title={t.noProxies}
            body={t.noProxiesBody}
            action={
              <Button color="primary" onPress={() => open()}>
                {t.addProxy}
              </Button>
            }
          />
        }
      />
      <div className="rp-console-inline-note">
        <ShieldCheck size={19} strokeWidth={1.6} />
        <div>
          <h2>{c.proxySafety}</h2>
          <p>{t.proxyPolicy}</p>
        </div>
      </div>
      {form && <ResourceForm {...form} onClose={() => setForm(null)} />}
      {disable && (
        <Confirm
          title={`${t.disabledConfirmTitle}: ${disable.name}`}
          body={t.disabledConfirmBody}
          action={t.disable}
          onClose={() => setDisable(null)}
          onConfirm={() =>
            save({
              id: disable.id,
              name: disable.name,
              url: "",
              enabled: false,
            })
          }
        />
      )}
    </ListPage>
  );
}

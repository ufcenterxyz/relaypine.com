"use client";

import { useEffect, useState, useSyncExternalStore } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Button, Tabs, Tab } from "@heroui/react";
import {
  ArrowRight,
  ArrowUpRight,
  ArrowUp,
  Github,
  Route,
  KeyRound,
  ReceiptText,
  Braces,
  Check,
} from "lucide-react";
import type { Copy } from "@/i18n/en";
import { en } from "@/i18n/en";
import { zh } from "@/i18n/zh";
import type { AuthCopy } from "@/i18n/auth-en";
import { authEn } from "@/i18n/auth-en";
import { authZh } from "@/i18n/auth-zh";
import type { DeepSeekCopy } from "@/i18n/deepseek-en";
import { deepseek as deepseekEn } from "@/i18n/deepseek-en";
import { deepseekZh } from "@/i18n/deepseek-zh";
import { marketing } from "@/i18n/marketing-en";
import { marketingZh } from "@/i18n/marketing-zh";
import { routingDemo } from "@/i18n/routing-demo-en";
import { routingDemoZh } from "@/i18n/routing-demo-zh";
import { landingEn } from "@/i18n/areas/landing-en";
import { landingZh } from "@/i18n/areas/landing-zh";
import { GITHUB_REPOSITORY_URL } from "@/config/links";
import { api } from "@/lib/api";
import { count, setFormatLocale } from "@/lib/format";
import type { Model } from "@/lib/types";
import { isDeepSeekModel, protocolsOf } from "@/lib/vendors";
import { RoutingDemo } from "./routing-demo";
import { AuthModal } from "./auth-modal";
import { Brand, CodeBlock, Dialog, ThemeToggle } from "./shared";

// The quickstart for one SDK at a deployment's base URLs: the hosted service
// on the landing page, and the workspace's own app URL once signed in.
export function sdkCode(provider: string, model = "MODEL_ID", appURL = "https://relaypine.com") {
  const baseURL = sdkBaseURL(appURL.replace(/\/$/, ""), provider === "openai" ? "openai" : "anthropic");
  return provider === "openai"
    ? `import OpenAI from "openai";\n\nconst client = new OpenAI({\n  apiKey: process.env.RELAYPINE_API_KEY,\n  baseURL: "${baseURL}",\n});\n\nconst response = await client.responses.create({\n  model: "${model}",\n  input: "Hello from RelayPine",\n});`
    : `import Anthropic from "@anthropic-ai/sdk";\n\nconst client = new Anthropic({\n  apiKey: process.env.RELAYPINE_API_KEY,\n  baseURL: "${baseURL}",\n});\n\nconst response = await client.messages.create({\n  model: "${model}",\n  max_tokens: 1024,\n  messages: [{ role: "user", content: "Hello" }],\n});`;
}

const sdkProviders = ["openai", "anthropic"] as const;
export type SdkProvider = (typeof sdkProviders)[number];

// The SDK each base URL serves and the APIs it carries. DeepSeek models are
// listed under both.
export function sdkLabel(provider: SdkProvider) {
  return provider === "openai" ? deepseekEn.sdkOpenAI : deepseekEn.sdkAnthropic;
}

export function sdkBaseURL(appURL: string, provider: SdkProvider) {
  return `${appURL}/${provider === "openai" ? "openai/v1" : "anthropic"}`;
}

// Each SDK base URL serves the enabled models of its protocol. A DeepSeek
// model has one ID on both.
export function sdkModels(models: Model[]): Record<SdkProvider, Model[]> {
  const enabled = models.filter((model) => model.enabled);
  return {
    openai: enabled.filter((model) => protocolsOf(model).includes("openai")),
    anthropic: enabled.filter((model) => protocolsOf(model).includes("anthropic")),
  };
}

// Claude Code and Codex settings for a workspace's DeepSeek models. The
// context limits keep agent sessions within the 2 MiB request limit.
export function deepSeekAgentSnippets(appURL: string, models: Model[]) {
  const deepseek = models.filter((model) => model.enabled && isDeepSeekModel(model) && model.kind !== "image");
  if (!deepseek.length) return null;
  const ids = deepseek.map((model) => model.id);
  const readsImages = (id: string) => !!deepseek.find((model) => model.id === id)?.input_modalities?.includes("image");
  // A model that reads text only receives images as "[Unsupported Image]".
  const textOnly = (id: string) => (readsImages(id) ? "" : deepseekEn.textOnly.replace("{model}", id));
  // Claude Code sends pasted screenshots to whichever model it runs and
  // cannot tell which models read text only, so every model it is given, the
  // small one for background tasks included, is one that accepts images:
  // deepseek-flash where it is published. deepseek-v4-pro, which reads text
  // only, is an opt-in main model.
  const claude = ids.includes("deepseek-flash") ? "deepseek-flash" : (ids.find(readsImages) ?? ids[0]);
  const optIn = ids.includes("deepseek-v4-pro") && claude !== "deepseek-v4-pro" ? "deepseek-v4-pro" : "";
  // Codex runs deepseek-v4-pro where it is published, with a note when that
  // model reads text only.
  const codex = ids.includes("deepseek-v4-pro") ? "deepseek-v4-pro" : ids.includes("deepseek-flash") ? "deepseek-flash" : ids[0];
  const base = appURL.replace(/\/$/, "");
  return {
    claudeCode: [
      `export ANTHROPIC_BASE_URL=${base}/anthropic`,
      "export ANTHROPIC_AUTH_TOKEN=<RelayPine API key>",
      `export ANTHROPIC_MODEL=${claude}`,
      `export ANTHROPIC_DEFAULT_OPUS_MODEL=${claude}`,
      `export ANTHROPIC_DEFAULT_SONNET_MODEL=${claude}`,
      `export ANTHROPIC_DEFAULT_HAIKU_MODEL=${claude}`,
      `export CLAUDE_CODE_SUBAGENT_MODEL=${claude}`,
      "export CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000",
      ...(optIn
        ? [
            `# ${deepseekEn.claudeCodeOptIn.replace("{model}", optIn)}`,
            ...(textOnly(optIn) ? [`# ${textOnly(optIn)}`] : []),
            `# export ANTHROPIC_MODEL=${optIn}`,
          ]
        : []),
    ].join("\n"),
    claudeCodeNote: readsImages(claude) ? deepseekEn.claudeCodeImages.replace("{model}", claude) : textOnly(claude),
    claudeCodeSettings: `{\n  "permissions": {\n    "deny": ["WebSearch"]\n  }\n}`,
    codex: [
      `model = "${codex}"`,
      'model_provider = "relaypine"',
      "model_context_window = 300000",
      "model_auto_compact_token_limit = 250000",
      'web_search = "disabled"',
      "",
      "[model_providers.relaypine]",
      'name = "RelayPine"',
      `base_url = "${base}/openai/v1"`,
      'wire_api = "responses"',
      'env_key = "RELAYPINE_API_KEY"',
    ].join("\n"),
    // The Claude Code note already covers a model both agents use.
    codexNote: codex === claude ? "" : textOnly(codex),
  };
}

// APIs with models come first, so examples never start on an empty one.
export function sdkOrder(
  available?: Record<SdkProvider, Model[]>,
): SdkProvider[] {
  if (!available) return [...sdkProviders];
  return [...sdkProviders].sort(
    (a, b) => Number(available[b].length > 0) - Number(available[a].length > 0),
  );
}

export function modelCount(n: number) {
  return n === 1 ? en.modelCountOne : en.modelCount.replace("{count}", count(n));
}

// The dictionaries the landing page and its two dialogs read. The console
// pages that import Integration, sdkLabel and the rest keep the English
// module constants; only this page's own rendering follows the choice.
export interface LandingCopy {
  t: Copy;
  m: Record<keyof typeof marketing, string>;
  w: AuthCopy;
  d: Record<keyof typeof routingDemo, string>;
  ds: DeepSeekCopy;
  l: Record<keyof typeof landingEn, string>;
}

export type LandingLocale = "en" | "zh";

const COPY: Record<LandingLocale, LandingCopy> = {
  en: { t: en, m: marketing, w: authEn, d: routingDemo, ds: deepseekEn, l: landingEn },
  zh: { t: zh, m: marketingZh, w: authZh, d: routingDemoZh, ds: deepseekZh, l: landingZh },
};

const LOCALE_KEY = "relaypine_locale";
const LOCALE_EVENT = "relaypine-locale";

function subscribeLocale(callback: () => void) {
  window.addEventListener(LOCALE_EVENT, callback);
  window.addEventListener("storage", callback);
  return () => {
    window.removeEventListener(LOCALE_EVENT, callback);
    window.removeEventListener("storage", callback);
  };
}

// A stored choice wins; a first visit follows the browser. The server render
// is English, and useSyncExternalStore switches to this after hydration.
function readLocale(): LandingLocale {
  try {
    const stored = window.localStorage.getItem(LOCALE_KEY);
    if (stored === "en" || stored === "zh") return stored;
  } catch {
    // A blocked storage is a first visit.
  }
  return /^zh/i.test(navigator.language || "") ? "zh" : "en";
}

function writeLocale(next: LandingLocale) {
  try {
    window.localStorage.setItem(LOCALE_KEY, next);
  } catch {
    // The choice then lasts until the page reloads.
  }
  window.dispatchEvent(new Event(LOCALE_EVENT));
}

function LocaleToggle({
  locale,
  onChange,
  label,
}: {
  locale: LandingLocale;
  onChange: (next: LandingLocale) => void;
  label: string;
}) {
  return (
    <div className="rp-locale" role="group" aria-label={label}>
      <button
        type="button"
        lang="en"
        aria-pressed={locale === "en"}
        onClick={() => onChange("en")}
      >
        EN
      </button>
      <button
        type="button"
        lang="zh-Hans"
        aria-pressed={locale === "zh"}
        onClick={() => onChange("zh")}
      >
        中文
      </button>
    </div>
  );
}

// Signed-in pages pass the workspace's models so the example runs as shown.
export function Integration({
  onClose,
  models,
  appURL = "https://relaypine.com",
  copy = COPY.en,
}: {
  onClose: () => void;
  models?: Model[];
  appURL?: string;
  copy?: LandingCopy;
}) {
  const { t, m, ds } = copy;
  const available = models && sdkModels(models);
  const order = sdkOrder(available);
  const [provider, setProvider] = useState<SdkProvider>(order[0]);
  const listed = available?.[provider];
  // The example calls a text endpoint, so it names a text model.
  const example = listed?.find((model) => model.kind !== "image")?.id;
  const agents = models ? deepSeekAgentSnippets(appURL, models) : null;
  return (
    <Dialog
      isOpen
      onClose={onClose}
      size="2xl"
      title={t.integrationTitle}
      description={example ? t.integrationBodyModels : t.integrationBody}
      className="rp-modal max-h-[85dvh]"
      classNames={{
        backdrop: "bg-black/40",
        header: "pt-7",
        body: "gap-4 pb-6",
      }}
    >
          <Tabs
            role="group"
            aria-label={t.provider}
            selectedKey={provider}
            onSelectionChange={(key) => setProvider(key as SdkProvider)}
            variant="underlined"
            color="primary"
          >
            {order.map((item) => (
              <Tab key={item} title={item === "openai" ? t.openai : t.anthropic} />
            ))}
          </Tabs>
          {listed && (
            <p className="text-sm text-default-500">
              {listed.length
                ? t.integrationModels.replace(
                    "{models}",
                    modelCount(listed.length),
                  )
                : t.integrationNoModels}
            </p>
          )}
          <CodeBlock
            label={m.codeFile}
            code={sdkCode(provider, example, appURL)}
            tone="ink"
          />
          {agents && (
            <section className="rp-integration-agents" aria-labelledby="deepseek-agents-title">
              <h3 id="deepseek-agents-title">{ds.agentsTitle}</h3>
              <p className="text-sm leading-6 text-default-500">{ds.servedBy}</p>
              <p className="text-sm leading-6 text-default-500">{ds.agentBodyLimit}</p>
              <CodeBlock label={ds.claudeCodeTitle} code={agents.claudeCode} />
              {agents.claudeCodeNote && <p className="text-sm leading-6 text-default-500">{agents.claudeCodeNote}</p>}
              <p className="text-sm leading-6 text-default-500">{ds.claudeCodeWebSearch}</p>
              <CodeBlock label="settings.json" code={agents.claudeCodeSettings} />
              <CodeBlock label={ds.codexTitle} code={agents.codex} />
              <p className="text-sm leading-6 text-default-500">{ds.codexWebSearch}</p>
              {agents.codexNote && <p className="text-sm leading-6 text-default-500">{agents.codexNote}</p>}
            </section>
          )}
    </Dialog>
  );
}

type Session = "unknown" | "in" | "out";
type AuthConfig = { app_url?: string };

export function Marketing() {
  const router = useRouter();
  const [auth, setAuth] = useState(false);
  const [docs, setDocs] = useState(false);
  const [provider, setProvider] = useState("openai");
  const [session, setSession] = useState<Session>("unknown");
  // The server has no way to know this deployment's URL, so the first paint
  // names the hosted service and the effect replaces it. That keeps the first
  // client render identical to the server's.
  const [appURL, setAppURL] = useState("https://relaypine.com");
  const locale = useSyncExternalStore(
    subscribeLocale,
    readLocale,
    () => "en" as LandingLocale,
  );
  const copy = COPY[locale];
  const { t, m, w, ds, l } = copy;
  const signedIn = session === "in";
  const year = new Date().getFullYear();

  useEffect(() => {
    document.documentElement.lang = locale === "zh" ? "zh-Hans" : "en";
    setFormatLocale(locale === "zh" ? "zh-CN" : "en-US");
  }, [locale]);

  useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;
    // The session and the deployment's own URL come from the two routes that
    // need no session: /api/auth/me answers 200 or 401, /api/auth/config is
    // open. Neither loads the workspace snapshot.
    void api<unknown>("/api/auth/me", undefined, "GET", controller.signal).then(
      () => {
        if (!cancelled) setSession("in");
      },
      () => {
        if (!cancelled) setSession("out");
      },
    );
    void api<AuthConfig>("/api/auth/config", undefined, "GET", controller.signal).then(
      (config) => {
        if (!cancelled) setAppURL(config.app_url || window.location.origin);
      },
      () => {
        if (!cancelled) setAppURL(window.location.origin);
      },
    );
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, []);

  // ?auth=login is where the console sends a visitor whose session is gone.
  // It waits for the session answer, so a signed-in visitor is sent on to the
  // console instead of seeing the sign-in dialog appear and disappear.
  useEffect(() => {
    if (session === "unknown") return;
    if (new URLSearchParams(window.location.search).get("auth") !== "login")
      return;
    if (session === "in") {
      router.replace("/app");
      return;
    }
    const timer = setTimeout(() => setAuth(true), 0);
    return () => clearTimeout(timer);
  }, [session, router]);

  const capabilities = [
    {
      icon: Route,
      title: m.routingTitle,
      description: m.routingDescription,
      detail: m.routingDetail,
    },
    {
      icon: ReceiptText,
      title: m.walletTitle,
      description: m.walletDescription,
      detail: m.walletDetail,
    },
    {
      icon: KeyRound,
      title: m.keysTitle,
      description: m.keysDescription,
      detail: m.keysDetail,
    },
  ];

  return (
    <div className="rp-marketing" id="top">
      <a className="rp-skip-link" href="#main">
        {l.skipToContent}
      </a>
      <header className="rp-site-header">
        <div className="rp-wrap rp-header-inner">
          <Brand />
          <nav aria-label="Main navigation" className="rp-marketing-nav">
            <a href="#gateway">{m.productNav}</a>
            <a href="#quickstart">{m.integrationNav}</a>
            <a
              href={GITHUB_REPOSITORY_URL}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={t.githubSourceNewTab}
            >
              <Github size={15} aria-hidden="true" />
              <span>{m.sourceNav}</span>
            </a>
          </nav>
          <div className="rp-header-actions">
            <LocaleToggle locale={locale} onChange={writeLocale} label={l.language} />
            <ThemeToggle />
            {signedIn ? (
              <Link href="/app" className="rp-header-signin">
                {t.console}
                <ArrowRight size={15} aria-hidden="true" />
              </Link>
            ) : (
              <Button
                onPress={() => setAuth(true)}
                className="rp-header-signin"
                endContent={<ArrowRight size={15} />}
              >
                {w.signIn}
              </Button>
            )}
          </div>
        </div>
      </header>
      <main id="main">
        <section className="rp-hero rp-wrap" aria-labelledby="hero-title">
          <div className="rp-hero-overline">
            <p className="rp-eyebrow">
              <span className="rp-signal-square" />
              {m.eyebrow}
            </p>
          </div>
          <div className="rp-hero-intro">
            <h1 id="hero-title">
              {m.title.split("\n").map((line) => (
                <span key={line}>{line}</span>
              ))}
            </h1>
            <div className="rp-hero-aside">
              <p className="rp-hero-description">{m.description}</p>
              <div className="rp-hero-actions">
                {signedIn ? (
                  <Button
                    as={Link}
                    href="/app"
                    color="primary"
                    size="lg"
                    endContent={<ArrowRight size={18} />}
                  >
                    {t.console}
                  </Button>
                ) : (
                  <Button
                    color="primary"
                    size="lg"
                    onPress={() => setAuth(true)}
                    endContent={<ArrowRight size={18} />}
                  >
                    {w.getStarted}
                  </Button>
                )}
                <a href="#quickstart">
                  {l.seeQuickstart}
                  <ArrowRight size={16} />
                </a>
                {/* The header has no room for the navigation on a phone. */}
                <a href="#gateway" className="rp-hero-phone-nav">
                  {m.productNav}
                  <ArrowRight size={16} />
                </a>
              </div>
              <p className="rp-hero-note">
                <Github size={13} aria-hidden="true" />
                {m.heroNote}
              </p>
            </div>
          </div>
          <div className="rp-providers">
            <p className="rp-eyebrow">{m.supported}</p>
            <div className="rp-provider">
              <span className="rp-provider-name">{t.openai}</span>
              <span className="rp-provider-detail">{m.openaiDetail}</span>
            </div>
            <div className="rp-provider">
              <span className="rp-provider-name">{t.anthropic}</span>
              <span className="rp-provider-detail">{m.anthropicDetail}</span>
            </div>
            <div className="rp-provider">
              <span className="rp-provider-name">{ds.vendor}</span>
              <span className="rp-provider-detail">{m.deepseekDetail}</span>
            </div>
          </div>
        </section>

        <section
          className="rp-wrap rp-workbench-section"
          id="gateway"
          aria-label={m.productNav}
        >
          <div className="rp-section-index">
            <span>{m.workbenchLabel}</span>
            <span>{m.workbenchHint}</span>
          </div>
          <RoutingDemo copy={copy} />
        </section>

        <section
          className="rp-wrap rp-native-section"
          id="quickstart"
          aria-labelledby="native-title"
        >
          <div className="rp-section-copy">
            <p className="rp-eyebrow">{m.nativeLabel}</p>
            <h2 id="native-title">{m.nativeTitle}</h2>
            <p className="rp-body-copy">{m.nativeDescription}</p>
            <ol className="rp-connection-steps">
              {[
                [m.stepOne, m.stepOneDetail],
                [m.stepTwo, m.stepTwoDetail],
                [m.stepThree, m.stepThreeDetail],
              ].map(([title, description], index) => (
                <li key={title}>
                  <span className="rp-step-number">0{index + 1}</span>
                  <div>
                    <h3>{title}</h3>
                    <p>{description}</p>
                  </div>
                </li>
              ))}
            </ol>
          </div>
          <div className="rp-sdk-panel">
            <div className="rp-sdk-heading">
              <Braces size={18} />
              <span>{m.integrationNav}</span>
              <span className="rp-sdk-language">TypeScript</span>
            </div>
            <Tabs
              role="group"
              aria-label={t.provider}
              selectedKey={provider}
              onSelectionChange={(key) => setProvider(String(key))}
              variant="underlined"
              color="primary"
              classNames={{
                base: "rp-sdk-tabs",
                tabList: "gap-6 p-0",
                tab: "h-12 px-0",
                cursor: "w-full",
              }}
            >
              <Tab key="openai" title={t.openai} />
              <Tab key="anthropic" title={t.anthropic} />
            </Tabs>
            <CodeBlock
              label={m.codeFile}
              code={sdkCode(provider, "MODEL_ID", appURL)}
              tone="ink"
            />
            <p className="rp-code-hint">
              <Check size={14} aria-hidden="true" />
              {t.integrationBody}
            </p>
          </div>
        </section>

        <section
          className="rp-capabilities"
          aria-labelledby="capabilities-title"
        >
          <div className="rp-wrap">
            <div className="rp-capabilities-heading">
              <div>
                <p className="rp-eyebrow">{m.capabilitiesLabel}</p>
                <h2 id="capabilities-title">{m.capabilitiesTitle}</h2>
              </div>
              <p className="rp-body-copy">{m.capabilitiesDescription}</p>
            </div>
            <div className="rp-capability-grid">
              {capabilities.map(
                ({ icon: Icon, title, description, detail }) => (
                  <article key={title}>
                    <div className="rp-capability-top">
                      <Icon size={24} strokeWidth={1.4} />
                    </div>
                    <h3>{title}</h3>
                    <p>{description}</p>
                    <span className="rp-feature-detail">{detail}</span>
                  </article>
                ),
              )}
            </div>
          </div>
        </section>

        <section className="rp-source-section" aria-labelledby="source-title">
          <div className="rp-wrap rp-source-grid">
            <div>
              <p className="rp-eyebrow">
                <Github size={15} aria-hidden="true" />
                {m.sourceLabel}
              </p>
              <h2 id="source-title">{m.sourceTitle}</h2>
            </div>
            <div className="rp-source-aside">
              <p>{m.sourceDescription}</p>
              <a
                href={GITHUB_REPOSITORY_URL}
                target="_blank"
                rel="noopener noreferrer"
                aria-label={t.githubSourceNewTab}
              >
                {m.sourceCta}
                <ArrowUpRight size={19} />
              </a>
              <span className="rp-source-license">
                {l.sourceLicense} <span aria-hidden="true">/</span> GITHUB
              </span>
            </div>
          </div>
        </section>

        <section className="rp-wrap rp-final-cta">
          <div>
            <h2>{m.startTitle}</h2>
            <p>{m.startDescription}</p>
          </div>
          <div className="rp-final-cta-action">
            {signedIn ? (
              <Button
                as={Link}
                href="/app"
                size="lg"
                color="primary"
                endContent={<ArrowRight size={18} />}
              >
                {t.console}
              </Button>
            ) : (
              <Button
                size="lg"
                color="primary"
                onPress={() => setAuth(true)}
                endContent={<ArrowRight size={18} />}
              >
                {w.getStarted}
              </Button>
            )}
            <p className="rp-final-note">{l.zeroBalance}</p>
          </div>
        </section>
      </main>
      <footer className="rp-site-footer">
        <div className="rp-wrap">
          <div className="rp-footer-main">
            <Brand />
            <p>{m.footerTagline}</p>
            <a href="#top">
              {m.backTop}
              <ArrowUp size={15} />
            </a>
          </div>
          <div className="rp-footer-bottom">
            <p>
              © {year} {t.copyright}
            </p>
            <div>
              <button type="button" onClick={() => setDocs(true)}>
                {t.integration}
              </button>
              <a
                href={GITHUB_REPOSITORY_URL}
                target="_blank"
                rel="noopener noreferrer"
                aria-label={t.githubSourceNewTab}
              >
                GitHub
                <ArrowUpRight size={12} />
              </a>
              <span>{t.providerNote}</span>
            </div>
          </div>
        </div>
      </footer>
      {auth && !signedIn && (
        <AuthModal onClose={() => setAuth(false)} copy={copy} />
      )}
      {docs && (
        <Integration
          onClose={() => setDocs(false)}
          appURL={appURL}
          copy={copy}
        />
      )}
    </div>
  );
}

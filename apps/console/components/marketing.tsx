"use client";

import { useEffect, useState } from "react";
import {
  Button,
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  Tabs,
  Tab,
} from "@heroui/react";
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
import { en as t } from "@/i18n/en";
import { marketing as m } from "@/i18n/marketing-en";
import { deepseek as ds } from "@/i18n/deepseek-en";
import { authEn as w } from "@/i18n/auth-en";
import { GITHUB_REPOSITORY_URL } from "@/config/links";
import { count } from "@/lib/api";
import type { Model } from "@/lib/types";
import { isDeepSeekModel, protocolsOf } from "@/lib/vendors";
import { RoutingDemo } from "./routing-demo";
import { AuthModal } from "./auth-modal";
import { Brand, ThemeToggle, CodeBlock } from "./shared";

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
  return provider === "openai" ? ds.sdkOpenAI : ds.sdkAnthropic;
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
  const textOnly = (id: string) => (readsImages(id) ? "" : ds.textOnly.replace("{model}", id));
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
            `# ${ds.claudeCodeOptIn.replace("{model}", optIn)}`,
            ...(textOnly(optIn) ? [`# ${textOnly(optIn)}`] : []),
            `# export ANTHROPIC_MODEL=${optIn}`,
          ]
        : []),
    ].join("\n"),
    claudeCodeNote: readsImages(claude) ? ds.claudeCodeImages.replace("{model}", claude) : textOnly(claude),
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
  return n === 1 ? t.modelCountOne : t.modelCount.replace("{count}", count(n));
}

// Signed-in pages pass the workspace's models so the example runs as shown.
export function Integration({
  onClose,
  models,
  appURL = "https://relaypine.com",
}: {
  onClose: () => void;
  models?: Model[];
  appURL?: string;
}) {
  const available = models && sdkModels(models);
  const order = sdkOrder(available);
  const [provider, setProvider] = useState<SdkProvider>(order[0]);
  const listed = available?.[provider];
  // The example calls a text endpoint, so it names a text model.
  const example = listed?.find((model) => model.kind !== "image")?.id;
  const agents = models ? deepSeekAgentSnippets(appURL, models) : null;
  return (
    <Modal
      isOpen
      onClose={onClose}
      size="2xl"
      scrollBehavior="inside"
      classNames={{
        base: "rp-modal max-h-[85dvh]",
        backdrop: "bg-black/40",
      }}
    >
      <ModalContent>
        <ModalHeader className="pt-7 text-xl font-medium tracking-tight">
          {t.integrationTitle}
        </ModalHeader>
        <ModalBody className="gap-4 pb-6">
          <p className="text-sm leading-6 text-default-500">
            {example ? t.integrationBodyModels : t.integrationBody}
          </p>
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
        </ModalBody>
      </ModalContent>
    </Modal>
  );
}

export function Marketing() {
  const [auth, setAuth] = useState(false);
  const [docs, setDocs] = useState(false);
  const [provider, setProvider] = useState("openai");
  useEffect(() => {
    const mode = new URLSearchParams(window.location.search).get("auth");
    if (mode === "login" || mode === "waitlist") {
      const timer = setTimeout(() => setAuth(true), 0);
      return () => clearTimeout(timer);
    }
  }, []);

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
        Skip to content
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
            <ThemeToggle />
            <Button
              onPress={() => setAuth(true)}
              className="rp-header-signin"
              endContent={<ArrowUpRight size={15} />}
            >
              {w.signIn}
            </Button>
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
              {m.title.split("\n").map((line, index) => (
                <span
                  key={line}
                  className={index ? "rp-hero-second" : undefined}
                >
                  {line}
                </span>
              ))}
            </h1>
            <div className="rp-hero-aside">
              <p className="rp-hero-description">{m.description}</p>
              <div className="rp-hero-actions">
                <Button
                  color="primary"
                  size="lg"
                  onPress={() => setAuth(true)}
                  endContent={<ArrowUpRight size={18} />}
                >
                  {w.getStarted}
                </Button>
                <a href="#quickstart">
                  {m.integrationNav}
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
          <RoutingDemo />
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
            <CodeBlock label={m.codeFile} code={sdkCode(provider)} tone="ink" />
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
                MIT LICENSE <span aria-hidden="true">/</span> GITHUB
              </span>
            </div>
          </div>
        </section>

        <section className="rp-wrap rp-final-cta">
          <div>
            <h2>{m.startTitle}</h2>
            <p>{m.startDescription}</p>
          </div>
          <Button
            size="lg"
            color="primary"
            onPress={() => setAuth(true)}
            endContent={<ArrowUpRight size={18} />}
          >
            {w.getStarted}
          </Button>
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
            <p>{t.copyright}</p>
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
      {auth && <AuthModal onClose={() => setAuth(false)} />}
      {docs && <Integration onClose={() => setDocs(false)} />}
    </div>
  );
}

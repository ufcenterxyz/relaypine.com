export const marketing = {
  eyebrow: "OPEN-SOURCE API INFRASTRUCTURE",
  // One line per span: each fits the headline column at every width, so no
  // span wraps and leaves an orphan word on a line of its own.
  title: "API gateway for\nOpenAI, Claude\nand DeepSeek.",
  description:
    "Route requests across API keys. Manage model access, usage, and billing in one workspace. Use your existing OpenAI and Anthropic SDKs, for DeepSeek models too.",
  heroNote: "MIT licensed · Self-hostable",
  productNav: "Routing",
  integrationNav: "Quickstart",
  sourceNav: "GitHub",
  supported: "SUPPORTED APIS",
  openaiDetail: "Responses / Chat Completions",
  anthropicDetail: "Messages / Streaming",
  deepseekDetail: "Official API · OpenAI & Anthropic formats",
  workbenchLabel: "ROUTING SIMULATOR",
  workbenchHint: "Compare load and budget routing.",
  nativeLabel: "INTEGRATION",
  nativeTitle: "Native SDKs.\nShared routing.",
  nativeDescription:
    "Set your RelayPine key and the provider's base URL. Requests and responses keep their original format.",
  stepOne: "Create an API key",
  stepOneDetail: "Assign model access and a request limit to your application.",
  stepTwo: "Set the base URL",
  stepTwoDetail: "Choose the endpoint for your OpenAI or Anthropic SDK.",
  stepThree: "Monitor usage",
  stepThreeDetail: "Check token usage, request latency, and wallet charges.",
  modelLink: "Open the quickstart",
  codeFile: "quickstart.ts",
  capabilitiesLabel: "GATEWAY CONTROLS",
  capabilitiesTitle: "Routing, access,\nand usage accounting.",
  capabilitiesDescription:
    "Configure upstream connections and application permissions separately. Inspect usage at the request level.",
  routingTitle: "Multi-key routing",
  routingDescription:
    "Select eligible keys by load or remaining budget. RPM, TPM, and cooldowns determine which keys can receive a request.",
  routingDetail: "RPM / TPM / local budgets",
  walletTitle: "Per-request billing",
  walletDescription:
    "Record input, output, and cached tokens for each request. Track charges and balance changes in the wallet ledger.",
  walletDetail: "Request logs / usage / ledger",
  keysTitle: "Scoped credentials",
  keysDescription:
    "Set application model permissions and rate limits. Connect the official OpenAI, Anthropic and DeepSeek APIs or compatible hosts, with an optional SOCKS5 proxy per upstream key.",
  keysDetail: "Model permissions / per-key proxy",
  sourceLabel: "SOURCE CODE",
  sourceTitle: "Inspect the code.\nRun your own gateway.",
  sourceDescription:
    "RelayPine is open source under the MIT license. Review the implementation, deploy an instance, or contribute on GitHub.",
  sourceCta: "View on GitHub",
  startTitle: "Connect your application.",
  startDescription: "Sign in with an email verification code to create a workspace.",
  footerTagline: "API routing for OpenAI, Claude and DeepSeek.",
  backTop: "Back to top",
};

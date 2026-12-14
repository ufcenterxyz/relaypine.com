export const deepseek = {
  vendor: "DeepSeek",
  hostPreset: "DeepSeek official",
  hostFormats: "OpenAI + Anthropic formats",
  hostLocked:
    "DeepSeek's official addresses are fixed: https://api.deepseek.com (OpenAI format) and https://api.deepseek.com/anthropic (Anthropic format), both with Bearer authentication.",
  hostAllowlistHelp: "Comma-separated DeepSeek model IDs. Empty serves every DeepSeek model.",
  legacyHost: "Migrate to DeepSeek official",
  legacyHostHelp:
    "This host points at DeepSeek's API without the DeepSeek official preset. Keep it disabled and add your key to DeepSeek official.",
  hostRequiresPreset:
    "DeepSeek's official API is configured through the DeepSeek official host. Keep this host disabled and add your key to DeepSeek official instead.",
  providerLocked: "A saved host's provider cannot change. Add a new host and enter its keys there.",
  limitsHelp:
    "DeepSeek publishes no per-key RPM or TPM limit and sends no rate-limit headers; these values are local guardrails. DeepSeek limits concurrency per account: 2,500 requests for deepseek-flash and 500 for deepseek-v4-pro, shared by all keys of the account. The default of 10 concurrent requests per key also bounds the gateway's own memory use; raise it only when the gateway has memory to spare.",
  quotaGroupHelp:
    "Keys on a DeepSeek account share its balance and concurrency. The rate limit group starts blank. Use one group per account.",
  quotaGroupShared:
    "Another DeepSeek key already uses this rate limit group. If this key belongs to a different DeepSeek account, give it its own group.",
  verifyScope: "Checks model access and reads the account balance. No paid request is sent; prices are not imported.",
  balanceLabel: "Provider balance",
  balanceUpdated: "Updated {time}",
  balanceRefresh: "Refresh balances",
  balanceUnavailable: "Balance unavailable",
  balanceExhaustedShort: "Balance exhausted",
  balanceCNYShort: "Funded in CNY",
  balanceExhausted:
    "Balance exhausted: DeepSeek refuses this key's requests (402), and RelayPine pauses the key for at least 5 minutes at a time.",
  balanceCNY:
    "This account is funded in CNY. DeepSeek charges it at its CNY prices, while RelayPine records upstream cost at DeepSeek's USD prices, so recorded cost differs from your CNY spend by the exchange rate.",
  discoveredImages: "Images",
  discoveredOutput: "Max output {tokens}",
  discoveredContext: "Context {tokens}",
  peakBasis: "USD per 1M tokens · peak price; off-peak is half",
  offPeakRates: "Off-peak rates",
  scheduleTitle: "DeepSeek price periods",
  scheduleHelp:
    "DeepSeek charges half its peak price off-peak. Peak hours: Monday to Friday, 01:00–04:00 and 06:00–10:00 UTC (09:00–12:00 and 14:00–18:00 Beijing time), except Chinese statutory public holidays. Saturdays and Sundays are off-peak all day, make-up working days (调休上班) included. Weekday rest days of a holiday period that are not statutory holidays (调休放假) bill at peak rates during peak hours. Reservations always use the peak price.",
  boundaryHelp:
    "A request bills off-peak only when it runs entirely outside peak hours, with at least a minute to spare at both ends.",
  scheduleOpen: "Show DeepSeek price periods",
  cacheWriteEqualsInput: "= cache-miss input",
  marginWarning:
    "Manual rates remove the DeepSeek reference price. Off-peak pricing then stops for both what customers pay and the upstream cost you record: this model bills the rates you enter at all hours. Set the cost rates to your own blended estimate of DeepSeek's peak and off-peak prices.",
  calendarWarning:
    "Chinese public holiday data ends on {date}. Until it is updated, later lunar holidays bill at peak rates during DeepSeek's peak hours.",
  calendarMissing:
    "No verified Chinese public holiday data is loaded, so lunar holidays bill at peak rates during DeepSeek's peak hours.",
  offPeakSuspended: "DeepSeek off-peak prices are suspended",
  offPeakSuspendedBody:
    "While they are suspended, every DeepSeek request settles at peak rates. Off-peak prices return when a later check matches DeepSeek's price page; review the latest prices with Update reference prices.",
  offPeakReason: "Reason: {reason}",
  offPeakChecked: "Checked {time}",
  pricePeriod: "Price period",
  pricePeriodPeak: "Peak price",
  pricePeriodOffPeak: "Off-peak price",
  reasoningTokens: "Reasoning tokens (included in output)",
  upperBound: "Upper bound",
  costBounded:
    "Upper bound: DeepSeek reported no usage, so the upstream reservation is recorded as the cost (half of it for a request wholly off-peak).",
  costReviewBound: "Upper bound: DeepSeek's content review refused the input, which DeepSeek bills at the cache-hit price.",
  contentReviewCharge:
    "DeepSeek's content review refused this input. DeepSeek bills refused input at its cache-hit price, and this charge covers it.",
  overrun: "Above reservation (not charged)",
  traceId: "DeepSeek trace ID",
  imagesRemoved: "Images sent as [Unsupported Image]",
  toolsRemoved: "Web search tools removed",
  servedByLabel: "Served by",
  servedBy:
    "DeepSeek models use the official API. Anthropic requests for deepseek-flash can also use Alibaba Cloud Bailian (Beijing). Both providers process requests in China under their respective terms and privacy policies.",
  bailianNotice: "This request used Alibaba Cloud Bailian in Beijing under Alibaba Cloud’s terms and privacy policy.",
  officialNotice:
    "Served by DeepSeek's official API. DeepSeek processes requests in the People's Republic of China under its terms and privacy policy.",
  apiFormat: "API format",
  formatChat: "Chat Completions",
  formatResponses: "Responses",
  formatMessages: "Anthropic Messages",
  formatCountTokens: "Anthropic token counting",
  formatImages: "Images",
  upstream: "Upstream",
  acceptsImages: "Accepts images",
  acceptsImagesHelp: "When off, DeepSeek receives each image as the text [Unsupported Image].",
  contextWindow: "Context window",
  contextWindowHelp:
    "Holds keep input plus output within the larger of this window and 1,048,576 tokens. Empty or 0 means no limit, so long requests hold much more. Applying DeepSeek's reference price, on import or with Update reference prices, sets the window to at least DeepSeek's 1,048,576, so an empty window gets that limit back.",
  outputLimit: "Upstream output limit",
  limitsSection: "DeepSeek limits",
  defaultThinking: "Thinking off by default",
  upstreamHint: "DeepSeek model IDs start with deepseek-, such as deepseek-flash or deepseek-v4-pro.",
  vendorNamed: "A model ID must not name another vendor's model.",
  upstreamInvalid: "DeepSeek models need an upstream model ID that starts with deepseek-.",
  offPeakRatesValue:
    "Input {input} · Output {output} · Cache read {cached} · Cache write {write} per 1M tokens, from DeepSeek's reference price.",
  marginWarningTitle: "Manual rates end off-peak pricing",
  contextWindowRange: "Enter a whole number of tokens from 0 to 100,000,000.",
  outputLimitRange: "Enter a whole number of tokens from 0 to 1,000,000.",
  apiOpenAI: "OpenAI API",
  apiAnthropic: "Anthropic API",
  apisBoth: "OpenAI + Anthropic APIs",
  sdkOpenAI: "OpenAI SDK (Chat Completions, Responses)",
  sdkAnthropic: "Anthropic SDK (Messages)",
  agentsTitle: "Coding agents with DeepSeek",
  claudeCodeTitle: "Claude Code with DeepSeek",
  codexTitle: "Codex with DeepSeek",
  agentBodyLimit:
    "With image input enabled, official deepseek-flash accepts up to 600 images across the conversation. Above 20 images, only the official route is eligible. The gateway allows 2 MiB per request, or 8 MiB for Anthropic Flash with up to 2 MiB per base64 image and 2 MiB of other content. Compact before 300,000 tokens and omit the [1m] suffix.",
  claudeCodeImages:
    "Claude Code sends pasted screenshots to the model it runs, so every Claude Code model here is {model}, which accepts images.",
  claudeCodeOptIn: "Optional: run {model} as the main model.",
  claudeCodeWebSearch:
    "DeepSeek's web search is not available through RelayPine. Deny Claude Code's WebSearch tool in settings.json.",
  codexWebSearch: `Codex's default cached web search is removed before the request reaches DeepSeek, so the web_search line is optional. Live web search is refused; Codex uses it by default with --yolo or another full-access sandbox, so keep web_search = "disabled" (or "cached") there.`,
  textOnly: "{model} reads text only: images reach it as [Unsupported Image].",
} as const;

type Widen<T> = T extends string ? string : { [K in keyof T]: Widen<T[K]> };
export type DeepSeekCopy = Widen<typeof deepseek>;

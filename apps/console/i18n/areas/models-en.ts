// Copy that belongs to the models area only. Shared copy lives in ../en.ts.
export const modelsEn = {
  description:
    "The models your workspace can call, with the rates you are charged in USD per one million tokens.",
  searchPlaceholder: "Search models by name or ID",
  ratesHelpTitle: "Rates, limits and pricing tiers",
  maxOutput: "Max output {tokens}",
  maxOutputHelp:
    "The most output tokens this gateway will request for this model. A request that asks for more is rejected.",
  tiersNote:
    "A model with a long context, Flex or off-peak price carries a Pricing tiers button with those rates. Sorting by Input uses the standard input rate.",
  pricingTiers: "Pricing tiers",
  pricingTiersFor: "Pricing tiers for {model}",
  tierHelp: "About {tier} for {model}",
  flexHelp:
    "Flex is OpenAI's slower processing tier at lower rates. Ask for it with {tier} on Responses or Chat Completions. OpenAI may refuse it when it lacks capacity; a refused request is not charged.",
  flexLimit:
    "Flex is priced only for prompts up to {tokens} tokens. A longer Flex prompt is refused.",
  flexLongHelp:
    "A longer prompt moves the whole Flex request, output included, to these rates.",
  offPeakHelp:
    "DeepSeek charges half its peak price off-peak. Reservations always use the peak price.",
  checked: "Rates checked {date}",
  viewUsage: "View usage",
  viewUsageFor: "View usage for {model}",
  callModel: "Call this model",
  callModelFor: "Call {model}",
  copyID: "Copy model ID {model}",
  noKeysTitle: "Create an API key to call these models",
  noKeysBody:
    "Your workspace has no API key yet. Create one, then point your SDK at the base URL and a model ID from this page.",
  emptyBody: "Models appear here once they are enabled for your workspace.",
  filteredBody: "No model matches the current search and provider filter.",
  footer: "Usage on these models is charged to your RelayPine balance.",
} as const;
export type modelsCopy = typeof modelsEn;

// Copy that belongs to the upstreams area only. Shared copy lives in ../en.ts.
export const upstreamsEn = {
  billingSource: "API funding",
  allSources: "All funding sources",
  metered: "Pay as you go",
  planCredits: "Subscription / pack",
  credentialsTab: "Keys and hosts",
  subscriptionsTab: "Plans and packs",
  usageTab: "Usage",
  usageUi: {
    title: "Usage over the last 30 days",
    note: "Gateway usage follows the credential ID across key rotations. Costs use local rates. Check the provider’s billing records for actual charges and plan balances.",
    updated: "As of",
    loading: "Calculating key usage…",
    unavailable: "Usage is temporarily unavailable. Try again shortly.",
    key: "Upstream key",
    completed: "Finished requests",
    success: "Success rate",
    passed: "{n} successful",
    tokens: "Known tokens",
    switched: "Failovers",
    cost: "Recorded cost",
    unknown: "Usage unknown for {n}",
    pending: "Cost pending for {n}",
    bounded: "Plus {amount} upper bound",
    untracked: "Cost untracked for {n}",
    idle: "No finished requests",
    zero: "No successes",
    missing: "Awaiting next report",
    foot: "Reports are cached for up to one minute. Each request counts once against the final key. Previous attempts count as failovers on the original keys.",
  },
  planBinding: "Linked plan",
  noPlanBinding: "Link later",
  addPlanInline: "New plan",
  planBindingHelp: "Link keys that share an allowance to the same plan. Rate limit groups stay under Advanced settings.",
  planSelectorHelp: "Plans are for tracking and reminders. Check allowances and overage fees with the provider.",
  selectUnbound: "Show unlinked plan keys",
  boundFilter: "Linked plan",
  clearPlanFilter: "All plan keys",
  planUnavailable: "Plan not found. Refresh and try again.",
  planSaveError: "Check the plan name, date, allowance and remaining amount.",
  needsReview: "Review",
  unclassified: "Unclassified",
  sourceHelp: "Choose a label only if billing is confirmed. A provider account can use both plan credits and paid credits.",
  apiKeyOnly: "Use a provider-issued API key. Do not paste personal sign-in credentials.",
  invalidKey: "Enter only the provider API key. Remove any header, session data or RelayPine key.",
  budgetPrecision: "Use up to six decimal places. A zero budget removes the spending cap.",
  // The one line of counts under the page description.
  hostCountOne: "1 API host",
  hostCount: "{count} API hosts",
  credentialCountOne: "1 credential",
  credentialCount: "{count} credentials",
  backupCountOne: "1 backup route",
  backupCount: "{count} backup routes",
  enabledOf: "{enabled} of {total} enabled",
  attentionOne: "1 key needs attention",
  attention: "{count} keys need attention",

  // Toolbar.
  filterLabel: "Filter credentials and API hosts",
  filterAll: "All",
  filterAttention: "Needs attention",
  filterBudgetUsed: "Budget used up",
  filterDisabledHosts: "Disabled hosts",
  searchLabel: "Search credentials, hosts, rate limit groups and proxies",
  searchPlaceholder: "Search credentials and hosts",
  showingCredentials: "Showing {shown} of {total} credentials",
  showingHosts: "{shown} of {total} hosts",
  clearFilters: "Clear filters",
  noMatches: "No matching credentials",
  noMatchesBody:
    "No credential matches the current filter and search. Clear them to see every credential.",
  noHostMatches: "No matching API hosts",
  noHostMatchesBody:
    "No API host matches the current filter and search. Clear them to see every host.",

  // Section explanations.
  healthTipTitle: "Health",
  healthTip:
    "Computed from the 100 most recent requests in this snapshot, not a live health check. A key is Failing when the last request that used it failed.",
  budgetTipTitle: "Local budget",
  budgetTip:
    "RelayPine's spending cap for this key. It is not the provider's credit. A zero budget means no local cap.",
  quotaTipTitle: "Rate limit groups",
  quotaTip:
    "Keys in a group share rate and concurrency limits. Set the group in Advanced settings. Track plan balances separately.",
  limitsTipTitle: "Limits",
  limitsTip:
    "The first line is what RelayPine enforces for this key. The button under it opens the limits the provider reported in its latest responses.",
  reportedLimitsLabel: "Provider-reported limits for {count} models",
  reportedLimitsTitle: "Provider-reported limits",

  // Health, derived from the loaded requests.
  healthUnmatched: "No match",
  healthUnmatchedDetail: "No matching enabled model with complete rates",
  modelsNextStepTitle: "Check the models for your keys",
  modelsNextStepBody: "At least one primary key has no matching enabled model. Check the provider, allowed models, sales rates and upstream costs.",
  healthHealthy: "Healthy",
  healthFailing: "Failing",
  healthIdle: "Idle",
  healthBudgetUsed: "Budget used up",
  healthDisabled: "Disabled",
  healthSucceeded: "{ok} of {total} loaded requests succeeded",
  healthFailed: "{failed} of {total} loaded requests failed",
  healthLastError: "Last error {code} · {when}",
  // A refused attempt the gateway recorded without an error code.
  healthLastErrorNoCode: "Last attempt failed · {when}",
  healthLastUsed: "Last used {when}",
  healthNoTraffic: "No requests in the loaded history",
  healthBudgetDetail: "Its local budget is used up",
  healthKeyDisabled: "This key is disabled",
  healthHostDisabled: "Its API host is disabled, so it serves no requests",
  healthProxyDisabled: "Its egress proxy is disabled, so it serves no requests",

  // The list of requests behind a health cell.
  requestsTitle: "Requests that used {name}",
  requestsScope: "From the 100 most recent requests in this snapshot.",
  requestsEmpty: "No request in this snapshot used this key.",
  outcome: "Outcome",
  outcomeServed: "Served",
  outcomeFailed: "Failed",
  outcomeRerouted: "Tried, then rerouted",

  // Credentials table.
  healthColumn: "Health",
  localBudget: "Local budget",
  budgetExhausted: "Exhausted",
  budgetLow: "Low",
  budgetLeft: "{amount} left",
  budgetSpent: "Spent {amount}",
  groupChip: "Group",
  egressChip: "Egress",
  hostDisabledChip: "Host disabled",
  proxyDisabledChip: "Proxy disabled",
  upstreamSecret: "Upstream API secret",
  auth: "Auth",
  concurrencyShort: "concurrent",
  // The abbreviated units of a limits line and of the reported limits.
  rpmShort: "RPM",
  tpmShort: "TPM",
  inputTpm: "in TPM",
  outputTpm: "out TPM",
  credentialsColumn: "Credentials",
  credentialsScope:
    "Health, spent and last used are computed from the 100 most recent requests in this snapshot.",

  // API hosts table.
  urlOpenAIFormat: "OpenAI format",
  urlAnthropicFormat: "Anthropic format",

  // Backup routes.
  backupsEmptyTitle: "No backup routes",
  backupsEmptyBody:
    "Add OpenRouter or ZenMux to keep serving requests when official APIs are unavailable.",

  // Disable confirmations.
  disableHostTitle: "Disable {name}?",
  disableHostAction: "Disable {name}",
  disableHostBody:
    "New requests will stop using this API host. You can enable it again at any time.",
  disableCredentialTitle: "Disable {name}?",
  disableCredentialAction: "Disable {name}",
  disableCredentialBody:
    "New requests will stop using this key. You can enable it again at any time.",
  disableBackupTitle: "Disable {name}?",
  disableBackupAction: "Disable {name}",
  disableBackupBody:
    "Requests that no official key can serve will no longer try this backup.",
  disableCredentialsStopOne: "1 enabled key is attached to this host.",
  disableCredentialsStop: "{count} enabled keys are attached to this host.",
  disableAndMore: "and {count} more",
  disableModelsOnlyOne: "1 enabled model will lose its last primary route.",
  disableModelsOnly: "{count} enabled models will lose their last primary route.",
  disableNoModelsOnly: "Every affected model has another primary route in this snapshot.",
  disableNoMatch: "This configuration matches no enabled model in the current snapshot.",
  disableBackupCovers:
    "{name} may handle stateless Chat Completions or Messages for {models} only. Other requests for models losing their last route may fail.",
  disableNoBackup: "No eligible backup was found for these models. Requests may fail.",
  disableRouteCaveat:
    "These checks use saved settings. Connectivity, rate limits and the budget required for a request may still prevent it from going through.",
  disableBackupOther:
    "{name} remains a candidate for supported stateless Chat Completions and Messages requests. Model coverage and capacity may vary.",
  disableBackupNoOther: "No other backup meets the current key, host, proxy and budget requirements.",

  // Credential dialog.
  credentialEyebrow: "Credential",
  credentialAddTitle: "Add credential",
  credentialAddIntro:
    "Choose an API host and enter the upstream key. We check the key's models and limits before saving; you can also save without verifying.",
  credentialSummaryHost: "API host",
  credentialSummarySecret: "Secret",
  credentialSummaryID: "ID",
  hostDisabledSuffix: "disabled",
  hostDisabledWarning:
    "This host is disabled. Keys on it stay saved but serve no requests until the host is enabled.",
  proxyDisabledWarning:
    "This egress proxy is disabled. Keys on it cannot serve requests until the proxy is enabled or another is assigned.",
  priorityHelp:
    "Higher numbers win the tie when the routing strategy scores two keys equally. It never overrides capacity or budget. 0 is the default.",
  limitsGroup: "Limits and budget",
  limitsCaveatLabel: "What a check imports and how saving works",
  limitsCaveatTitle: "What a check imports",
  revealSecret: "Show the secret",
  hideSecret: "Hide the secret",
  cancelRequest: "Cancel request",
  verifiedStatus: "Metadata verified. {count} models found.",
  verifiedStatusWorkspace:
    "This key needs a workspace selection before it can be checked.",

  // Backup dialog.
  revealManagementKey: "Show the management key",
  hideManagementKey: "Hide the management key",

  // API host dialog.
  originLocked:
    "This host has saved keys. You can edit the path. To change the scheme, hostname or port, add a new API host and enter the keys there.",
  editHostIntro:
    "Change this host's name, address, authentication or allowed models. Its provider cannot change.",

  plansUi: {
    title: "Upstream plans",
    add: "Add plan",
    edit: "Edit plan",
    archived: "Archived",
    archive: "Archive plan and stop reminders",
    archiveHelp: "Existing links, routing and billing stay unchanged. Clear this option to resume reminders.",
    added: "Plan created. Save the key to finish linking it.",
    emptyList: "No plans yet",
    help: "Record the provider’s quota once per plan, even if several keys share it. Update the remaining balance manually. These records do not affect routing or billing.",
    review: "Needs review · {count}",
    name: "Plan name",
    kind: "Plan type",
    monthly: "Monthly plan",
    pack: "Quota pack",
    renew: "Next renewal",
    expires: "Expiry date",
    date: "Renewal or expiry",
    unit: "Quota unit",
    requests: "Requests",
    tokens: "Tokens",
    credits: "Credits",
    usd: "USD",
    allowance: "Total quota",
    remaining: "Remaining",
    balance: "Remaining / total",
    updated: "Balance updated",
    unknown: "Unknown",
    keys: "Linked keys",
    view: "View keys linked to {name}",
    unlinked: "No keys",
    expired: "Expired",
    verify: "Check renewal",
    soon: "Expires soon",
    renewalSoon: "Renews soon",
    depleted: "Used up",
    note: "Leave the total blank if unknown. A blank balance means unknown, while zero means the quota is used up.",
    nameError: "Use up to 100 UTF-8 bytes for the plan name.",
    integerError: "Enter a whole number from 0 to 1,000,000,000,000.",
    usdError: "Enter a USD amount from 0 to 1,000,000,000 with up to 6 decimal places.",
    dateError: "Choose a valid calendar date.",
    over: "Remaining quota cannot exceed the total.",
  },
} as const;

type Widen<T> = T extends string ? string : { [K in keyof T]: Widen<T[K]> };
export type UpstreamsCopy = Widen<typeof upstreamsEn>;

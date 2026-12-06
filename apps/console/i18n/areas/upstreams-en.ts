// Copy that belongs to the upstreams area only. Shared copy lives in ../en.ts.
export const upstreamsEn = {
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
  searchLabel: "Search credentials, hosts, quota groups and proxies",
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
  quotaTipTitle: "Quota groups",
  quotaTip:
    "Keys in one group share the upstream rate limit. Set it in a key's Advanced settings.",
  limitsTipTitle: "Limits",
  limitsTip:
    "The first line is what RelayPine enforces for this key. The button under it opens the limits the provider reported in its latest responses.",
  reportedLimitsLabel: "Provider-reported limits for {count} models",
  reportedLimitsTitle: "Provider-reported limits",

  // Health, derived from the loaded requests.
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
  disableHostAction: "Disable host",
  disableHostBody:
    "New requests will stop using this API host. You can enable it again at any time.",
  disableCredentialTitle: "Disable {name}?",
  disableCredentialAction: "Disable credential",
  disableCredentialBody:
    "New requests will stop using this key. You can enable it again at any time.",
  disableBackupTitle: "Disable {name}?",
  disableBackupAction: "Disable backup",
  disableBackupBody:
    "Requests that no official key can serve will no longer try this backup.",
  disableCredentialsStopOne: "1 credential stops serving:",
  disableCredentialsStop: "{count} credentials stop serving:",
  disableAndMore: "and {count} more",
  disableModelsOnlyOne: "1 enabled model is routed only to this host.",
  disableModelsOnly: "{count} enabled models are routed only to this host.",
  disableNoModelsOnly: "No enabled model is routed only to this host.",
  disableBackupCovers: "They fall through to backup route {name}.",
  disableNoBackup:
    "No backup route is configured, so those requests will return an error to customers.",
  disableResponsesNote:
    "Responses and token counting never fall back to a backup.",
  disableCredentialServesNone: "It serves no enabled model on {host}.",
  disableCredentialServesOne: "It serves 1 enabled model on {host}.",
  disableCredentialServes: "It serves {count} enabled models on {host}.",
  disableCredentialOthersOne: "1 other key can serve the same models.",
  disableCredentialOthers: "{count} other keys can serve the same models.",
  disableCredentialNoOthers:
    "No other key can serve the same models, so those requests will return an error to customers.",
  disableBackupOther: "They move to backup route {name}.",
  disableBackupNoOther:
    "No other backup route is configured, so those requests will return an error to customers.",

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
  editHostIntro:
    "Change this host's name, address, authentication or allowed models. Its provider cannot change.",
} as const;

type Widen<T> = T extends string ? string : { [K in keyof T]: Widen<T[K]> };
export type UpstreamsCopy = Widen<typeof upstreamsEn>;

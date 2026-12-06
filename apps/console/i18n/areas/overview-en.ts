// Copy that belongs to the overview area only. Shared copy lives in ../en.ts.
export const overviewEn = {
  time: "Time",
  // The metric strip of the customer's workspace.
  balanceCaption: "After active reservations",
  spend: "Spend",
  spendCaption: "Across the latest {count} requests",
  requestsScopeCap: "Latest 100 in this snapshot",
  requestsScope: "{count} in this snapshot",
  successRate: "{rate} succeeded",
  keysCaption: "{active} of {total} in this workspace",
  keysOfTotal: "{active} of {total}",
  // The setup checklist of a customer workspace.
  setupTitle: "Workspace setup",
  // The request activity chart.
  chartScope: "Latest {shown} of {total} requests",
  chartScopeAll: "Latest {shown} of {total} requests, all workspaces",
  tokensInBars: "confirmed tokens in the latest {count} requests",
  withoutUsage: "{count} requests without usage",
  peakTokens: "peak {peak} tokens",
  legendOther: "other",
  chartSummary:
    "The latest {count} requests, from {from} to {to}: {completed} completed, {errors} with errors{other}. {tokens} confirmed tokens{peak}{unknown}. Bars run from oldest to newest; red bars are errors and outlined marks are requests without usage.",
  chartRow: "{time} · {model} · {tokens} · {status}",
  // The fragments chartSummary is composed with.
  chartOther: ", {count} {label}",
  chartPeak: "; the scale maximum is {peak} tokens",
  chartUnknown: "; {count} requests have no usage",
  // The recent requests table.
  tableScope: "Showing the latest {shown} of {total} requests in this snapshot.",
  tableScopeAll:
    "Showing the latest {shown} of {total} requests across all workspaces.",
  detailsFor: "Details: {model}, {time}, {id}",
  // The operator's gateway overview.
  gatewayEyebrow: "GATEWAY",
  gatewayTitle: "Gateway overview",
  models: "Models",
  enabledOfTotal: "{enabled} of {total}",
  disabledCount: "{count} disabled",
  noneDisabled: "None disabled",
  needsPricingOne: "1 needs pricing",
  needsPricing: "{count} need pricing",
  allPriced: "All priced",
  suspendedCount: "{count} suspended",
  allActive: "All active",
  workspacesCap: "First 500 workspaces",
  attentionTitle: "Needs attention",
  budgetOne: "1 credential has used up its local budget.",
  budgetMany: "{count} credentials have used up their local budget.",
  hostOne: "1 API host is disabled.",
  hostMany: "{count} API hosts are disabled.",
  modelOne: "1 model is not priced.",
  modelMany: "{count} models are not priced.",
  proxyOne: "1 egress proxy is disabled.",
  proxyMany: "{count} egress proxies are disabled.",
  errorsRate: "{rate} of the latest {count} requests have errors.",
  reviewCredentials: "Review credentials",
  reviewHosts: "Review hosts",
  setRates: "Set rates",
  reviewProxies: "Review proxies",
  viewErrors: "View errors",
  // The operator's own workspace.
  ownEyebrow: "YOUR WORKSPACE",
} as const;
export type overviewCopy = typeof overviewEn;

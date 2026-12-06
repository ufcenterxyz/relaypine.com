// Copy that belongs to the keys area only. Shared copy lives in ../en.ts.
export const keysEn = {
  // Page
  searchKeys: "Search keys by name or prefix",
  filterKeys: "Filter keys by status",
  filterActive: "Active",
  filterRevoked: "Revoked",
  keysScope: "The {count} most recent keys are loaded.",
  keysCap: "The 500 most recent keys are loaded. Older keys are not in this view.",
  searchScope: "The search covers the loaded keys only.",
  clearFilters: "Clear search and filters",
  adminDescription: "Keys for your own workspace ({project}). Each workspace manages its own keys.",
  adminScope:
    "This page lists the keys of your own workspace. There is no route to another workspace's keys.",
  reviewWorkspaces: "Review workspaces",

  // Columns
  lastUsed: "Last used",
  lastUsedScope:
    "Last used is the newest request for the key among the 100 most recent requests in this snapshot. A key with no request there may still be in use.",
  noRequestsLoaded: "No requests in the loaded history",
  modelsListTitle: "Models this key can call",
  allModelsShort: "All enabled models",

  // Create dialog
  createEyebrow: "API KEY",
  createDescription:
    "A key authenticates the requests of one application. Its secret is shown once, right after you create it.",
  nameHelp: "Up to 100 characters.",
  nameTooLong: "Enter a name of at most 100 characters.",
  rpmHelp:
    "Requests per minute for this key, from 1 to 10,000. A request over the limit is answered with 429.",
  rpmInvalid: "Enter a whole number from 1 to 10,000.",
  allModelsSwitch: "All enabled models",
  allModelsHelp: "The key can call every model that is enabled now or later.",
  chooseModels: "Choose the models this key can call",
  modelsSelected: "{count} of {total} enabled models selected. At most 100.",
  modelsSearch: "Search enabled models",
  modelsEmpty: "No enabled model matches the search.",
  modelsRequired: "Select at least one model, or allow all enabled models.",
  modelsTooMany: "Select at most 100 models.",
  rotateNote: "To rotate a key: create the new key, deploy it, then revoke the old one.",

  // Secret dialog
  secretEyebrow: "NEW API KEY",
  secretLabel: "API key secret",
  copyKey: "Copy key",
  keyCopied: "Key copied to clipboard",
  baseURLsHelp: "Point your SDK at the endpoint of the API it calls.",
  scopeTitle: "What this key can do",
  savedIt: "I've saved it",
  closeConfirmTitle: "Close without copying?",
  closeConfirmBody:
    "This secret will not be shown again. Copy it now, or close and create a new key.",
  closeWithoutCopying: "Close without copying",
  back: "Back",

  // Revoke dialog
  revokeEyebrow: "API KEY",
  revokeName: "Revoke {name}",
  revokeDetailPrefix: "Key prefix",
  revokeDetailModels: "Model access",
  revokeDetailRpm: "Requests / minute",
  revokeDetailCreated: "Created",
} as const;
export type keysCopy = typeof keysEn;

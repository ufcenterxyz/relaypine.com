// Copy that belongs to the customers area only. Shared copy lives in ../en.ts.
export const customersEn = {
  // Toolbar.
  searchPlaceholder: "Search name, email or workspace ID",
  searchLabel: "Search workspaces",
  filterLabel: "Filter workspaces by requests in the loaded history",
  withRequests: "With requests",
  withoutRequests: "No requests",
  clearFilters: "Clear filters",
  capNote: "Showing the first 500 workspaces in this snapshot.",
  // Table.
  spend: "Spend",
  lastActivity: "Last activity",
  // The accessible name of a row's request count, which links to that
  // workspace's requests in Usage.
  requestFor: "request in the loaded history for",
  requestsFor: "requests in the loaded history for",
  activityTip:
    "Computed from the 100 most recent requests in this snapshot.",
  activityScope:
    "Requests, Spend and Last activity are computed from the 100 most recent requests of every workspace in this snapshot.",
  noFilteredMatch: "No workspace matches the current search or filter.",
  noFilterMatch: "No workspace is in this filter.",
  noResultsLoaded:
    "No match in the 500 workspaces loaded in this snapshot.",
  // Credit dialog.
  creditEyebrow: "Workspace",
  amountHelp: "From $0.01 to $1,000.00, with at most two decimals.",
  amountDecimals: "Enter an amount with at most two decimals.",
  amountMin: "Enter an amount of at least $0.01.",
  amountMax: "Enter an amount of at most $1,000.00.",
  reasonHelp: "{count} of 300 characters, at least 5.",
  reasonShort: "Enter a reason of at least 5 characters.",
  reasonLong: "Enter a reason of at most 300 characters.",
  creditSubmit: "Add {amount} credit",
  creditDone: "Added {amount} to {workspace}.",
} as const;
export type customersCopy = typeof customersEn;

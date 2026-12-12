// Copy that belongs to the usage area only. Shared copy lives in ../en.ts.
export const usageEn = {
  // Toolbar.
  pageTitle: "Call details",
  streamTitle: "Request stream",
  filters: "More filters and open by ID",
  allRequests: "All requests",
  prevRequest: "Previous request",
  nextRequest: "Next request",
  copyId: "Copy request ID",
  resize: "Resize request details",
  placeholder: "Model, key or request ID",
  inputOutput: "Input / output",
  cacheReads: "Input tokens read from cache",
  cacheWrites: "Input tokens written to cache",
  outsideSample: "The selected request is outside this sample.",
  outsideList: "The selected request is outside this list.",

  filterStatus: "Filter requests by status",
  search: "Search model, ID, status, error code or key",
  searchAdmin: "Search model, ID, status, error code, workspace or key",
  filterKey: "Filter by API key",
  allKeys: "All keys",
  filterWorkspace: "Filter by workspace",
  allWorkspaces: "All workspaces",
  openById: "Open by ID",
  openByIdTitle: "Open a request by ID",
  openByIdBody:
    "Paste a request ID, or a link to a request. Requests older than this snapshot open here too.",
  requestIdLabel: "Request ID",
  requestIdPlaceholder: "req_…",
  requestIdInvalid:
    "Enter a request ID that starts with req_, or paste a link to a request.",
  openRequest: "Open request",
  // Filter chips.
  activeFilters: "Active filters",
  chipStatus: "Status",
  chipKey: "Key",
  chipModel: "Model",
  chipWorkspace: "Workspace",
  chipSearch: "Search",
  removeFilter: "Remove filter {label}",
  clearFilters: "Clear filters",
  // Counts and scope.
  filteredBy: "filtered by {filter}",
  scopeNote:
    "Showing {shown} of the {total} most recent requests in this snapshot.",
  // No request matches the active filters.
  noMatchTitle: "No matching requests",
  noMatchSearch:
    "No request in the {total} most recent requests of this snapshot matches “{query}”; older requests are not loaded.",
  noMatchSearchFiltered:
    "No request in the {total} most recent requests of this snapshot matches “{query}” with these filters; older requests are not loaded.",
  noMatchFiltered:
    "No request in the {total} most recent requests of this snapshot matches these filters; older requests are not loaded.",
  clearSearchAndFilters: "Clear search and filters",
  // Table.
  time: "Time",
  detailsFor: "Details: {model}, {id}",
  usageNotReported: "Usage not reported",
  tokensCount: "{count} tokens",
  // Request detail.
  copyLink: "Copy link",
  recordedError: "Error in the request log",
  requestNotFound: "No request with this ID exists in this workspace.",
  // The gateway's own refusal when the upstream sent no readable message
  // (services/gateway/internal/relay/upstream_error.go, contracts/http.md).
  genericRefusal: "The selected upstream rejected or failed the request",
  genericRefusalNote:
    "The upstream’s own message was not returned for this request.",
  failedNoMessage:
    "The reply recorded for this request carries no error message.",
  credentialRemoved: "Credential removed",
  upstreamUnavailable: "Not available",
  // Routes tried.
  attemptServed: "Served",
  attemptUsagePending: "Usage pending",
  attemptUsageRecorded: "Usage recorded",
  attemptUnknown: "Unknown",
} as const;
export type usageCopy = typeof usageEn;

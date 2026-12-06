// Copy that belongs to the proxies area only. Shared copy lives in ../en.ts.
export const proxiesEn = {
  // Table
  usedBy: "Used by",
  usedByOne: "1 credential",
  usedByMany: "{count} credentials",
  usedByTitle: "Credentials routed through this proxy",
  usedByNote: "Change it in Upstreams → credential → Advanced settings.",
  usedByLink: "Open Upstreams",
  notAssigned: "Not assigned",

  // Toolbar
  filterLabel: "Filter proxies by status",
  searchLabel: "Search proxies",
  searchPlaceholder: "Search name or host",
  clearFilters: "Clear filters",

  // Metric strip
  assignedProxies: "Assigned",
  assignedCaption: "with an enabled credential",
  unassignedProxies: "Not assigned",
  unassignedCaption: "no enabled credential uses it",

  // Policy note above the table
  policyNote:
    "A proxy fails closed: when it is unreachable or disabled, requests routed through it fail with an error. RelayPine never retries them over a direct connection, so a broken proxy cannot leak your upstream IP.",

  // Add and edit dialogs
  addProxyDescription:
    "The gateway dials this SOCKS5 proxy for every credential assigned to it. Assign it in Upstreams → credential → Advanced settings.",
  editProxyDescription:
    "Rename it or replace the connection. Credentials assigned to it keep using it.",
  currentConnection: "Current connection",
  urlPlaceholder: "socks5://user:password@host:1080",
  proxyDNSNote:
    "socks5 and socks5h behave the same here: the gateway resolves the hostname itself and hands the proxy an IP address.",
  showURL: "Show the URL",
  hideURL: "Hide the URL",
  enabledHelp:
    "A disabled proxy is removed from routing: credentials assigned to it cannot serve requests.",

  // Disable confirmation
  disableTitle: "Disable {name}?",
  disableAction: "Disable {name}",
  disableBodyOne:
    "Requests routed through this proxy will fail. The credential assigned to it cannot serve traffic until you re-enable it or you assign another proxy. The gateway does not fall back to a direct connection.",
  disableBodyMany:
    "Requests routed through this proxy will fail. The {count} credentials assigned to it cannot serve traffic until you re-enable it or you assign another proxy. The gateway does not fall back to a direct connection.",
  disableBodyAllOffOne:
    "Requests routed through this proxy will fail. The credential assigned to it is already disabled, so no traffic is affected. The gateway does not fall back to a direct connection.",
  disableBodyAllOffMany:
    "Requests routed through this proxy will fail. The {count} credentials assigned to it are already disabled, so no traffic is affected. The gateway does not fall back to a direct connection.",
  disableBodyNone:
    "Requests routed through this proxy will fail. No credential is assigned to it, so no traffic is affected. The gateway does not fall back to a direct connection.",
  affectedLabel: "Affected credentials:",
  alreadyDisabled: "already disabled",
  andMore: "and {count} more",

  // Empty state
  assignInUpstreams: "Assign it to a credential in Upstreams",
  noDisabledProxies: "No proxy is disabled.",
  noEnabledProxies: "No proxy is enabled.",
  clearFiltersBody: "Clear the filters to see all proxies.",
} as const;
export type proxiesCopy = typeof proxiesEn;

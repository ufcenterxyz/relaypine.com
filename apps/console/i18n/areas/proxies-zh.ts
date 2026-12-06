import type { proxiesEn } from "./proxies-en";

// Copy that belongs to the proxies area only. Shared copy lives in ../zh.ts.
export const proxiesZh: Record<keyof typeof proxiesEn, string> = {
  // Table
  usedBy: "使用方",
  usedByOne: "1 个上游密钥",
  usedByMany: "{count} 个上游密钥",
  usedByTitle: "通过此代理路由的上游密钥",
  usedByNote: "在上游服务 → 上游密钥 → 高级设置中修改。",
  usedByLink: "打开上游服务",
  notAssigned: "未分配",

  // Toolbar
  filterLabel: "按状态筛选代理",
  searchLabel: "搜索代理",
  searchPlaceholder: "搜索名称或主机",
  clearFilters: "清除筛选",

  // Metric strip
  assignedProxies: "使用中",
  assignedCaption: "有已启用的上游密钥",
  unassignedProxies: "未使用",
  unassignedCaption: "没有已启用的上游密钥使用它",

  // Policy note above the table
  policyNote:
    "代理失败即拒绝：无法连接或已停用时，通过它路由的请求会报错。RelayPine 不会改用直连重试，因此故障的代理不会泄露你的上游 IP。",

  // Add and edit dialogs
  addProxyDescription:
    "网关会为每个分配给它的上游密钥连接此 SOCKS5 代理。在上游服务 → 上游密钥 → 高级设置中分配。",
  editProxyDescription: "重命名或更换连接地址。已分配给它的上游密钥会继续使用它。",
  currentConnection: "当前连接",
  urlPlaceholder: "socks5://user:password@host:1080",
  proxyDNSNote: "socks5 和 socks5h 在这里行为相同：网关自行解析主机名，并把 IP 地址交给代理。",
  showURL: "显示地址",
  hideURL: "隐藏地址",
  enabledHelp: "停用的代理会从路由中移除：分配给它的上游密钥无法处理请求。",

  // Disable confirmation
  disableTitle: "停用 {name}？",
  disableAction: "停用 {name}",
  disableBodyOne:
    "通过此代理路由的请求将失败。在重新启用或改用其他代理之前，分配给它的上游密钥无法处理流量。网关不会回退到直连。",
  disableBodyMany:
    "通过此代理路由的请求将失败。在重新启用或改用其他代理之前，分配给它的 {count} 个上游密钥无法处理流量。网关不会回退到直连。",
  disableBodyAllOffOne:
    "通过此代理路由的请求将失败。分配给它的上游密钥已处于停用状态，因此不会影响任何流量。网关不会回退到直连。",
  disableBodyAllOffMany:
    "通过此代理路由的请求将失败。分配给它的 {count} 个上游密钥已处于停用状态，因此不会影响任何流量。网关不会回退到直连。",
  disableBodyNone:
    "通过此代理路由的请求将失败。没有上游密钥分配给它，因此不会影响任何流量。网关不会回退到直连。",
  affectedLabel: "受影响的上游密钥：",
  alreadyDisabled: "已停用",
  andMore: "另有 {count} 个",

  // Empty state
  assignInUpstreams: "在上游服务中把它分配给上游密钥",
  noDisabledProxies: "没有停用的代理。",
  noEnabledProxies: "没有启用的代理。",
  clearFiltersBody: "清除筛选后可查看全部代理。",
};

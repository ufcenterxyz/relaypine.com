import type { usageEn } from "./usage-en";

// Copy that belongs to the usage area only. Shared copy lives in ../zh.ts.
export const usageZh: Record<keyof typeof usageEn, string> = {
  // Toolbar.
  filters: "更多筛选和按 ID 打开",
  pageTitle: "调用明细",
  streamTitle: "请求流",
  allRequests: "全部记录",
  prevRequest: "上一条请求",
  nextRequest: "下一条请求",
  copyId: "复制请求 ID",
  resize: "调整请求详情宽度",
  placeholder: "模型、密钥或请求 ID",
  inputOutput: "输入 / 输出",
  cacheReads: "输入中的缓存读取 Token",
  cacheWrites: "输入中的缓存写入 Token",
  outsideSample: "所选请求不在当前统计范围内。",
  outsideList: "所选请求不在当前列表中。",

  filterStatus: "按状态筛选请求",
  search: "搜索模型、ID、状态、错误代码或密钥",
  searchAdmin: "搜索模型、ID、状态、错误代码、工作空间或密钥",
  filterKey: "按 API 密钥筛选",
  allKeys: "所有密钥",
  filterWorkspace: "按工作空间筛选",
  allWorkspaces: "所有工作空间",
  openById: "按 ID 打开",
  openByIdTitle: "按 ID 打开请求",
  openByIdBody:
    "粘贴请求 ID 或请求链接。超出此数据快照的请求也可以在这里打开。",
  requestIdLabel: "请求 ID",
  requestIdPlaceholder: "req_…",
  requestIdInvalid: "请输入以 req_ 开头的请求 ID，或粘贴请求链接。",
  openRequest: "打开请求",
  // Filter chips.
  activeFilters: "当前筛选",
  chipStatus: "状态",
  chipKey: "密钥",
  chipModel: "模型",
  chipWorkspace: "工作空间",
  chipSearch: "搜索",
  removeFilter: "移除筛选 {label}",
  clearFilters: "清除筛选",
  // Counts and scope.
  filteredBy: "按 {filter} 筛选",
  scopeNote: "显示数据快照中最近 {total} 个请求里的 {shown} 个。",
  // No request matches the active filters.
  noMatchTitle: "没有匹配的请求",
  noMatchSearch:
    "数据快照中最近 {total} 个请求里没有匹配“{query}”的请求；更早的请求未加载。",
  noMatchSearchFiltered:
    "数据快照中最近 {total} 个请求里没有在当前筛选下匹配“{query}”的请求；更早的请求未加载。",
  noMatchFiltered:
    "数据快照中最近 {total} 个请求里没有匹配当前筛选的请求；更早的请求未加载。",
  clearSearchAndFilters: "清除搜索和筛选",
  // Table.
  time: "时间",
  detailsFor: "详情：{model}，{id}",
  usageNotReported: "未报告用量",
  tokensCount: "{count} Token",
  // Request detail.
  copyLink: "复制链接",
  recordedError: "请求记录中的错误",
  requestNotFound: "此工作空间中没有这个 ID 的请求。",
  // The gateway's own refusal when the upstream sent no readable message
  // (services/gateway/internal/relay/upstream_error.go, contracts/http.md).
  genericRefusal: "所选上游服务拒绝或处理失败",
  genericRefusalNote: "此请求没有返回上游服务自身的消息。",
  failedNoMessage: "此请求记录的回复没有错误消息。",
  credentialRemoved: "上游密钥已删除",
  upstreamUnavailable: "不可用",
  // Routes tried.
  attemptServed: "已服务",
  attemptUsagePending: "用量待确认",
  attemptUsageRecorded: "用量已记录",
  attemptUnknown: "未知",
};

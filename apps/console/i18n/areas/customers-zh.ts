import type { customersEn } from "./customers-en";

// Copy that belongs to the customers area only. Shared copy lives in ../zh.ts.
export const customersZh: Record<keyof typeof customersEn, string> = {
  // Toolbar.
  searchPlaceholder: "搜索名称、邮箱或工作空间 ID",
  searchLabel: "搜索工作空间",
  filterLabel: "按已加载记录中的请求数筛选工作空间",
  withRequests: "有请求",
  withoutRequests: "无请求",
  clearFilters: "清除筛选",
  capNote: "显示数据快照中前 500 个工作空间。",
  // Table.
  spend: "消费",
  lastActivity: "最近活动",
  activityScope: "请求、消费和最近活动均根据数据快照中每个工作空间最近 100 个请求计算。",
  noFilteredMatch: "没有工作空间匹配当前搜索或筛选。",
  noFilterMatch: "此筛选下没有工作空间。",
  noResultsLoaded: "数据快照已加载的 500 个工作空间中没有匹配项。",
  noCustomersBody: "客户首次登录时会创建工作空间，并显示在这里。",
  // Credit dialog.
  creditEyebrow: "工作空间",
  amountHelp: "从 $0.01 到 $1,000.00，最多两位小数。",
  amountDecimals: "请输入最多两位小数的金额。",
  amountMin: "请输入至少 $0.01 的金额。",
  amountMax: "请输入不超过 $1,000.00 的金额。",
  reasonHelp: "300 个字符中的 {count} 个，至少 5 个。",
  reasonShort: "请输入至少 5 个字符的原因。",
  reasonLong: "请输入不超过 300 个字符的原因。",
  creditSubmit: "充值 {amount}",
  creditDone: "已为 {workspace} 充值 {amount}。",
};

import type { overviewEn } from "./overview-en";

// Copy that belongs to the overview area only. Shared copy lives in ../zh.ts.
export const overviewZh: Record<keyof typeof overviewEn, string> = {
  time: "时间",
  // The metric strip of the customer's workspace.
  balanceCaption: "已扣除进行中请求的预留金额",
  spend: "消费",
  spendCaption: "最近 {count} 个请求合计",
  requestsScopeCap: "数据快照中最近 100 条",
  requestsScope: "数据快照中 {count} 条",
  successRate: "成功率 {rate}",
  keysCaption: "本工作空间 {total} 个中的 {active} 个",
  keysOfTotal: "{total} 个中的 {active} 个",
  // The setup checklist of a customer workspace.
  setupTitle: "工作空间配置",
  // The request activity chart.
  chartScope: "最近 {total} 个请求中的 {shown} 个",
  chartScopeAll: "全部工作空间最近 {total} 个请求中的 {shown} 个",
  tokensInBars: "最近 {count} 个请求中已确认的 Token",
  withoutUsage: "{count} 个请求没有用量",
  peakTokens: "峰值 {peak} Token",
  legendOther: "其他",
  chartSummary:
    "最近 {count} 个请求，{from} 至 {to}：{completed} 个已完成，{errors} 个出错{other}。已确认 Token {tokens}{peak}{unknown}。柱状图从早到晚排列；红色表示出错的请求，空心标记表示没有用量的请求。",
  chartRow: "{time} · {model} · {tokens} · {status}",
  // The fragments chartSummary is composed with.
  chartOther: "，另有 {count} 个{label}",
  chartPeak: "；纵轴最大值为 {peak} Token",
  chartUnknown: "；{count} 个请求没有用量",
  // The recent requests table.
  tableScope: "显示数据快照中最近 {total} 个请求里的 {shown} 个。",
  tableScopeAll: "显示全部工作空间最近 {total} 个请求里的 {shown} 个。",
  detailsFor: "详情：{model}，{time}，{id}",
  // The operator's gateway overview.
  gatewayEyebrow: "网关",
  gatewayTitle: "网关概览",
  models: "模型",
  enabledOfTotal: "{total} 个中的 {enabled} 个",
  disabledCount: "{count} 个已停用",
  noneDisabled: "没有停用的",
  needsPricingOne: "1 个待设置费率",
  needsPricing: "{count} 个待设置费率",
  allPriced: "全部已设置费率",
  suspendedCount: "{count} 个已暂停",
  allActive: "全部正常",
  workspacesCap: "前 500 个工作空间",
  attentionTitle: "需要关注",
  budgetOne: "1 个上游密钥的本地预算已用完。",
  budgetMany: "{count} 个上游密钥的本地预算已用完。",
  hostOne: "1 个 API 地址已停用。",
  hostMany: "{count} 个 API 地址已停用。",
  modelOne: "1 个模型未设置费率。",
  modelMany: "{count} 个模型未设置费率。",
  proxyOne: "1 个出口代理已停用。",
  proxyMany: "{count} 个出口代理已停用。",
  errorsRate: "最近 {count} 个请求中有 {rate} 出错。",
  reviewCredentials: "检查上游密钥",
  reviewHosts: "检查 API 地址",
  setRates: "设置费率",
  reviewProxies: "检查出口代理",
  viewErrors: "查看错误",
  // The operator's own workspace.
  ownEyebrow: "你的工作空间",
};

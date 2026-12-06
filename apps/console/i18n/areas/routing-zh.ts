import type { routingEn } from "./routing-en";

// Copy that belongs to the routing area only. Shared copy lives in ../zh.ts.
// Every rule here was read from services/gateway/internal/relay/handler.go
// (the candidate sort) and limiter.go (the load score).
export const routingZh: Record<keyof typeof routingEn, string> = {
  pageDescription: "对此部署中的所有工作空间生效。",
  strategyBody: "为每个请求对符合条件的上游密钥排序，并按该顺序依次尝试。",
  leastLoadRule: "选择最繁忙的限额（每分钟请求数、每分钟 Token 数或进行中的请求）使用率最低的上游密钥。",
  leastLoadWhen: "适合各上游密钥规模相近、希望均衡使用时。",
  highestBalanceRule:
    "选择本地预算上限剩余最多的上游密钥。已触及自身某个速率限制的上游密钥排在后面。这个上限是你在上游服务中为上游密钥设置的，不是供应商账户余额。没有上限的上游密钥视为无限额，并优先被选中。",
  highestBalanceWhen: "适合某个上游密钥接近上限、需要保留时。",
  balancedRule: "把本地预算上限已使用的比例加到负载上，因此接近上限的上游密钥最后使用。",
  balancedWhen: "适合各上游密钥在规模和预算上都有差异时。",
  tieNote: "并列时优先选择优先级更高的上游密钥，其次是上游密钥 ID 更小的。备用通道始终在所有主通道之后按优先级尝试。",
  // What happens over a limit is the same for both fields, so it is said once,
  // under the heading; the fields carry their ranges only.
  limitsConsequence: "超出限额时，网关返回 HTTP 429 并附带 Retry-After。",
  rpmHelp: "每个工作空间 1 到 100,000。",
  concurrencyHelp: "进行中的请求 1 到 1,000 个。",
  // The note under the explainer, when one backup provider is configured.
  // Both supported providers are named by backupEn.routingBody.
  backupNote: "只有所有官方通道都失败或不可用后，{providers} 才会承接请求，顺序在上游服务中设置。",
  rpmError: "每分钟请求数必须是 1 到 100,000 之间的整数。",
  concurrencyError: "并发请求数必须是 1 到 1,000 之间的整数。",
  unsaved: "有未保存的修改",
  allSaved: "所有修改已保存",
  discard: "放弃修改",
  selectedStrategy: "当前策略",
  pipelineBody: "只有符合条件的上游密钥才会进入路由候选池。",
  eligibilityBody: "上游密钥与地址均已启用 · 模型权限 · 预算未用完",
  leastLoadSelect: "最低负载 — 可用容量最多的上游密钥",
  highestBalanceSelect: "最高剩余预算 — 本地预算上限剩余最多的上游密钥",
  balancedSelect: "均衡 — 负载加上本地预算上限已使用的比例",
  eligibilityNote:
    "上游密钥及其地址都已启用、可以服务该模型、且本地预算上限未用完时才算符合条件。处于冷却中的上游密钥排在最后，已触及自身速率限制的上游密钥排在更后。同一额度组中的上游密钥共享容量。",
};

import type { UpstreamsCopy } from "./upstreams-en";

// Copy that belongs to the upstreams area only. Shared copy lives in ../zh.ts.
export const upstreamsZh: UpstreamsCopy = {
  // The one line of counts under the page description.
  hostCountOne: "1 个 API 地址",
  hostCount: "{count} 个 API 地址",
  credentialCountOne: "1 个上游密钥",
  credentialCount: "{count} 个上游密钥",
  backupCountOne: "1 条备用通道",
  backupCount: "{count} 条备用通道",
  enabledOf: "{total} 个中 {enabled} 个已启用",
  attentionOne: "1 个密钥需要关注",
  attention: "{count} 个密钥需要关注",

  // Toolbar.
  filterLabel: "筛选上游密钥和 API 地址",
  filterAll: "全部",
  filterAttention: "需要关注",
  filterBudgetUsed: "预算已用完",
  filterDisabledHosts: "已停用的地址",
  searchLabel: "搜索上游密钥、地址、额度组和代理",
  searchPlaceholder: "搜索上游密钥和地址",
  showingCredentials: "显示 {total} 个上游密钥中的 {shown} 个",
  showingHosts: "{total} 个地址中的 {shown} 个",
  clearFilters: "清除筛选",
  noMatches: "没有匹配的上游密钥",
  noMatchesBody: "没有上游密钥匹配当前筛选和搜索。清除后可查看全部上游密钥。",
  noHostMatches: "没有匹配的 API 地址",
  noHostMatchesBody: "没有 API 地址匹配当前筛选和搜索。清除后可查看全部地址。",

  // Section explanations.
  healthTipTitle: "健康状态",
  healthTip:
    "根据数据快照中最近 100 个请求计算，并非实时健康检查。使用某个密钥的最近一次请求失败时，该密钥标记为“失败”。",
  budgetTipTitle: "本地预算",
  budgetTip: "RelayPine 为此密钥设置的消费上限，不是供应商的余额。预算为 0 表示不设本地上限。",
  quotaTipTitle: "额度组",
  quotaTip: "同一组的密钥共享上游速率限制。在密钥的“高级设置”中填写。",
  limitsTipTitle: "限额",
  limitsTip: "第一行是 RelayPine 对此密钥实施的限额；下方的按钮展示供应商在最近响应中报告的限额。",
  reportedLimitsLabel: "{count} 个模型的供应商报告限额",
  reportedLimitsTitle: "供应商报告的限额",

  // Health, derived from the loaded requests.
  healthHealthy: "正常",
  healthFailing: "失败",
  healthIdle: "空闲",
  healthBudgetUsed: "预算已用完",
  healthDisabled: "已停用",
  healthSucceeded: "已加载的 {total} 个请求中 {ok} 个成功",
  healthFailed: "已加载的 {total} 个请求中 {failed} 个失败",
  healthLastError: "最近错误 {code} · {when}",
  // A refused attempt the gateway recorded without an error code.
  healthLastErrorNoCode: "最近一次尝试失败 · {when}",
  healthLastUsed: "最近使用 {when}",
  healthNoTraffic: "已加载的记录中没有请求",
  healthBudgetDetail: "它的本地预算已用完",
  healthKeyDisabled: "此密钥已停用",
  healthHostDisabled: "它所在的 API 地址已停用，因此不处理任何请求",
  healthProxyDisabled: "它的出口代理已停用，因此不处理任何请求",

  // The list of requests behind a health cell.
  requestsTitle: "使用过 {name} 的请求",
  requestsScope: "来自数据快照中最近 100 个请求。",
  requestsEmpty: "此数据快照中没有请求使用过这个密钥。",
  outcome: "结果",
  outcomeServed: "已服务",
  outcomeFailed: "失败",
  outcomeRerouted: "尝试后改走其他通道",

  // Credentials table.
  healthColumn: "健康状态",
  localBudget: "本地预算",
  budgetExhausted: "已用完",
  budgetLow: "偏低",
  budgetLeft: "剩余 {amount}",
  budgetSpent: "已消费 {amount}",
  groupChip: "额度组",
  egressChip: "出口",
  hostDisabledChip: "地址已停用",
  proxyDisabledChip: "代理已停用",
  upstreamSecret: "上游 API 密钥",
  auth: "认证",
  concurrencyShort: "并发",
  // The abbreviated units of a limits line and of the reported limits.
  rpmShort: "RPM",
  tpmShort: "TPM",
  inputTpm: "输入 TPM",
  outputTpm: "输出 TPM",
  credentialsColumn: "上游密钥",
  credentialsScope: "健康状态、已消费和最近使用均根据数据快照中最近 100 个请求计算。",

  // API hosts table.
  urlOpenAIFormat: "OpenAI 格式",
  urlAnthropicFormat: "Anthropic 格式",

  // Backup routes.
  backupsEmptyTitle: "暂无备用通道",
  backupsEmptyBody: "添加 OpenRouter 或 ZenMux，在官方 API 不可用时继续处理请求。",

  // Disable confirmations.
  disableHostTitle: "停用 {name}？",
  disableHostAction: "停用 {name}",
  disableHostBody: "新请求将不再使用此 API 地址。你随时可以重新启用。",
  disableCredentialTitle: "停用 {name}？",
  disableCredentialAction: "停用 {name}",
  disableCredentialBody: "新请求将不再使用此密钥。你随时可以重新启用。",
  disableBackupTitle: "停用 {name}？",
  disableBackupAction: "停用 {name}",
  disableBackupBody: "官方密钥都无法处理的请求将不再尝试此备用通道。",
  disableCredentialsStopOne: "1 个上游密钥将停止服务：",
  disableCredentialsStop: "{count} 个上游密钥将停止服务：",
  disableAndMore: "另有 {count} 个",
  disableModelsOnlyOne: "有 1 个已启用模型只路由到此地址。",
  disableModelsOnly: "有 {count} 个已启用模型只路由到此地址。",
  disableNoModelsOnly: "没有已启用模型只路由到此地址。",
  disableBackupCovers: "它们会转到备用通道 {name}。",
  disableNoBackup: "没有配置备用通道，这些请求将向客户返回错误。",
  disableResponsesNote: "Responses 和 Token 计数始终不会回退到备用通道。",
  disableCredentialServesNone: "它在 {host} 上不服务任何已启用模型。",
  disableCredentialServesOne: "它在 {host} 上服务 1 个已启用模型。",
  disableCredentialServes: "它在 {host} 上服务 {count} 个已启用模型。",
  disableCredentialOthersOne: "另有 1 个密钥可以服务同样的模型。",
  disableCredentialOthers: "另有 {count} 个密钥可以服务同样的模型。",
  disableCredentialNoOthers: "没有其他密钥可以服务同样的模型，这些请求将向客户返回错误。",
  disableBackupOther: "它们会转到备用通道 {name}。",
  disableBackupNoOther: "没有配置其他备用通道，这些请求将向客户返回错误。",

  // Credential dialog.
  credentialEyebrow: "上游密钥",
  credentialAddTitle: "添加上游密钥",
  credentialAddIntro:
    "选择 API 地址并输入上游密钥。保存前我们会检查该密钥的模型和限额；也可以不验证直接保存。",
  credentialSummaryHost: "API 地址",
  credentialSummarySecret: "密钥",
  credentialSummaryID: "ID",
  hostDisabledSuffix: "已停用",
  hostDisabledWarning: "此地址已停用。其上的密钥仍会保存，但在地址启用前不处理任何请求。",
  proxyDisabledWarning: "此出口代理已停用。在启用该代理或改用其他代理前，其上的密钥无法处理请求。",
  priorityHelp:
    "路由策略给两个密钥打出相同分数时，数值高的优先。它不会覆盖容量或预算。默认值为 0。",
  limitsGroup: "限额与预算",
  limitsCaveatLabel: "检查会导入什么，以及保存如何生效",
  limitsCaveatTitle: "检查会导入什么",
  revealSecret: "显示密钥",
  hideSecret: "隐藏密钥",
  cancelRequest: "取消请求",
  verifiedStatus: "元数据已验证，发现 {count} 个模型。",
  verifiedStatusWorkspace: "需要先为此密钥选择工作空间，才能继续检查。",

  // Backup dialog.
  revealManagementKey: "显示管理密钥",
  hideManagementKey: "隐藏管理密钥",

  // API host dialog.
  editHostIntro: "修改此地址的名称、地址、认证方式或允许的模型。它的提供商不能修改。",
};

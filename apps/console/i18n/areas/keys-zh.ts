import type { keysEn } from "./keys-en";

// Copy that belongs to the keys area only. Shared copy lives in ../zh.ts.
export const keysZh: Record<keyof typeof keysEn, string> = {
  // Page
  searchKeys: "按名称或前缀搜索密钥",
  filterKeys: "按状态筛选密钥",
  filterActive: "有效",
  filterRevoked: "已撤销",
  keysScope: "已加载最近 {count} 个密钥。",
  keysCap: "已加载最近 500 个密钥，更早的密钥不在此列表中。",
  searchScope: "搜索仅覆盖已加载的密钥。",
  clearFilters: "清除搜索和筛选",
  adminDescription: "你自己工作空间（{project}）的密钥。每个工作空间管理自己的密钥。",
  adminScope: "此页面列出你自己工作空间的密钥，没有前往其他工作空间密钥的入口。",
  reviewWorkspaces: "查看工作空间",

  // Columns
  lastUsed: "最近使用",
  lastUsedScope:
    "最近使用指数据快照中最近 100 个请求里该密钥最新的一次请求。那里没有请求的密钥仍可能在使用中。",
  noRequestsLoaded: "已加载的记录中没有请求",
  modelsListTitle: "此密钥可调用的模型",

  // Create dialog
  createEyebrow: "API 密钥",
  createDescription: "密钥用于验证某个应用的请求。创建后只会显示一次完整密钥。",
  nameHelp: "最多 100 个 UTF-8 字节，约 33 个汉字。",
  nameTooLong: "名称不能超过 100 个 UTF-8 字节，请缩短名称。",
  rpmHelp: "此密钥每分钟可发起的请求数，范围 1 到 10,000。超出限制的请求将返回 429。",
  rpmInvalid: "请输入 1 到 10,000 之间的整数。",
  allModelsSwitch: "所有已启用的模型",
  allModelsHelp: "此密钥可以调用现在和之后启用的所有模型。",
  chooseModels: "选择此密钥可调用的模型",
  modelsSelected: "已选择 {total} 个已启用模型中的 {count} 个，最多 100 个。",
  modelsSearch: "搜索已启用的模型",
  modelsEmpty: "没有匹配的已启用模型。",
  modelsRequired: "请至少选择一个模型，或允许所有已启用的模型。",
  modelsTooMany: "最多选择 100 个模型。",
  rotateNote: "轮换密钥：先创建新密钥并部署，再撤销旧密钥。",

  // Secret dialog
  secretEyebrow: "新 API 密钥",
  secretLabel: "API 密钥",
  copyKey: "复制密钥",
  keyCopied: "密钥已复制到剪贴板",
  baseURLsHelp: "将 SDK 指向它所调用 API 的接入地址。",
  scopeTitle: "此密钥的权限",
  savedIt: "我已保存",
  closeConfirmBody: "此密钥不会再次显示。请立即复制，或关闭并重新创建密钥。",
  closeWithoutCopying: "不复制，直接关闭",
  back: "返回",

  // Revoke dialog
  revokeEyebrow: "API 密钥",
  revokeName: "撤销 {name}",
  revokeDetailPrefix: "密钥前缀",
  revokeDetailModels: "模型权限",
  revokeDetailRpm: "每分钟请求数",
  revokeDetailCreated: "创建时间",
};

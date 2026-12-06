import type { billingEn } from "./billing-en";

// Copy that belongs to the billing area only. Shared copy lives in ../zh.ts.
export const billingZh: Record<keyof typeof billingEn, string> = {
  // Balance strip
  available: "可用",
  total: "总额",
  availableCaption: "当前可消费",
  reservedCaption: "为进行中的请求预留",
  totalCaption: "可用 + 预留",
  balanceHelpLabel: "余额如何扣费",
  balanceHelpTitle: "余额如何扣费",
  balanceHelpLedger: "每一笔扣费和入账都会记录在账本中。",
  fundingCustomer: "余额由你的工作空间管理员充值，没有自助支付。",
  fundingAdmin: "余额从“工作空间”页面充值，没有自助支付。",
  zeroBalance: "请求需要大于零的余额。请联系你的工作空间管理员充值。",
  zeroBalanceAdmin: "请求需要大于零的余额。请在{workspaces}为此工作空间充值。",

  // Ledger
  ledger: "账本",
  credit: "入账",
  adjustment: "调整",
  noCharge: "无扣费",
  creditedBy: "操作人 {operator}",
  entryType: "条目类型",
  charges: "扣费",
  credits: "入账",
  searchLedger: "搜索关联编号或原因",
  exportCsv: "导出 CSV",
  exportCsvHelp: "将匹配的 {shown} 条记录全部导出为 CSV。",
  exportCsvHelpCapped: "从最近加载的 {loaded} 条账本记录中，将匹配的 {shown} 条全部导出为 CSV。",
  resetFilters: "重置筛选",
  noLedger: "暂无账本记录",
  noLedgerBody: "API 用量的扣费以及为此工作空间充值的入账会显示在这里。",
  viewUsage: "查看用量",
  noLedgerMatch: "没有账本记录匹配当前筛选。",
  noLedgerMatchCapped: "最近加载的 {count} 条账本记录中没有匹配当前筛选的；更早的记录未加载。",
  ledgerScopeOne: "显示唯一的一条账本记录。",
  ledgerScopeAll: "显示全部 {count} 条账本记录。",
  ledgerScopeCapped: "显示最近 {count} 条账本记录，更早的记录未加载。",
};

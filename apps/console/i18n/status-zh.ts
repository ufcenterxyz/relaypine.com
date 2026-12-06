import type { StatusCopy } from "./status-en";

// One label per state the console shows. A raw value never reaches the screen.
export const statusZh: StatusCopy = {
  // Request status.
  completed: "已完成",
  failed: "失败",
  canceled: "已取消",
  notSent: "未发送",
  inProgress: "进行中",
  billingPending: "计费待确认",
  usageUnknown: "用量未知",
  usageUnavailable: "用量不可用",
  // Recorded cost.
  costPending: "成本待确认",
  costUntracked: "未跟踪",
  costBounded: "上限值",
  costRecorded: "已记录",
  // Resources.
  enabled: "已启用",
  disabled: "已停用",
  keyActive: "有效",
  keyRevoked: "已撤销",
  // Workspaces.
  tenantActive: "正常",
  tenantSuspended: "已暂停",
};

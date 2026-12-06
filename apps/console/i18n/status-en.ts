// One label per state the console shows. A raw value never reaches the screen.
export const statusEn = {
  // Request status.
  completed: "Completed",
  failed: "Failed",
  canceled: "Canceled",
  notSent: "Not sent",
  inProgress: "In progress",
  billingPending: "Billing pending",
  usageUnknown: "Usage unknown",
  usageUnavailable: "Usage unavailable",
  // Recorded cost.
  costPending: "Cost pending",
  costUntracked: "Not tracked",
  costBounded: "Upper bound",
  costRecorded: "Recorded",
  // Resources.
  enabled: "Enabled",
  disabled: "Disabled",
  keyActive: "Active",
  keyRevoked: "Revoked",
  // Workspaces.
  tenantActive: "Active",
  tenantSuspended: "Suspended",
} as const;
export type StatusCopy = typeof statusEn;

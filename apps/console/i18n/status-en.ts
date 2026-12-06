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

type Widen<T> = T extends string ? string : { [K in keyof T]: Widen<T[K]> };
export type StatusCopy = Widen<typeof statusEn>;

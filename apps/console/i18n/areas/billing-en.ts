// Copy that belongs to the billing area only. Shared copy lives in ../en.ts.
export const billingEn = {
  // Balance strip
  available: "Available",
  total: "Total",
  availableCaption: "Spendable now",
  reservedCaption: "Held for requests in flight",
  totalCaption: "Available + reserved",
  balanceHelpLabel: "How your balance is charged",
  balanceHelpTitle: "How your balance is charged",
  balanceHelpLedger: "Every charge and credit is recorded in the ledger.",
  fundingCustomer:
    "Credit is added by your workspace administrator. There is no self-serve payment.",
  fundingAdmin:
    "Credit is added from Workspaces. There is no self-serve payment.",
  zeroBalance:
    "Requests need a positive balance. Ask your workspace administrator to add credit.",
  zeroBalanceAdmin:
    "Requests need a positive balance. Add credit to this workspace from {workspaces}.",

  // Ledger
  ledger: "Ledger",
  credit: "Credit",
  adjustment: "Adjustment",
  noCharge: "No charge",
  creditedBy: "by {operator}",
  entryType: "Entry type",
  charges: "Charges",
  credits: "Credits",
  searchLedger: "Search reference or reason",
  exportCsv: "Export CSV",
  exportCsvHelp: "Download all {shown} matching entries as CSV.",
  exportCsvHelpCapped:
    "Download all {shown} matching entries as CSV, from the {loaded} most recent ledger entries.",
  resetFilters: "Reset filters",
  noLedger: "No ledger activity",
  noLedgerBody:
    "Charges for API usage and credits added to this workspace appear here.",
  viewUsage: "View usage",
  noLedgerMatch: "No ledger entry matches these filters.",
  noLedgerMatchCapped:
    "No ledger entry in the {count} most recent matches these filters. Older entries are not loaded.",
  ledgerScopeOne: "Showing the only ledger entry.",
  ledgerScopeAll: "Showing all {count} ledger entries.",
  ledgerScopeCapped:
    "Showing the {count} most recent ledger entries. Older entries are not loaded.",
} as const;
export type billingCopy = typeof billingEn;

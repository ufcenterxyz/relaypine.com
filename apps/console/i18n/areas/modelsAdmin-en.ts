// Copy that belongs to the modelsAdmin area only. Shared copy lives in ../en.ts.
export const modelsAdminEn = {
  description:
    "Every configured model with its sales rates, upstream cost and margin in USD per one million tokens.",
  searchPlaceholder: "Search by name or model ID",
  searchLabel: "Search models by name, public ID or upstream ID",
  salesRates: "Sales rates",
  costRates: "Cost rates",
  margin: "Margin",
  marginHelp:
    "Margin is (customer rate − upstream cost) / customer rate, for input and for output.",
  marginUnknown: "Margin —",
  marginLine: "Margin {value}",
  allRates: "All rates for {model}",
  allRatesTitle: "All rates · USD per 1M tokens",
  customerRate: "Customer rate",
  upstreamCost: "Upstream cost",
  noRateSet: "No rate set",
  noNeedsPricing: "Every metered model has rates.",
  filteredBody: "No model matches the current search, status and provider filters.",
  noRateSetHelp: "This model has no rates. Set them in the Edit dialog to enable it.",
  usageOnlyRates: "Usage only: requests are recorded without a RelayPine charge.",
  setRates: "Set rates",
  setRatesFor: "Set rates for {model}",
  editFor: "Edit {model}",
  enableFor: "Enable {model}",
  disableFor: "Disable {model}",
  disableBody:
    "New requests for {model} are refused until you enable it again.",
  ratesSection: "Rates · USD per 1M tokens",
  rateUnit: "$/1M",
  longInputCost: "Long input cost",
  longOutputCost: "Long output cost",
  longCachedCost: "Long cached input cost",
  longCacheWriteCost: "Long cache write cost",
  imageInputCost: "Image input cost",
  imageOutputCost: "Image output cost",
  marginNote:
    "The line under each upstream cost is the margin: (customer rate − upstream cost) / customer rate.",
  rateRange: "Rates must be between 0 and $1,000 per million tokens.",
  addDescription:
    "Rates are in USD per million tokens. An enabled model with rates is charged to the workspace balance.",
  editDescription:
    "Update this model's identity, rates and limits. Rates are in USD per million tokens.",
  usageOnlyNote:
    "The gateway refuses to enable a usage-only model. Set rates and switch the billing mode to Metered first.",
  usageOnlyEnabled:
    "A usage-only model cannot be enabled. Set rates and switch the billing mode to Metered first.",
  usageOnlyZero:
    "Usage-only models must have zero sales and upstream cost rates.",
  longContextSection: "Long context rates · USD per 1M tokens",
  imageRatesSection: "Image rates · USD per 1M tokens",
  moreActions: "More actions",

  // Import from upstream
  stepAnnouncement: "Step {step} of 3: {label}",
  changeCredential: "Change credential",
  discovered: "{count} models discovered",
  alreadyConfigured: "{count} already configured",
  alreadyConfiguredSection: "Already configured ({count})",
  unavailableSection: "Unavailable ({count})",
  noneAvailable: "Every discovered model is already configured.",
  selectAllImportable: "Select all importable ({available} of {total})",
  selectedOne: "1 model selected.",
  selectedMany: "{count} models selected.",
  droppedSelections:
    "{count} selections were dropped because those models are no longer available.",
  reviewHeadingOne: "Reference price for 1 model",
  reviewHeading: "Reference prices for {count} models",
  importOne: "Import 1 model",
  importMany: "Import {count} models",
  importAndSetRates: "Import and set rates",
  importAndSetRatesFor: "Import and set rates for {model}",
  importedOne: "1 model imported.",
  importedMany: "{count} models imported.",
  importedSkipped: "{skipped} already configured and left unchanged.",
  importedDisabledOne:
    "1 model imported disabled — set its rates to enable it.",
  importedDisabledMany:
    "{count} models imported disabled — set their rates to enable them.",
  importedMixed:
    "{enabled} imported, {disabled} of them disabled — set the rates of the disabled models to enable them.",
  importedNone:
    "No models imported; {skipped} already configured and left unchanged.",
  requestInterrupted: "The request was interrupted. Try again.",

  // Update reference prices
  priceSearch: "Search models in this preview",
  changedOnly: "Changed only",
  changedSummary: "{changed} of {total} prices changed",
  noChange: "No change",
  showDetails: "Show details",
  hideDetails: "Hide details",
  expiresIn: "expires in {time}",
  expired: "expired",
  selectAllMatches: "Select all reference matches",
  clearSelection: "Clear selection",
  applyOne: "Apply to 1 model",
  applyMany: "Apply to {count} models",
  updatedOne: "Updated 1 model.",
  updatedMany: "Updated {count} models.",
  noRows: "No model in this preview matches the current filters.",
  noCurrentTier: "No current price for this tier.",
  noReferenceTier: "The reference has no price for this tier.",
  noCurrentRates: "No current sales rates are set for this model.",
  noCurrentCosts: "No current upstream costs are set for this model.",
  costImageInput: "Cost: image input",
  costImageOutput: "Cost: image output",
  tierNew: "new price",
  tierRemoved: "removed",
} as const;
export type modelsAdminCopy = typeof modelsAdminEn;

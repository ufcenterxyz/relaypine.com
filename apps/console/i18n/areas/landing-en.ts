// Copy that belongs to the landing area only. Shared copy lives in ../en.ts.
export const landingEn = {
  skipToContent: "Skip to content",
  language: "Language",
  seeQuickstart: "See the quickstart",
  // The one place the landing page says what a new workspace costs.
  zeroBalance:
    "New workspaces start with a $0.00 balance. An administrator adds credit before requests run.",
  sourceLicense: "MIT LICENSE",
} as const;
export type landingCopy = typeof landingEn;

// Copy that belongs to the landing area only. Shared copy lives in ../en.ts.
// The landing page is English until Phase 2 ships the LocaleProvider and the
// Chinese twin of this file, so the strings the area reworded live here rather
// than in the shared dictionaries other surfaces read.
export const landingEn = {
  skipToContent: "Skip to content",
  mainNav: "Main navigation",
  seeQuickstart: "See the quickstart",
  // One line per span: each fits the headline column at every width, so no
  // span wraps and leaves an orphan word on a line of its own.
  heroTitle: "API gateway for\nOpenAI, Claude\nand DeepSeek.",
  // The closing call to action, for a visitor who already has a session: the
  // line under the heading must not tell them to sign in again.
  startDescriptionSignedIn:
    "Open the console to create an API key and set your base URL.",
  // The one place the landing page says what a new workspace costs.
  zeroBalance:
    "New workspaces start with a $0.00 balance. An administrator adds credit before requests run.",
  sourceLicense: "MIT LICENSE",
  // {time} is m:ss, the same shape as the expiry countdown above the button.
  resendIn: "Resend in {time}",
  // The simulator names the key from stage 3, so the line under it has to say
  // what is happening at stage 3 rather than repeat the wait.
  decisionSelected: "Selected. Dispatching…",
} as const;
export type landingCopy = typeof landingEn;

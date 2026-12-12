// Copy that belongs to the landing area only. Shared copy lives in ../en.ts.
export const landingEn = {
  skipToContent: "Skip to content",
  mainNav: "Main navigation",
  seeQuickstart: "Quickstart",
  integrationGuide: "Integration guide",
  heroTitle: "An AI gateway for ",
  heroAccent: "native SDKs",
  requestExample: "Example request",
  copyCode: "Copy code",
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

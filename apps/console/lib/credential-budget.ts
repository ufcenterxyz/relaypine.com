import type { Credential } from "./types";

/** How much of a key's local cap is left; 0 when it is used up. */
export function localBudgetLeft(credential: Credential) {
  if (!credential.budget_micros) return Infinity;
  return Math.max(
    0,
    credential.budget_micros - credential.spent_micros - credential.held_micros,
  );
}

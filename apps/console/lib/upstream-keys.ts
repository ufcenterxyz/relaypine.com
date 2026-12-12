import { up } from "@/i18n";
import type { BillingSource } from "./types";

// Keep in sync with rejectSessionInput in the admin API. This catches paste
// mistakes only. Opaque secrets have no reliable billing information.
export function invalidUpstreamKey(value: string) {
  return /^(?:\{|\[|authorization:|bearer |cookie:|x-api-key:|sk-ant-oat|rp_live_|rps_)/i.test(value.trim());
}

export function sourceLabels(): Record<BillingSource, string> {
  return {
    metered: up.metered,
    plan_credits: up.planCredits,
    unclassified: up.unclassified,
  };
}

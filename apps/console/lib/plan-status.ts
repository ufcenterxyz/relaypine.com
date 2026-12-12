import type { UpstreamPlan } from "./types";

type PlanStatus = "expired" | "soon" | "empty" | "normal";

// A date-only value belongs to the operator's local calendar. Advancing by
// calendar days also works across daylight-saving changes.
export function planDateStatus(plan: UpstreamPlan, today = new Date()): Exclude<PlanStatus, "empty"> {
  if (plan.archived || !plan.next_date) return "normal";
  const day = (offset: number) => {
    const date = new Date(today.getFullYear(), today.getMonth(), today.getDate() + offset);
    return [
      date.getFullYear(),
      String(date.getMonth() + 1).padStart(2, "0"),
      String(date.getDate()).padStart(2, "0"),
    ].join("-");
  };
  if (plan.next_date < day(0)) return "expired";
  return plan.next_date <= day(7) ? "soon" : "normal";
}

export function planStatus(plan: UpstreamPlan, today = new Date()): PlanStatus {
  if (plan.archived) return "normal";
  const date = planDateStatus(plan, today);
  if (date === "expired") return date;
  return plan.remaining === 0 ? "empty" : date;
}

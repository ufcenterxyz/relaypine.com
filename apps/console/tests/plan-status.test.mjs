import assert from "node:assert/strict";
import test from "node:test";
import { planDateStatus, planStatus } from "../lib/plan-status.ts";

test("renewal window includes today through the seventh local calendar day", () => {
  const now = new Date(2026, 11, 28, 23, 59);
  for (const [next_date, status] of [
    ["", "normal"],
    ["2026-12-27", "expired"],
    ["2026-12-28", "soon"],
    ["2027-01-04", "soon"],
    ["2027-01-05", "normal"],
  ]) {
    assert.equal(planDateStatus({ next_date }, now), status);
  }
});

test("unknown, exhausted and archived plans remain distinct", () => {
  const now = new Date(2026, 11, 28);
  assert.equal(planStatus({ allowance: 0 }, now), "normal");
  assert.equal(planStatus({ remaining: 0 }, now), "empty");
  const plan = { remaining: 0, next_date: "2026-12-27" };
  assert.equal(planStatus(plan, now), "expired");
  assert.equal(planStatus({ ...plan, archived: true }, now), "normal");
});

test("the reminder window spans a daylight saving clock change", () => {
  const now = new Date(2026, 2, 5, 23, 59);
  assert.equal(planDateStatus({ next_date: "2026-03-12" }, now), "soon");
  assert.equal(planDateStatus({ next_date: "2026-03-13" }, now), "normal");
});

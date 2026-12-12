import assert from "node:assert/strict";
import test from "node:test";
import { usageRows } from "../lib/credential-usage.ts";

const keys = ["a", "b", "c", "d"].map((id) => ({ id, enabled: id !== "b" }));
const account = (id, ...ids) => ({
  id,
  members: ids.map((credential_id) => ({ credential_id })),
});
const items = [
  {
    credential_id: "a", completed: 90, successful: 90, unknown_usage: 1,
    tokens: 180, cost_micros: 125, bounded_micros: 42,
    pending_cost: 3, untracked: 1, failed_over: 0,
  },
  {
    credential_id: "b", completed: 10, successful: 0, unknown_usage: 3,
    tokens: 80, cost_micros: 25, bounded_micros: 8,
    pending_cost: 1, untracked: 2, failed_over: 7,
  },
];

test("account totals count each current key once, including disabled keys", () => {
  const accounts = [account("first", "a", "b", "a", "deleted")];
  const reports = [...items, { ...items[0], credential_id: "deleted" }];
  const rows = usageRows(keys, accounts, reports, "account", "");
  assert.equal(rows[0].keyCount, 2);
  assert.deepEqual(rows[0].item, {
    completed: 100, successful: 90, unknown_usage: 4,
    tokens: 260, cost_micros: 150, bounded_micros: 50,
    pending_cost: 4, untracked: 3, failed_over: 7,
  });
  assert.deepEqual(rows.slice(1).map((row) => row.key.id), ["c", "d"]);
});

test("a missing report stays distinct from idle or partial usage", () => {
  const accounts = [account("first", "b", "c"), account("second", "d")];
  const idle = {
    credential_id: "a", completed: 0, successful: 0, unknown_usage: 0,
    tokens: 0, cost_micros: 0, bounded_micros: 0,
    pending_cost: 0, untracked: 0, failed_over: 2,
  };
  const rows = usageRows(keys, accounts, [idle, items[1]], "account", "");
  assert.equal(rows[1].item.completed, 0);
  assert.equal(rows[1].item.failed_over, 2);
  const partial = rows.find((row) => row.account?.id === "first");
  assert.equal(partial.item.completed, 10);
  assert.equal(partial.missing, 1);
  const missing = rows.find((row) => row.account?.id === "second");
  assert.equal(missing.item, undefined);
  assert.equal(missing.missing, 1);
});

test("both views follow current membership and respect stale account filters", () => {
  const accounts = [account("first", "a", "b"), account("second", "c")];
  const detail = usageRows(keys, accounts, items, "key", "first");
  assert.deepEqual(detail.map((row) => row.key.id), ["a", "b"]);
  const moved = [account("first", "b"), account("second", "a", "c")];
  for (const group of ["account", "key"]) {
    const rows = usageRows(keys, moved, items, group, "first");
    assert.equal(rows.length, 1);
    assert.equal(rows[0].item.completed, 10);
    assert.deepEqual(usageRows(keys, moved, items, group, "gone"), []);
  }
});

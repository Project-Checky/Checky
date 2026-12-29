import assert from "node:assert/strict";
import { test } from "node:test";

const { offSentence, switchedOff } = await import("../src/lib/features.ts");

const team = { id: "team", label: "Team analysis", reason: "needs Review depth" };
const reviews = { id: "reviews", label: "Review depth", reason: "switched off" };

test("a page finds out that its feature is off", () => {
  assert.equal(switchedOff({ switched_off: [reviews, team] }, "team"), team);
  assert.equal(switchedOff({ switched_off: [reviews] }, "team"), null);
  assert.equal(switchedOff(null, "team"), null);
});

test("the sentence says what a feature needs", () => {
  assert.equal(offSentence(team), "This feature needs Review depth, which is switched off.");
  assert.equal(offSentence(reviews), "An admin has switched this feature off.");
});

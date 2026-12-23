// The mapping and the wording of the verdict ledger (src/lib/verdict.ts).
// Run: node --test scripts/verdict.test.mjs

import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import path from "node:path";
import { test } from "node:test";

// The app uses extensionless imports, which Node's TypeScript loader needs resolved.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.includes("/src/lib/") && specifier.startsWith("./") && !path.extname(specifier)) {
      return next(new URL(specifier + ".ts", context.parentURL).href, context);
    }
    return next(specifier, context);
  },
});

const { answer, columnHead, countSentence, decisionSentence, formatValue, ledgerLinks, openSentence, pickBalance, question, sharedReason, subLine, toLedger, unitLine, valueTitle } = await import("../src/lib/verdict.ts");

const ZERO = { better: 0, same: 0, worse: 0, not_comparable: 0, not_measured: 0 };
const counts = (fields) => ({ ...ZERO, ...fields });

const row = (fields = {}) => ({
  id: "rule_violations",
  label: "Rule violations",
  basis: "per_kloc",
  good: "lower",
  from: { count: 201, value: 0.588, at_least: false },
  to: { count: 1, value: 0.0014, at_least: false },
  status: "better",
  reason: "",
  detector: "rule_violation",
  verdicts: [],
  ...fields,
});

const balance = (payload = {}, fields = {}) => ({
  id: "n_balance",
  kind: "verdict.balance",
  frame: "pair:aaa..bbb",
  thinker: "verdict.balance",
  status: "active",
  payload: {
    from: { label: "t0", commit: "a".repeat(40), date: "2025-02-28" },
    to: { label: "head", commit: "b".repeat(40), date: "2026-11-27" },
    cutoff: "2025-03-01",
    loc: { from: 342038, to: 716214 },
    same_band: 0.02,
    verdict: "mixed",
    counts: { better: 2, same: 1, worse: 3, not_comparable: 0, not_measured: 0 },
    worse_with_decision: 2,
    rows: [row()],
    ...payload,
  },
  ...fields,
});

test("a well formed note maps to a ledger", () => {
  const ledger = toLedger(balance());
  assert.equal(ledger.verdict, "mixed");
  assert.equal(ledger.from.date, "2025-02-28");
  assert.deepEqual(ledger.loc, { from: 342038, to: 716214 });
  assert.equal(ledger.sameBand, 0.02);
  assert.equal(ledger.worseWithDecision, 2);
  assert.deepEqual(ledger.counts, counts({ better: 2, same: 1, worse: 3 }));
  assert.equal(ledger.rows[0].detector, "rule_violation");
  assert.deepEqual(ledger.rows[0].from, { count: 201, value: 0.588, atLeast: false });
});

test("a missing or malformed note gives null", () => {
  assert.equal(toLedger(null), null);
  assert.equal(toLedger(undefined), null);
  assert.equal(toLedger({ ...balance(), payload: "nonsense" }), null);
  assert.equal(toLedger(balance({ verdict: "great" })), null);
  assert.equal(toLedger(balance({ rows: [] })), null);
  assert.equal(toLedger(balance({ rows: "x" })), null);
  // A row without a known status is dropped. With no row left there is nothing to show.
  assert.equal(toLedger(balance({ rows: [row({ status: "fine" })] })), null);
});

test("fields of a row are read defensively", () => {
  const ledger = toLedger(
    balance({
      counts: "x",
      worse_with_decision: "two",
      loc: null,
      rows: [row({ status: "not_measured", basis: "odd", detector: null, from: null, to: { count: "1", value: Infinity }, verdicts: [{ note: "n_v" }, { verdict: "intended", note: "n_w", drift_item: "n_d", title: "New cycle" }] })],
    }),
  );
  const [only] = ledger.rows;
  assert.deepEqual(ledger.counts, ZERO);
  assert.equal(ledger.worseWithDecision, null);
  assert.deepEqual(ledger.loc, { from: null, to: null });
  assert.equal(only.basis, "raw");
  assert.equal(only.detector, null);
  assert.deepEqual(only.from, { count: null, value: null, atLeast: false });
  assert.deepEqual(only.to, { count: null, value: null, atLeast: false });
  assert.deepEqual(only.verdicts, [{ note: "n_w", driftItem: "n_d", title: "New cycle", verdict: "intended" }]);
});

test("the live note from t0 is the one shown", () => {
  const old = balance({ from: { label: "d30", date: "2026-10-27" } }, { id: "n_d30" });
  const gone = balance({}, { id: "n_gone", status: "superseded" });
  const live = balance({}, { id: "n_live" });
  assert.equal(pickBalance([old, gone, live]).id, "n_live");
  assert.equal(pickBalance([old]).id, "n_d30");
  assert.equal(pickBalance([]), null);
});

test("each verdict has its answer, qualified when rows were left open", () => {
  const all = counts({ better: 1 });
  assert.deepEqual(answer("better", all), { word: "Better.", rest: "" });
  assert.deepEqual(answer("worse", all), { word: "Worse.", rest: "" });
  assert.deepEqual(answer("mixed", all), { word: "Mixed.", rest: "" });
  assert.deepEqual(answer("unchanged", all), { word: "Unchanged.", rest: "" });
  assert.deepEqual(answer("not_measured", counts({ not_measured: 5 })), { word: "Not measured.", rest: "" });
  const open = counts({ better: 2, not_measured: 1 });
  assert.deepEqual(answer("better", open), { word: "Better,", rest: "on what was measured." });
  assert.deepEqual(answer("worse", counts({ worse: 1, not_comparable: 1 })), { word: "Worse,", rest: "on what was measured." });
  assert.deepEqual(answer("unchanged", counts({ same: 1, not_measured: 1 })), { word: "Unchanged,", rest: "on what was measured." });
  assert.deepEqual(answer("mixed", counts({ better: 1, worse: 1, not_measured: 1 })), { word: "Mixed.", rest: "" });
});

test("a reason every row shares is shown once", () => {
  const same = { status: "not_measured", reason: "This repository states no rules." };
  assert.equal(sharedReason([same, same, same]), "This repository states no rules.");
  assert.equal(sharedReason([same, { ...same, reason: "Other." }]), "");
  assert.equal(sharedReason([same, { status: "better", reason: "" }]), "");
  assert.equal(sharedReason([same]), "");
});

test("the title names the repository and the month of the earlier snapshot", () => {
  assert.equal(question("Artemis", { label: "t0", date: "2025-02-28" }), "Artemis since February 2025");
  assert.equal(question("Apache Hadoop", { label: "t0", date: "" }), "Apache Hadoop since t0");
  assert.equal(columnHead({ label: "t0", date: "2025-02-28" }), "Feb 2025");
  assert.equal(columnHead({ label: "head", date: "2026-11-27T13:07:00Z" }), "Nov 2026");
  assert.equal(columnHead({ label: "head", date: "" }), "head");
});

test("the count sentence follows the mockup, singular and plural", () => {
  assert.equal(countSentence(counts({ better: 2, worse: 3, same: 1 })), "Better on 2 counts, worse on 3, unchanged on 1.");
  assert.equal(countSentence(counts({ better: 1, worse: 1, same: 1 })), "Better on 1 count, worse on 1, unchanged on 1.");
  assert.equal(countSentence(counts({ worse: 2, same: 1 })), "Worse on 2 counts, unchanged on 1.");
  assert.equal(countSentence(counts({ same: 1 })), "Unchanged on 1 count.");
  assert.equal(countSentence(ZERO), "");
});

test("rows left open get a sentence of their own", () => {
  assert.equal(openSentence(counts({ not_comparable: 1 })), "1 measure could not be compared.");
  assert.equal(openSentence(counts({ not_comparable: 2 })), "2 measures could not be compared.");
  assert.equal(openSentence(counts({ not_measured: 1 })), "1 measure could not be measured.");
  assert.equal(openSentence(counts({ not_measured: 3 })), "3 measures could not be measured.");
  assert.equal(openSentence(counts({ not_comparable: 1, not_measured: 2 })), "1 measure could not be compared and 2 could not be measured.");
  assert.equal(openSentence(counts({ better: 4 })), "");
});

test("the clause on intended changes names the decision model", () => {
  assert.equal(decisionSentence(3, 2), "Two of the three changes for the worse were intended, by the decision model's reading.");
  assert.equal(decisionSentence(3, 1), "One of the three changes for the worse was intended, by the decision model's reading.");
  assert.equal(decisionSentence(1, 1), "The change for the worse was intended, by the decision model's reading.");
  assert.equal(decisionSentence(2, 2), "Both changes for the worse were intended, by the decision model's reading.");
  assert.equal(decisionSentence(4, 4), "All four changes for the worse were intended, by the decision model's reading.");
  assert.equal(decisionSentence(12, 11), "11 of the 12 changes for the worse were intended, by the decision model's reading.");
  assert.equal(decisionSentence(3, 0), "");
  assert.equal(decisionSentence(3, null), "");
  assert.equal(decisionSentence(0, 1), "");
});

test("the sub-line joins counts, decisions and what was left open", () => {
  assert.equal(
    subLine({ counts: counts({ better: 2, worse: 3, same: 1 }), worseWithDecision: 2 }),
    "Better on 2 counts, worse on 3, unchanged on 1. Two of the three changes for the worse were intended, by the decision model's reading.",
  );
  assert.equal(
    subLine({ counts: counts({ better: 1, worse: 2, same: 1, not_comparable: 1 }), worseWithDecision: 1 }),
    "Better on 1 count, worse on 2, unchanged on 1. One of the two changes for the worse was intended, by the decision model's reading. 1 measure could not be compared.",
  );
});

test("values per 1,000 lines, as a percentage and raw", () => {
  assert.equal(formatValue("per_kloc", 0.588), "0.59");
  assert.equal(formatValue("per_kloc", 0.0014), "<0.01");
  assert.equal(formatValue("per_kloc", 0), "0");
  assert.equal(formatValue("per_kloc", 24.007), "24.0");
  assert.equal(formatValue("per_kloc", 1234.5), "1,235");
  assert.equal(formatValue("share", 0.142857), "14%");
  assert.equal(formatValue("share", 0.024), "2.4%");
  assert.equal(formatValue("share", 0.0004), "<0.1%");
  assert.equal(formatValue("share", 0), "0%");
  assert.equal(formatValue("raw", 3), "3");
  assert.equal(formatValue("raw", 3.5), "3.5");
  assert.equal(formatValue("raw", null), "");
});

test("the unit of a row", () => {
  assert.equal(unitLine({ id: "rule_violations", basis: "per_kloc" }), "per 1,000 lines");
  assert.equal(unitLine({ id: "modules_in_cycle", basis: "share" }), "share of all modules");
  assert.equal(unitLine({ id: "files_per_change", basis: "raw" }), "before the cutoff and from it on");
  assert.equal(unitLine({ id: "other", basis: "raw" }), "");
});

test("a capped count is marked as a lower bound in the tooltip", () => {
  assert.equal(valueTitle("per_kloc", { count: 201, value: 0.588, atLeast: false }, 342038, "t0"), "201 in 342,038 lines at t0");
  assert.equal(
    valueTitle("per_kloc", { count: 500, value: 1.46, atLeast: true }, 342038, "t0"),
    "at least 500 in 342,038 lines at t0. The detector stopped at its cap, so the count is a lower bound",
  );
  assert.equal(valueTitle("share", { count: 2, value: 0.14, atLeast: false }, null, "head"), "2 at head");
  assert.equal(valueTitle("raw", { count: null, value: 4, atLeast: false }, null, "head"), "4 at head");
  assert.equal(valueTitle("raw", { count: null, value: null, atLeast: false }, null, "head"), "Not measured at head");
});

test("a ledger row links its findings only when head has some", () => {
  const head = new Set(["rules"]);
  const at = (count, detector = "rules") => ({ id: "rule_violations", detector, to: { count, value: count, atLeast: false } });
  assert.equal(ledgerLinks("r", at(3), {}, head).findings, "/r/findings?detector=rules");
  assert.equal(ledgerLinks("r", at(0), {}, head).findings, null);
  assert.equal(ledgerLinks("r", at(null), {}, head).findings, null);
  assert.equal(ledgerLinks("r", at(3, "cycle"), {}, head).findings, null);
});

// The sample export must look like what internal/thinkers/facts/verdict_balance.go writes, or the card is
// checked against data the thinker never produces. These constants mirror those of the thinker.
const THINKER_ROWS = [
  ["rule_violations", "Rule violations", "per_kloc", "rule_violation"],
  ["untested_hotspots", "Hotspots without a test", "per_kloc", "untested_hotspot"],
  ["duplicated_lines", "Duplicated lines", "per_kloc", "duplicates"],
  ["modules_in_cycle", "Modules inside a cycle", "share", "cycle.module"],
  ["files_per_change", "Files touched per change, median", "raw", null],
];
const DRIFT_TYPES = { modules_in_cycle: ["cycle_added", "cycle_merged"], untested_hotspots: ["hotspot_emerging"] };
const DRIFT_METRICS = { modules_in_cycle: ["repo.cycle_count"] };
const MAX_VERDICTS = 5;

test("the sample note is written the way the thinker writes it", async () => {
  const { readFile } = await import("node:fs/promises");
  const dir = new URL("../sample-results/sample/notes/", import.meta.url);
  const read = async (kind) => JSON.parse(await readFile(new URL(`${kind}.json`, dir), "utf8")).notes;
  const [balanceNotes, items, verdicts] = await Promise.all([read("verdict.balance"), read("drift.item"), read("drift.verdict")]);
  assert.equal(balanceNotes.length, 1);
  const [note] = balanceNotes;
  const payload = note.payload;
  const itemById = new Map(items.map((item) => [item.id, item]));
  const verdictById = new Map(verdicts.map((entry) => [entry.id, entry]));

  assert.deepEqual(
    payload.rows.map((row) => [row.id, row.label, row.basis, row.detector]),
    THINKER_ROWS,
  );
  const tally = { better: 0, same: 0, worse: 0, not_comparable: 0, not_measured: 0 };
  for (const row of payload.rows) {
    tally[row.status] += 1;
    if (row.status === "not_comparable") assert.ok(row.from.at_least || row.to.at_least, `${row.id}: not_comparable only comes from a capped count`);
    if (row.status === "not_measured") {
      assert.ok(row.reason, `${row.id}: a row not measured gives its reason`);
      for (const side of [row.from, row.to]) assert.deepEqual([side.count, side.value], [null, null]);
    }
    if (row.status !== "not_comparable" && row.status !== "not_measured") assert.equal(row.reason, "");
    if (row.status !== "worse") assert.deepEqual(row.verdicts, [], `${row.id}: verdicts only on a worse row`);
    assert.ok(row.verdicts.length <= MAX_VERDICTS);
    const magnitudes = row.verdicts.map((entry) => {
      const item = itemById.get(entry.drift_item);
      assert.ok(item, `${row.id}: drift item ${entry.drift_item} is in the sample`);
      assert.equal(item.frame, note.frame);
      const type = item.payload.type;
      const metricOk = type === "metric_delta" && (DRIFT_METRICS[row.id] ?? []).includes(item.payload.measures?.metric);
      assert.ok((DRIFT_TYPES[row.id] ?? []).includes(type) || metricOk, `${row.id}: drift item of type ${type} does not belong to the measure`);
      const judged = verdictById.get(entry.note);
      assert.ok(judged, `${row.id}: drift verdict ${entry.note} is in the sample`);
      assert.equal(judged.payload.drift_item, entry.drift_item);
      assert.equal(judged.payload.verdict, entry.verdict);
      assert.equal(entry.title, item.payload.title);
      return item.payload.magnitude ?? 0;
    });
    assert.deepEqual(magnitudes, [...magnitudes].sort((a, b) => b - a), `${row.id}: largest drift item first`);
  }
  assert.deepEqual(payload.counts, tally);
  assert.equal(payload.worse_with_decision, payload.rows.filter((row) => row.status === "worse" && row.verdicts.some((entry) => entry.verdict === "intended")).length);
  const verdict = tally.better && tally.worse ? "mixed" : tally.better ? "better" : tally.worse ? "worse" : tally.same ? "unchanged" : "not_measured";
  assert.equal(payload.verdict, verdict);
  assert.equal(note.summary, "Better on 1 count, worse on 2, unchanged on 1 between t0 and head.");
  assert.ok(payload.rows.some((row) => (row.from.at_least || row.to.at_least) && row.status !== "not_comparable"), "the sample shows a capped count whose status stands");
  assert.notEqual(toLedger(note), null);
});

// The mapping and the wording of team harmony (src/lib/harmony.ts).
// Run: node --test scripts/harmony.test.mjs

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

const {
  FLAG_WORD,
  JUDGEMENT_LINE,
  KNOWN_SIGNALS,
  KNOWN_THEMES,
  MOVEMENT_WORD,
  baseLine,
  countSentence,
  coverageSentence,
  formatSignal,
  headQuarter,
  movementPhrase,
  movementShort,
  pickHarmony,
  rowTitle,
  themeReadable,
  themeSignals,
  themeSummary,
  toHarmony,
  toneLine,
  toneMeasured,
  unitLine,
  unthemedSignals,
} = await import("../src/lib/harmony.ts");
const { joinClauses } = await import("../src/lib/chartSummary.ts");

const signal = (fields = {}) => ({
  id: "reviewers_per_pr",
  label: "Reviewers per pull request",
  group: "collaboration",
  unit: "per pull request",
  latest: { quarter: "2026-Q3", value: 1.9, n: 58 },
  baseline: 1.6,
  movement: "up",
  reason: "",
  ...fields,
});

const harmony = (payload = {}, fields = {}) => ({
  id: "n_harmony",
  kind: "team.harmony",
  frame: "repo",
  thinker: "team.harmony",
  status: "active",
  valid_from: "2026-11-20T00:00:00Z",
  payload: {
    window_from: "2024-11-12",
    window_to: "2026-11-20",
    rule: "The latest full quarter against the median of up to four earlier ones.",
    caveats: ["These measures describe recorded activity, not how the team feels.", "Chat leaves no trace."],
    tone_model: "decision-small",
    coverage: { pull_requests: 400, with_discussion: 312, comments: 3940, comments_judged: 1130, bot_comments: 418 },
    signals: [signal(), signal({ id: "share_warm", label: "Comments read as warm", group: "tone", unit: "share", latest: { quarter: "2026-Q3", value: 0.31, n: 166 }, baseline: 0.24 })],
    quarters: [
      { quarter: "2026-Q2", from: "2026-04-01", to: "2026-07-01", partial: false, enough_people: true, merged_pull_requests: 61, values: { reviewers_per_pr: 1.7 }, n: { reviewers_per_pr: 61 } },
      { quarter: "2026-Q3", from: "2026-07-01", to: "2026-10-01", partial: false, enough_people: true, merged_pull_requests: 58, values: { reviewers_per_pr: 1.9 }, n: { reviewers_per_pr: 58 } },
    ],
    ...payload,
  },
  ...fields,
});

const byId = (parsed, id) => parsed.signals.find((entry) => entry.id === id);

test("a well formed note maps to a harmony", () => {
  const parsed = toHarmony(harmony());
  assert.equal(parsed.note.id, "n_harmony");
  assert.equal(parsed.windowFrom, "2024-11-12");
  assert.equal(parsed.toneModel, "decision-small");
  assert.deepEqual(parsed.coverage, { pullRequests: 400, withDiscussion: 312, comments: 3940, commentsJudged: 1130, botComments: 418 });
  assert.deepEqual(byId(parsed, "reviewers_per_pr").latest, { quarter: "2026-Q3", value: 1.9, n: 58 });
  assert.equal(byId(parsed, "reviewers_per_pr").movement, "up");
  assert.equal(parsed.quarters.length, 2);
  assert.equal(parsed.quarters[1].merged, 58);
  assert.equal(parsed.quarters[1].values.reviewers_per_pr, 1.9);
});

test("every known signal is there, collaboration first, in the thinker's order", () => {
  const parsed = toHarmony(harmony());
  assert.deepEqual(
    parsed.signals.map((entry) => entry.id),
    KNOWN_SIGNALS.map((entry) => entry.id),
  );
  const absent = byId(parsed, "share_thin");
  assert.equal(absent.movement, "not_enough_data");
  assert.equal(absent.latest, null);
  assert.ok(absent.reason.length > 0, "a signal the note lacks says why it shows nothing");
  assert.equal(absent.label, "Thinly reviewed");
});

test("a missing or malformed note gives null and never throws", () => {
  assert.equal(toHarmony(null), null);
  assert.equal(toHarmony(undefined), null);
  assert.equal(toHarmony({ ...harmony(), payload: "nope" }), null);
  assert.equal(toHarmony({ ...harmony(), payload: [] }), null);
});

test("malformed fields degrade to not enough data", () => {
  const parsed = toHarmony(
    harmony({
      caveats: "not a list",
      coverage: null,
      tone_model: 7,
      signals: [
        signal({ latest: { quarter: "2026-Q3", value: "1.9", n: "58" } }),
        signal({ id: "threads_per_pr", movement: "sideways" }),
        signal({ id: "effective_reviewers", latest: "2026-Q3" }),
        signal({ id: "share_thanks", group: undefined, unit: undefined, label: undefined }),
        signal({ id: "who_knows", group: "gossip" }),
        "a string",
        null,
      ],
      quarters: [{ quarter: "", values: {} }, { quarter: "2026-Q3", values: "x", n: null, enough_people: true }, 5],
    }),
  );
  assert.deepEqual(parsed.caveats, []);
  assert.equal(parsed.toneModel, null);
  assert.deepEqual(parsed.coverage, { pullRequests: null, withDiscussion: null, comments: null, commentsJudged: null, botComments: null });
  // A movement the note states cannot stand without a value to move.
  assert.equal(byId(parsed, "reviewers_per_pr").movement, "not_enough_data");
  assert.equal(byId(parsed, "reviewers_per_pr").latest.value, null);
  assert.equal(byId(parsed, "threads_per_pr").movement, "not_enough_data");
  assert.equal(byId(parsed, "effective_reviewers").latest, null);
  // A known id keeps its group, label and unit when the payload drops them.
  assert.equal(byId(parsed, "share_thanks").group, "tone");
  assert.equal(byId(parsed, "share_thanks").unit, "share");
  assert.equal(byId(parsed, "share_thanks").label, "Comments that thank or praise");
  assert.equal(byId(parsed, "who_knows"), undefined, "an unknown id with no valid group is dropped");
  assert.deepEqual(
    parsed.quarters.map((entry) => entry.quarter),
    ["2026-Q3"],
  );
  assert.deepEqual(parsed.quarters[0].values, {});
});

test("an unknown signal with a valid group is kept after the known ones of its group", () => {
  const parsed = toHarmony(harmony({ signals: [signal({ id: "new_signal", label: "New", group: "collaboration" })] }));
  const ids = parsed.signals.map((entry) => entry.id);
  assert.equal(ids.indexOf("new_signal"), ids.indexOf("median_minutes_to_merge") + 1);
});

test("a quarter with too few people states nothing, and so does one without the flag", () => {
  const parsed = toHarmony(
    harmony({
      quarters: [
        { quarter: "2024-Q4", from: "2024-11-12", to: "2025-01-01", partial: true, enough_people: false, merged_pull_requests: 9, values: { reviewers_per_pr: 1.2 }, n: {} },
        { quarter: "2025-Q1", from: "2025-01-01", to: "2025-04-01", partial: false, merged_pull_requests: 41, values: { reviewers_per_pr: 1.4 }, n: {} },
      ],
    }),
  );
  assert.deepEqual(
    parsed.quarters.map((entry) => [entry.enoughPeople, entry.values.reviewers_per_pr]),
    [
      [false, null],
      [false, null],
    ],
  );
  assert.equal(parsed.quarters[0].partial, true);
});

test("the live note shown is the newest one", () => {
  const old = harmony({}, { id: "n_old", valid_from: "2026-01-01T00:00:00Z" });
  const now = harmony({}, { id: "n_new" });
  const gone = harmony({}, { id: "n_gone", valid_from: "2027-01-01T00:00:00Z", status: "superseded" });
  assert.equal(pickHarmony([old, now, gone]).id, "n_new");
  assert.equal(pickHarmony([]), null);
});

test("values in the unit of their signal", () => {
  assert.equal(formatSignal({ id: "share_thin", unit: "share" }, 0.195), "20%");
  assert.equal(formatSignal({ id: "share_thin", unit: "" }, 0.004), "<1%");
  assert.equal(formatSignal({ id: "median_minutes_to_merge", unit: "minutes" }, 640), "10.7 h");
  assert.equal(formatSignal({ id: "reviewers_per_pr", unit: "per pull request" }, 1.9), "1.90");
  assert.equal(formatSignal({ id: "reviewers_per_pr", unit: "per pull request" }, 12.25), "12.3");
  assert.equal(formatSignal({ id: "effective_reviewers", unit: "people" }, 3), "3");
  assert.equal(formatSignal({ id: "reviewers_per_pr", unit: "" }, null), "");
  assert.equal(unitLine({ id: "share_thin", unit: "share", label: "Thinly reviewed" }), "");
  assert.equal(unitLine({ id: "median_minutes_to_merge", unit: "minutes", label: "Time from opening to merge, median" }), "");
  assert.equal(unitLine({ id: "effective_reviewers", unit: "people", label: "Effective number of reviewers" }), "people");
  assert.equal(unitLine({ id: "comments_per_100_lines", unit: "per_100_lines", label: "Inline review comments per 100 changed lines" }), "per 100 lines");
  assert.equal(unitLine({ id: "reviewers_per_pr", unit: "per pull request", label: "Reviewers per pull request" }), "", "the label names the unit already");
});

test("the column head is the quarter most signals end in", () => {
  const parsed = toHarmony(harmony());
  assert.equal(headQuarter(parsed.signals), "2026-Q3");
  assert.equal(headQuarter([{ latest: null }, { latest: { quarter: "2026-Q3", value: null, n: null } }]), "");
});

test("movement is worded neutrally, never as better or worse", () => {
  const words = Object.values(MOVEMENT_WORD).join(" ");
  assert.doesNotMatch(words, /better|worse|good|bad/i);
  assert.equal(countSentence([{ movement: "up" }, { movement: "up" }, { movement: "level" }, { movement: "not_enough_data" }]), "2 up, 1 level. 1 signal without enough data.");
  assert.equal(countSentence([{ movement: "not_enough_data" }, { movement: "not_enough_data" }]), "2 signals without enough data.");
  assert.equal(movementPhrase(toHarmony(harmony()).signals[0]), "up from a baseline of 1.60");
  assert.equal(movementPhrase({ ...signal(), movement: "level" }), "level with a baseline of 1.60");
  assert.equal(movementPhrase({ ...signal(), movement: "not_enough_data", baseline: null }), "not enough earlier quarters to compare");
  assert.equal(themeReadable({ reading: "Mixed" }), true);
  assert.equal(themeReadable({ reading: "Not enough data" }), false);
  assert.equal(themeReadable({ reading: "First reading" }), false);
  assert.equal(movementShort(signal()), "up from 1.60");
  assert.equal(movementShort({ ...signal(), movement: "level" }), "level with 1.60");
  assert.equal(movementShort({ ...signal(), movement: "up", baseline: null }), "not enough data");
  assert.equal(baseLine(signal()), "58 pull requests");
  assert.equal(baseLine(signal({ id: "share_people_reviewing", latest: { quarter: "2026-Q3", value: 0.5, n: 1 } })), "1 active person");
  assert.equal(baseLine(signal({ id: "share_warm", latest: { quarter: "2026-Q3", value: 0.31, n: 166 } })), "166 judged comments");
  // The base of a signal this module does not know could be anything, so it is not worded.
  assert.equal(baseLine(signal({ id: "new_signal" })), "");
  assert.equal(baseLine(signal({ latest: null })), "");
  assert.equal(rowTitle(signal()), "1.90 in Q3 2026, from 58 against a baseline of 1.60");
  assert.equal(rowTitle({ ...signal(), latest: null, reason: "Too few pull requests." }), "Too few pull requests.");
});

test("tone without a model is stated plainly", () => {
  const unmeasured = toHarmony(
    harmony({
      tone_model: null,
      signals: [signal(), ...["share_positive_signs", "share_warm", "share_tense", "share_thanks"].map((id) => signal({ id, group: "tone", unit: "share", latest: null, baseline: null, movement: "not_enough_data", reason: "No model judged the comments." }))],
    }),
  );
  assert.equal(toneMeasured(unmeasured), false);
  assert.match(toneLine(unmeasured), /^Tone was not measured/);
  const measured = toHarmony(harmony());
  assert.equal(toneMeasured(measured), true);
  assert.equal(toneLine(measured), "");
  const TONE_IDS = ["share_positive_signs", "share_warm", "share_tense", "share_thanks"];
  const quiet = (reasonOf) => toHarmony(harmony({ signals: [signal(), ...TONE_IDS.map((id) => signal({ id, group: "tone", unit: "share", latest: null, baseline: null, movement: "not_enough_data", reason: reasonOf(id) }))] }));
  assert.equal(toneLine(quiet(() => "Only 12 comments were judged.")), "Only 12 comments were judged.", "one shared reason is given as it is");
  assert.match(toneLine(quiet((id) => `Too little for ${id}.`)), /enough comments or signs/, "differing reasons give the general line");
});

test("a direction without a baseline is not stated", () => {
  const [row] = toHarmony(harmony({ signals: [signal({ latest: { quarter: "2026-Q3", value: 0, n: 58 }, baseline: null, movement: "up" })] })).signals;
  assert.equal(row.movement, "not_enough_data");
  assert.equal(row.latest.value, 0, "a value of zero is a value");
  assert.equal(formatSignal(row, row.latest.value), "0");
  assert.equal(formatSignal({ id: "share_thin", unit: "share" }, 0), "0%");
});

test("quarters come out in order of time, each once", () => {
  const q = (quarter, value) => ({ quarter, from: "", to: "", partial: false, enough_people: true, merged_pull_requests: 1, values: { share_thin: value }, n: {} });
  const parsed = toHarmony(harmony({ quarters: [q("2026-Q3", 0.3), q("2025-Q4", 0.1), q("2026-Q1", 0.2), q("2026-Q3", 0.9)] }));
  assert.deepEqual(parsed.quarters.map((entry) => [entry.quarter, entry.values.share_thin]), [["2025-Q4", 0.1], ["2026-Q1", 0.2], ["2026-Q3", 0.3]]);
});

// The labels and units reach the card from the note, so the built-in list and the sample must be the thinker's
// own, or the sample shows a card that real data never draws.
test("the signals are the thinker's: ids, labels, groups and units", async () => {
  const { readFile } = await import("node:fs/promises");
  const { signals } = JSON.parse(await readFile(new URL("../../internal/thinkers/team/harmony.json", import.meta.url), "utf8"));
  const thinker = signals.map((entry) => [entry.id, entry.label, entry.group, entry.unit]);
  assert.equal(thinker.length, 14);
  assert.deepEqual(KNOWN_SIGNALS.map((entry) => [entry.id, entry.label, entry.group, entry.unit]), thinker);
  const sample = JSON.parse(await readFile(new URL("../sample-results/sample/notes/team.harmony.json", import.meta.url), "utf8")).notes[0].payload;
  assert.deepEqual(sample.signals.map((entry) => [entry.id, entry.label, entry.group, entry.unit]), thinker);
});

test("the coverage sentence leaves out what the note lacks", () => {
  assert.equal(
    coverageSentence({ pullRequests: 400, withDiscussion: 312, comments: 3940, commentsJudged: 1130, botComments: 418 }),
    "400 merged pull requests, 312 with discussion; 3,940 comments by people, tone judged for 1,130 of them; 418 by bots left out.",
  );
  assert.equal(coverageSentence({ pullRequests: null, withDiscussion: null, comments: null, commentsJudged: null, botComments: null }), "");
});

// The sample export must look like what internal/thinkers/team/team_harmony.go writes, or the card is tested
// against a shape the thinker never produces.
test("the sample note follows the contract and names no person", async () => {
  const { readFile } = await import("node:fs/promises");
  const file = new URL("../sample-results/sample/notes/team.harmony.json", import.meta.url);
  const notes = JSON.parse(await readFile(file, "utf8")).notes;
  assert.equal(notes.length, 1);
  const payload = notes[0].payload;
  for (const key of ["window_from", "window_to", "rule", "caveats", "tone_model", "coverage", "signals", "quarters", "headline", "themes"]) assert.ok(key in payload, `payload has ${key}`);
  assert.deepEqual(
    payload.signals.map((entry) => entry.id),
    KNOWN_SIGNALS.map((entry) => entry.id),
  );
  for (const entry of payload.signals) {
    assert.ok(["up", "down", "level", "not_enough_data"].includes(entry.movement), entry.id);
    if (entry.latest?.value === null || entry.latest === null) assert.ok(entry.reason, `${entry.id}: a missing value has a reason`);
  }
  const text = JSON.stringify(payload);
  assert.doesNotMatch(text, /"(login|logins|author|authors|name|people_list)":|@[a-z]/i, "no person in the payload");
  const parsed = toHarmony(notes[0]);
  assert.ok(parsed.signals.some((entry) => entry.movement === "not_enough_data"), "the sample shows a signal without enough data");
  assert.ok(parsed.quarters.some((entry) => !entry.enoughPeople), "the sample shows a quarter with too few people");
  assert.equal(toneMeasured(parsed), true);
});

const THEMES = [
  { id: "spread", label: "Review spread", reading: "Broadening", flag: "good", sentence: "Reviewers per pull request rose from 1.60 to 1.90.", question: "", signals: ["reviewers_per_pr", "share_people_reviewing", "effective_reviewers"] },
  { id: "depth", label: "Review depth", reading: "Getting shallower", flag: "look", sentence: "The share merged without an approval rose from 12% to 17%.", question: "Is review getting lighter than the team would choose?", signals: ["comments_per_100_lines", "threads_per_pr", "share_thin", "share_without_approval", "share_self_merged", "share_changes_requested"] },
  { id: "flow", label: "Flow", reading: "Faster", flag: "none", sentence: "The median time to merge fell from 19.0 h to 10.7 h, together with shallower reviews.", question: "", signals: ["median_minutes_to_merge"] },
  { id: "tone", label: "Tone", reading: "Warmer", flag: "good", sentence: "The share of comments read as warm rose from 24% to 31%.", question: "", signals: ["share_warm", "share_tense", "share_thanks", "share_positive_signs"] },
];

test("themes and the headline are read in the thinker's order", () => {
  const parsed = toHarmony(harmony({ headline: "Two things going well, one to look at.", themes: [THEMES[3], THEMES[0], THEMES[2], THEMES[1]] }));
  assert.equal(parsed.headline, "Two things going well, one to look at.");
  assert.deepEqual(parsed.themes.map((entry) => entry.id), ["spread", "depth", "flow", "tone"]);
  assert.deepEqual(parsed.themes[1], THEMES[1]);
  assert.deepEqual(
    themeSignals(parsed, parsed.themes[0]).map((entry) => [entry.id, entry.movement]),
    [
      ["reviewers_per_pr", "up"],
      ["share_people_reviewing", "not_enough_data"],
      ["effective_reviewers", "not_enough_data"],
    ],
    "a theme shows its signals in its order, the absent ones without data",
  );
});

test("a note without themes still maps, with no theme layer", () => {
  const parsed = toHarmony(harmony());
  assert.equal(parsed.headline, "");
  assert.deepEqual(parsed.themes, []);
  assert.equal(parsed.signals.length, KNOWN_SIGNALS.length, "the signals are all there for the old page");
  assert.deepEqual(toHarmony(harmony({ themes: "nope", headline: 3 })).themes, []);
});

test("malformed themes degrade without throwing", () => {
  const parsed = toHarmony(
    harmony({
      themes: [
        { ...THEMES[0], flag: "great" },
        { ...THEMES[1], reading: "" },
        { id: "flow", reading: "Faster", flag: "none", question: "Why so fast?" },
        { ...THEMES[3], id: "gossip" },
        { ...THEMES[0], reading: "Narrowing" },
        null,
        "a string",
      ],
    }),
  );
  assert.deepEqual(parsed.themes.map((entry) => [entry.id, entry.reading, entry.flag]), [
    ["spread", "Broadening", "none"],
    ["flow", "Faster", "none"],
  ]);
  const flow = parsed.themes[1];
  assert.equal(flow.label, "Flow", "a known id keeps its label");
  assert.deepEqual(flow.signals, ["median_minutes_to_merge"], "and its signals");
  assert.equal(flow.question, "", "only a theme to look at asks a question");
  assert.equal(flow.sentence, "");
});

test("only themes judge, signals stay neutral", () => {
  assert.doesNotMatch(Object.values(MOVEMENT_WORD).join(" "), /better|worse|good|bad|look|well/i);
  assert.deepEqual(Object.keys(FLAG_WORD).sort(), ["good", "look"]);
  assert.match(JUDGEMENT_LINE, /themes/);
  assert.match(JUDGEMENT_LINE, /up, down or level/);
  assert.doesNotMatch(JUDGEMENT_LINE + Object.values(FLAG_WORD).join(" "), /mood/i);
});

test("Checky reads the headline and the flagged themes first", () => {
  const parsed = toHarmony(harmony({ headline: "Two things going well, one to look at.", themes: THEMES }));
  const text = joinClauses(themeSummary(parsed));
  assert.equal(text, "Two things going well, one to look at; to look at: review depth getting shallower; going well: review spread broadening, tone warmer; flow faster");
  assert.doesNotMatch(text, /\. /);
});

test("signals named by no theme are collected for the last section", () => {
  const parsed = toHarmony(harmony({ themes: THEMES.slice(0, 2) }));
  assert.deepEqual(
    unthemedSignals(parsed).map((entry) => entry.id),
    ["median_minutes_to_merge", "share_positive_signs", "share_warm", "share_tense", "share_thanks"],
  );
  assert.deepEqual(unthemedSignals(toHarmony(harmony({ themes: THEMES }))), []);
});

// The theme labels and signal lists reach the page from the note, so the built-in list and the sample must be the
// thinker's own.
test("the themes are the thinker's: ids, labels and signals, in the dashboard and in the sample", async () => {
  const { readFile } = await import("node:fs/promises");
  const { themes } = JSON.parse(await readFile(new URL("../../internal/thinkers/team/harmony.json", import.meta.url), "utf8"));
  const thinker = themes.map((entry) => [entry.id, entry.label, entry.signals]);
  assert.equal(thinker.length, 4);
  assert.deepEqual(KNOWN_THEMES.map((entry) => [entry.id, entry.label, [...entry.signals]]), thinker);
  const sample = JSON.parse(await readFile(new URL("../sample-results/sample/notes/team.harmony.json", import.meta.url), "utf8")).notes[0].payload;
  assert.deepEqual(sample.themes.map((entry) => [entry.id, entry.label, entry.signals]), thinker);
  const parsed = toHarmony({ id: "n", kind: "team.harmony", frame: "repo", thinker: "team.harmony", status: "active", valid_from: "", payload: sample });
  assert.deepEqual(new Set(parsed.themes.map((entry) => entry.flag)), new Set(["look", "good", "none"]), "the sample shows each flag");
  assert.ok(parsed.headline.length > 0);
  for (const entry of parsed.themes) assert.equal(entry.question !== "", entry.flag === "look", entry.id);
  assert.doesNotMatch(JSON.stringify(sample.themes) + sample.headline, /mood|@[a-z]/i);
});

// The port that writes the sample's themes must answer the shared cases exactly as the thinker does; the Go test
// TestTheSharedCases (internal/thinkers/team) runs the same file against the thinker.
const port = await import("./harmonyThemes.mjs");
const shared = JSON.parse(await (await import("node:fs/promises")).readFile(new URL("../../internal/thinkers/team/testdata/harmony_themes_cases.json", import.meta.url), "utf8"));
const ID_ORDER = KNOWN_SIGNALS.map((entry) => entry.id);
const caseSignals = (given) =>
  ID_ORDER.map((id) => {
    const [movement, baseline, value, reason] = given[id] ?? ["not_enough_data", null, null, ""];
    return { id, movement, baseline, latest: { value }, reason };
  });

for (const entry of shared.cases) {
  test(`shared case: ${entry.name}`, () => {
    const themes = port.readThemes(caseSignals(entry.signals));
    assert.deepEqual(
      themes.map(({ id, reading, flag, sentence, question }) => ({ id, reading, flag, sentence, question })),
      entry.expect.themes,
    );
    assert.equal(port.headline(themes), entry.expect.headline);
  });
}

test("shared movements, with the band edge inside and an absolute band on a zero baseline", () => {
  for (const entry of shared.movement) assert.equal(port.movement(entry.latest, entry.baseline, entry.band), entry.expect, JSON.stringify(entry));
});

test("the port's themes are the thinker's, and the sample's themes are the port's on the sample's signals", async () => {
  assert.deepEqual(
    port.THEMES.map(([id, label, signals]) => [id, label, signals]),
    KNOWN_THEMES.map((entry) => [entry.id, entry.label, [...entry.signals]]),
  );
  const { readFile } = await import("node:fs/promises");
  const sample = JSON.parse(await readFile(new URL("../sample-results/sample/notes/team.harmony.json", import.meta.url), "utf8")).notes[0].payload;
  assert.deepEqual(sample.themes, port.readThemes(sample.signals), "run pnpm sample after a change to the rules");
  assert.equal(sample.headline, port.headline(sample.themes));
});

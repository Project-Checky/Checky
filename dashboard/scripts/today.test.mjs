// The data behind the briefing of the day (src/lib/today.ts).
// Run: node --conditions=react-server --test scripts/today.test.mjs

import assert from "node:assert/strict";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { registerHooks } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

// The app uses extensionless imports, which Node's TypeScript loader needs resolved.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.includes("/src/lib/") && specifier.startsWith("./") && !path.extname(specifier)) {
      return next(new URL(specifier + ".ts", context.parentURL).href, context);
    }
    return next(specifier, context);
  },
});

const { besideTiles, comparisonLabel, comparisonPhrase, comparisonTitle, cutToModule, dayLabel, fullDay, getToday, longDay, measureSeries, monthLabel, shortDay, unitFor, withAllStructure } = await import(
  "../src/lib/today.ts"
);

const snapshot = (label, date, flags = {}) => ({ label, commit: `commit-${label}`, date, frame: `snap:${label}`, ...flags });
const T0 = snapshot("t0", "2025-02-28T13:58:56Z");
const OLD = snapshot("pre", "2026-06-28T10:00:00Z");
const D30 = snapshot("d30", "2026-10-27T18:00:00Z", { relative: true });
const DAY = snapshot("2026-11-25", "2026-11-25T18:00:00Z", { key: false, relative: true });
const PREV = snapshot("prev", "2026-11-26T17:00:00Z", { relative: true });
const HEAD = snapshot("head", "2026-11-27T13:07:00Z");
const pair = (from, to = HEAD) => ({ label: `${from.label}..${to.label}`, from: from.commit, to: to.commit, frame: `pair:${from.label}..${to.label}` });

const facts = (from, to = HEAD, fields = {}) => ({
  id: `facts-${from.label}-${to.label}`,
  kind: "news.facts",
  frame: pair(from, to).frame,
  payload: { compare: from.label, window: { from_label: from.label, to_label: to.label, from_date: from.date, to_date: to.date } },
  ...fields,
});
const briefing = (from, role, fields = {}) => ({
  id: `briefing-${from.label}-${role}`,
  kind: "briefing.today",
  frame: pair(from).frame,
  payload: { role, compare: from.label, facts: `facts-${from.label}-head`, mood: "attentive", headline: `For ${role} against ${from.label}`, tiles: [], usual: [] },
  ...fields,
});

/** Writes an export with the given notes into a temporary results folder and points the app at it. */
async function fixture(t, repo, notes) {
  const dir = await mkdtemp(path.join(tmpdir(), "checky-today-"));
  const previous = process.env.CHECKY_RESULTS_DIR;
  process.env.CHECKY_RESULTS_DIR = dir;
  t.after(async () => {
    if (previous === undefined) delete process.env.CHECKY_RESULTS_DIR;
    else process.env.CHECKY_RESULTS_DIR = previous;
    await rm(dir, { recursive: true, force: true });
  });
  const manifest = {
    snapshots: [T0, OLD, D30, DAY, PREV, HEAD],
    // The first pair stays first, as in the repo files. One pair does not end at the newest snapshot.
    pairs: [pair(T0), pair(T0, OLD), pair(D30), pair(PREV)],
  };
  const root = path.join(dir, repo);
  await mkdir(path.join(root, "notes"), { recursive: true });
  await writeFile(path.join(root, "manifest.json"), JSON.stringify(manifest));
  const kinds = new Set(notes.map((note) => note.kind));
  for (const kind of kinds) {
    const items = notes.filter((note) => note.kind === kind).map((note) => ({ status: "active", current: true, level: 3, ...note }));
    await writeFile(path.join(root, "notes", `${kind}.json`), JSON.stringify({ kind, notes: items }));
  }
}

test("the comparisons are the facts of pairs that end at the newest snapshot: prev, d30, then the newest of the rest", async (t) => {
  await fixture(t, "order", [facts(T0), facts(T0, OLD), facts(OLD), facts(D30), facts(PREV)]);
  const today = await getToday("order", "cto");
  // The facts of pre..head have no pair in the manifest, and the facts of t0..pre end at an older snapshot.
  assert.deepEqual(today.comparisons.map((entry) => entry.compare), ["prev", "d30", "t0"]);
  assert.equal(today.facts.compare, "prev", "the first comparison is the default");
  assert.equal(today.briefing, null);
});

test("the search param chooses the comparison, and an unknown one falls back to the first", async (t) => {
  await fixture(t, "choice", [facts(T0), facts(D30), facts(PREV)]);
  assert.equal((await getToday("choice", "cto", "d30")).facts.compare, "d30");
  assert.equal((await getToday("choice", "cto", "t0")).facts.compare, "t0");
  assert.equal((await getToday("choice", "cto", "last-week")).facts.compare, "prev");
});

test("the briefing must match the role, the comparison, the frame and the facts note", async (t) => {
  await fixture(t, "match", [
    facts(D30),
    facts(PREV),
    briefing(PREV, "cto"),
    briefing(PREV, "engineer"),
    // written from facts that a later run replaced
    briefing(D30, "cto", { payload: { ...briefing(D30, "cto").payload, facts: "facts-of-an-earlier-run" } }),
    // refused after it was written
    briefing(D30, "engineer", { status: "rejected" }),
  ]);
  assert.equal((await getToday("match", "cto")).briefing.headline, "For cto against prev");
  assert.equal((await getToday("match", "engineer")).briefing.headline, "For engineer against prev");
  assert.equal((await getToday("match", "cto", "d30")).briefing, null);
  assert.equal((await getToday("match", "engineer", "d30")).briefing, null);
});

test("without the search param the first comparison with a briefing for the role is shown", async (t) => {
  await fixture(t, "default", [facts(T0), facts(D30), facts(PREV), briefing(D30, "cto"), briefing(T0, "cto"), briefing(PREV, "engineer")]);
  const cto = await getToday("default", "cto");
  // No briefing was written for the CTO against prev, so the page starts at the next comparison that has one.
  assert.deepEqual([cto.facts.compare, cto.byDefault, cto.written], ["d30", "d30", ["d30", "t0"]]);
  assert.equal(cto.briefing.headline, "For cto against d30");
  assert.equal((await getToday("default", "cto", "last-week")).facts.compare, "d30", "an unknown one falls back to the same comparison");
  // The reader can still choose the comparison without a briefing. The page then shows the earlier briefing with the switch.
  const prev = await getToday("default", "cto", "prev");
  assert.deepEqual([prev.facts.compare, prev.briefing, prev.byDefault], ["prev", null, "d30"]);
  const engineer = await getToday("default", "engineer");
  assert.deepEqual([engineer.facts.compare, engineer.byDefault, engineer.written], ["prev", "prev", ["prev"]]);
  // Without any briefing the first comparison stays the default.
  await fixture(t, "default-none", [facts(D30), facts(PREV)]);
  const none = await getToday("default-none", "cto");
  assert.deepEqual([none.facts.compare, none.byDefault, none.written], ["prev", "prev", []]);
});

test("without facts there is no briefing of the day", async (t) => {
  await fixture(t, "empty", [briefing(PREV, "cto")]);
  assert.equal(await getToday("empty", "cto"), null);
  assert.equal(await getToday("no-such-repo", "cto"), null);
});

test("payload fields are read with their fallbacks", async (t) => {
  const payload = {
    ...facts(PREV).payload,
    figures: [
      { id: "ai_marker_prs", label: "Marked", value: 3, of: 10, usual: { value: 20, of: 301, basis: "the 30 days before" }, state: "watch", series: [{ date: "2026-11-27", value: 3 }, { date: "x" }] },
      { id: "unapproved_merges", label: "Unapproved", value: null, hint: "Reviews are not fetched" },
    ],
    candidates: [{ type: "decision", tier: 4, roles: ["cto"], title: "1 draft", entries: [{ ref: "adr:d1", note: "n1", title: "Split core" }, { ref: "adr:d2", note: null }] }],
    lines: { "repo.files": [{ date: "2026-11-26", label: "prev", value: 6598 }, { date: "2026-11-27", label: "head" }] },
    coverage: { compared: ["16 merged changes"], not_covered: ["production"] },
    known: ["65 of 67 modules sit in a dependency cycle"],
  };
  const tiles = [{ candidates: ["decision"], title: "A draft", rows: [{ text: "One row", note: "n1", tag: "better" }, { text: "No tag" }], why: "Open", measured: true }];
  await fixture(t, "fields", [facts(PREV, HEAD, { payload }), briefing(PREV, "cto", { payload: { ...briefing(PREV, "cto").payload, mood: "furious", tiles } })]);
  const today = await getToday("fields", "cto");

  const [marked, unapproved] = today.facts.figures;
  assert.deepEqual([marked.value, marked.of, marked.state, marked.usual.of], [3, 10, "watch", 301]);
  assert.deepEqual(marked.series, [{ date: "2026-11-27", value: 3 }], "a point without a value is left out");
  assert.deepEqual([unapproved.value, unapproved.usual, unapproved.state, unapproved.hint], [null, null, "none", "Reviews are not fetched"]);
  assert.deepEqual(today.facts.candidates[0].entries.map((entry) => entry.note), ["n1", null]);
  assert.deepEqual(today.facts.lines["repo.files"].map((point) => point.value), [6598]);
  assert.deepEqual([today.facts.compared, today.facts.notCovered], [["16 merged changes"], ["production"]]);
  // Facts written before the fields from_day and to_day existed get the same words from the dates.
  assert.deepEqual([today.facts.window.fromDay, today.facts.window.toDay], ["Thursday 26 Nov 2026", "Friday 27 Nov 2026"]);
  const written = { ...payload, window: { ...payload.window, from_day: "Wednesday 25 Nov 2026", to_day: "Saturday 28 Nov 2026" } };
  await fixture(t, "fields-days", [facts(PREV, HEAD, { payload: written })]);
  const days = (await getToday("fields-days", "cto")).facts.window;
  assert.deepEqual([days.fromDay, days.toDay], ["Wednesday 25 Nov 2026", "Saturday 28 Nov 2026"], "the days of the facts win");

  assert.equal(today.briefing.mood, "calm", "an unknown mood is not shown");
  const [tile] = today.briefing.tiles;
  assert.deepEqual([tile.type, tile.measured], ["decision", true], "the type is the first candidate type");
  assert.deepEqual(tile.rows.map((row) => [row.note, row.tag]), [["n1", "better"], [null, "same"]]);
});

test("a comparison is named by its distance in time, never by the label of its snapshot", () => {
  const entry = (from) => ({ compare: from.label, window: { fromDay: longDay(from.date), fromDate: from.date } });
  assert.equal(comparisonLabel(entry(PREV)), "Since Thursday");
  assert.equal(comparisonLabel(entry(D30)), "30 days");
  assert.equal(comparisonLabel(entry(T0)), "Feb 2025");
  assert.equal(comparisonLabel(entry(OLD)), "Sunday 28 Jun 2026");
  assert.equal(comparisonPhrase(entry(PREV)), "since Thursday");
  assert.equal(comparisonPhrase(entry(D30)), "the last 30 days");
  assert.equal(comparisonPhrase(entry(T0)), "since Feb 2025");
  assert.equal(comparisonPhrase(entry(OLD)), "since Sunday 28 Jun 2026");
  assert.equal(comparisonTitle(entry(PREV)), "Compared with the commit of Thursday 26 Nov 2026");
  for (const from of [PREV, D30, T0, OLD]) {
    const words = [comparisonLabel(entry(from)), comparisonPhrase(entry(from)), comparisonTitle(entry(from))].join(" ");
    assert.doesNotMatch(words, /\b(prev|d30|t0|pre|head)\b/, from.label);
  }
  assert.equal(dayLabel(HEAD.date), "Friday 27 Nov");
});

test("a day is written as the facts write it, with the months of internal/isotime", () => {
  assert.equal(fullDay("2026-11-26T22:08:05Z"), "26 Nov 2026");
  assert.equal(longDay("2026-11-26T22:08:05Z"), "Thursday 26 Nov 2026");
  assert.equal(shortDay("2026-11-13T20:38:42Z"), "13 Nov");
  // Intl writes "Sept" for en-GB. The facts write "Sep".
  assert.deepEqual([fullDay("2025-09-03"), monthLabel("2025-09-30T18:00:00Z"), dayLabel("2025-09-01T00:00:00Z")], ["3 Sep 2025", "Sep 2025", "Monday 1 Sep"]);
  assert.deepEqual([fullDay(""), shortDay("not a date"), monthLabel("")], ["", "", ""]);
});

test("each measure of the trend has one point per snapshot, oldest first", async (t) => {
  const metric = (at, name, value, scope = "repo") => ({ id: `${at.label}-${name}-${scope}`, kind: "metric.value", frame: at.frame, payload: { metric: name, scope, value } });
  await fixture(t, "trend", [
    metric(HEAD, "repo.module_edges", 789),
    metric(T0, "repo.module_edges", 349),
    metric(DAY, "repo.module_edges", 790),
    metric(HEAD, "repo.files", 6658),
    metric(HEAD, "repo.file_cycle_count", 85),
    metric(HEAD, "repo.loc", 1),
    metric(HEAD, "repo.modules", 9, "module"),
    { ...metric(HEAD, "repo.modules", 67), frame: "snap:not-in-the-manifest" },
  ]);
  const series = await measureSeries("trend");
  assert.deepEqual(Object.keys(series), ["dependencies", "file-cycles", "modules", "files"]);
  assert.deepEqual(series.dependencies.map((point) => [point.label, point.value, point.key, point.relative]), [
    ["t0", 349, true, false],
    ["2026-11-25", 790, false, true],
    ["head", 789, true, false],
  ]);
  assert.deepEqual(series.files.map((point) => point.value), [6658]);
  assert.deepEqual(series.modules, [], "module values and unknown snapshots are left out");
});

test("the sample export shows three comparisons, a briefing for both roles, and one comparison without", async (t) => {
  const previous = process.env.CHECKY_RESULTS_DIR;
  process.env.CHECKY_RESULTS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../sample-results");
  t.after(() => {
    if (previous === undefined) delete process.env.CHECKY_RESULTS_DIR;
    else process.env.CHECKY_RESULTS_DIR = previous;
  });
  for (const role of ["cto", "engineer"]) {
    const today = await getToday("sample", role);
    assert.deepEqual(today.comparisons.map((entry) => entry.compare), ["prev", "d30", "t0"]);
    assert.deepEqual(today.comparisons.map(comparisonLabel), ["Since Thursday", "30 days", "Mar 2025"]);
    assert.equal(today.briefing.tiles.length, 3);
    // Every tile leads with a candidate this role has in the facts. The rest of the types of the role are
    // split as the thinker briefing.today splits them: "usual" when all their candidates are, else "left_out".
    const candidates = today.facts.candidates.filter((candidate) => candidate.roles.includes(role));
    const mine = new Set(candidates.map((candidate) => candidate.type));
    const inTiles = today.briefing.tiles.flatMap((tile) => tile.candidates);
    for (const type of inTiles) assert.ok(mine.has(type), `${role}: ${type}`);
    const left = [...mine].filter((type) => !inTiles.includes(type));
    const unusual = new Set(candidates.filter((candidate) => candidate.unusual).map((candidate) => candidate.type));
    const { usual, left_out: leftOut } = today.briefing.note.payload;
    assert.deepEqual([usual, leftOut], [left.filter((type) => !unusual.has(type)), left.filter((type) => unusual.has(type))], role);
    // The facts name the days. No sentence uses the label of a snapshot.
    assert.match(today.facts.window.fromDay, /^[A-Z][a-z]+day \d{1,2} [A-Z][a-z]{2} \d{4}$/);
    const sentences = [
      ...candidates.flatMap((candidate) => [candidate.title, ...candidate.facts]),
      ...today.facts.known,
      today.briefing.headline,
      today.briefing.detail,
      ...today.briefing.tiles.flatMap((tile) => [tile.title, tile.why, ...tile.rows.map((item) => item.text)]),
    ];
    for (const sentence of sentences) assert.doesNotMatch(sentence, /\b(prev|d30|t0|head)\b/, sentence);
    assert.ok((await getToday("sample", role, "d30")).briefing, `${role}: 30 days`);
    assert.equal((await getToday("sample", role, "t0")).briefing, null, `${role}: the long comparison has no briefing`);
  }
  // The first tile of a comparison with a new rule break is the rule break.
  assert.equal((await getToday("sample", "cto", "d30")).briefing.tiles[0].type, "rule-break");
  assert.equal((await getToday("sample", "engineer", "d30")).briefing.tiles[0].measured, true);
});

test("a module cuts the entries, hides a tile without an entry left, and drops the rows about other modules", () => {
  const entry = (ref, note, ...modules) => ({ ref, note, modules });
  const candidates = [
    { type: "structure", entries: [entry("module:exam", "n-exam", "exam", "lecture"), entry("module:admin", "n-admin", "admin", "exam")] },
    { type: "large-change", entries: [entry("pr:409", "n-409", "core", "admin")] },
    { type: "hotspot-change", entries: [entry("pr:409", "n-409", "core", "admin"), entry("pr:412", "n-412", "exam", "lecture")] },
    { type: "bug-reports", entries: [entry("issue:418", "n-418")] },
  ];
  const row = (text, note = null) => ({ text, note, tag: "same" });
  const tiles = [
    { type: "structure", candidates: ["structure"], rows: [row("exam uses lecture", "n-exam"), row("admin uses exam", "n-admin"), row("One cycle is new")] },
    { type: "large-change", candidates: ["large-change", "hotspot-change"], rows: [row("#409 is large", "n-409"), row("#412 too", "n-412"), row("A note outside the entries", "n-other")] },
    { type: "bug-reports", candidates: ["bug-reports"], rows: [row("One report", "n-418")] },
  ];

  const lecture = cutToModule(candidates, tiles, "lecture");
  assert.deepEqual(lecture.candidates.map((candidate) => [candidate.type, candidate.entries.map((item) => item.ref)]), [
    ["structure", ["module:exam"]],
    ["hotspot-change", ["pr:412"]],
  ]);
  // The second tile stays through its second candidate. A row without a note of an entry stays as written.
  assert.deepEqual(lecture.tiles.map((tile) => [tile.type, tile.rows.map((item) => item.text)]), [
    ["structure", ["exam uses lecture", "One cycle is new"]],
    ["large-change", ["#412 too", "A note outside the entries"]],
  ]);

  const admin = cutToModule(candidates, tiles, "admin");
  // #409 is an entry of two candidates. Its row stays, because one of them is still there.
  assert.deepEqual(admin.tiles.map((tile) => tile.rows.map((item) => item.text)), [
    ["admin uses exam", "One cycle is new"],
    ["#409 is large", "A note outside the entries"],
  ]);
  assert.deepEqual(cutToModule(candidates, tiles, "no-such-module"), { candidates: [], tiles: [] });
  assert.equal(candidates[0].entries.length, 2, "the facts are not changed");
});

test("a candidate measured as unusual never stands under the usual ones, and a second candidate of a tile type is listed", () => {
  const candidate = (type, unusual, title = type) => ({ type, unusual, title });
  const candidates = [
    candidate("structure", true, "17 new dependencies"),
    candidate("large-change", true),
    candidate("bug-reports", true),
    candidate("ai-marker", false),
    candidate("rule-break", true, "200 rule breaks are gone"),
    candidate("structure", false, "4 dependencies are gone"),
    candidate("decision", false),
  ];
  const tiles = [{ type: "structure", candidates: ["structure"] }, { type: "large-change", candidates: ["large-change", "hotspot-change"] }];
  // The facts decide. The lists "usual" and "left_out" of the briefing are not read.
  const beside = besideTiles(candidates, tiles);
  assert.deepEqual(beside.news.map((entry) => entry.title), ["bug-reports", "200 rule breaks are gone"]);
  assert.deepEqual(beside.usual.map((entry) => entry.title), ["ai-marker", "4 dependencies are gone", "decision"]);
  // Without tiles every candidate stands in the strip, each in its part.
  const all = besideTiles(candidates, []);
  assert.deepEqual([all.news.length, all.usual.length], [4, 3]);
});

test("the unit of a count of one is singular", () => {
  assert.deepEqual(["issues", "rule breaks", "changes", "drafts", "pull requests", "findings", "endpoints"].map((unit) => unitFor(unit, 1)), [
    "issue", "rule break", "change", "draft", "pull request", "finding", "endpoint",
  ]);
  assert.equal(unitFor("issues", 2), "issues");
  assert.equal(unitFor("issues", 0), "issues");
  assert.equal(unitFor("rule break", 1), "rule break", "a unit that is singular already stays");
  assert.equal(unitFor("files in the largest change", 1), "files in the largest change", "an unknown unit stays as written");
});

test("the cut to a module reads every change of the module graph, not only the entries the facts keep", () => {
  const frame = "pair:d30..head";
  const item = (id, type, src, dst, magnitude, other = frame) => ({
    id,
    kind: "drift.item",
    frame: other,
    summary: `Between d30 and head ${src} ${type === "new_usage" ? "started to use" : "no longer uses"} ${dst}.`,
    payload: { type, title: `${type}: ${src} ${dst}`, magnitude, measures: { src, dst }, modules: [src, dst] },
  });
  const drift = [
    item("n-ui", "new_usage", "client", "ui", 0.9),
    item("n-atlas", "new_usage", "core", "atlas", 0.3),
    item("n-text", "new_usage", "core", "text", 0.1),
    item("n-deimos", "new_usage", "core", "deimos", 0.2),
    item("n-gone", "edge_removed", "core", "quiz", 0.5),
    item("n-weight", "edge_weight", "core", "exam", 0.8),
    item("n-other-pair", "new_usage", "core", "exam", 0.7, "pair:t0..head"),
  ];
  const entry = (note, ...modules) => ({ ref: `module:${modules[0]}`, note, title: note, modules, detail: "" });
  const candidates = [
    // The facts kept the two largest of four new dependencies.
    { type: "structure", direction: "worse", entries: [entry("n-ui", "client", "ui"), entry("n-atlas", "core", "atlas")], more: 2 },
    { type: "structure", direction: "better", entries: [entry("n-gone", "core", "quiz")], more: 0 },
    { type: "findings", direction: "neutral", entries: [entry("n-finding", "core")], more: 9 },
  ];

  const all = withAllStructure(candidates, drift, frame);
  assert.deepEqual(all[0].entries.map((row) => row.note), ["n-ui", "n-atlas", "n-deimos", "n-text"], "the missing ones follow, largest first");
  assert.equal(all[0].more, 0);
  assert.deepEqual([all[0].entries[3].ref, all[0].entries[3].modules, all[0].entries[3].detail], ["module:core", ["core", "text"], "core started to use text."]);
  assert.equal(all[1], candidates[1], "a candidate with every entry in the facts stays as it is");
  assert.equal(all[2], candidates[2], "only the structure candidates have drift items behind them");

  const tiles = [{ type: "structure", candidates: ["structure"], rows: [{ text: "client uses ui", note: "n-ui", tag: "watch" }, { text: "core uses text", note: "n-text", tag: "watch" }] }];
  const core = cutToModule(all, tiles, "core");
  assert.deepEqual(core.candidates[0].entries.map((row) => row.note), ["n-atlas", "n-deimos", "n-text"]);
  assert.deepEqual(core.tiles[0].rows.map((row) => row.text), ["core uses text"]);
  // Without the drift items the module text would have no change at all, and its tile would be hidden.
  assert.deepEqual(cutToModule(candidates, tiles, "text").tiles, []);
  assert.deepEqual(cutToModule(all, tiles, "text").candidates.map((row) => row.entries.map((item) => item.note)), [["n-text"]]);

  // The export keeps the 100 largest drift items of a type. What it does not hold stays counted.
  const cut = withAllStructure([{ ...candidates[0], more: 5 }], drift, frame);
  assert.deepEqual([cut[0].entries.length, cut[0].more], [4, 3]);
});

test("the sample facts agree with their file chart: the large change touched every ranked hotspot file", async (t) => {
  const previous = process.env.CHECKY_RESULTS_DIR;
  process.env.CHECKY_RESULTS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../sample-results");
  t.after(() => {
    if (previous === undefined) delete process.env.CHECKY_RESULTS_DIR;
    else process.env.CHECKY_RESULTS_DIR = previous;
  });
  const today = await getToday("sample", "engineer");
  const hotspots = today.facts.note.payload.files.filter((file) => file.hotspot !== null);
  const large = today.facts.candidates.find((candidate) => candidate.type === "large-change");
  assert.ok(large.facts.includes(`It touched ${hotspots.length} of the ${hotspots.length} hotspot files.`));
  assert.deepEqual(hotspots.filter((file) => !file.touched).map((file) => file.path), []);
});

test("the sample export has news for one module and none for another", async (t) => {
  const previous = process.env.CHECKY_RESULTS_DIR;
  process.env.CHECKY_RESULTS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../sample-results");
  t.after(() => {
    if (previous === undefined) delete process.env.CHECKY_RESULTS_DIR;
    else process.env.CHECKY_RESULTS_DIR = previous;
  });
  const today = await getToday("sample", "engineer");
  const mine = today.facts.candidates.filter((candidate) => candidate.roles.includes("engineer"));
  assert.deepEqual(cutToModule(mine, today.briefing.tiles, "exam").tiles.map((tile) => tile.type), ["structure", "large-change", "findings"]);
  const admin = cutToModule(mine, today.briefing.tiles, "admin");
  assert.deepEqual(admin.tiles.map((tile) => tile.type), ["large-change"]);
  assert.deepEqual(admin.tiles[0].rows.map((row) => row.note), ["n_b8fa1031723155c8", null], "the row about #412 is gone");
  assert.deepEqual(cutToModule(mine, today.briefing.tiles, "account").tiles, []);
});

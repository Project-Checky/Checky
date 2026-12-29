// Tests of the pure helpers of the companion (src/lib/checkyLines.ts, checkyGuide.ts, checkyBoxes.ts). Run: pnpm test:checky
import assert from "node:assert/strict";
import { test } from "node:test";

const { LINES, greetingMoment, pickLine, pickOf } = await import("../src/lib/checkyLines.ts");
const { PAGE_LINES, TOUR_ORDER, edgeScroll, matchView, nearestSnap, scrollToShow, tourLine, tourStops, viewOf } = await import("../src/lib/checkyGuide.ts");
const { boxContext, boxLine, matchTitle, readingOrder } = await import("../src/lib/checkyBoxes.ts");
const { NAV, navFor } = await import("../src/lib/nav.ts");
const { MASCOT_MOODS, restingMood } = await import("../src/lib/mascot.ts");

// Every value a random source can give that changes the choice, the borders included.
const RANDOMS = [0, 0.01, 0.2, 0.25, 0.34, 0.5, 0.66, 0.75, 0.99, 0.999999];

/** Every line pickLine can give for a moment. */
const reachable = (moment, last, facts) => new Set(RANDOMS.map((value) => pickLine(moment, last, facts, () => value)));

test("pickLine never repeats the last line when there is another one", () => {
  for (const [moment, lines] of Object.entries(LINES)) {
    // the facts that keep every line of the moment in play
    const facts = { repo: "Artemis", repos: 3, stops: 4, left: 1 };
    assert.ok(lines.length > 1, `${moment} has more than one line`);
    for (const line of lines) {
      const last = line.replaceAll("{repo}", "Artemis");
      const next = reachable(moment, last, facts);
      assert.ok(!next.has(last), `${moment}: "${last}" came twice in a row`);
      assert.equal(next.size, lines.length - 1, `${moment}: every other line can follow "${last}"`);
    }
    assert.equal(reachable(moment, null, facts).size, lines.length, `${moment}: every line can come first`);
  }
});

test("a moment with one line left says it again", () => {
  assert.equal(pickLine("tourStart", "Let me show you around.", { stops: 3 }), "Let me show you around.");
  assert.equal(pickOf(["Only."], "Only."), "Only.");
  assert.equal(pickOf([], "Only."), "");
  // a random source that returns 1 must not read past the end
  assert.equal(pickOf(["a", "b"], null, () => 1), "b");
});

test("lines that name a count are left out for other counts", () => {
  const all = (moment) => new Set(LINES[moment]);
  assert.deepEqual(reachable("start", null, { repos: 3 }), all("start"));
  for (const repos of [undefined, 0, 1, 2, 4]) {
    assert.deepEqual(reachable("start", null, { repos }), new Set(["Where to?"]), `start page with ${repos} repositories`);
  }
  assert.deepEqual(reachable("tourStart", null, { stops: 4 }), all("tourStart"));
  for (const stops of [undefined, 1, 2, 3, 5]) {
    assert.deepEqual(reachable("tourStart", null, { stops }), new Set(["Let me show you around."]), `tour with ${stops} stops`);
  }
  assert.deepEqual(reachable("tourNext", null, { left: 1 }), all("tourNext"));
  for (const left of [undefined, 0, 2, 3]) {
    assert.deepEqual(reachable("tourNext", null, { left }), new Set(["Next stop."]), `tour with ${left} stops left`);
  }
});

test("pickLine fills {repo}, and leaves the line out without a name", () => {
  assert.equal(pickLine("open", null, { repo: "Artemis" }, () => 0), "Ask me about Artemis.");
  const named = reachable("open", null, { repo: "Sample B" });
  assert.ok(named.has("Ask me about Sample B."));
  for (const facts of [{}, { repo: "" }]) {
    const lines = reachable("open", null, facts);
    assert.equal(lines.size, LINES.open.length - 1);
    for (const line of lines) assert.ok(!line.includes("{repo}") && !line.startsWith("Ask me about"), line);
  }
  for (const moment of Object.keys(LINES)) {
    for (const line of reachable(moment, null, { repo: "Artemis", repos: 3, stops: 4 })) assert.ok(!line.includes("{"), `${moment}: ${line}`);
  }
});

test("no line holds an em dash", () => {
  for (const line of [...Object.values(LINES).flat(), ...Object.values(PAGE_LINES)]) assert.ok(!line.includes("—"), line);
});

test("greetingMoment changes at 5, 11 and 21 o'clock", () => {
  const expected = { 0: "greetLate", 4: "greetLate", 5: "greetMorning", 10: "greetMorning", 11: "greetDay", 20: "greetDay", 21: "greetLate", 23: "greetLate" };
  for (const [hour, moment] of Object.entries(expected)) assert.equal(greetingMoment(Number(hour)), moment, `${hour} o'clock`);
});

test("viewOf names the repository and the view of every page of the app", () => {
  const cases = {
    "/": [null, "start"],
    "/checky": [null, "other"],
    "/login": [null, "other"],
    "/logout": [null, "other"],
    "/api/sample/checky": [null, "other"],
    "/sample": ["sample", "briefing"],
    "/sample/": ["sample", "briefing"],
    "/sample/findings": ["sample", "findings"],
    "/sample/findings/n_8b2d7df8ba3f538e": ["sample", "finding"],
    "/sample/drift": ["sample", "drift"],
    "/sample/map": ["sample", "map"],
    "/sample/map/exam": ["sample", "module"],
    "/sample/adrs": ["sample", "adrs"],
    "/sample/ask": ["sample", "ask"],
    "/sample/insights": ["sample", "insights"],
    "/sample/bonus": ["sample", "bonus"],
    "/sample/runs": ["sample", "runs"],
    "/sample/notes/n_8b2d7df8ba3f538e": ["sample", "note"],
    // pages that do not exist
    "/sample/notes": ["sample", "other"],
    "/sample/nothing": ["sample", "other"],
    "/sample/nothing/below": ["sample", "other"],
    // a repository whose name is a view name, and names the address bar shows encoded
    "/map": ["map", "briefing"],
    "/map/map/map": ["map", "module"],
    "/sample-b/drift": ["sample-b", "drift"],
    "/my%20repo/map/web%2Fapi": ["my repo", "module"],
  };
  for (const [pathname, [repo, view]] of Object.entries(cases)) assert.deepEqual(viewOf(pathname), { repo, view }, pathname);
});

test("every view but 'other' has a line, and every tour stop is a navigation item", () => {
  for (const [view, line] of Object.entries(PAGE_LINES)) assert.equal(line === "", view === "other", view);
  const ids = NAV.map((item) => item.id);
  for (const stop of TOUR_ORDER) assert.ok(ids.includes(stop), stop);
});

// The navigation of a repo with data for every view, and of one that has only findings.
const everyKind = Object.fromEntries(NAV.flatMap((item) => item.requires ?? []).map((kind) => [kind, 1]));
const full = navFor("sample", everyKind);
const small = navFor("sample", { "finding.ranked": 3 });
const idOf = (text, links = full) => matchView(text, links)?.id ?? null;

test("matchView finds a view by its name, with and without 'go to'", () => {
  const cases = {
    drift: "drift",
    "Drift": "drift",
    "  DRIFT  ": "drift",
    "drift?": "drift",
    "Go to Drift.": "drift",
    "go to the drift page": "drift",
    "switch to drift": "drift",
    "the changes": "drift",
    map: "map",
    "show me the map": "map",
    "show map": "map",
    "please go to the map": "map",
    "navigate to the map view": "map",
    "bring me to the module map": "map",
    findings: "findings",
    "take me to findings": "findings",
    "jump to findings": "findings",
    "findings tab": "findings",
    decisions: "adrs",
    "open decisions": "adrs",
    "go to adrs": "adrs",
    "Decisions!": "adrs",
    briefing: "briefing",
    "go to the briefing": "briefing",
    home: "briefing",
    ask: "ask",
    "open ask": "ask",
    insights: "insights",
    "go to insights": "insights",
    bonus: "bonus",
    "Before/after March 2025": "bonus",
    "show me the before/after march 2025 page": "bonus",
    runs: "runs",
    "Runs and cost": "runs",
    "go to runs and cost": "runs",
  };
  for (const [text, id] of Object.entries(cases)) assert.equal(idOf(text), id, text);
  // the label and the id of every item match, with and without "go to"
  for (const link of full) {
    for (const name of [link.id, link.label]) {
      assert.equal(matchView(name, full), link, name);
      assert.equal(matchView(`go to ${name}`, full), link, `go to ${name}`);
      assert.equal(matchView(`Go to the ${name} page`, full), link, `Go to the ${name} page`);
    }
  }
});

test("matchView leaves questions alone", () => {
  const questions = [
    "why did the drift grow?",
    "what is drift?",
    "explain drift",
    "is drift bad",
    "show drift changes",
    "what is the map?",
    "show me the drift of the exam module",
    "how many findings are there?",
    "what should I fix first?",
    "which decisions were derived from the history?",
    "who owns the billing module?",
    "what needs me today?",
    "go to",
    "open",
    "show me around",
    "",
    "   ",
    "?",
  ];
  for (const text of questions) assert.equal(idOf(text), null, JSON.stringify(text));
});

test("matchView finds only views the repository has", () => {
  assert.deepEqual(small.map((link) => link.id), ["briefing", "findings", "ask", "runs"]);
  assert.equal(idOf("findings", small), "findings");
  assert.equal(idOf("go to drift", small), null);
  assert.equal(idOf("map", small), null);
  assert.equal(idOf("decisions", small), null);
  // without a briefing the start page of the repo is called "Overview"
  assert.equal(small[0].label, "Overview");
  assert.equal(idOf("overview", small), "briefing");
  assert.equal(idOf("go to the briefing", small), "briefing");
});

test("nearestSnap gives the nearest point within reach", () => {
  const points = [
    { x: 0, y: 0, item: "dock" },
    { x: 100, y: 0, item: "perch" },
    { x: 100, y: 100, item: "card" },
  ];
  assert.equal(nearestSnap(90, 10, points, 140)?.item, "perch");
  assert.equal(nearestSnap(10, 10, points, 140)?.item, "dock");
  assert.equal(nearestSnap(100, 80, points, 140)?.item, "card");
  assert.equal(nearestSnap(100, 0, points, 0)?.item, "perch", "a drop on the point itself");
  assert.deepEqual(nearestSnap(90, 10, points, 140), points[1], "the point is returned as it was given");
  // the border of the reach counts as within
  assert.equal(nearestSnap(-140, 0, points, 140)?.item, "dock");
  assert.equal(nearestSnap(-141, 0, points, 140), null);
  assert.equal(nearestSnap(400, 400, points, 140), null);
  assert.equal(nearestSnap(0, 0, [], 140), null);
});

test("the tour goes through the tab bar in its order", () => {
  // the views of the bar: every item of lib/nav.ts but "ask", which is the field of the top bar, and
  // "plugins", which Checky knows nothing about
  assert.deepEqual([...TOUR_ORDER], NAV.filter((item) => !item.search && item.id !== "plugins").map((item) => item.id));
  const lines = [
    { nav: "map", line: "14 modules." },
    { nav: "briefing", line: "Start here." },
  ];
  // the order of the page wins, an id twice or outside the tour is left out, a view without a line gets null
  assert.deepEqual(tourStops(["briefing", "findings", "map", "map", "ask", "nothing"], lines), [
    { nav: "briefing", line: "Start here." },
    { nav: "findings", line: null },
    { nav: "map", line: "14 modules." },
  ]);
  assert.deepEqual(tourStops(["map", "briefing"], lines).map((stop) => stop.nav), ["map", "briefing"]);
  assert.deepEqual(tourStops([], lines), []);
  // the navigation of the sample repository: 6 tabs, no Before/after
  const sample = navFor("sample", { briefing: 1, "finding.ranked": 1, "drift.item": 1, "code.dependency_graph": 1, adr: 1, topic: 1 });
  assert.deepEqual(tourStops(sample.map((link) => link.id), []).map((stop) => stop.nav), ["briefing", "findings", "drift", "map", "adrs", "runs"]);
});

test("tourLine names the count of each stop, and falls back to the page line without one", () => {
  assert.equal(tourLine("briefing", { count: 6, since: "since Thursday" }), "Start here. 6 merged changes since Thursday.");
  assert.equal(tourLine("briefing", { count: 1, since: "the last 30 days" }), "Start here. 1 merged change in the last 30 days.");
  assert.equal(tourLine("briefing", { count: 5, overview: true }), "The overview. 5 ranked findings, the top of the board below.");
  assert.equal(tourLine("findings", { count: 11 }), "11 findings, one dot each. The further right, the sooner to fix.");
  assert.equal(tourLine("drift", { count: 1 }), "1 thing changed between the two snapshots. Biggest first.");
  assert.equal(tourLine("map", { count: 1400 }), "1,400 modules. An arrow means one uses the other.");
  assert.equal(tourLine("adrs", { count: 2, documented: 1, derived: 1 }), "2 decisions. Some are written down, some I derived from the history.");
  assert.equal(tourLine("adrs", { count: 2, documented: 2, derived: 0 }), "2 decisions. Written down in the repository.");
  assert.equal(tourLine("adrs", { count: 1, documented: 0, derived: 1 }), "1 decision. Derived from the history, none written down.");
  assert.equal(tourLine("insights", { count: null }), "The charts behind the briefing: where the changes landed and how the structure moved.");
  assert.equal(tourLine("bonus", { count: 1902, after: 1416, month: "March 2025" }), "1,902 changes before March 2025, 1,416 after. First: better or worse since then?");
  assert.equal(tourLine("bonus", { count: 5, after: null }), "5 changes before the cutoff. First: better or worse since then?");
  assert.equal(tourLine("runs", { count: 88 }), "88 runs so far. Here is how much of the code went to a model.");
  for (const nav of TOUR_ORDER) {
    assert.equal(tourLine(nav, { count: null }), PAGE_LINES[nav], `${nav} without a count`);
    assert.equal(tourLine(nav, { count: 0 }), PAGE_LINES[nav], `${nav} with nothing counted`);
    assert.ok(!tourLine(nav, { count: 3, after: 2, documented: 1, derived: 2 }).includes("\u2014"), nav);
  }
});

// The visible lines of real boxes of the sample repository (innerText, one entry per line).
const BOX_TEXT = {
  figures: ["New rule breaks", "0", "1 rule checked", "Merged changes", "6", "usual 5 a day", "The largest change has 212 files.", "New bug reports", "2"],
  ledger: [
    "Sample since March 2025",
    "Mixed.",
    "Better on 1 count, worse on 2, unchanged on 1. One of the two changes for the worse was intended, by the decision model's reading.",
    "Source note",
  ],
  structure: ["Structure", "exam and lecture now depend on each other", "exam started to use lecture at 3 places. ›", "watch"],
  largeChange: ["Large change", "#409 moved the export services in one step", "212 files", "#409 changed 212 files in 6 modules. ›", "watch"],
  aiMarker: ["AI marker", "More new pull requests carry an AI marker", "3 of 7 pull requests", "usual 9 of 148", "3 of 7 pull requests opened since Thursday carry a visible AI marker."],
  raise: ["To raise with your team", "Messages to users go through the notification module", "Checky", "Checky wrote this draft with a model, from the changes. No human has confirmed it", "draft from the changes", "not confirmed", "Open the draft"],
  landed: ["Changes by module", "14 modules. Size is lines of code, colour is merged changes since Thursday.", "Merged changes:", "0", "1"],
  modelUse: ["Model use", "tokens sent to a model", "11%", "of the tokens it would take to send every source file once", "43,372 tokens sent to a model"],
  planned: ["Direction and intent", "1", "made things worse", "0", "made things better"],
  timeline: ["Timeline", "When the team decided what, by year. Zoom the strip, search and sort the list.", "Show all", "Reviewed", "Reason stated", "none yet", "Guesses", "2024-04", "2024-07"],
  scores: ["All findings by score", "Architecture 6", "Change risk 5", "Each dot is one ranked finding, placed by its score.", "Selected: all 11 findings", "0", "0.1", "0.2"],
  periods: ["The two periods", "before 2025-03-01: 1,902 changes · after: 1,416 changes", "Measure", "Before", "After"],
  thinkers: ["Runs per thinker", "sorted by cost", "Thinker", "Runs", "Notes", "Rejected", "Input tokens", "Output tokens", "Cost", "judge.findings", "2"],
};

test("boxLine says one sentence from the title and the first numbers of a box", () => {
  const cases = [
    ["Key figures", BOX_TEXT.figures, 'This is "Key figures": New rule breaks: 0, 1 rule checked.'],
    ["Sample since March 2025", BOX_TEXT.ledger, 'This is "Sample since March 2025": Better on 1 count, worse on 2, unchanged on 1.'],
    // the type chip above the title is no label of the number below it
    ["exam and lecture now depend on each other", BOX_TEXT.structure, 'This is "exam and lecture now depend on each other": exam started to use lecture at 3 places.'],
    ["#409 moved the export services in one step", BOX_TEXT.largeChange, 'This is "#409 moved the export services in one step": 212 files.'],
    ["More new pull requests carry an AI marker", BOX_TEXT.aiMarker, 'This is "More new pull requests carry an AI marker": 3 of 7 pull requests, usual 9 of 148.'],
    ["Changes by module", BOX_TEXT.landed, 'This is "Changes by module": 14 modules. Size is lines of code, colour is merged changes since Thursday.'],
    ["Model use", BOX_TEXT.modelUse, 'This is "Model use": 11% of the tokens it would take to send every source file once.'],
    ["Direction and intent", BOX_TEXT.planned, 'This is "Direction and intent": 1 made things worse.'],
    ["The two periods", BOX_TEXT.periods, 'This is "The two periods": before 2025-03-01: 1,902 changes · after: 1,416 changes.'],
    // no number: the description
    ["To raise with your team", BOX_TEXT.raise, 'This is "To raise with your team": Messages to users go through the notification module.'],
    // the ticks of a time axis and of a score axis are no facts
    ["Timeline", BOX_TEXT.timeline, 'This is "Timeline": When the team decided what, by year.'],
    ["All findings by score", BOX_TEXT.scores, 'This is "All findings by score": Selected: all 11 findings.'],
    // the numbers of a table are further down than he reads
    ["Runs per thinker", BOX_TEXT.thinkers, 'This is "Runs per thinker": sorted by cost.'],
  ];
  for (const [title, lines, line] of cases) assert.equal(boxLine(title, lines), line, title);
});

test("boxLine stays honest and short when a box gives little", () => {
  assert.equal(boxLine("", []), "Right here.");
  assert.equal(boxLine("Empty", ["Empty", "  ", "Details"]), 'This is "Empty".');
  assert.equal(boxLine("", ["Merged changes", "6"]), "Merged changes: 6.");
  // a dash of the page never reaches his line, and a long sentence is cut at a word
  assert.equal(boxLine("Drift", ["Two modules \u2014 exam and lecture \u2014 changed 4 times."]), 'This is "Drift": Two modules, exam and lecture, changed 4 times.');
  const long = boxLine("Long", [`${"word ".repeat(80)}with 1 number`]);
  assert.ok(long.length <= 201 && long.endsWith("…"), long);
  for (const lines of Object.values(BOX_TEXT)) {
    const line = boxLine("A box", lines);
    assert.ok(!line.includes("\u2014") && line.length <= 201, line);
  }
});

test("boxContext gives the agent the title and the lines, at most 600 characters", () => {
  assert.equal(boxContext("Model use", BOX_TEXT.modelUse.slice(0, 3)), "Model use\ntokens sent to a model\n11%");
  const long = boxContext("Many", Array.from({ length: 200 }, (_, at) => `line ${at}`));
  assert.ok(long.length <= 600 && long.startsWith("Many\nline 0\n"), long.slice(0, 40));
});

test("matchTitle finds the box an answer names, by whole words, the longest title first", () => {
  const titles = ["Timeline", "Model use", "The biggest shifts, before and after", "Map", "Runs per thinker", "Runs"];
  assert.equal(matchTitle("Look at the timeline of the decisions.", titles), 0);
  assert.equal(matchTitle("Model use shows 11%.", titles), 1);
  assert.equal(matchTitle("See The Biggest Shifts, before and after on the drift page", titles), 2);
  assert.equal(matchTitle("runs per thinker", titles), 4);
  // short titles and parts of words do not count
  assert.equal(matchTitle("the map", titles), -1);
  assert.equal(matchTitle("timelines", titles), -1);
  assert.equal(matchTitle("", titles), -1);
  assert.equal(matchTitle("Timeline", []), -1);
});

test("readingOrder reads rows top to bottom and each row left to right", () => {
  const boxes = [
    { id: "trend", top: 2045, left: 80 },
    { id: "landed", top: 1457, left: 560 },
    { id: "raise", top: 1457, left: 80 },
    { id: "figures", top: 509, left: 80 },
    // a few pixels lower is the same row
    { id: "tile-2", top: 1050, left: 560 },
    { id: "tile-1", top: 1046, left: 80 },
  ];
  assert.deepEqual(readingOrder(boxes).map((box) => box.id), ["figures", "tile-1", "tile-2", "raise", "landed", "trend"]);
  assert.deepEqual(readingOrder([]), []);
});

test("a strong drawing rests in a calm one that loops, so Checky never stands frozen (docs/adr/0304)", () => {
  assert.equal(restingMood("happy"), "calm");
  assert.equal(restingMood("alarmed"), "attentive");
  assert.equal(restingMood("waving"), "calm");
  assert.equal(restingMood("oops"), "confused");
  // He sleeps in the sleepy drawing; a sleepy place (no data yet) only shows it on arrival.
  assert.equal(restingMood("sleepy"), "sleepy");
  assert.equal(restingMood("sleepy", true), "calm");
  // "walk" shows only while he walks; it is never a mood he stands in.
  for (const mood of MASCOT_MOODS.filter((mood) => mood !== "walk")) {
    const rest = restingMood(mood, true);
    assert.equal(restingMood(rest, true), rest, `${mood} rests in ${rest}, which rests in itself`);
    assert.ok(!["happy", "alarmed", "waving", "oops", "walk"].includes(rest), `${mood} rests in a calm drawing, not ${rest}`);
  }
});

// ---- chart summaries (src/lib/chartSummary.ts, docs/adr/0301) --------------------------------------
const { joinClauses, plainNumber, seriesSummary, topList } = await import("../src/lib/chartSummary.ts");

test("seriesSummary names the peak first, then the ends, the low and the average", () => {
  const points = [
    { at: "7 Nov", value: 1 },
    { at: "12 Nov", value: 8 },
    { at: "15 Nov", value: 0 },
    { at: "20 Nov", value: 6 },
  ];
  assert.equal(seriesSummary("Merged changes", points), "Merged changes: highest 8 on 12 Nov; 1 on 7 Nov to 6 on 20 Nov; lowest 0 on 15 Nov; average 3.75");
  // a value that comes more than once is named with its last point
  assert.equal(seriesSummary("", [{ at: "a", value: 2 }, { at: "b", value: 5 }, { at: "c", value: 5 }]).split("; ")[0], "highest 5 at 2 points, last on c");
  assert.equal(seriesSummary("Files", [{ at: "Q1 2025", value: 3 }, { at: "Q2 2025", value: 3 }], plainNumber, "in"), "Files: 3 at all 2 points; from Q1 2025 to Q2 2025");
  assert.equal(seriesSummary("One", [{ at: "Q1 2025", value: 0.5 }], (value) => `${value * 100}%`, "in"), "One: 50% in Q1 2025");
  assert.equal(seriesSummary("None", []), "");
});

test("topList ranks the largest first and keeps the given order for equal values", () => {
  const items = [
    { name: "core", value: 1 },
    { name: "exam", value: 3 },
    { name: "course", value: 2 },
    { name: "lecture", value: 2 },
  ];
  assert.equal(topList(items), "exam 3, course 2, lecture 2");
  assert.equal(topList(items, 1, (value) => value.toFixed(2)), "exam 3.00");
  assert.equal(topList([]), "");
  assert.equal(plainNumber(12345.67), "12,345.7");
  assert.equal(plainNumber(0.6875), "0.69");
});

test("joinClauses keeps whole clauses within the limit, never a full stop inside, the first one always", () => {
  assert.equal(joinClauses(["a", "", "b"]), "a; b");
  assert.equal(joinClauses(["One. Two", "three"]), "One, Two; three");
  const long = Array.from({ length: 30 }, (_, at) => `clause number ${at}`);
  const joined = joinClauses(long);
  assert.ok(joined.length <= 200 && joined.endsWith(String(joined.split("; ").length - 1)), joined);
  const cut = joinClauses(["word ".repeat(60)]);
  assert.ok(cut.length <= 200 && cut.endsWith("…"), cut);
});

test("boxLine adds the first clause of the first chart to the fact of the box, in one sentence", () => {
  const spark = "Merged changes: highest 8 on 17 Nov; 1 on 7 Nov to 6 on 20 Nov; lowest 0 on 15 Nov; average 4.2";
  // the name of the chart is left out when the sentence says it already
  assert.equal(boxLine("Merged changes", ["Merged changes", "6", "usual 5 a day"], [spark]), 'This is "Merged changes": 6, usual 5 a day; highest 8 on 17 Nov.');
  assert.equal(boxLine("Key figures", ["Merged changes", "6", "usual 5 a day"], [spark]), 'This is "Key figures": Merged changes: 6, usual 5 a day; highest 8 on 17 Nov.');
  // a box with no fact of its own is told by its chart
  assert.equal(boxLine("Dependency matrix", ["Dependency matrix"], ["heaviest use, in references: exam uses lecture 12; 14 modules"]), 'This is "Dependency matrix": heaviest use, in references: exam uses lecture 12.');
  assert.equal(boxLine("", [], ["exam 3, course 2"]), "exam 3, course 2.");
  // the fact comes first: a chart that does not fit next to it is left out
  const fact = `Dependencies ${"between modules ".repeat(9)}at 40 snapshots`;
  assert.equal(boxLine("Trend", ["Trend", fact], [spark]), `This is "Trend": ${fact}.`);
  // without charts, as before
  assert.equal(boxLine("Merged changes", ["Merged changes", "6", "usual 5 a day"]), 'This is "Merged changes": 6, usual 5 a day.');
  for (const line of [boxLine("Key figures", ["Merged changes", "6", "usual 5 a day"], [spark]), boxLine("X", [], [spark.repeat(3)])]) {
    assert.ok(line.length <= 201, line);
    assert.ok(!/[.!?]\s/.test(line), `one sentence: ${line}`);
  }
});

test("boxContext puts the chart summaries right after the title", () => {
  assert.equal(boxContext("Merged changes", ["Merged changes", "6", "0", "10"], ["Merged changes: highest 8 on 17 Nov"]), "Merged changes\nChart: Merged changes: highest 8 on 17 Nov\n6\n0\n10");
  assert.equal(boxContext("A", ["A", "b"]), "A\nb");
  // several long charts: the first whole, the others by their first clause, so the words of the box keep room
  const long = (name) => `${name}: highest 301 in Q3 2026; ${"182 in Q3 2023 to 160 in Q4 2026; ".repeat(3)}average 233`;
  const context = boxContext("Review", ["Review", "Merged pull requests rose by 65%."], [long("Merged"), long("Comments"), long("Thin")]);
  assert.ok(context.includes(`Chart: ${long("Merged")}\nChart: Comments: highest 301 in Q3 2026\nChart: Thin: highest 301 in Q3 2026\nMerged pull requests rose by 65%.`), context);
});

test("boxLine stays one sentence with a chart, and keeps a chart's name that is only a word of the fact", () => {
  // a fact of two sentences: the chart clause goes after the first one
  const landed = boxLine("Changes by module", ["Changes by module", "14 modules. Size is lines of code, colour is merged changes since Thursday."], ["most merged changes since Thursday: exam 3, course 2; 9 of 14 modules changed"]);
  assert.equal(landed, 'This is "Changes by module": 14 modules; most merged changes since Thursday: exam 3, course 2.');
  assert.ok(!/[.!?]\s/.test(landed), landed);
  // "worse" is a word of the fact, not its label: the clause keeps it
  const ledger = boxLine("Is Sample better?", ["Is Sample better?", "Better on 1 count, worse on 2, unchanged on 1."], ["worse: Rule violations 0 to 0.02 per 1,000 lines; 1 the same"]);
  assert.equal(ledger, 'This is "Is Sample better?": Better on 1 count, worse on 2, unchanged on 1; worse: Rule violations 0 to 0.02 per 1,000 lines.');
  // a fact that starts with the name of the chart drops the name from the clause
  assert.equal(
    boxLine("Over 2 years", ["Over 2 years", "Dependencies between modules at 40 snapshots, Mar 2025 to Nov 2026."], ["Dependencies between modules: highest 34 on 20 Nov 2026; 23 on 1 Mar 2025"]),
    'This is "Over 2 years": Dependencies between modules at 40 snapshots, Mar 2025 to Nov 2026; highest 34 on 20 Nov 2026.',
  );
});

// ---- what he notices on a page (src/lib/checkyNotice.ts, docs/adr/0302) ----------------------------
// checkyNotice.ts imports "./checkyLines" without an extension, as the app does; Node needs it resolved.
const { registerHooks } = await import("node:module");
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.endsWith("/src/lib/checkyNotice.ts") && specifier === "./checkyLines") {
      return next(new URL("./checkyLines.ts", context.parentURL).href, context);
    }
    return next(specifier, context);
  },
});
const { markWeight, noticeLine, pickNotable } = await import("../src/lib/checkyNotice.ts");

/** Marks and rows as the sample briefing shows them. */
const RULES_ROW = { tone: "worse", word: "worse", row: ["Rule violations · per 1,000 lines", "0", "0.02", "worse"], whole: false };
const CYCLE_ROW = { tone: "worse", word: "worse", row: ["Modules inside a cycle · share of all modules", "intended", "New cycle between exam and lecture", "0%", "14%", "worse"], whole: false };
const AI_FIGURE = { tone: "alert", word: "usual 9 of 148", row: ["Pull requests opened with an AI marker", "3 of 7", "usual 9 of 148", "A marker is a lower bound."], whole: false };

test("pickNotable walks to the heaviest mark, the box higher up on a tie", () => {
  const figures = { title: "Key figures", top: 509, marks: [AI_FIGURE] };
  const ledger = { title: "Sample since March 2025", top: 686, marks: [{ tone: "same", word: "same", row: [], whole: false }, RULES_ROW, CYCLE_ROW] };
  // worse beats a value marked against its usual one, though the figures stand higher
  assert.deepEqual(pickNotable([figures, ledger]), { index: 1, line: 'Heads up: "Rule violations" got worse, 0 to 0.02 per 1,000 lines.', mark: RULES_ROW });
  assert.deepEqual(pickNotable([{ ...ledger, marks: [CYCLE_ROW] }]), { index: 0, line: 'Heads up: "Modules inside a cycle" got worse, 0% to 14%.', mark: CYCLE_ROW });
  // the same weight twice: the box higher on the page, wherever it stands in the list
  const low = { title: "Low", top: 900, marks: [CYCLE_ROW] };
  const high = { title: "High", top: 100, marks: [RULES_ROW] };
  assert.equal(pickNotable([low, high])?.index, 1);
  assert.equal(pickNotable([high, low])?.index, 0);
});

test("a mark in a card of a row of cards belongs to that card: he stands there and names it", () => {
  // The row "Key figures" is the outer box; its card "New bug reports" carries the mark (docs/adr/0324).
  const quiet = { tone: "same", word: "usual 313 in the 31 days before", row: ["Merged changes", "294", "usual 313 in the 31 days before"], whole: true, inner: "Merged changes" };
  const marked = { tone: "alert", word: "usual 48 in the 31 days before", row: ["New bug reports", "77", "usual 48 in the 31 days before"], whole: true, inner: "New bug reports" };
  const picked = pickNotable([{ title: "Key figures", top: 100, marks: [quiet, marked] }]);
  assert.equal(picked.index, 0);
  assert.equal(picked.mark, marked);
  assert.equal(picked.mark.inner, "New bug reports");
  assert.equal(picked.line, 'Heads up: "New bug reports" is at 77, usual 48 in the 31 days before.');
  // A mark of the box itself keeps the title of the box.
  const own = { tone: "alert", word: "against the goal", row: ["2 breaks", "against the goal"], whole: true };
  assert.equal(pickNotable([{ title: "Rules", top: 0, marks: [own] }]).line, 'Heads up: "Rules", against the goal.');
});

test("pickNotable stays quiet when nothing calls for attention", () => {
  const quiet = (marks) => pickNotable([{ title: "Box", top: 0, marks }]);
  assert.equal(pickNotable([]), null);
  assert.equal(quiet([]), null);
  assert.equal(quiet([{ tone: "better", word: "better", row: [], whole: true }, { tone: "same", word: "same", row: [], whole: true }]), null);
  // a count of zero, a bare red number and no new rule break say nothing
  assert.equal(quiet([{ tone: "alert", word: "0 worse", row: [], whole: true }]), null);
  assert.equal(quiet([{ tone: "alert", word: "8", row: ["exam", "8"], whole: false }]), null);
  assert.equal(quiet([{ tone: "new", word: "0", row: ["New rule breaks", "0"], whole: false }]), null);
  assert.equal(markWeight({ tone: "new", word: "2", row: [], whole: true }), 4);
  // a red badge that says "worse" counts as worse
  assert.equal(markWeight({ tone: "alert", word: "worse", row: [], whole: true }), markWeight(RULES_ROW));
  assert.ok(markWeight({ tone: "alert", word: "against the goal", row: [], whole: true }) > markWeight({ tone: "warning", word: "watch", row: [], whole: true }));
});

test("noticeLine says one sentence from the words of the row", () => {
  const cases = [
    ["Key figures", { tone: "new", word: "1", row: ["New rule breaks", "1", "1 rule checked"], whole: false }, 'Something new: "New rule breaks" is at 1.'],
    ["Key figures", { tone: "alert", word: "usual 5 a day", row: ["Merged changes", "12", "usual 5 a day"], whole: false }, 'Heads up: "Merged changes" is at 12, usual 5 a day.'],
    [
      "The biggest shifts, before and after",
      { tone: "alert", word: "against the goal", row: ["New usage: exam now uses lecture (3 references)", "3 references", "new", "against the goal", "Evidence", "Details"], whole: false },
      'Heads up: "New usage: exam now uses lecture (3 references)", against the goal.',
    ],
    ["Decisions", { tone: "alert", word: "2 violations", row: ["Use the notification module", "2026-01-12", "accepted", "2 violations"], whole: false }, 'Heads up: "Use the notification module", 2 violations.'],
    ["Runs", { tone: "alert", word: "failed", row: ["nightly", "failed"], whole: false }, 'Heads up: "nightly" is marked "failed".'],
    ["Structure", { tone: "warning", word: "watch", row: ["exam started to use lecture at 3 places.", "watch"], whole: false }, 'Worth a look: "exam started to use lecture at 3 places" is marked "watch".'],
    ["Merged changes", { tone: "alert", word: "The largest change has 212 files.", row: ["Merged changes", "6", "The largest change has 212 files."], whole: true }, 'Heads up: "Merged changes": The largest change has 212 files.'],
    // a name that holds the step already does not repeat it
    ["Shifts", { tone: "worse", word: "worse", row: ["Exam.java became a hotspot: 0.41 to 0.93", "0.41", "0.93", "worse"], whole: false }, 'Heads up: "Exam.java became a hotspot: 0.41 to 0.93" got worse.'],
    // without a title and a name he still says what the mark says
    ["", { tone: "worse", word: "worse", row: ["worse"], whole: true }, "Heads up: this got worse."],
  ];
  for (const [title, mark, line] of cases) assert.equal(noticeLine(title, mark), line, line);
});

test("noticeLine stays short and holds no em dash", () => {
  const long = noticeLine("Box", { tone: "alert", word: "against the goal", row: [`${"word ".repeat(60)}end`, "against the goal"], whole: false });
  assert.ok(long.length <= 201, long);
  const dashed = noticeLine("Box", { tone: "alert", word: "2 breaks", row: ["exam — lecture", "2 breaks"], whole: false });
  assert.equal(dashed, 'Heads up: "exam, lecture", 2 breaks.');
  assert.ok(!dashed.includes("—"));
});

test("when no answer came at all he says why in a friendly line, honest about a rebuild", async () => {
  const { MARK_QUICK, SORRY_LINES, TRY_FULL, sorryLine } = await import("../src/lib/checkyLines.ts");
  const rebuild = "The command \"node\" failed with exit code 3. No completed analysis for artemis at /data/boards/artemis.sqlite. Run checky run for this repository first.";
  assert.equal(sorryLine(rebuild), SORRY_LINES.rebuild);
  assert.equal(sorryLine("The command gave no answer within 45 seconds and was stopped."), SORRY_LINES.other);
  assert.equal(sorryLine(""), SORRY_LINES.other);
  for (const line of [...Object.values(SORRY_LINES), MARK_QUICK, TRY_FULL]) assert.ok(!/[–—]/.test(line), line);
  assert.match(SORRY_LINES.rebuild, /rebuilt/);
});

test("edgeScroll scrolls only near the edges, faster the nearer", () => {
  assert.equal(edgeScroll(450, 900), 0);
  assert.equal(edgeScroll(80, 900), 0);
  assert.equal(edgeScroll(820, 900), 0);
  assert.ok(edgeScroll(40, 900) < 0);
  assert.ok(edgeScroll(890, 900) > edgeScroll(850, 900));
  assert.equal(edgeScroll(-500, 900), edgeScroll(0, 900), "outside the window it is not faster than at the edge");
  assert.equal(edgeScroll(100, 200), 0, "a low window keeps a calm middle");
});

test("scrollToShow brings a box at the bottom into view and leaves the others", () => {
  assert.equal(scrollToShow({ top: 200, bottom: 500 }, 900), 0);
  assert.equal(scrollToShow({ top: 825, bottom: 1271 }, 900), 395, "a box that fits shows whole");
  assert.equal(scrollToShow({ top: 850, bottom: 3000 }, 900), 514, "of a tall one a good part shows");
  assert.equal(scrollToShow({ top: -300, bottom: 1500 }, 900), 0, "the reader is in the middle of it");
  assert.equal(scrollToShow({ top: 200, bottom: 900 }, 250), 120, "its top never leaves the window");
});

// Tests of the sources of a box (docs/adr/0324): which notes a box names (src/lib/checkySources.ts), what
// the server reads of them and how much (src/lib/explainSources.ts), the deeper answer in the browser
// (src/lib/checkyExplainClient.ts) and on the server with and without a model (src/lib/explain.ts).
// Run: pnpm test:explain
import assert from "node:assert/strict";
import { registerHooks } from "node:module";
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

const here = path.dirname(fileURLToPath(import.meta.url));
// The server part reads the sample export and runs the stand-in command instead of a model.
process.env.CHECKY_RESULTS_DIR = path.join(here, "..", "sample-results");
process.env.CHECKY_ASK_CMD = JSON.stringify([process.execPath, path.join(here, "fake-ask.mjs")]);
delete process.env.CHECKY_AUTH;

const { MAX_REFS, boxSources, cleanRefs, figureSources, parseRef, sourcesAttr } = await import("../src/lib/checkySources.ts");
const { MAX_CONTEXT, buildSources, describeNote, pickLinks } = await import("../src/lib/explainSources.ts");
const { answerWithin, explainAnswer, knownAnswer } = await import("../src/lib/checkyExplainClient.ts");

const FACTS = "n_00000000000000f1";
const BRIEFING = "n_00000000000000b1";
const ISSUE = "n_00000000000000a1";
const FINDING = "n_00000000000000c1";
const RANKED = "n_00000000000000c2";
const JUDGMENT = "n_00000000000000c3";

function note(id, kind, summary, payload = {}, extra = {}) {
  return { id, kind, summary, payload, subject: [], level: 2, status: "active", current: true, payload_omitted: false, ...extra };
}

const issue = (number, title, date) => ({ ref: `issue:${number}`, note: number === 14840 ? ISSUE : "", title, date, labels: ["bug", "exam", "quiz"], modules: [], files: null, url: `https://github.com/acme/app/issues/${number}`, detail: "" });

const NOTES = [
  note(FACTS, "news.facts", "Facts between d30 and head: 294 merged changes.", {
    compare: "d30",
    window: { from_day: "Wednesday 28 Oct 2026", to_day: "Saturday 28 Nov 2026" },
    figures: [{ id: "bug_reports", label: "New bug reports", value: 77, of: null, usual: { value: 48, basis: "the 31 days before" } }],
    known: ["64 of 68 modules sit in a dependency cycle"],
    candidates: [
      {
        type: "bug-reports",
        direction: "neutral",
        title: "77 new bug reports since 28 Oct 2026",
        facts: ["77 issues with the label bug opened since 28 Oct 2026", "48 issues in the 31 days before"],
        usual: { value: 48, basis: "the 31 days before" },
        modules: [],
        entries: [issue(14840, "Exam grading: Wrong automatic score-preview", "2026-11-27T20:56:01Z"), issue(14839, "Modelling grading: Overall score is not displayed", "2026-11-27T19:43:14Z"), issue(14834, "Quiz: drag and drop does not save", "2026-11-27T14:12:33Z")],
        more: 74,
      },
      {
        type: "review",
        direction: "neutral",
        title: "25 of 292 pull requests merged without an approval",
        facts: [],
        usual: null,
        modules: [],
        entries: [{ ref: "pr:14808", note: "", title: "`Development`: Add an entry point per component", date: "2026-11-27T11:52:58Z", labels: [], modules: ["client-core", "client-exam", "client-quiz"], files: 1092, url: "https://github.com/acme/app/pull/14808", detail: "Merged without an approval; 1,092 file paths changed" }],
        more: 24,
      },
      {
        type: "structure",
        direction: "worse",
        title: "Since 28 Oct 2026: 16 new dependencies between modules",
        facts: ["core uses atlas now; it did not on 28 Oct 2026"],
        usual: null,
        modules: ["core", "atlas"],
        entries: [{ ref: "module:core", note: FINDING, title: "New usage: core uses atlas", date: "", labels: [], modules: ["core", "atlas"], files: null, url: "", detail: "core uses atlas now; it did not on 28 Oct 2026" }],
        more: 15,
      },
      { type: "structure", direction: "better", title: "Since 28 Oct 2026: 6 dependencies between modules are gone", facts: [], usual: null, modules: [], entries: [], more: 0 },
      {
        type: "large-change",
        direction: "neutral",
        title: "5 merged changes touched 345 file paths or more",
        facts: [],
        usual: null,
        modules: [],
        entries: [{ ref: "pr:14808", note: "", title: "`Development`: Add an entry point per component", date: "2026-11-27T11:52:58Z", labels: [], modules: [], files: 1092, url: "https://github.com/acme/app/pull/14808", detail: "1,092 file paths changed in 34 modules" }],
        more: 4,
      },
    ],
  }),
  note(BRIEFING, "briefing.today", "Briefing of the day for CTO against d30", {
    headline: "Since 28 Oct 2026, 16 new dependencies appeared.",
    detail: "I compared two days.",
    tiles: [{ type: "structure", candidates: ["structure"], title: "New dependencies between modules", why: "Modules use each other in new ways", rows: [{ text: "core uses atlas now, with 4 references and none before.", note: FINDING, tag: "watch" }] }],
  }),
  note(
    ISSUE,
    "github.issue",
    'Issue #14840 "Exam grading: Wrong automatic score-preview" by AdaLovelace, opened on 2026-11-27.',
    { title: "Exam grading: Wrong automatic score-preview", author: "AdaLovelace", body: "### Describe the bug\nThe preview is wrong, says @grace-hopper.\u0000 It counts 2 of 7 tests.", state: "open", labels: ["bug", "exam"], url: "https://github.com/acme/app/issues/14840" },
    { subject: [{ type: "issue", ref: "14840" }, { type: "person", ref: "AdaLovelace" }] },
  ),
  note(FINDING, "finding.candidate", "File cycle between a.ts and b.ts: 4 references close the circle.", { title: "File cycle between a.ts and b.ts", detector: "cycle.file", category: "architecture", modules: ["core", "atlas"], measures: { files: 2 } }),
  note(RANKED, "finding.ranked", "Rank 3 at head: File cycle between a.ts and b.ts (score 0.4).", { title: "File cycle between a.ts and b.ts", finding: FINDING, rank: 3, score: 0.4 }),
  note(JUDGMENT, "judgment", "Confirmed: the cycle is made of 2 direct imports.", { verdict: "confirmed", claim: "The cycle is made of 2 direct imports.", impact: "A change to a.ts also touches b.ts.", action: "Consider moving the constant.", finding: FINDING }),
  note("n_00000000000000d1", "metric.value", "file.reach of a.ts is 0.6", { value: 0.6 }),
];
const RELATIONS = [
  { from: RANKED, to: FINDING, type: "derived_from" },
  { from: RANKED, to: "n_00000000000000d1", type: "derived_from" },
  { from: JUDGMENT, to: FINDING, type: "derived_from" },
];
const lookup = (notes = NOTES) => ({
  note: (id) => notes.find((entry) => entry.id === id),
  outgoing: (id) => RELATIONS.filter((relation) => relation.from === id),
  incoming: (id) => RELATIONS.filter((relation) => relation.to === id),
});

test("a source is a note id, alone or with one part; anything else is dropped", () => {
  assert.deepEqual(parseRef(`${FACTS}#bug-reports`), { id: FACTS, part: "bug-reports" });
  assert.deepEqual(parseRef(`${FACTS}#pr:14808`), { id: FACTS, part: "pr:14808" });
  assert.deepEqual(parseRef(FACTS), { id: FACTS, part: "" });
  for (const bad of ["", "../../etc/passwd", "n_xyz", `${FACTS}#a#b`, `${FACTS}#../x`, `${FACTS}#A B`, "artemis/notes/n_00000000000000f1", `${FACTS}#${"a".repeat(61)}`]) assert.equal(parseRef(bad), null, bad);
  assert.deepEqual(cleanRefs(`${FACTS}#review  ${FACTS}#review bogus ${ISSUE}`), [`${FACTS}#review`, ISSUE]);
  assert.deepEqual(cleanRefs([FACTS, 7, null, { id: FACTS }, "x".repeat(500)]), [FACTS]);
  assert.deepEqual(cleanRefs({ sources: FACTS }), []);
});

test("a request names at most MAX_REFS sources", () => {
  const many = Array.from({ length: 40 }, (_, index) => `n_${String(index).padStart(16, "0")}`);
  assert.equal(MAX_REFS, 12);
  assert.equal(cleanRefs(many).length, 12);
  assert.equal(cleanRefs(many.join(" ")).length, 12);
});

test("a key figure names the measured fact of the same subject, then the facts", () => {
  assert.equal(figureSources(FACTS, "bug_reports"), `${FACTS}#bug-reports ${FACTS}`);
  assert.equal(figureSources(FACTS, "unapproved_merges"), `${FACTS}#review ${FACTS}`);
  assert.equal(figureSources(FACTS, "merged_changes"), `${FACTS}#large-change ${FACTS}#hotspot-change ${FACTS}`);
  assert.equal(figureSources(FACTS, "something_new"), FACTS);
  assert.equal(sourcesAttr(null, "", false, undefined), undefined);
  assert.equal(sourcesAttr(`${FACTS}#structure`, null, `${BRIEFING}#structure`), `${FACTS}#structure ${BRIEFING}#structure`);
});

test("the page of a note, a finding or a decision is a source of its boxes, and so is a link to one", () => {
  const box = (hrefs = []) => ({
    getAttribute: () => null,
    querySelectorAll: (selector) => (selector === "a[href]" ? hrefs.map((href) => ({ getAttribute: () => href })) : []),
  });
  for (const view of ["notes", "findings", "adrs"]) {
    assert.deepEqual(boxSources(box(), `/acme/${view}/${FINDING}`), [FINDING], view);
    assert.deepEqual(boxSources(box([`/acme/${view}/${RANKED}?since=d30`]), "/acme"), [RANKED], view);
  }
  assert.deepEqual(boxSources(box([`/acme/map/${RANKED}`, `https://example.org/acme/adrs/${RANKED}`, "/acme/adrs/new"]), "/acme/adrs"), []);
});

test("a measured fact gives its sentence, its usual value, its items and the notes behind them", () => {
  const { context, links, fallback } = buildSources("acme", [`${FACTS}#bug-reports`, FACTS], lookup());
  assert.match(context, /^\[news\.facts\] Measured, Wednesday 28 Oct 2026 to Saturday 28 Nov 2026: 77 new bug reports since 28 Oct 2026/);
  assert.match(context, /- Usual value: 48 in the 31 days before/);
  assert.match(context, /Items behind it, newest first \(3 listed, 74 more not listed\):/);
  assert.match(context, /- #14840 \(issue, 2026-11-27\): Exam grading: Wrong automatic score-preview \| labels: bug, exam, quiz/);
  // the overview of the facts, as the second source
  assert.match(context, /\[news\.facts\] The measured facts, .*\n- New bug reports: 77, usual 48 in the 31 days before/);
  // one level behind: the issue itself, with the start of its text
  assert.match(context, /Behind it: \[github\.issue\] Issue #14840 .*\n {2}body: ### Describe the bug The preview is wrong/);
  assert.deepEqual(
    links.map((link) => [link.href, link.external]),
    [
      ["https://github.com/acme/app/issues/14840", true],
      ["https://github.com/acme/app/issues/14839", true],
      ["https://github.com/acme/app/issues/14834", true],
      [`/acme/notes/${FACTS}`, false],
    ],
  );
  assert.equal(links[0].title, "#14840 Exam grading: Wrong automatic score-preview");
  assert.equal(
    fallback,
    '77 new bug reports since 28 Oct 2026, against a usual 48 in the 31 days before. The two newest: #14840 "Exam grading: Wrong automatic score-preview" and #14839 "Modelling grading: Overall score is not displayed". 75 more stand behind this.',
  );
});

test("no name of a person and no control character reaches the model", () => {
  const { context } = buildSources("acme", [`${FACTS}#bug-reports`], lookup());
  assert.ok(!/AdaLovelace|grace-hopper/.test(context), context);
  assert.match(context, /The preview is wrong, says they\. It counts 2 of 7 tests\./);
  assert.ok(!/[\u0000-\u0009\u000b-\u001f]/.test(context));
  assert.equal(describeNote(NOTES[2]).split("\n")[0], '[github.issue] Issue #14840 "Exam grading: Wrong automatic score-preview", opened on 2026-11-27.');
});

test("the good side of a type, one pull request, and one tile of the briefing are parts of their own", () => {
  const worse = buildSources("acme", [`${FACTS}#structure`], lookup());
  assert.match(worse.context, /16 new dependencies between modules/);
  assert.match(worse.context, /- core \(module\): New usage: core uses atlas \| core uses atlas now; it did not on 28 Oct 2026/);
  assert.equal(worse.links[0].href, `/acme/notes/${FINDING}`);
  assert.match(worse.fallback, /^Since 28 Oct 2026: 16 new dependencies between modules\. core uses atlas now; it did not on 28 Oct 2026\. For example: "New usage: core uses atlas"\. 15 more stand behind this\.$/);
  assert.match(buildSources("acme", [`${FACTS}#structure-better`], lookup()).context, /6 dependencies between modules are gone/);
  // a fact that only says the sentence again is left out of the answer without a model
  const repeated = structuredClone(NOTES);
  repeated[0].payload.candidates[1].facts = ["25 of 292 pull requests merged since 28 Oct 2026 had no approval before the merge"];
  assert.match(buildSources("acme", [`${FACTS}#review`], lookup(repeated)).fallback, /^25 of 292 pull requests merged without an approval\. The newest: #14808 /);

  const pull = buildSources("acme", [`${FACTS}#pr:14808`], lookup());
  assert.match(pull.context, /^\[news\.facts\] #14808 \(pull request, 2026-11-27\): Development: Add an entry point per component/);
  assert.match(pull.context, /- Named by the fact "25 of 292 pull requests merged without an approval": Merged without an approval; 1,092 file paths changed/);
  assert.match(pull.context, /- Named by the fact "5 merged changes touched 345 file paths or more": 1,092 file paths changed in 34 modules/);
  assert.equal(pull.links[0].href, "https://github.com/acme/app/pull/14808");
  assert.match(pull.fallback, /^#14808 "Development: Add an entry point per component" is named by 2 measured facts: /);

  const tile = buildSources("acme", [`${BRIEFING}#structure`], lookup());
  assert.match(tile.context, /A model wrote this from the facts: New dependencies between modules\n- core uses atlas now, with 4 references and none before\.\n {2}why: Modules use each other in new ways/);
  assert.equal(tile.fallback, "Modules use each other in new ways. core uses atlas now, with 4 references and none before.");
  // a part the note does not have gives nothing, and so does a note of another repository
  assert.deepEqual(buildSources("acme", [`${FACTS}#no-such-part`, "n_ffffffffffffffff"], lookup()), { context: "", links: [], fallback: null });
});

test("any other note gives its summary, its content fields and one level of what it was built from", () => {
  const { context, links, fallback } = buildSources("acme", [RANKED], lookup());
  assert.match(context, /^\[finding\.ranked\] Rank 3 at head: File cycle between a\.ts and b\.ts \(score 0\.4\)\.\n {2}rank: 3\n {2}score: 0\.4/);
  // the judgment of the finding first, then the finding; a raw measurement is left out
  assert.match(context, /Behind it: \[judgment\] Confirmed: the cycle is made of 2 direct imports\.\n {2}verdict: confirmed\n {2}claim: .*\n {2}impact: A change to a\.ts also touches b\.ts\./);
  assert.match(context, /Behind it: \[finding\.candidate\] File cycle between a\.ts and b\.ts: 4 references close the circle\./);
  assert.ok(!context.includes("metric.value"));
  assert.deepEqual(links, [{ title: "File cycle between a.ts and b.ts", href: `/acme/notes/${RANKED}`, external: false, names: [] }]);
  // without a model: the summary, and what the judgment says the finding means
  assert.equal(fallback, "Rank 3 at head: File cycle between a.ts and b.ts (score 0.4). A change to a.ts also touches b.ts.");
});

test("the context is bounded, whatever the page names and however large the notes are", () => {
  const big = Array.from({ length: 30 }, (_, index) =>
    note(`n_${String(index).padStart(16, "0")}`, "adr", `Decision ${index}: ${"long ".repeat(400)}`, { title: `Decision ${index}`, context: "c".repeat(9000), decision: "d ".repeat(4000), consequences: "e".repeat(9000), body: "f".repeat(9000) }),
  );
  const refs = cleanRefs(big.map((entry) => entry.id));
  const { context, links } = buildSources("acme", refs, lookup(big));
  assert.equal(MAX_CONTEXT, 6000);
  assert.ok(context.length <= MAX_CONTEXT, String(context.length));
  assert.ok(context.length > 3000);
  assert.ok(links.length <= MAX_REFS);
  // one note is one block of at most a few lines, never its whole payload
  assert.ok(context.split("\n\n").every((block) => block.length <= 2200));
  // the same note named twice is read once
  const twice = buildSources("acme", [RANKED, RANKED, FINDING], lookup());
  assert.equal(twice.context.split("[finding.ranked]").length, 2);
  assert.equal(twice.context.split("[finding.candidate]").length, 2);
});

test("the sources under an answer are the ones he named, then the first of the context, three at most", () => {
  const { links } = buildSources("acme", [`${FACTS}#bug-reports`], lookup());
  const shown = pickLinks(links, "Start with #14834, where answers are not saved, then #14839.");
  assert.deepEqual(
    shown.map((link) => link.title.split(" ")[0]),
    ["#14839", "#14834", "#14840"],
  );
  // "#1483" is no mention of "#14834"
  assert.deepEqual(
    pickLinks(links, "See #1483.", 2).map((link) => link.title.split(" ")[0]),
    ["#14840", "#14839"],
  );
});

// ---- the browser ---------------------------------------------------------------------------------------

test("a drop asks with its mode and sources; a notice also with what he said", async () => {
  const asked = [];
  const fetcher = async (url, init) => {
    asked.push(JSON.parse(init.body));
    return new Response(JSON.stringify({ ok: true, line: "Deep answer.", written: true, sources: [{ title: "#1 A", href: "https://github.com/acme/app/issues/1", external: true }, { title: "bad", href: "javascript:alert(1)" }, { title: "Note", href: "/acme/notes/n_1" }, { title: "other host", href: "//evil.example/x" }] }));
  };
  const box = { title: "New bug reports", text: "77", page: "briefing" };
  const drop = { mode: "drop", sources: [`${FACTS}#bug-reports`, FACTS] };
  const answer = await explainAnswer("acme", box, "cto", drop, fetcher);
  assert.deepEqual(answer, { line: "Deep answer.", written: true, sources: [{ title: "#1 A", href: "https://github.com/acme/app/issues/1", external: true }, { title: "Note", href: "/acme/notes/n_1", external: false }], questions: [] });
  assert.deepEqual(asked[0], { title: "New bug reports", text: "77", page: "briefing", persona: "cto", mode: "drop", sources: [`${FACTS}#bug-reports`, FACTS] });
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.deepEqual(knownAnswer("acme", box, "cto", drop), answer);
  // the same box again costs no request; the notice is another answer
  await explainAnswer("acme", box, "cto", drop, fetcher);
  assert.equal(asked.length, 1);
  await explainAnswer("acme", box, "cto", { mode: "notice", sources: drop.sources, said: "Heads up: it is at 77." }, fetcher);
  assert.equal(asked.length, 2);
  assert.equal(asked[1].mode, "notice");
  assert.equal(asked[1].said, "Heads up: it is at 77.");
});

test("an answer without a model is said but not kept, so the next drop asks the model again", async () => {
  let calls = 0;
  const fetcher = async () => {
    calls += 1;
    return new Response(JSON.stringify(calls === 1 ? { ok: true, line: "77 new bug reports. The two newest: #1 and #2.", written: false, sources: [] } : { ok: true, line: "From the model.", written: true, sources: [] }));
  };
  const box = { title: "Bug reports", text: "77", page: "briefing" };
  const ask = { mode: "drop", sources: [FACTS] };
  const first = await answerWithin("acme-f", box, "cto", ask, 1000, fetcher);
  assert.deepEqual(first, { line: "77 new bug reports. The two newest: #1 and #2.", written: false, sources: [], questions: [] });
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(knownAnswer("acme-f", box, "cto", ask), null);
  assert.equal((await answerWithin("acme-f", box, "cto", ask, 1000, fetcher)).line, "From the model.");
  // nothing within the wait limit: null, so he says the line of the box
  const slow = () => new Promise((resolve) => setTimeout(() => resolve(new Response(JSON.stringify({ ok: false }))), 80));
  assert.equal(await answerWithin("acme-f", { title: "Slow", text: "s" }, "cto", ask, 20, slow), null);
});

// ---- the server ----------------------------------------------------------------------------------------

const { explainFor } = await import("../src/lib/explain.ts");
const { getNotes } = await import("../src/lib/board.ts");
const viewer = { sub: "tester", name: "Tester", role: "admin" };

test("the server answers a drop from the sources of the box, with the sources to open", async () => {
  const [facts] = (await getNotes("sample", "news.facts")).filter((entry) => entry.payload.compare === "d30");
  assert.ok(facts, "the sample export has the facts of the 30 day comparison");
  const sources = [`${facts.id}#bug-reports`, facts.id, "n_ffffffffffffffff", "../../secret"];
  const result = await explainFor(viewer, "sample", { title: "New bug reports", text: "New bug reports\n3", page: "briefing", persona: "cto", mode: "drop", sources });
  assert.equal(result.ok, true);
  assert.equal(result.written, true);
  // the stand-in command got the context: the candidate and the overview of the facts
  assert.match(result.line, /^This is about new bug reports, and it matters for your team\. I read [2-9] sources behind it\./);
  assert.ok(result.sources.length >= 1 && result.sources.length <= 3);
  for (const source of result.sources) assert.match(source.href, /^(\/sample\/notes\/n_[0-9a-f]+|https:\/\/)/);
  // asked again: from the memory of the server, the same answer
  assert.deepEqual(await explainFor(viewer, "sample", { title: "New bug reports", text: "New bug reports\n3", page: "briefing", persona: "cto", mode: "drop", sources }), result);
});

test("without a model line the server builds the answer from the same sources", async () => {
  const [facts] = (await getNotes("sample", "news.facts")).filter((entry) => entry.payload.compare === "d30");
  const candidate = facts.payload.candidates.find((entry) => entry.type === "bug-reports");
  // the stand-in command fails for a title with "fail", as a model that is switched off does
  const result = await explainFor(viewer, "sample", { title: "Bug reports fail", text: "3", page: "briefing", persona: "cto", mode: "drop", sources: [`${facts.id}#bug-reports`] });
  assert.equal(result.ok, true);
  assert.equal(result.written, false);
  assert.ok(result.line.startsWith(candidate.title.replace(/`/g, "")), result.line);
  assert.ok(result.line.length <= 460);
  assert.ok(result.sources.length >= 1);
});

test("a box without sources in the export gets the short line, and the tour line is as before", async () => {
  const none = await explainFor(viewer, "sample", { title: "Merged changes", text: "6", page: "briefing", persona: "cto", mode: "drop", sources: ["n_ffffffffffffffff"] });
  const short = { ok: true, line: "Here you see what merged changes means for your team. Look at the first lines before you go on." };
  // a drop gets its questions also with the short line (docs/adr/0344); the tour line has none
  assert.deepEqual(none, { ...short, questions: ["What stands behind merged changes?", "Which items count here?", "Where should I start?"] });
  const line = await explainFor(viewer, "sample", { title: "Merged changes", text: "6", page: "briefing", persona: "cto" });
  assert.deepEqual(line, short);
  // sources are read for a drop and a notice only
  const [facts] = await getNotes("sample", "news.facts");
  const tour = await explainFor(viewer, "sample", { title: "Tour stop", text: "6", page: "briefing", persona: "cto", sources: [facts.id] });
  assert.deepEqual(Object.keys(tour).sort(), ["line", "ok"]);
  assert.deepEqual(await explainFor(viewer, "no-such-repo", { title: "X", text: "", mode: "drop", sources: [facts.id] }), { ok: false });
  assert.deepEqual(await explainFor(null, "sample", { title: "X", text: "", mode: "drop", sources: [facts.id] }), { ok: false });
});

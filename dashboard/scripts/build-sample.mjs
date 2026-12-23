// Writes the sample export under sample-results/sample/.
// The layout is the one of `checky run`: manifest.json, notes/<kind>.json, relations.json, attachments/<id>.json.
// The output depends on this file only: a fixed seed, sorted lists, no clock. Run: node scripts/build-sample.mjs

import { createHash } from "node:crypto";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { headline as harmonyHeadline, movement as harmonyMovement, readThemes } from "./harmonyThemes.mjs";

const OUT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../sample-results/sample");

const REPO = "sample";
const GITHUB = "example/sample";
const RECORDED = "2026-11-28T01:10:00Z";
const T0 = { label: "t0", commit: "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c", date: "2025-03-01T09:00:00Z", frame: "snap:9b8c7d6e5f4a" };
const HEAD = { label: "head", commit: "4f2a9c1e7b3d5a6088c1d2e3f4a5b6c7d8e9f0a1", date: "2026-11-20T16:42:10Z", frame: "snap:4f2a9c1e7b3d" };
const PAIR = { label: "t0..head", frame: "pair:9b8c7d6e5f4a..4f2a9c1e7b3d" };

// More snapshots for the briefing of the day. They carry repo metrics only.
// Relative ones are counted back from the head commit: the day before ("prev"), 30 days before ("d30"),
// and one light snapshot per day in between. The quarter starts give the trend its line.
const snap = (label, date, flags = {}) => {
  const commit = createHash("sha1").update(`snapshot|${label}`).digest("hex");
  return { label, commit, date, frame: `snap:${commit.slice(0, 12)}`, ...flags };
};
const QUARTERS = [
  ["2025-04", "2025-03-31"],
  ["2025-07", "2025-06-30"],
  ["2025-10", "2025-09-30"],
  ["2026-01", "2025-12-31"],
  ["2026-04", "2026-03-31"],
  ["2026-07", "2026-06-30"],
  ["2026-10", "2026-09-30"],
].map(([label, day]) => snap(label, `${day}T18:00:00Z`, { key: false }));
const D30 = snap("d30", "2026-10-20T15:20:00Z", { relative: true });
const DAILY = Array.from({ length: 13 }, (_, index) => `2026-11-${String(6 + index).padStart(2, "0")}`).map((day) =>
  snap(day, `${day}T18:00:00Z`, { key: false, relative: true }),
);
const PREV = snap("prev", "2026-11-19T17:05:00Z", { relative: true });
const pairWithHead = (from) => ({ label: `${from.label}..head`, frame: `pair:${from.commit.slice(0, 12)}..${HEAD.commit.slice(0, 12)}`, from });
const PAIR_D30 = pairWithHead(D30);
const PAIR_PREV = pairWithHead(PREV);

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const noteId = (key) => `n_${createHash("sha1").update(key).digest("hex").slice(0, 16)}`;
const round = (value, digits = 2) => Number(value.toFixed(digits));
const blobUrl = (commit, file, start, end) =>
  `https://github.com/${GITHUB}/blob/${commit}/${file}#L${start}${end && end !== start ? `-L${end}` : ""}`;

const notes = [];
const relations = [];
const attachments = new Map();

function note(kind, key, fields) {
  const item = {
    id: noteId(`${kind}|${key}`),
    kind,
    schema_version: 1,
    level: fields.level,
    summary: fields.summary,
    subject: fields.subject,
    time_model: fields.time_model ?? "state",
    valid_from: fields.valid_from ?? HEAD.date,
    valid_to: null,
    recorded_at: RECORDED,
    status: fields.status ?? "active",
    confidence: fields.confidence ?? 1.0,
    payload: fields.payload,
    locator: fields.locator ?? null,
    frame: fields.frame,
    finding_key: fields.finding_key ?? null,
    thinker: fields.thinker,
    has_attachment: fields.has_attachment ?? false,
  };
  if (fields.omitted_sources) item.omitted_sources = fields.omitted_sources;
  notes.push(item);
  return item;
}

function relate(from, to, type, selector = "", confidence = null) {
  relations.push({ from: from.id, to: to.id, type, selector, confidence });
}

const subject = (type, ref) => ({ type, ref });
const modules = (...names) => names.map((name) => subject("module", name));

// ---------------------------------------------------------------------------
// Modules and files
// ---------------------------------------------------------------------------

const SERVER_SUFFIXES = ["Service", "Repository", "Resource", "Dto", "Mapper", "Validator", "Config", "Scheduler", "Event", "Listener", "Factory", "Policy", "ExportService", "ImportService", "Settings", "Cache"];
const CLIENT_SUFFIXES = ["service", "component", "detail.component", "list.component", "model", "routes", "store", "resolver", "pipe", "form.component", "dialog.component", "guard"];

const MODULES = [
  { name: "core", group: "server", stem: "Core", files: 34, since: "t0" },
  { name: "account", group: "server", stem: "Account", files: 18, since: "t0" },
  { name: "course", group: "server", stem: "Course", files: 27, since: "t0" },
  { name: "lecture", group: "server", stem: "Lecture", files: 22, since: "t0" },
  { name: "exam", group: "server", stem: "Exam", files: 41, since: "t0" },
  { name: "assessment", group: "server", stem: "Assessment", files: 19, since: "t0" },
  { name: "notification", group: "server", stem: "Notification", files: 11, since: "head" },
  { name: "admin", group: "server", stem: "Admin", files: 13, since: "t0" },
  { name: "client-core", group: "client", stem: "core", files: 24, since: "t0" },
  { name: "client-shared", group: "client", stem: "shared", files: 21, since: "t0" },
  { name: "client-course", group: "client", stem: "course", files: 17, since: "t0" },
  { name: "client-lecture", group: "client", stem: "lecture", files: 14, since: "t0" },
  { name: "client-exam", group: "client", stem: "exam", files: 23, since: "t0" },
  { name: "client-admin", group: "client", stem: "admin", files: 8, since: "head" },
];

// Files the findings point at. They come first in their module.
const NAMED = {
  lecture: ["LectureService", "Lecture", "LectureExportService"],
  exam: ["ExamService", "ExamSession", "ExamScheduler", "ExamExportService"],
  admin: ["AdminExamResource"],
  course: ["CourseResource", "CourseService"],
  account: ["AccountService"],
  "client-exam": ["exam.service", "exam-detail.component"],
  "client-lecture": ["lecture.service"],
};

function filesOf(module, count) {
  const server = module.group === "server";
  const named = NAMED[module.name] ?? [];
  const names = [...named];
  const suffixes = server ? SERVER_SUFFIXES : CLIENT_SUFFIXES;
  const prefixes = server ? ["", "Draft", "Archived", "Shared", "Public"] : ["", "draft-", "archive-", "public-"];
  for (const prefix of prefixes) {
    for (const suffix of suffixes) {
      if (names.length >= count) break;
      const name = server ? `${prefix}${module.stem}${suffix}` : `${prefix}${module.stem}.${suffix}`;
      if (!names.includes(name)) names.push(name);
    }
  }
  const folder = server ? `src/main/java/demo/${module.name}` : `src/main/webapp/app/${module.stem}`;
  return names.slice(0, count).map((name) => `${folder}/${name}.${server ? "java" : "ts"}`);
}

// Module edges with the number of file-level references at head and at t0 (0: the edge did not exist).
const EDGES = [
  ["account", "core", 86, 71],
  ["course", "core", 142, 118],
  ["course", "account", 31, 24],
  ["lecture", "core", 198, 160],
  ["lecture", "course", 54, 49],
  ["lecture", "exam", 11, 6],
  ["exam", "core", 240, 171],
  ["exam", "course", 67, 52],
  ["exam", "assessment", 22, 15],
  ["exam", "lecture", 3, 0],
  ["assessment", "core", 91, 80],
  ["assessment", "course", 18, 18],
  ["notification", "core", 44, 0],
  ["notification", "account", 12, 0],
  ["lecture", "notification", 8, 0],
  ["exam", "notification", 14, 0],
  ["assessment", "notification", 6, 0],
  ["admin", "core", 38, 33],
  ["admin", "account", 27, 21],
  ["admin", "course", 9, 9],
  ["admin", "exam", 4, 0],
  ["client-shared", "client-core", 61, 44],
  ["client-course", "client-core", 77, 70],
  ["client-course", "client-shared", 49, 37],
  ["client-lecture", "client-core", 58, 51],
  ["client-lecture", "client-shared", 36, 30],
  ["client-lecture", "client-course", 21, 19],
  ["client-exam", "client-core", 83, 62],
  ["client-exam", "client-shared", 52, 35],
  ["client-exam", "client-course", 26, 22],
  ["client-exam", "client-lecture", 7, 0],
  ["client-admin", "client-core", 29, 0],
  ["client-admin", "client-shared", 17, 0],
  ["client-admin", "client-course", 6, 0],
];

// File-level references that the code excerpts show. [src file, dst file, line, heuristic]
const PINNED = {
  "lecture->exam": [
    ["src/main/java/demo/lecture/LectureService.java", "src/main/java/demo/exam/ExamService.java", 3, 0],
    ["src/main/java/demo/lecture/LectureService.java", "src/main/java/demo/exam/ExamSession.java", 4, 0],
  ],
  "exam->lecture": [
    ["src/main/java/demo/exam/ExamService.java", "src/main/java/demo/lecture/LectureService.java", 5, 0],
    ["src/main/java/demo/exam/ExamScheduler.java", "src/main/java/demo/lecture/Lecture.java", 7, 0],
    ["src/main/java/demo/exam/ExamExportService.java", "src/main/java/demo/lecture/LectureService.java", 9, 1],
  ],
  "admin->exam": [
    ["src/main/java/demo/admin/AdminExamResource.java", "src/main/java/demo/exam/ExamService.java", 4, 0],
    ["src/main/java/demo/admin/AdminExamResource.java", "src/main/java/demo/exam/ExamSession.java", 5, 0],
  ],
  "course->account": [["src/main/java/demo/course/CourseService.java", "src/main/java/demo/account/AccountService.java", 4, 0]],
  "client-exam->client-lecture": [
    ["src/main/webapp/app/exam/exam-detail.component.ts", "src/main/webapp/app/lecture/lecture.service.ts", 4, 0],
  ],
};

function buildGraph(snapshot, seed) {
  const atHead = snapshot.label === "head";
  const random = mulberry32(seed);
  const present = MODULES.filter((module) => atHead || module.since === "t0").sort((a, b) => a.name.localeCompare(b.name));
  const moduleNames = present.map((module) => module.name);

  const files = [];
  const fileModule = [];
  const perModule = new Map();
  for (const entry of present) {
    const count = atHead ? entry.files : Math.max(4, Math.round(entry.files * 0.78));
    const list = filesOf(entry, count);
    perModule.set(entry.name, list);
    for (const file of list) {
      files.push(file);
      fileModule.push(moduleNames.indexOf(entry.name));
    }
  }
  const order = files.map((file, index) => ({ file, module: fileModule[index] })).sort((a, b) => a.file.localeCompare(b.file));
  const sortedFiles = order.map((entry) => entry.file);
  const sortedModule = order.map((entry) => entry.module);
  const indexOf = new Map(sortedFiles.map((file, index) => [file, index]));

  // A file near the start of its module is used more often than one at the end.
  const pick = (list) => list[Math.min(list.length - 1, Math.floor(Math.pow(random(), 2.2) * list.length))];

  // The resolver of `checky run` writes one row per file pair. A pair that is taken is drawn again
  // from a second stream, so the first stream and every number that comes from it stay as they were.
  const again = mulberry32(seed ^ 0x9e3779b9);
  const taken = new Set();
  const edges = [];
  const add = (from, to, a, b, line, flag) => {
    while (a === b || taken.has(`${a}|${b}`)) {
      a = from[Math.floor(again() * from.length)];
      b = to[Math.floor(again() * to.length)];
    }
    taken.add(`${a}|${b}`);
    edges.push([indexOf.get(a), indexOf.get(b), line, flag]);
  };
  for (const [src, dst, head, t0] of EDGES) {
    const weight = atHead ? head : t0;
    if (weight === 0 || !perModule.has(src) || !perModule.has(dst)) continue;
    const from = perModule.get(src);
    const to = perModule.get(dst);
    const pinned = (PINNED[`${src}->${dst}`] ?? []).filter(([a, b]) => indexOf.has(a) && indexOf.has(b)).slice(0, weight);
    for (const [a, b, line, flag] of pinned) add(from, to, a, b, line, flag);
    for (let i = pinned.length; i < weight; i++) {
      const a = pick(from);
      const b = pick(to);
      add(from, to, a, b, 3 + Math.floor(random() * 38), random() < 0.07 ? 1 : 0);
    }
  }
  // References inside a module. They are part of the attachment and not of the module edges.
  for (const entry of present) {
    const list = perModule.get(entry.name);
    for (let i = 0; i < Math.round(list.length * 1.6); i++) {
      const a = pick(list);
      const b = pick(list);
      if (a !== b) add(list, list, a, b, 3 + Math.floor(random() * 38), 0);
    }
  }
  edges.sort((x, y) => x[0] - y[0] || x[1] - y[1] || x[2] - y[2] || x[3] - y[3]);

  const loc = new Map();
  const complexity = new Map();
  const churn = new Map();
  for (const file of sortedFiles) {
    const lines = 40 + Math.floor(Math.pow(random(), 1.8) * 520);
    loc.set(file, lines);
    complexity.set(file, 2 + Math.floor(lines / 14 + random() * 9));
    churn.set(file, Math.floor(Math.pow(random(), 2.5) * 30));
  }
  const pin = (file, lines, cc, commits) => {
    if (!loc.has(file)) return;
    loc.set(file, lines);
    complexity.set(file, cc);
    churn.set(file, commits);
  };
  pin("src/main/java/demo/exam/ExamService.java", atHead ? 1284 : 760, atHead ? 214 : 121, atHead ? 86 : 41);
  pin("src/main/java/demo/course/CourseResource.java", atHead ? 902 : 811, atHead ? 139 : 128, atHead ? 58 : 63);
  pin("src/main/java/demo/lecture/LectureService.java", 388, 47, atHead ? 29 : 17);
  pin("src/main/webapp/app/exam/exam.service.ts", 271, 33, atHead ? 37 : 12);

  const pairs = new Map();
  for (const [a, b, line, flag] of edges) {
    const src = moduleNames[sortedModule[a]];
    const dst = moduleNames[sortedModule[b]];
    if (src === dst) continue;
    const key = `${src}->${dst}`;
    let entry = pairs.get(key);
    if (!entry) {
      entry = { src, dst, weight: 0, heuristic: 0, samples: [] };
      pairs.set(key, entry);
    }
    entry.weight += 1;
    entry.heuristic += flag;
    entry.samples.push({ src_file: sortedFiles[a], dst_file: sortedFiles[b], line, heuristic: flag === 1 });
  }
  const moduleEdges = [...pairs.values()]
    .sort((x, y) => x.src.localeCompare(y.src) || x.dst.localeCompare(y.dst))
    .map((entry) => {
      const pinnedFirst = PINNED[`${entry.src}->${entry.dst}`] ?? [];
      const isPinned = (sample) => pinnedFirst.some(([a, b, line]) => a === sample.src_file && b === sample.dst_file && line === sample.line);
      const samples = [...entry.samples].sort(
        (x, y) =>
          Number(isPinned(y)) - Number(isPinned(x)) ||
          x.src_file.localeCompare(y.src_file) ||
          x.dst_file.localeCompare(y.dst_file) ||
          x.line - y.line,
      );
      return { src: entry.src, dst: entry.dst, weight: entry.weight, samples: samples.slice(0, 5) };
    });

  const moduleRows = present.map((module) => {
    const list = perModule.get(module.name);
    return { name: module.name, group: module.group, files: list.length, loc: list.reduce((sum, file) => sum + loc.get(file), 0) };
  });
  const heuristic = edges.filter((edge) => edge[3] === 1).length;
  const resolution = {
    resolved: edges.length - heuristic,
    external: Math.round(edges.length * 2.6),
    unresolved: atHead ? 37 : 22,
    heuristic,
    rate: round(edges.length / (edges.length + (atHead ? 37 : 22)), 4),
  };

  return {
    snapshot,
    moduleNames,
    moduleRows,
    moduleEdges,
    perModule,
    files: sortedFiles,
    fileModule: sortedModule,
    edges,
    loc,
    complexity,
    churn,
    resolution,
    crossRefs: moduleEdges.reduce((sum, edge) => sum + edge.weight, 0),
  };
}

/** Modules that are part of a cycle, as sorted lists. */
function cyclesOf(graph) {
  const next = new Map(graph.moduleNames.map((name) => [name, []]));
  for (const edge of graph.moduleEdges) next.get(edge.src).push(edge.dst);
  const reach = (from) => {
    const seen = new Set();
    const stack = [...next.get(from)];
    while (stack.length > 0) {
      const current = stack.pop();
      if (seen.has(current)) continue;
      seen.add(current);
      stack.push(...next.get(current));
    }
    return seen;
  };
  const reached = new Map(graph.moduleNames.map((name) => [name, reach(name)]));
  const done = new Set();
  const cycles = [];
  for (const name of graph.moduleNames) {
    if (done.has(name) || !reached.get(name).has(name)) continue;
    const members = graph.moduleNames.filter((other) => reached.get(name).has(other) && reached.get(other).has(name));
    members.forEach((member) => done.add(member));
    cycles.push(members);
  }
  return cycles;
}

// ---------------------------------------------------------------------------
// E0 and E1: snapshot, commit, graph, churn
// ---------------------------------------------------------------------------

const graphs = { t0: buildGraph(T0, 20250301), head: buildGraph(HEAD, 20261120) };
const graphNotes = {};
const snapshotNotes = {};
const churnNotes = {};

for (const snapshot of [T0, HEAD]) {
  const graph = graphs[snapshot.label];
  const java = graph.files.filter((file) => file.endsWith(".java")).length;
  snapshotNotes[snapshot.label] = note("repo.snapshot", snapshot.label, {
    level: 0,
    summary: `Snapshot ${snapshot.label}: commit ${snapshot.commit.slice(0, 8)} of ${snapshot.date.slice(0, 10)} with ${graph.files.length} source files`,
    subject: [subject("repo", REPO), subject("commit", snapshot.commit)],
    valid_from: snapshot.date,
    payload: {
      label: snapshot.label,
      commit: snapshot.commit,
      date: snapshot.date,
      files: graph.files.length,
      by_language: { java: { files: java, bytes: java * 6100 }, typescript: { files: graph.files.length - java, bytes: (graph.files.length - java) * 3900 } },
      by_role: { production: graph.files.length, test: Math.round(graph.files.length * 0.6) },
    },
    locator: { commit: snapshot.commit, path: null, start: null, end: null, url: `https://github.com/${GITHUB}/tree/${snapshot.commit}` },
    frame: snapshot.frame,
    thinker: "feeder.git",
  });

  const cycles = cyclesOf(graph);
  graphNotes[snapshot.label] = note("code.dependency_graph", snapshot.label, {
    level: 1,
    summary: `Dependency graph of ${snapshot.label}: ${graph.files.length} files, ${graph.edges.length.toLocaleString("en-US")} references, ${graph.moduleRows.length} modules`,
    subject: [subject("repo", REPO)],
    valid_from: snapshot.date,
    payload: { commit: snapshot.commit, modules: graph.moduleRows, module_edges: graph.moduleEdges, resolution: graph.resolution },
    frame: snapshot.frame,
    thinker: "model.dependencies",
    has_attachment: true,
  });
  attachments.set(graphNotes[snapshot.label].id, {
    files: graph.files,
    file_module: graph.fileModule,
    modules: graph.moduleNames,
    edges: graph.edges,
    test_edges: [],
  });
  relate(graphNotes[snapshot.label], snapshotNotes[snapshot.label], "derived_from");
  graph.cycles = cycles;
}

const commitNote = note("git.commit", HEAD.commit, {
  level: 0,
  summary: "Commit 4f2a9c1e: Add exam hook to lecture service",
  subject: [subject("commit", HEAD.commit)],
  time_model: "event",
  payload: {
    sha: HEAD.commit,
    author_name: "Sample Author",
    author_key: "a1b2c3d4e5f6",
    author_date: HEAD.date,
    subject: "Add exam hook to lecture service",
    body: "",
    pr_number: 412,
    trailers: [],
    files: [
      { path: "src/main/java/demo/exam/ExamService.java", added: 31, deleted: 2 },
      { path: "src/main/java/demo/lecture/LectureService.java", added: 10, deleted: 0 },
    ],
    n_files: 2,
    is_merge: false,
  },
  locator: { commit: HEAD.commit, path: null, start: null, end: null, url: `https://github.com/${GITHUB}/commit/${HEAD.commit}` },
  frame: "repo",
  thinker: "feeder.git",
});

for (const snapshot of [T0, HEAD]) {
  const atHead = snapshot.label === "head";
  const from = atHead ? "2025-03-01" : "2023-09-01";
  const commits = atHead ? 4812 : 3105;
  churnNotes[snapshot.label] = note("history.churn", snapshot.label, {
    level: 1,
    summary: `Churn from ${from} to ${snapshot.date.slice(0, 10)}: ${commits.toLocaleString("en-US")} commits changed ${graphs[snapshot.label].files.length - 14} files`,
    subject: [subject("repo", REPO)],
    valid_from: snapshot.date,
    payload: { window_from: from, window_to: snapshot.date.slice(0, 10), commits, files: graphs[snapshot.label].files.length - 14 },
    frame: snapshot.frame,
    thinker: "model.history",
    has_attachment: true,
    omitted_sources: { "git.commit": commits - (atHead ? 1 : 0) },
  });
  if (atHead) relate(churnNotes.head, commitNote, "derived_from");
}

// ---------------------------------------------------------------------------
// E2: metrics
// ---------------------------------------------------------------------------

const metricNotes = { t0: new Map(), head: new Map() };

function metric(snapshot, name, scope, ref, value, extra = {}) {
  const structure = !["module.complexity", "module.churn_12m", "file.complexity", "file.loc", "file.churn_12m", "file.hotspot"].includes(name);
  const source = structure ? graphNotes[snapshot.label] : churnNotes[snapshot.label];
  const short = name.split(".")[1].replace(/_/g, " ");
  const summary =
    scope === "file_table"
      ? `Table ${name} at ${snapshot.label}: one value for each of ${value} production files`
      : `${scope === "module" ? `Module ${ref}` : "Repository"} at ${snapshot.label}: ${short} ${value}${extra.unit ? ` ${extra.unit}` : ""}`;
  const item = note("metric.value", `${snapshot.label}|${name}|${ref}`, {
    level: 2,
    summary,
    subject: [scope === "module" ? subject("module", ref) : subject("repo", REPO)],
    valid_from: snapshot.date,
    payload: { metric: name, scope, value, unit: extra.unit ?? "", details: extra.details ?? {} },
    frame: snapshot.frame,
    thinker: structure ? "metric.structure" : "metric.change",
    has_attachment: scope === "file_table",
  });
  relate(item, source, "derived_from");
  metricNotes[snapshot.label].set(`${name}|${ref}`, item);
  return item;
}

for (const snapshot of [T0, HEAD]) {
  const graph = graphs[snapshot.label];
  const inCycle = new Set(graph.cycles.flat());
  for (const row of graph.moduleRows) {
    const ca = new Set(graph.moduleEdges.filter((edge) => edge.dst === row.name).map((edge) => edge.src)).size;
    const ce = new Set(graph.moduleEdges.filter((edge) => edge.src === row.name).map((edge) => edge.dst)).size;
    const files = graph.perModule.get(row.name);
    metric(snapshot, "module.fan_in", "module", row.name, ca, { unit: "modules" });
    metric(snapshot, "module.fan_out", "module", row.name, ce, { unit: "modules" });
    metric(snapshot, "module.instability", "module", row.name, ca + ce === 0 ? 0 : round(ce / (ca + ce)), { details: { ca, ce } });
    metric(snapshot, "module.loc", "module", row.name, row.loc, { unit: "lines" });
    metric(snapshot, "module.files", "module", row.name, row.files, { unit: "files" });
    metric(snapshot, "module.in_cycle", "module", row.name, inCycle.has(row.name) ? 1 : 0);
    metric(snapshot, "module.complexity", "module", row.name, files.reduce((sum, file) => sum + graph.complexity.get(file), 0));
    metric(snapshot, "module.churn_12m", "module", row.name, files.reduce((sum, file) => sum + graph.churn.get(file), 0), { unit: "commits" });
  }
  metric(snapshot, "repo.modules", "repo", REPO, graph.moduleRows.length, { unit: "modules" });
  metric(snapshot, "repo.module_edges", "repo", REPO, graph.moduleEdges.length, { unit: "edges" });
  metric(snapshot, "repo.cross_module_refs", "repo", REPO, graph.crossRefs, { unit: "references" });
  metric(snapshot, "repo.cycle_count", "repo", REPO, graph.cycles.length, { unit: "cycles" });
  metric(snapshot, "repo.file_cycle_count", "repo", REPO, snapshot.label === "head" ? 4 : 3, { unit: "cycles" });
  metric(snapshot, "repo.resolution_rate", "repo", REPO, graph.resolution.rate);
  metric(snapshot, "repo.files", "repo", REPO, graph.files.length, { unit: "files" });
  metric(snapshot, "repo.loc", "repo", REPO, graph.moduleRows.reduce((sum, module) => sum + module.loc, 0), { unit: "lines" });
  for (const name of ["file.fan_in", "file.reach", "file.complexity", "file.loc", "file.churn_12m", "file.hotspot"]) {
    metric(snapshot, name, "file_table", name, graph.files.length);
  }
}

const headMetric = (name, ref) => metricNotes.head.get(`${name}|${ref}`);
const headValue = (name, ref) => headMetric(name, ref).payload.value;

// ---------------------------------------------------------------------------
// Decisions and drift (kinds of stage 3, so the related notes of a finding can be shown)
// ---------------------------------------------------------------------------

const rule = note("rule", "admin-not-on-exam", {
  level: 0,
  summary: "Rule admin-not-on-exam: the admin module must not depend on the exam module",
  subject: [subject("rule", "admin-not-on-exam")],
  time_model: "decision",
  valid_from: "2024-06-12T00:00:00Z",
  payload: {
    rule_id: "admin-not-on-exam",
    title: "Admin does not depend on exam",
    type: "forbidden_dependency",
    description: "Administration screens read exam data through the course module only.",
    origin: "documented",
    source_path: "docs/architecture/module-rules.md",
    approximation: "Checked on imports. The original text speaks of any use.",
    params: { from: "admin", to: "exam" },
  },
  locator: {
    commit: HEAD.commit,
    path: "docs/architecture/module-rules.md",
    start: 21,
    end: 24,
    url: blobUrl(HEAD.commit, "docs/architecture/module-rules.md", 21, 24),
  },
  frame: "repo",
  thinker: "feeder.rules",
});

const adr = note("adr", "adr-0004", {
  level: 0,
  summary: "ADR 0004: exam reads lecture data through course, not through lecture",
  subject: [subject("adr", "adr-0004")],
  time_model: "decision",
  valid_from: "2024-02-05T00:00:00Z",
  payload: {
    adr_id: "adr-0004",
    title: "Exam reads lecture data through course",
    origin: "documented",
    adr_status: "accepted",
    date: "2024-02-05",
    context: "Exam and lecture are released by two teams.",
    decision: "Exam asks course for lecture data. It does not import lecture.",
    consequences: "Course carries the lecture title in its own model.",
    sources: [],
    path: "docs/adr/0004-exam-reads-lecture-through-course.md",
    model: "",
  },
  locator: {
    commit: HEAD.commit,
    path: "docs/adr/0004-exam-reads-lecture-through-course.md",
    start: 1,
    end: 22,
    url: blobUrl(HEAD.commit, "docs/adr/0004-exam-reads-lecture-through-course.md", 1, 22),
  },
  frame: "repo",
  thinker: "feeder.adr",
});

function driftItem(key, type, title, direction, magnitude, measures, moduleNames, selectors, locations = []) {
  const item = note("drift.item", key, {
    level: 2,
    summary: title,
    subject: moduleNames.length > 0 ? modules(...moduleNames) : [subject("repo", REPO)],
    payload: {
      type,
      title,
      from_commit: T0.commit,
      to_commit: HEAD.commit,
      direction,
      magnitude,
      measures,
      modules: moduleNames,
      graph_selectors: selectors,
      locations,
      changes: [],
    },
    frame: PAIR.frame,
    thinker: "drift.diff",
  });
  relate(item, graphNotes.t0, "derived_from");
  relate(item, graphNotes.head, "derived_from");
  return item;
}

const drift = {
  examLecture: driftItem("new_usage|exam->lecture", "new_usage", "New usage: exam now uses lecture (3 references)", "neutral", 0.21, { src: "exam", dst: "lecture", weight_after: 3 }, ["exam", "lecture"], ["exam->lecture"], [
    { path: "src/main/java/demo/exam/ExamService.java", start: 5, end: 5, role: "new import" },
  ]),
  adminExam: driftItem("new_usage|admin->exam", "new_usage", "New usage: admin now uses exam (4 references)", "neutral", 0.24, { src: "admin", dst: "exam", weight_after: 4 }, ["admin", "exam"], ["admin->exam"], [
    { path: "src/main/java/demo/admin/AdminExamResource.java", start: 4, end: 5, role: "new import" },
  ]),
  clientExamLecture: driftItem("new_usage|client-exam->client-lecture", "new_usage", "New usage: client-exam now uses client-lecture (7 references)", "neutral", 0.3, { src: "client-exam", dst: "client-lecture", weight_after: 7 }, ["client-exam", "client-lecture"], ["client-exam->client-lecture"], [
    { path: "src/main/webapp/app/exam/exam-detail.component.ts", start: 4, end: 4, role: "new import" },
  ]),
  cycle: driftItem("cycle_added|exam+lecture", "cycle_added", "New cycle between exam and lecture", "worse", 0.82, { modules: ["exam", "lecture"] }, ["exam", "lecture"], ["exam->lecture", "lecture->exam"]),
};

const verdict = note("drift.verdict", "new_usage|exam->lecture", {
  level: 3,
  summary: "The new use of lecture in exam goes against ADR 0004",
  subject: modules("exam", "lecture"),
  confidence: 0.74,
  payload: { drift_item: drift.examLecture.id, verdict: "against_goal", confidence: 0.74, basis: [adr.id], against_derived_adr: false, model: "llm-large" },
  frame: PAIR.frame,
  thinker: "classify.drift",
});
relate(verdict, drift.examLecture, "derived_from");
relate(verdict, adr, "evidence");
relate(verdict, adr, "violates");

// ---------------------------------------------------------------------------
// E0 code spans and E2 findings
// ---------------------------------------------------------------------------

const CODE = {
  lectureImports: `package demo.lecture;

import demo.exam.ExamService;
import demo.exam.ExamSession;
import org.springframework.stereotype.Service;

@Service
public class LectureService {

    private final ExamService examService;

    public LectureService(ExamService examService) {
        this.examService = examService;
    }
`,
  examImports: `package demo.exam;

import demo.core.Clock;
import demo.course.CourseService;
import demo.lecture.LectureService;
import demo.notification.NotificationService;
import org.springframework.stereotype.Service;

@Service
public class ExamService {

    private final LectureService lectureService;
`,
  examTitle: `    public ExamSummary summarise(Exam exam) {
        String title = lectureService.findTitle(exam.getLectureId());
        return new ExamSummary(exam.getId(), title, exam.getStart(), exam.getEnd());
    }
`,
  examGrade: `    public Grade gradeSubmission(Submission submission, GradingKey key, boolean late) {
        int points = 0;
        for (Answer answer : submission.getAnswers()) {
            Question question = answer.getQuestion();
            if (question.isBonus() && !key.allowsBonus()) {
                continue;
            }
            if (question.getType() == QuestionType.CHOICE) {
                points += answer.isCorrect() ? question.getPoints() : 0;
            } else if (question.getType() == QuestionType.TEXT) {
                points += key.pointsFor(answer.getReview());
            } else if (question.getType() == QuestionType.CODE && answer.getBuild() != null) {
                points += answer.getBuild().passed() ? question.getPoints() : question.getPoints() / 2;
            }
        }
        if (late && !key.acceptsLate()) {
            points = Math.max(0, points - key.latePenalty());
        }
        return key.gradeFor(points);
    }
`,
  adminExam: `package demo.admin;

import demo.core.Paging;
import demo.exam.ExamService;
import demo.exam.ExamSession;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class AdminExamResource {

    private final ExamService examService;
`,
  courseResource: `    @PutMapping("/courses/{id}")
    public CourseDto update(@PathVariable long id, @RequestBody CourseDto dto, Principal principal) {
        Course course = courseService.find(id);
        if (!accountService.mayEdit(principal, course)) {
            throw new AccessDenied(id);
        }
        if (dto.getStart() != null && dto.getEnd() != null && dto.getStart().isAfter(dto.getEnd())) {
            throw new InvalidPeriod(dto.getStart(), dto.getEnd());
        }
        if (dto.isArchived() && !course.isArchived()) {
            courseService.archive(course);
        } else if (!dto.isArchived() && course.isArchived()) {
            courseService.restore(course);
        }
        return mapper.toDto(courseService.save(course, dto));
    }
`,
  courseImports: `package demo.course;

import demo.account.Account;
import demo.account.AccountService;
import demo.core.Clock;
import org.springframework.stereotype.Service;
`,
  clientExamService: `import { HttpClient } from '@angular/common/http';
import { Injectable } from '@angular/core';
import { Observable } from 'rxjs';

import { ExamSummary } from './exam.model';

@Injectable({ providedIn: 'root' })
export class ExamService {
    constructor(private http: HttpClient) {}

    summary(id: number): Observable<ExamSummary> {
        return this.http.get<ExamSummary>(\`api/exams/\${id}/summary\`);
    }
`,
  examRest: `    @GetMapping("/exams/{id}/summary")
    public ExamSummary summary(@PathVariable long id) {
        return summarise(find(id));
    }
`,
  clientExamDetail: `import { Component, inject } from '@angular/core';

import { CourseService } from '../course/course.service';
import { LectureService } from '../lecture/lecture.service';
import { ExamService } from './exam.service';

@Component({ selector: 'app-exam-detail', templateUrl: './exam-detail.component.html' })
export class ExamDetailComponent {
    private lectures = inject(LectureService);
`,
  exportBlock: `        StringBuilder csv = new StringBuilder();
        csv.append("id;title;start;end;participants\\n");
        for (Row row : rows) {
            csv.append(row.getId()).append(';');
            csv.append(escape(row.getTitle())).append(';');
            csv.append(format(row.getStart())).append(';');
            csv.append(format(row.getEnd())).append(';');
            csv.append(row.getParticipants()).append('\\n');
        }
        return csv.toString().getBytes(StandardCharsets.UTF_8);
`,
};

const spanNotes = new Map();

function span(snapshot, file, start, text, role) {
  const key = `${snapshot.label}|${file}|${start}`;
  const known = spanNotes.get(key);
  if (known) return known;
  const end = start + text.replace(/\n$/, "").split("\n").length - 1;
  const url = blobUrl(snapshot.commit, file, start, end);
  const item = note("code.span", key, {
    level: 0,
    summary: `${file.split("/").at(-1)} lines ${start} to ${end}: ${role}`,
    subject: [subject("file", file)],
    valid_from: snapshot.date,
    payload: { path: file, start, end, text, language: file.endsWith(".java") ? "java" : "typescript", commit: snapshot.commit, url, role },
    locator: { commit: snapshot.commit, path: file, start, end, url },
    frame: snapshot.frame,
    thinker: "evidence.spans",
  });
  spanNotes.set(key, item);
  return item;
}

const J = "src/main/java/demo";
const W = "src/main/webapp/app";

/**
 * Candidates at head. reach, activity and confidence are the factors of the ranking; null means
 * the factor could not be computed and falls back to the default of config/ranking.yaml.
 */
const SEVERITY = {
  rule_violation: 1.0,
  "cycle.module": 0.9,
  hotspot: 0.7,
  hidden_coupling: 0.6,
  hub: 0.5,
  unstable_dependency: 0.5,
  new_usage: 0.5,
  scanner: 0.5,
  oversized_component: 0.4,
  duplicates: 0.4,
  knowledge_island: 0.4,
};

const HEAD_FINDINGS = [
  {
    detector: "rule_violation",
    category: "architecture",
    key: "rule_violation:admin|exam",
    title: "admin depends on exam against the rule admin-not-on-exam",
    summary: "The module admin uses exam at 4 places although the rule admin-not-on-exam forbids it",
    modules: ["admin", "exam"],
    files: [`${J}/admin/AdminExamResource.java`],
    measures: { rule: "admin-not-on-exam", references: 4, files: 1 },
    selectors: ["admin->exam"],
    spans: [[`${J}/admin/AdminExamResource.java`, 1, CODE.adminExam, "import that breaks the rule"]],
    metrics: [["module.fan_out", "admin"]],
    reach: 0.71,
    activity: 0.83,
    confidence: 1.0,
    thinker: "detector.rules",
    violates: rule,
    derived: [drift.adminExam],
  },
  {
    detector: "cycle.module",
    category: "architecture",
    key: "cycle.module:exam|lecture",
    title: "Cycle between lecture and exam",
    summary: "Cycle between the modules lecture and exam over 14 references",
    modules: ["lecture", "exam"],
    files: [`${J}/lecture/LectureService.java`, `${J}/exam/ExamService.java`, `${J}/exam/ExamScheduler.java`, `${J}/exam/ExamExportService.java`],
    measures: { references: 14, modules: 2, weakest_edge: "exam->lecture", weakest_edge_references: 3 },
    selectors: ["lecture->exam", "exam->lecture"],
    spans: [
      [`${J}/lecture/LectureService.java`, 1, CODE.lectureImports, "import that closes the cycle"],
      [`${J}/exam/ExamService.java`, 1, CODE.examImports, "import on the weakest edge of the cycle"],
      [`${J}/exam/ExamService.java`, 52, CODE.examTitle, "call that reads the lecture title"],
    ],
    metrics: [["module.in_cycle", "exam"], ["module.in_cycle", "lecture"], ["repo.cycle_count", REPO]],
    reach: 0.93,
    activity: 0.88,
    confidence: 0.93,
    thinker: "detector.structure",
    derived: [drift.cycle],
  },
  {
    detector: "hotspot",
    category: "change_risk",
    key: `hotspot:${J}/exam/ExamService.java`,
    title: "Hotspot ExamService.java",
    summary: "ExamService.java changed in 86 commits in twelve months and has a complexity of 214",
    modules: ["exam"],
    files: [`${J}/exam/ExamService.java`],
    measures: { commits_12m: 86, complexity: 214, loc: 1284, hotspot: 0.99, churn_percentile: 0.99, complexity_percentile: 1.0 },
    selectors: [],
    spans: [[`${J}/exam/ExamService.java`, 118, CODE.examGrade, "most complex function, complexity 31"]],
    metrics: [["file.hotspot", "file.hotspot"], ["file.churn_12m", "file.churn_12m"], ["file.complexity", "file.complexity"]],
    reach: 0.97,
    activity: 0.99,
    confidence: 1.0,
    thinker: "detector.change",
    details: { top_functions: [{ name: "gradeSubmission", start: 118, end: 137, complexity: 31 }, { name: "schedule", start: 204, end: 251, complexity: 22 }] },
  },
  {
    detector: "hotspot",
    category: "change_risk",
    key: `hotspot:${J}/course/CourseResource.java`,
    title: "Hotspot CourseResource.java",
    summary: "CourseResource.java changed in 58 commits in twelve months and has a complexity of 139",
    modules: ["course"],
    files: [`${J}/course/CourseResource.java`],
    measures: { commits_12m: 58, complexity: 139, loc: 902, hotspot: 0.96, churn_percentile: 0.98, complexity_percentile: 0.98 },
    selectors: [],
    spans: [[`${J}/course/CourseResource.java`, 88, CODE.courseResource, "most complex function, complexity 24"]],
    metrics: [["file.hotspot", "file.hotspot"]],
    reach: 0.64,
    activity: 0.98,
    confidence: 1.0,
    thinker: "detector.change",
    details: { top_functions: [{ name: "update", start: 88, end: 103, complexity: 24 }] },
  },
  {
    detector: "hidden_coupling",
    category: "change_risk",
    key: `hidden_coupling:${J}/exam/ExamService.java|${W}/exam/exam.service.ts`,
    title: "ExamService.java and exam.service.ts change together",
    summary: "ExamService.java and exam.service.ts changed together in 23 commits and have no static reference",
    modules: ["exam", "client-exam"],
    files: [`${J}/exam/ExamService.java`, `${W}/exam/exam.service.ts`],
    measures: { shared_commits: 23, share: 0.62, static_edge: false },
    selectors: [],
    spans: [
      [`${J}/exam/ExamService.java`, 64, CODE.examRest, "server side of the shared changes"],
      [`${W}/exam/exam.service.ts`, 1, CODE.clientExamService, "client side of the shared changes"],
    ],
    metrics: [],
    reach: 0.9,
    activity: 0.95,
    confidence: 0.86,
    thinker: "detector.change",
  },
  {
    detector: "hub",
    category: "architecture",
    key: "hub:course",
    title: "course is a hub",
    summary: "The module course is used by 4 modules and uses 2 modules itself",
    modules: ["course"],
    files: [],
    measures: { fan_in: headValue("module.fan_in", "course"), fan_out: headValue("module.fan_out", "course"), neighbours: ["account", "admin", "assessment", "core", "exam", "lecture"] },
    selectors: ["lecture->course", "exam->course", "assessment->course", "admin->course", "course->core", "course->account"],
    spans: [],
    metrics: [["module.fan_in", "course"], ["module.fan_out", "course"]],
    reach: 0.86,
    activity: 0.77,
    confidence: 0.97,
    thinker: "detector.structure",
  },
  {
    detector: "unstable_dependency",
    category: "architecture",
    key: "unstable_dependency:exam|lecture",
    title: "exam depends on lecture, which is less stable",
    summary: `The module exam (instability ${headValue("module.instability", "exam")}) depends on lecture (instability ${headValue("module.instability", "lecture")})`,
    modules: ["exam", "lecture"],
    files: [`${J}/exam/ExamService.java`],
    measures: {
      instability: headValue("module.instability", "exam"),
      instability_of_dependency: headValue("module.instability", "lecture"),
      unstable_share: 0.2,
      references: 3,
    },
    selectors: ["exam->lecture"],
    spans: [[`${J}/exam/ExamService.java`, 1, CODE.examImports, "import on the weakest edge of the cycle"]],
    metrics: [["module.instability", "exam"], ["module.instability", "lecture"]],
    reach: 0.86,
    activity: 0.6,
    confidence: 0.97,
    thinker: "detector.structure",
  },
  {
    detector: "new_usage",
    category: "architecture",
    key: "new_usage:client-exam|client-lecture",
    title: "client-exam uses client-lecture for the first time",
    summary: "The module client-exam uses client-lecture at 7 places. At t0 there was no such reference",
    modules: ["client-exam", "client-lecture"],
    files: [`${W}/exam/exam-detail.component.ts`],
    measures: { weight_after: 7, weight_before: 0 },
    selectors: ["client-exam->client-lecture"],
    spans: [[`${W}/exam/exam-detail.component.ts`, 1, CODE.clientExamDetail, "first import of client-lecture"]],
    metrics: [],
    reach: 0.48,
    activity: null,
    confidence: 1.0,
    thinker: "detector.usage",
    derived: [drift.clientExamLecture],
  },
  {
    detector: "oversized_component",
    category: "architecture",
    key: "oversized_component:exam",
    title: "exam is much larger than the other modules",
    summary: `The module exam has ${headValue("module.loc", "exam").toLocaleString("en-US")} lines, more than any other module`,
    modules: ["exam"],
    files: [],
    measures: { loc: headValue("module.loc", "exam"), files: headValue("module.files", "exam"), percentile: 1.0, median_loc: 4630 },
    selectors: [],
    spans: [],
    metrics: [["module.loc", "exam"], ["module.files", "exam"]],
    reach: 0.93,
    activity: 0.91,
    confidence: 1.0,
    thinker: "detector.structure",
  },
  {
    detector: "duplicates",
    category: "change_risk",
    key: `duplicates:${J}/exam/ExamExportService.java|${J}/lecture/LectureExportService.java`,
    title: "Same block in LectureExportService.java and ExamExportService.java",
    summary: "10 lines with 184 tokens appear in LectureExportService.java and in ExamExportService.java",
    modules: ["lecture", "exam"],
    files: [`${J}/lecture/LectureExportService.java`, `${J}/exam/ExamExportService.java`],
    measures: { tokens: 184, lines: 10, copies: 2 },
    selectors: [],
    spans: [
      [`${J}/lecture/LectureExportService.java`, 40, CODE.exportBlock, "first copy"],
      [`${J}/exam/ExamExportService.java`, 61, CODE.exportBlock, "second copy"],
    ],
    metrics: [],
    reach: 0.41,
    activity: 0.52,
    confidence: 1.0,
    thinker: "detector.change",
  },
  {
    detector: "knowledge_island",
    category: "change_risk",
    key: `knowledge_island:${J}/exam/ExamService.java`,
    title: "ExamService.java is changed by one person",
    summary: "91% of the changes to ExamService.java in twelve months come from one author",
    modules: ["exam"],
    files: [`${J}/exam/ExamService.java`],
    measures: { top_share: 0.91, authors: 3, commits_12m: 86 },
    selectors: [],
    spans: [],
    metrics: [["file.churn_12m", "file.churn_12m"]],
    reach: 0.97,
    activity: 0.99,
    confidence: 1.0,
    thinker: "detector.change",
  },
  {
    detector: "scanner",
    category: "security",
    key: "scanner:sample",
    title: "No scanner result for this snapshot",
    summary: "Security was not analysed: no scanner result (SARIF) was given for this snapshot",
    modules: [],
    files: [],
    measures: {},
    selectors: [],
    spans: [],
    metrics: [],
    reach: null,
    activity: null,
    confidence: null,
    thinker: "detector.scanner",
    notAnalysed: true,
    details: { reason: "no SARIF file in the configuration" },
  },
];

const T0_FINDINGS = [
  {
    detector: "hotspot",
    category: "change_risk",
    key: `hotspot:${J}/course/CourseResource.java`,
    title: "Hotspot CourseResource.java",
    summary: "CourseResource.java changed in 63 commits in twelve months and has a complexity of 128",
    modules: ["course"],
    files: [`${J}/course/CourseResource.java`],
    measures: { commits_12m: 63, complexity: 128, loc: 811, hotspot: 0.98, churn_percentile: 0.99, complexity_percentile: 0.99 },
    selectors: [],
    spans: [[`${J}/course/CourseResource.java`, 81, CODE.courseResource, "most complex function, complexity 22"]],
    metrics: [],
    reach: 0.66,
    activity: 0.99,
    confidence: 1.0,
    thinker: "detector.change",
  },
  {
    detector: "hub",
    category: "architecture",
    key: "hub:course",
    title: "course is a hub",
    summary: "The module course is used by 4 modules and uses 2 modules itself",
    modules: ["course"],
    files: [],
    measures: { fan_in: 4, fan_out: 2, neighbours: ["account", "admin", "assessment", "core", "exam", "lecture"] },
    selectors: ["lecture->course", "exam->course", "assessment->course", "admin->course", "course->core", "course->account"],
    spans: [],
    metrics: [],
    reach: 0.84,
    activity: 0.8,
    confidence: 0.98,
    thinker: "detector.structure",
  },
  {
    detector: "oversized_component",
    category: "architecture",
    key: "oversized_component:exam",
    title: "exam is much larger than the other modules",
    summary: "The module exam has more lines than any other module",
    modules: ["exam"],
    files: [],
    measures: { files: 32, percentile: 1.0 },
    selectors: [],
    spans: [],
    metrics: [],
    reach: 0.9,
    activity: 0.72,
    confidence: 1.0,
    thinker: "detector.structure",
  },
  {
    detector: "scanner",
    category: "security",
    key: "scanner:sample",
    title: "No scanner result for this snapshot",
    summary: "Security was not analysed: no scanner result (SARIF) was given for this snapshot",
    modules: [],
    files: [],
    measures: {},
    selectors: [],
    spans: [],
    metrics: [],
    reach: null,
    activity: null,
    confidence: null,
    thinker: "detector.scanner",
    notAnalysed: true,
    details: { reason: "no SARIF file in the configuration" },
  },
];

const MISSING_VALUE = 0.5;

function buildFindings(snapshot, list) {
  const scored = list.map((finding) => {
    const severity = SEVERITY[finding.detector];
    const missing = [];
    if (finding.reach === null) missing.push("reach");
    if (finding.activity === null) missing.push("activity");
    if (finding.confidence === null) missing.push("confidence");
    const factors = {
      severity,
      reach: finding.reach ?? MISSING_VALUE,
      activity: finding.activity ?? MISSING_VALUE,
      confidence: finding.confidence ?? MISSING_VALUE,
    };
    const score = round(factors.severity * factors.reach * factors.activity * factors.confidence, 4);
    return { finding, factors, missing, score };
  });
  scored.sort((a, b) => b.score - a.score || b.factors.severity - a.factors.severity || a.finding.key.localeCompare(b.finding.key));

  return scored.map(({ finding, factors, missing, score }, index) => {
    const rank = index + 1;
    const subjects = finding.modules.length > 0 ? modules(...finding.modules) : [subject("repo", REPO)];
    const locations = finding.spans.map(([file, start, text, role]) => ({
      path: file,
      start,
      end: start + text.replace(/\n$/, "").split("\n").length - 1,
      role,
    }));
    const candidate = note("finding.candidate", `${snapshot.label}|${finding.key}`, {
      level: 2,
      summary: finding.summary,
      subject: subjects,
      valid_from: snapshot.date,
      payload: {
        detector: finding.detector,
        category: finding.category,
        title: finding.title,
        measures: finding.measures,
        locations,
        graph_selectors: finding.selectors,
        modules: finding.modules,
        files: finding.files,
        analysis_status: finding.notAnalysed ? "not_analysed" : "analysed",
        details: finding.details ?? {},
      },
      frame: snapshot.frame,
      finding_key: finding.key,
      thinker: finding.thinker,
    });
    if (finding.notAnalysed) {
      relate(candidate, snapshotNotes[snapshot.label], "derived_from");
    } else {
      relate(candidate, finding.detector === "hotspot" || finding.detector === "hidden_coupling" || finding.detector === "knowledge_island" ? churnNotes[snapshot.label] : graphNotes[snapshot.label], "derived_from");
    }
    for (const selector of finding.selectors) relate(candidate, graphNotes[snapshot.label], "evidence", selector);
    for (const [name, ref] of finding.metrics) relate(candidate, metricNotes[snapshot.label].get(`${name}|${ref}`), "derived_from");
    for (const [file, start, text, role] of finding.spans) relate(candidate, span(snapshot, file, start, text, role), "evidence");
    for (const source of finding.derived ?? []) relate(candidate, source, "derived_from");
    if (finding.violates) relate(candidate, finding.violates, "violates");

    const ranked = note("finding.ranked", `${snapshot.label}|${finding.key}`, {
      level: 2,
      summary: `Rank ${rank} of ${scored.length}: ${finding.title}, score ${score.toFixed(2)}`,
      subject: subjects,
      valid_from: snapshot.date,
      confidence: factors.confidence,
      payload: { finding: candidate.id, finding_key: finding.key, detector: finding.detector, title: finding.title, rank, score, factors, missing },
      frame: snapshot.frame,
      finding_key: finding.key,
      thinker: "rank.findings",
    });
    relate(ranked, candidate, "derived_from");
    if (!missing.includes("activity")) relate(ranked, churnNotes[snapshot.label], "derived_from");
    if (!missing.includes("reach")) relate(ranked, metricNotes[snapshot.label].get("file.reach|file.reach"), "derived_from");
    return { ...finding, rank, score, factors, missing, candidate, ranked };
  });
}

const headFindings = buildFindings(HEAD, HEAD_FINDINGS);
const t0Findings = buildFindings(T0, T0_FINDINGS);
const byKey = new Map(headFindings.map((finding) => [finding.key, finding]));
const spanOf = (file, start) => spanNotes.get(`head|${file}|${start}`);

// One relation of the kind the first sample had: the commit that added the edge.
relate(byKey.get("cycle.module:exam|lecture").candidate, commitNote, "relates_to", "", 0.8);
relate(byKey.get("cycle.module:exam|lecture").candidate, adr, "violates");

// ---------------------------------------------------------------------------
// Decision model and LLM: triage and judgment
// ---------------------------------------------------------------------------

const TRIAGE = {
  "rule_violation:admin|exam": [0.97, 0.9, 0.88],
  "cycle.module:exam|lecture": [0.91, 0.84, 0.77],
  [`hotspot:${J}/exam/ExamService.java`]: [0.94, 0.81, 0.8],
  [`hidden_coupling:${J}/exam/ExamService.java|${W}/exam/exam.service.ts`]: [0.58, 0.44, 0.52],
  "hub:course": [0.72, 0.55, 0.61],
  [`hotspot:${J}/course/CourseResource.java`]: [0.88, 0.7, 0.74],
  "unstable_dependency:exam|lecture": [0.49, 0.38, 0.45],
  "oversized_component:exam": [0.8, 0.5, 0.66],
  [`knowledge_island:${J}/exam/ExamService.java`]: [0.83, 0.62, 0.7],
  "new_usage:client-exam|client-lecture": [0.66, 0.4, 0.5],
  [`duplicates:${J}/exam/ExamExportService.java|${J}/lecture/LectureExportService.java`]: [0.9, 0.35, 0.8],
};

const triageNotes = new Map();
for (const finding of headFindings) {
  const values = TRIAGE[finding.key];
  if (!values) continue;
  const [plausible, severityScore, severityConfidence] = values;
  const item = note("finding.triage", `head|${finding.key}`, {
    level: 2,
    summary: `${finding.title}: plausible with probability ${plausible.toFixed(2)}, severity ${severityScore.toFixed(2)}`,
    subject: finding.candidate.subject,
    confidence: plausible,
    payload: { finding: finding.ranked.id, plausible, severity_score: severityScore, severity_confidence: severityConfidence, model: "decision-small" },
    frame: HEAD.frame,
    finding_key: finding.key,
    thinker: "triage.findings",
  });
  relate(item, finding.ranked, "derived_from");
  triageNotes.set(finding.key, item);
}

const JUDGMENTS = [
  {
    key: "rule_violation:admin|exam",
    verdict: "confirmed",
    confidence: "high",
    summary: "The admin resource imports two exam classes. Move the two calls behind the course module.",
    claim: "AdminExamResource imports ExamService and ExamSession directly, which the rule admin-not-on-exam forbids.",
    impact: "Every change of the exam service can break the administration screens, and the two teams must release together.",
    action: "Add the two read calls to the course module and let AdminExamResource use them.",
    evidence: [[`${J}/admin/AdminExamResource.java`, 1, "import demo.exam.ExamService;"]],
    rule: true,
  },
  {
    key: "cycle.module:exam|lecture",
    verdict: "confirmed",
    confidence: "high",
    summary: "The cycle blocks separate releases of exam. Cut the edge from exam to lecture first.",
    claim: "The exam module uses the lecture module at three places, and the call in ExamService only reads the lecture title.",
    impact: "A change in lecture can break exam, so the two modules cannot be released separately.",
    action: "Pass the lecture title into exam as a value and remove the three references.",
    evidence: [
      [`${J}/lecture/LectureService.java`, 1, "import demo.exam.ExamService;"],
      [`${J}/exam/ExamService.java`, 52, "String title = lectureService.findTitle(exam.getLectureId());"],
    ],
    onCandidate: true,
  },
  {
    key: `hotspot:${J}/exam/ExamService.java`,
    verdict: "confirmed",
    confidence: "medium",
    summary: "ExamService mixes grading rules for three question types in one function. Split gradeSubmission by question type.",
    claim: "gradeSubmission decides the points for choice, text and code questions and also applies the late penalty.",
    impact: "A new question type or a new penalty rule changes the same function, so unrelated grading rules can break each other.",
    action: "Move the points of each question type into its own class and keep the late penalty in one place.",
    evidence: [[`${J}/exam/ExamService.java`, 118, "if (question.getType() == QuestionType.CHOICE) {"]],
  },
  {
    key: "oversized_component:exam",
    verdict: "needs_context",
    confidence: "low",
    summary: "The size of exam alone does not show a problem. The module boundaries inside exam are not visible from the measurements.",
    claim: "The module exam is the largest module, but the measurements do not show whether it has separable parts.",
    impact: "If the module keeps growing, more teams will change the same module.",
    action: "Check whether grading and scheduling can become two modules.",
    evidence: [],
  },
  {
    key: `knowledge_island:${J}/exam/ExamService.java`,
    verdict: "disputed",
    confidence: "medium",
    summary: "One author wrote most changes, but the file was reviewed by others. The finding overstates the risk.",
    claim: "The share of one author is 91%, but authorship of commits does not show who knows the file.",
    impact: "If the main author leaves, changes to grading may slow down.",
    action: "Let a second person take the next two changes to ExamService.",
    evidence: [],
  },
];

const judgmentNotes = new Map();
for (const entry of JUDGMENTS) {
  const finding = byKey.get(entry.key);
  const evidence = entry.evidence.map(([file, start, quote]) => ({ note: spanOf(file, start).id, quote }));
  const item = note("judgment", `head|${entry.key}`, {
    level: 3,
    summary: entry.summary,
    subject: finding.candidate.subject,
    confidence: { high: 0.85, medium: 0.6, low: 0.35 }[entry.confidence],
    payload: {
      // The schema allows the id of the ranked note or of the candidate. Both occur here.
      finding: entry.onCandidate ? finding.candidate.id : finding.ranked.id,
      verdict: entry.verdict,
      claim: entry.claim,
      impact: entry.impact,
      action: entry.action,
      confidence: entry.confidence,
      evidence,
      model: "llm-large",
    },
    frame: HEAD.frame,
    finding_key: entry.key,
    thinker: "judge.findings",
  });
  relate(item, finding.ranked, "derived_from");
  if (triageNotes.has(entry.key)) relate(item, triageNotes.get(entry.key), "derived_from");
  for (const [file, start] of entry.evidence) relate(item, spanOf(file, start), "evidence");
  if (entry.rule) relate(item, rule, "evidence");
  judgmentNotes.set(entry.key, item);
}

const topic = note("topic", "coupling-lecture-exam", {
  level: 4,
  summary: "Coupling between lecture and exam",
  subject: modules("lecture", "exam"),
  confidence: 0.8,
  payload: {
    title: "Coupling between lecture and exam",
    description: "The two modules depend on each other. One cycle, one rule violation next to it and their judgments belong to this topic.",
    members: [judgmentNotes.get("cycle.module:exam|lecture").id, judgmentNotes.get("rule_violation:admin|exam").id],
    dimension: "architecture",
    model: "llm-large",
  },
  frame: HEAD.frame,
  thinker: "topic.compose",
});
relate(topic, judgmentNotes.get("cycle.module:exam|lecture"), "derived_from");
relate(topic, judgmentNotes.get("rule_violation:admin|exam"), "derived_from");

// ---------------------------------------------------------------------------
// E4: briefings
// ---------------------------------------------------------------------------

const analysed = headFindings.filter((finding) => !finding.notAnalysed);

function fixFirst(list) {
  return list.map((finding, index) => ({
    rank: index + 1,
    finding: finding.candidate.id,
    ranked: finding.ranked.id,
    judgment: judgmentNotes.get(finding.key)?.id ?? null,
    title: finding.title,
  }));
}

const lights = graphs.head.moduleRows
  .map((module) => {
    const own = analysed.filter((finding) => finding.modules.includes(module.name));
    const best = Math.min(...own.map((finding) => finding.rank), Number.POSITIVE_INFINITY);
    return { module: module.name, light: best <= 3 ? "red" : own.length > 0 ? "amber" : "green", findings: own.length };
  })
  .sort((a, b) => a.module.localeCompare(b.module));

const repoValue = (label, name) => metricNotes[label].get(`${name}|${REPO}`).payload.value;
const trendRow = (name, label, direction) => ({
  metric: name,
  label,
  before: repoValue("t0", name),
  after: repoValue("head", name),
  delta: round(repoValue("head", name) - repoValue("t0", name), 4),
  direction,
  notes: [metricNotes.t0.get(`${name}|${REPO}`).id, metricNotes.head.get(`${name}|${REPO}`).id],
});
const trend = {
  from: "t0",
  to: "head",
  direction: "worse",
  metrics: [
    trendRow("repo.cycle_count", "Module cycles", "worse"),
    trendRow("repo.file_cycle_count", "File cycles", "worse"),
    trendRow("repo.cross_module_refs", "References between modules", "neutral"),
    trendRow("repo.module_edges", "Module edges", "neutral"),
    trendRow("repo.modules", "Modules", "neutral"),
    trendRow("repo.loc", "Lines of code", "neutral"),
    { metric: "findings.ranked", label: "Ranked findings", before: t0Findings.filter((f) => !f.notAnalysed).length, after: analysed.length, delta: analysed.length - t0Findings.filter((f) => !f.notAnalysed).length, direction: "worse" },
  ],
};

const BRIEFINGS = [
  {
    persona: "cto",
    headline: "One rule is broken and a new cycle ties exam to lecture",
    mood: "alarmed",
    list: analysed.slice(0, 5),
  },
  {
    persona: "engineer",
    headline: `${analysed.length} findings, ${analysed.filter((finding) => finding.modules.includes("exam")).length} of them touch exam`,
    mood: "attentive",
    list: analysed.slice(0, 10),
  },
];

for (const briefing of BRIEFINGS) {
  const entries = fixFirst(briefing.list);
  const item = note("briefing", `head|${briefing.persona}`, {
    level: 4,
    summary: `Briefing for ${briefing.persona} at head: ${briefing.headline}`,
    subject: [subject("persona", briefing.persona), subject("repo", REPO)],
    payload: {
      persona: briefing.persona,
      snapshot: "head",
      headline: briefing.headline,
      mood: briefing.mood,
      fix_first: entries,
      module_lights: briefing.persona === "cto" ? lights : [],
      trend: briefing.persona === "cto" ? trend : {},
      // A view spec. Another part of the dashboard renders it.
      view: { title: briefing.headline, blocks: [{ component: "FindingList", notes: entries.map((entry) => entry.ranked) }] },
    },
    frame: HEAD.frame,
    thinker: "briefing.compose",
  });
  for (const finding of briefing.list) {
    relate(item, finding.ranked, "derived_from");
    const judgment = judgmentNotes.get(finding.key);
    if (judgment) relate(item, judgment, "derived_from");
  }
}

// ---------------------------------------------------------------------------
// The briefing of the day: repo metrics over time, the facts of three comparisons, a briefing per role
// ---------------------------------------------------------------------------

// Repo metrics at the snapshots without a graph: modules, dependencies between modules, file cycles,
// files, modules in a cycle. One dependency went on 6 Nov, admin -> exam came on 9 Nov and
// client-exam -> client-lecture on 17 Nov. exam -> lecture, and with it the cycle, is new at head.
const DAILY_FILES = [283, 283, 283, 286, 286, 287, 287, 288, 288, 289, 289, 290, 290];
const HISTORY = [
  [QUARTERS[0], 12, 23, 3, 216, 0],
  [QUARTERS[1], 12, 24, 3, 224, 0],
  [QUARTERS[2], 13, 28, 2, 241, 0],
  [QUARTERS[3], 13, 29, 2, 248, 0],
  [QUARTERS[4], 13, 29, 3, 255, 0],
  [QUARTERS[5], 14, 32, 3, 270, 0],
  [QUARTERS[6], 14, 32, 3, 279, 0],
  [D30, 14, 32, 3, 281, 0],
  ...DAILY.map((day, index) => [day, 14, index < 3 ? 31 : index < 11 ? 32 : 33, 3, DAILY_FILES[index], 0]),
  [PREV, 14, 33, 3, 290, 0],
];

const lightSnapshotNotes = {};
for (const [snapshot, moduleCount, edges, fileCycles, files, inCycle] of HISTORY) {
  const source = note("repo.snapshot", snapshot.label, {
    level: 0,
    summary: `Snapshot ${snapshot.label}: commit ${snapshot.commit.slice(0, 8)} of ${snapshot.date.slice(0, 10)} with ${files} source files`,
    subject: [subject("repo", REPO), subject("commit", snapshot.commit)],
    valid_from: snapshot.date,
    payload: { label: snapshot.label, commit: snapshot.commit, date: snapshot.date, files, by_language: {}, by_role: {} },
    locator: { commit: snapshot.commit, path: null, start: null, end: null, url: `https://github.com/${GITHUB}/tree/${snapshot.commit}` },
    frame: snapshot.frame,
    thinker: "feeder.git",
  });
  lightSnapshotNotes[snapshot.label] = source;
  const values = [
    ["repo.modules", moduleCount, "modules"],
    ["repo.module_edges", edges, "edges"],
    ["repo.file_cycle_count", fileCycles, "cycles"],
    ["repo.files", files, "files"],
    ["repo.cycle_count", inCycle > 0 ? 1 : 0, "cycles", inCycle > 0 ? { sizes: [inCycle] } : {}],
  ];
  for (const [name, value, unit, details = {}] of values) {
    const item = note("metric.value", `${snapshot.label}|${name}|${REPO}`, {
      level: 2,
      summary: `Repository at ${snapshot.label}: ${name.split(".")[1].replace(/_/g, " ")} ${value} ${unit}`,
      subject: [subject("repo", REPO)],
      valid_from: snapshot.date,
      payload: { metric: name, scope: "repo", value, unit, details },
      frame: snapshot.frame,
      thinker: "metric.structure",
    });
    relate(item, source, "derived_from");
  }
}

function changepoint(from, to, count, moduleNames, score) {
  const item = note("drift.changepoint", `${from.label}..${to.label}`, {
    level: 2,
    summary: `Between ${from.label} (${from.date.slice(0, 10)}) and ${to.label} (${to.date.slice(0, 10)}) the module graph changed more than in other periods: score ${score} per quarter against a median of 0.31 over 8 steps`,
    subject: modules(...moduleNames),
    valid_from: to.date,
    payload: {
      window_from: from.date,
      window_to: to.date,
      from_commit: from.commit,
      to_commit: to.commit,
      score,
      modules: moduleNames,
      items: [],
      title: `Large restructuring between ${from.label} and ${to.label}: ${count} differences in the module graph, most in ${moduleNames.join(", ")}`,
      label_from: from.label,
      label_to: to.label,
      item_count: count,
      median_score: 0.31,
      steps: 8,
    },
    frame: "repo",
    thinker: "drift.changepoint",
  });
  relate(item, lightSnapshotNotes[from.label], "derived_from");
  relate(item, lightSnapshotNotes[to.label], "derived_from");
  return item;
}
const notificationStep = changepoint(QUARTERS[1], QUARTERS[2], 6, ["notification", "lecture", "exam", "assessment"], 1.42);
changepoint(QUARTERS[4], QUARTERS[5], 4, ["client-admin", "client-core", "client-shared", "client-course"], 0.97);

// A decision a model derived from the first restructuring. Nobody confirmed it: the CTO page asks to raise it.
const draft = note("adr", "derived-7c1e52aa", {
  level: 3,
  summary: "derived-7c1e52aa: Messages to users go through the notification module",
  subject: [subject("adr", "derived-7c1e52aa")],
  time_model: "decision",
  valid_from: QUARTERS[2].date,
  status: "proposed",
  confidence: 0.6,
  payload: {
    adr_id: "derived-7c1e52aa",
    title: "Messages to users go through the notification module",
    origin: "derived",
    adr_status: "proposed",
    date: QUARTERS[2].date.slice(0, 10),
    context: "Between July and October 2025 the module notification appeared. Lecture, exam and assessment started to call it.",
    decision: "A module that tells a user something calls notification. It does not send mail itself.",
    consequences: "Later changes are expected to call notification for every message.",
    sources: [notificationStep.id],
    changepoint: notificationStep.id,
    path: null,
    model: "llm-large",
  },
  frame: "repo",
  thinker: "adr.retro",
});
relate(draft, notificationStep, "derived_from");

// Events. The real export holds these kinds only where another note names them, as here.
const PULLS = `https://github.com/${GITHUB}/pull`;
const ISSUES = `https://github.com/${GITHUB}/issues`;

function change(number, title, mergedAt, files, moduleNames, intent, commits) {
  return note("change", `pr:${number}`, {
    level: 1,
    summary: `Pull request #${number}: ${title}`,
    subject: [subject("pr", String(number)), ...modules(...moduleNames)],
    time_model: "event",
    valid_from: mergedAt,
    payload: {
      authors: ["Sample Author"],
      change_id: `pr:${number}`,
      ci: { failed: 0, runs: 4 },
      commits,
      external_refs: [],
      files,
      intent,
      issue_numbers: [],
      labels: [],
      merged_at: mergedAt,
      modules: moduleNames,
      pr_number: number,
      release: "",
      title,
    },
    frame: "repo",
    thinker: "link.change",
  });
}

function githubItem(kind, number, title, author, createdAt, labels, body, mergedAt = null) {
  const pull = kind === "github.pull_request";
  const url = `${pull ? PULLS : ISSUES}/${number}`;
  return note(kind, String(number), {
    level: 0,
    summary: `${pull ? "Pull request" : "Issue"} #${number} "${title}" by ${author}, ${mergedAt ? `merged on ${mergedAt.slice(0, 10)}` : "open"}.`,
    subject: [subject(pull ? "pr" : "issue", String(number)), subject("person", author)],
    time_model: "event",
    valid_from: createdAt,
    confidence: null,
    payload: { author, author_type: "User", body, body_rest: "", closed_at: mergedAt, created_at: createdAt, labels, merge_commit_sha: null, merged_at: mergedAt, number, state: mergedAt ? "closed" : "open", title, url },
    locator: { commit: null, path: null, start: null, end: null, url },
    frame: "repo",
    thinker: "feed.github",
  });
}

const EXPORT_MODULES = ["core", "lecture", "exam", "assessment", "course", "admin"];
const largeChange = change(409, "Move the export services into a shared package", "2026-11-20T09:12:00Z", 212, EXPORT_MODULES,
  "The export services of lecture, exam and assessment move into one package in core. The behaviour stays the same.", [snap("pr-409").commit]);
const hookChange = change(412, "Add exam hook to lecture service", HEAD.date, 2, ["exam", "lecture"],
  "Lecture tells exam when a lecture is moved. Exam reads the lecture service to plan its sessions again.", [HEAD.commit]);
relate(hookChange, commitNote, "derived_from");
const markedPull = githubItem("github.pull_request", 415, "Cache course lookups in the exam scheduler", "t-arnold", "2026-11-20T08:40:00Z", ["exam"],
  "The scheduler asked for the same course once per session. It now asks once per run.\n\nGenerated with an AI coding tool.", "2026-11-20T15:02:00Z");
// Opened after the code snapshot of the day: events carry their own time.
const bugIssue = githubItem("github.issue", 418, "Exam sessions keep the old room after a lecture is moved", "m-keller", "2026-11-20T18:55:00Z", ["bug", "exam"],
  "### Describe the bug\n\nMove a lecture to another room. The exam sessions planned from it still show the old room.");

function pairDrift(pair, key, type, title, direction, magnitude, measures, moduleNames, selectors) {
  const item = note("drift.item", `${pair.label}|${key}`, {
    level: 2,
    summary: title,
    subject: modules(...moduleNames),
    payload: { type, title, from_commit: pair.from.commit, to_commit: HEAD.commit, direction, magnitude, measures, modules: moduleNames, graph_selectors: selectors, locations: [], changes: [] },
    frame: pair.frame,
    thinker: "drift.diff",
  });
  relate(item, graphNotes.head, "derived_from");
  return item;
}
const sinceDrift = (pair) => ({
  usage: pairDrift(pair, "new_usage|exam->lecture", "new_usage", "New usage: exam now uses lecture (3 references)", "neutral", 0.21, { src: "exam", dst: "lecture", weight_after: 3 }, ["exam", "lecture"], ["exam->lecture"]),
  cycle: pairDrift(pair, "cycle_added|exam+lecture", "cycle_added", "New cycle between exam and lecture", "worse", 0.82, { modules: ["exam", "lecture"] }, ["exam", "lecture"], ["exam->lecture", "lecture->exam"]),
});
const prevDrift = sinceDrift(PAIR_PREV);
const d30Drift = {
  ...sinceDrift(PAIR_D30),
  adminExam: pairDrift(PAIR_D30, "new_usage|admin->exam", "new_usage", "New usage: admin now uses exam (4 references)", "neutral", 0.24, { src: "admin", dst: "exam", weight_after: 4 }, ["admin", "exam"], ["admin->exam"]),
};

// The shapes of the news.facts payload (internal/kind/news.go).
const BOTH = ["cto", "engineer"];
const figure = (id, label, unit, fields) => ({ id, label, value: null, of: null, unit, usual: null, state: "none", series: [], hint: "", ...fields });
const entry = (ref, title, fields = {}) => ({ ref, note: null, title, date: "", labels: [], modules: [], files: null, url: "", detail: "", ...fields });
const candidate = (type, tier, roles, title, fields = {}) => ({
  type, tier, unusual: tier < 3, direction: "neutral", roles, title, value: null, of: null, unit: "", usual: null, facts: [], modules: [], entries: [], more: 0, ...fields,
});
const perDay = (value) => ({ value, of: null, basis: "median per day, 30 days before" });
const before = (value, days, of = null) => ({ value, of, basis: `the ${days} days before` });
// "19 Nov 2026": a day as news.facts writes it. Its sentences name days, never the labels of the snapshots.
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const dayOf = (date) => {
  const time = new Date(date);
  return `${time.getUTCDate()} ${MONTHS[time.getUTCMonth()]} ${time.getUTCFullYear()}`;
};
const [ON_PREV, ON_D30, ON_T0] = [PREV, D30, T0].map((snapshot) => dayOf(snapshot.date));
// "Thursday 19 Nov 2026": an end of the window, as news.facts writes window.from_day and window.to_day.
const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const weekdayOf = (date) => `${WEEKDAYS[new Date(date).getUTCDay()]} ${dayOf(date)}`;

// One point per day for the 14 days up to the newest event (7 to 20 Nov): merged changes, bug reports, marked pull requests.
const LAST_DAYS = Array.from({ length: 14 }, (_, index) => `2026-11-${String(7 + index).padStart(2, "0")}`);
const series = (values) => LAST_DAYS.map((date, index) => ({ date, value: values[index] }));
const MERGED = series([1, 0, 6, 5, 7, 4, 6, 2, 0, 5, 8, 4, 5, 6]);
const BUGS = series([0, 0, 1, 2, 0, 1, 1, 0, 0, 1, 3, 1, 0, 2]);
const MARKED = series([0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 2, 2, 3, 3]);
const NO_REVIEWS = figure("unapproved_merges", "Merged without an approval", "pull requests", { hint: "Reviews are not fetched" });

// The structure of the last 14 days: one point per daily snapshot, then the day before and the newest.
const recent = [...HISTORY.slice(-14).map(([snapshot, , edges, fileCycles, files, inCycle]) => ({ snapshot, edges, fileCycles, files, inCycle })), { snapshot: HEAD, edges: repoValue("head", "repo.module_edges"), fileCycles: repoValue("head", "repo.file_cycle_count"), files: repoValue("head", "repo.files"), inCycle: graphs.head.cycles.flat().length }];
const line = (field) => recent.map((row) => ({ date: row.snapshot.date.slice(0, 10), label: row.snapshot.label, value: row[field] }));
const LINES = { "repo.module_edges": line("edges"), "repo.file_cycle_count": line("fileCycles"), modules_in_cycle: line("inCycle"), "repo.files": line("files") };

const ruleFinding = byKey.get("rule_violation:admin|exam");
const unstable = byKey.get("unstable_dependency:exam|lecture");
const firstUse = byKey.get("new_usage:client-exam|client-lecture");
const hotspots = headFindings.filter((finding) => finding.detector === "hotspot");
const resolved = `${Math.round(repoValue("head", "repo.resolution_rate") * 100)}% of imports resolved`;
const EVENTS_TO = "2026-11-20T21:30:00Z";

const decisionCandidate = candidate("decision", 4, BOTH, "1 decision was derived from the changes and is not confirmed.", {
  unusual: false,
  value: 1,
  unit: "decision draft",
  facts: ["1 decision draft is open. A model derived it from the restructuring between July and October 2025."],
  entries: [entry(`adr:${draft.payload.adr_id}`, draft.payload.title, { note: draft.id, date: draft.payload.date, detail: "Derived from 6 differences in the module graph." })],
});
const largeEntry = entry("pr:409", largeChange.payload.title, { note: largeChange.id, date: largeChange.payload.merged_at, modules: EXPORT_MODULES, files: 212, url: `${PULLS}/409`, detail: "212 files in 6 modules." });
const hookEntry = entry("pr:412", hookChange.payload.title, { note: hookChange.id, date: HEAD.date, modules: ["exam", "lecture"], files: 2, url: `${PULLS}/412`, detail: "2 files in 2 modules." });
const ruleEntry = entry(`rule:${rule.payload.rule_id}`, ruleFinding.title, { note: ruleFinding.candidate.id, date: HEAD.date, modules: ["admin", "exam"], detail: "4 references from admin to exam." });
const usageEntries = (drift) => [
  entry("module:exam", "exam now uses lecture", { note: drift.usage.id, date: HEAD.date, modules: ["exam", "lecture"], detail: "3 references, none before." }),
  entry("module:lecture", "New cycle between exam and lecture", { note: drift.cycle.id, date: HEAD.date, modules: ["exam", "lecture"], detail: "1 new cycle of 2 modules." }),
];
const hotspotFact = `It touched ${hotspots.length} of the ${hotspots.length} hotspot files.`;

// Where the changes landed (field `landed` of the facts): the merged changes of each comparison that touched a module.
// A change counts for every module it touched, so the counts of one comparison add up to more than its changes.
const LANDED_CHANGES = {
  prev: { account: 1, admin: 1, assessment: 1, "client-course": 1, "client-exam": 1, core: 1, course: 2, exam: 3, lecture: 2 },
  d30: { account: 12, admin: 9, assessment: 14, "client-core": 11, "client-course": 18, "client-exam": 24, "client-lecture": 8, "client-shared": 9, core: 22, course: 31, exam: 46, lecture: 27, notification: 6 },
  t0: { account: 118, admin: 74, assessment: 127, "client-admin": 12, "client-core": 133, "client-course": 171, "client-exam": 214, "client-lecture": 88, "client-shared": 96, core: 240, course: 301, exam: 388, lecture: 262, notification: 41 },
};
// One entry per module at head, sorted by name. `news`: the candidate types rule-break and structure of the same facts that name the module,
// without the candidates that got better.
const landed = (compare, candidates) =>
  graphs.head.moduleRows
    .map((row) => row.name)
    .sort()
    .map((name) => ({
      module: name,
      loc: headValue("module.loc", name),
      changes: LANDED_CHANGES[compare][name] ?? 0,
      news: ["rule-break", "structure"].filter((type) => candidates.some((entry) => entry.type === type && entry.direction !== "better" && entry.modules.includes(name))),
    }));

// The files of the file chart (field `files` of the facts), sorted by path. The sample has fewer than 300 files, so the list holds all of them.
// `touched`: a merged change of the comparison touched the file. Since the day before: six files, two of them of pull request 412
// and both ranked hotspot files, as the facts of pull request 409 say.
// In 30 days: also every file with 20 or more commits in twelve months. Since t0: every file with a commit in twelve months.
const TOUCHED_PREV = [`${J}/exam/ExamService.java`, `${J}/lecture/LectureService.java`, `${J}/course/CourseResource.java`, `${J}/course/CourseService.java`, `${J}/admin/AdminExamResource.java`, `${W}/exam/exam.service.ts`];
const TOUCHED = {
  prev: (file) => TOUCHED_PREV.includes(file),
  d30: (file) => TOUCHED_PREV.includes(file) || graphs.head.churn.get(file) >= 20,
  t0: (file) => graphs.head.churn.get(file) > 0,
};
const hotspotRank = new Map(hotspots.map((finding) => [finding.files[0], finding.rank]));
const chartFiles = (compare) =>
  [...graphs.head.perModule]
    .flatMap(([module, files]) => files.map((file) => ({ path: file, module })))
    .sort((a, b) => a.path.localeCompare(b.path))
    .map(({ path: file, module }) => ({
      path: file,
      module,
      commits: graphs.head.churn.get(file),
      complexity: graphs.head.complexity.get(file),
      hotspot: hotspotRank.get(file) ?? null,
      touched: TOUCHED[compare](file),
    }));

function newsFacts(pair, compare, payload) {
  const breaks = payload.figures[0].value;
  const item = note("news.facts", pair.label, {
    level: 3,
    summary: `Facts between ${compare} and head: ${payload.window.changes.toLocaleString("en-US")} merged changes, ${breaks} new rule ${breaks === 1 ? "break" : "breaks"}, ${payload.candidates.length} candidates.`,
    subject: [subject("repo", REPO)],
    payload: { compare, ...payload, landed: landed(compare, payload.candidates), files: chartFiles(compare) },
    frame: pair.frame,
    thinker: "news.facts",
  });
  const named = new Set(payload.candidates.flatMap((entry) => entry.entries.map((row) => row.note)).filter(Boolean));
  for (const source of notes.filter((other) => named.has(other.id))) relate(item, source, "derived_from");
  return item;
}

const window = (from, days, changes) => ({
  from_label: from.label, to_label: "head", from_day: weekdayOf(from.date), to_day: weekdayOf(HEAD.date), from_commit: from.commit, to_commit: HEAD.commit, from_date: from.date, to_date: HEAD.date, events_from: from.date, events_to: EVENTS_TO, days, changes,
});

const factsPrev = newsFacts(PAIR_PREV, "prev", {
  window: window(PREV, 1, 6),
  figures: [
    figure("rule_breaks", "New rule breaks", "rule breaks", { value: 0, state: "same", hint: "1 rule checked" }),
    figure("merged_changes", "Merged changes", "changes", { value: 6, usual: perDay(5), state: "same", series: MERGED, hint: "The largest change has 212 files." }),
    figure("bug_reports", "New bug reports", "issues", { value: 2, usual: perDay(1), state: "same", series: BUGS, hint: "Issues with the label bug." }),
    figure("ai_marker_prs", "Pull requests opened with an AI marker", "pull requests", { value: 3, of: 7, usual: before(9, 30, 148), state: "watch", series: MARKED, hint: "A marker is a lower bound." }),
    NO_REVIEWS,
  ],
  candidates: [
    // A structure candidate has no value and no unit: its title counts dependencies and modules.
    candidate("structure", 1, BOTH, `Since ${ON_PREV}: 1 new dependency between modules and 1 new dependency cycle`, {
      direction: "worse",
      facts: [`exam uses lecture at 3 places. It did not on ${ON_PREV}.`, "exam and lecture now form 1 cycle of 2 modules.", `No module was in a cycle on ${ON_PREV}.`],
      modules: ["exam", "lecture"],
      entries: usageEntries(prevDrift),
    }),
    candidate("large-change", 2, BOTH, "#409 changed 212 files in 6 modules.", {
      value: 212,
      unit: "files",
      facts: ["#409 changed 212 files in 6 modules.", hotspotFact, "99 of 100 changes merged in the last 90 days have fewer than 96 files."],
      modules: EXPORT_MODULES,
      entries: [largeEntry],
    }),
    candidate("ai-marker", 3, ["cto"], `3 of 7 pull requests opened since ${ON_PREV} carry an AI marker.`, {
      unusual: true,
      value: 3,
      of: 7,
      unit: "pull requests",
      usual: before(9, 30, 148),
      facts: [`3 of 7 pull requests opened since ${ON_PREV} carry a visible AI marker.`, "The 3 pull requests come from 2 authors.", "1 of the 3 is merged.", "In the 30 days before, 9 of 148 pull requests carried a marker."],
      entries: [
        entry("pr:415", markedPull.payload.title, { note: markedPull.id, date: markedPull.payload.created_at, labels: ["exam"], url: `${PULLS}/415`, detail: "Marker of an AI coding tool in the text. Merged." }),
        entry("pr:416", "Paginate the lecture list", { date: "2026-11-20T11:20:00Z", labels: ["lecture"], url: `${PULLS}/416`, detail: "Marker of an AI coding tool in the text. Open." }),
        entry("pr:417", "Add a room filter to the exam page", { date: "2026-11-20T13:48:00Z", labels: ["exam"], url: `${PULLS}/417`, detail: "Marker of an AI coding tool in a commit. Open." }),
      ],
    }),
    candidate("bug-reports", 3, BOTH, `2 new bug reports since ${ON_PREV}`, {
      unusual: false,
      value: 2,
      unit: "bug reports",
      usual: perDay(1),
      facts: [`2 issues with the label bug were opened since ${ON_PREV}.`, "The median of the 30 days before is 1 a day."],
      entries: [
        entry("issue:418", bugIssue.payload.title, { note: bugIssue.id, date: bugIssue.payload.created_at, labels: ["bug", "exam"], url: `${ISSUES}/418` }),
        entry("issue:419", "The course list shows archived courses", { date: "2026-11-20T10:15:00Z", labels: ["bug", "course"], url: `${ISSUES}/419` }),
      ],
    }),
    candidate("findings", 3, ["engineer"], `1 finding is new since ${ON_PREV} and none is gone.`, {
      unusual: true,
      value: 1,
      unit: "new finding",
      facts: [`Rank ${unstable.rank} is new: ${unstable.title}.`, `No finding of ${ON_PREV} is gone.`],
      modules: ["exam", "lecture"],
      entries: [entry("module:exam", unstable.title, { note: unstable.ranked.id, date: HEAD.date, modules: unstable.modules, detail: `Rank ${unstable.rank}, detector ${unstable.detector}.` })],
    }),
    candidate("endpoints", 3, ["engineer"], `1 endpoint was added since ${ON_PREV}.`, {
      unusual: true,
      value: 1,
      unit: "new endpoint",
      facts: ["GET /api/exams/{id}/lecture is new in the module exam."],
      modules: ["exam"],
      entries: [entry("endpoint:GET /api/exams/{id}/lecture", "GET /api/exams/{id}/lecture", { date: HEAD.date, modules: ["exam"], detail: "Handler ExamResource.getLecture." })],
    }),
    candidate("hotspot-change", 3, ["engineer"], "2 of 6 merged changes touched a hotspot file.", {
      unusual: true,
      value: 2,
      of: 6,
      unit: "merged changes",
      facts: ["2 of 6 merged changes touched a hotspot file.", "Both touched ExamService.java."],
      modules: ["exam"],
      entries: [largeEntry, hookEntry],
    }),
    decisionCandidate,
  ],
  lines: LINES,
  coverage: { compared: ["6 merged changes", "1 rule", resolved], not_covered: ["production", "CI results", "reviews"] },
  known: ["1 dependency breaks the rule admin-not-on-exam. It is not new.", `The repository had 3 file cycles on ${ON_T0}.`],
});

const factsD30 = newsFacts(PAIR_D30, "d30", {
  window: window(D30, 31, 148),
  figures: [
    figure("rule_breaks", "New rule breaks", "rule breaks", { value: 1, state: "watch", hint: "1 rule checked" }),
    figure("merged_changes", "Merged changes", "changes", { value: 148, usual: before(131, 31), state: "same", series: MERGED, hint: "The largest change has 212 files." }),
    figure("bug_reports", "New bug reports", "issues", { value: 21, usual: before(17, 31), state: "same", series: BUGS, hint: "Issues with the label bug." }),
    figure("ai_marker_prs", "Pull requests opened with an AI marker", "pull requests", { value: 12, of: 155, usual: before(4, 31, 139), state: "watch", series: MARKED, hint: "A marker is a lower bound." }),
    NO_REVIEWS,
  ],
  candidates: [
    candidate("rule-break", 1, BOTH, `1 dependency breaks the rule admin-not-on-exam. It did not on ${ON_D30}.`, {
      direction: "worse",
      value: 1,
      unit: "new rule break",
      facts: ["admin depends on exam against the rule admin-not-on-exam: 4 references.", `The snapshot of ${ON_D30} has no break of this rule.`, "1 rule checked."],
      modules: ["admin", "exam"],
      entries: [ruleEntry],
    }),
    candidate("structure", 1, BOTH, `Since ${ON_D30}: 3 new dependencies between modules and 1 new dependency cycle`, {
      direction: "worse",
      facts: ["admin started to use exam: 4 references.", "client-exam started to use client-lecture: 7 references.", "exam started to use lecture: 3 references.", "exam and lecture now form 1 cycle of 2 modules."],
      modules: ["admin", "client-exam", "client-lecture", "exam", "lecture"],
      entries: [
        entry("module:admin", "admin now uses exam", { note: d30Drift.adminExam.id, date: "2026-11-09", modules: ["admin", "exam"], detail: "4 references, none before." }),
        entry("module:client-exam", "client-exam now uses client-lecture", { date: "2026-11-17", modules: ["client-exam", "client-lecture"], detail: "7 references, none before." }),
        ...usageEntries(d30Drift),
      ],
    }),
    candidate("large-change", 2, BOTH, "2 merged changes have more files than 99 of 100 changes.", {
      value: 212,
      unit: "files in the largest change",
      facts: ["#409 changed 212 files in 6 modules.", "#377 changed 131 files in 4 modules.", "99 of 100 changes merged in the last 90 days have fewer than 96 files."],
      modules: EXPORT_MODULES,
      entries: [largeEntry, entry("pr:377", "Rename the course roles", { date: "2026-10-29T14:05:00Z", modules: ["course", "account", "admin", "client-course"], files: 131, url: `${PULLS}/377`, detail: "131 files in 4 modules." })],
    }),
    candidate("ai-marker", 3, ["cto"], "12 of 155 pull requests opened in the last 30 days carry an AI marker.", {
      unusual: true,
      value: 12,
      of: 155,
      unit: "pull requests",
      usual: before(4, 31, 139),
      facts: ["12 of 155 pull requests opened in the last 30 days carry a visible AI marker.", "The 12 pull requests come from 4 authors.", "7 of the 12 are merged.", "In the 31 days before, 4 of 139 pull requests carried a marker."],
      entries: [entry("pr:415", markedPull.payload.title, { note: markedPull.id, date: markedPull.payload.created_at, labels: ["exam"], url: `${PULLS}/415`, detail: "Marker of an AI coding tool in the text. Merged." })],
      more: 11,
    }),
    candidate("bug-reports", 3, BOTH, "21 bug reports came in during the last 30 days.", {
      unusual: false,
      value: 21,
      unit: "bug reports",
      usual: before(17, 31),
      facts: ["21 issues with the label bug were opened in the last 30 days.", "The 31 days before had 17."],
      entries: [entry("issue:418", bugIssue.payload.title, { note: bugIssue.id, date: bugIssue.payload.created_at, labels: ["bug", "exam"], url: `${ISSUES}/418` })],
      more: 20,
    }),
    candidate("findings", 3, ["engineer"], `3 findings are new since ${ON_D30} and 1 is gone.`, {
      unusual: true,
      value: 3,
      unit: "new findings",
      facts: [`Rank ${ruleFinding.rank} is new: ${ruleFinding.title}.`, `Rank ${unstable.rank} is new: ${unstable.title}.`, `Rank ${firstUse.rank} is new: ${firstUse.title}.`, `1 finding of ${ON_D30} is gone: a duplicate in the lecture module.`],
      modules: ["admin", "client-exam", "client-lecture", "exam", "lecture"],
      entries: [ruleFinding, unstable, firstUse].map((finding) =>
        entry(`module:${finding.modules[0]}`, finding.title, { note: finding.ranked.id, date: HEAD.date, modules: finding.modules, detail: `Rank ${finding.rank}, detector ${finding.detector}.` }),
      ),
    }),
    candidate("endpoints", 3, ["engineer"], "2 endpoints were added and 1 changed in the last 30 days.", {
      unusual: true,
      value: 3,
      unit: "endpoints",
      facts: ["GET /api/exams/{id}/lecture is new in the module exam.", "GET /api/admin/exams is new in the module admin.", "PUT /api/lectures/{id} has another handler."],
      modules: ["admin", "exam", "lecture"],
      entries: [
        entry("endpoint:GET /api/exams/{id}/lecture", "GET /api/exams/{id}/lecture", { date: HEAD.date, modules: ["exam"], detail: "Handler ExamResource.getLecture." }),
        entry("endpoint:GET /api/admin/exams", "GET /api/admin/exams", { date: "2026-11-09", modules: ["admin"], detail: "Handler AdminExamResource.list." }),
        entry("endpoint:PUT /api/lectures/{id}", "PUT /api/lectures/{id}", { date: "2026-11-12", modules: ["lecture"], detail: "Handler LectureResource.update, before LectureResource.save." }),
      ],
    }),
    candidate("hotspot-change", 3, ["engineer"], "19 of 148 merged changes touched a hotspot file.", {
      unusual: true,
      value: 19,
      of: 148,
      unit: "merged changes",
      facts: ["19 of 148 merged changes touched a hotspot file.", "14 of the 19 touched ExamService.java."],
      modules: ["course", "exam"],
      entries: [largeEntry, hookEntry],
      more: 17,
    }),
    candidate("structure", 4, BOTH, `Since ${ON_D30}: 1 dependency between modules is gone`, {
      unusual: false,
      direction: "better",
      facts: [`lecture used assessment at 2 places on ${ON_D30}. It does not any more.`],
      modules: ["lecture", "assessment"],
      entries: [entry("module:lecture", "lecture no longer uses assessment", { date: "2026-11-06", modules: ["lecture", "assessment"], detail: "2 references before, none now." })],
    }),
    decisionCandidate,
  ],
  lines: LINES,
  coverage: { compared: ["148 merged changes", "1 rule", resolved], not_covered: ["production", "CI results", "reviews"] },
  known: [`The repository had 3 file cycles on ${ON_T0}.`],
});

// The long comparison. No briefing is written for it below, so the page shows the earlier briefing for it.
newsFacts(PAIR, "t0", {
  window: window(T0, 629, 1260),
  figures: [
    figure("rule_breaks", "New rule breaks", "rule breaks", { value: 1, state: "watch", hint: "1 rule checked" }),
    figure("merged_changes", "Merged changes", "changes", { value: 1260, series: MERGED, hint: "No usual value: the history before is shorter than the window." }),
    figure("bug_reports", "New bug reports", "issues", { value: 214, series: BUGS, hint: "Issues with the label bug." }),
    figure("ai_marker_prs", "Pull requests opened with an AI marker", "pull requests", { value: 61, of: 1302, series: MARKED, hint: "A marker is a lower bound." }),
    NO_REVIEWS,
  ],
  candidates: [
    candidate("rule-break", 1, BOTH, `1 dependency breaks the rule admin-not-on-exam. It did not on ${ON_T0}.`, {
      direction: "worse",
      value: 1,
      unit: "new rule break",
      facts: ["admin depends on exam against the rule admin-not-on-exam: 4 references.", "1 rule checked."],
      modules: ["admin", "exam"],
      entries: [ruleEntry],
    }),
    candidate("structure", 1, BOTH, `Since ${ON_T0}: 11 new dependencies between modules and 1 new dependency cycle`, {
      direction: "worse",
      facts: [`The repository has 34 dependencies between modules. It had 23 on ${ON_T0}.`, "exam and lecture now form 1 cycle of 2 modules."],
      modules: ["admin", "client-exam", "client-lecture", "exam", "lecture"],
      entries: [drift.adminExam, drift.clientExamLecture, drift.examLecture, drift.cycle].map((item) =>
        entry(`module:${item.payload.modules[0]}`, item.payload.title, { note: item.id, date: HEAD.date, modules: item.payload.modules }),
      ),
      more: 8,
    }),
    decisionCandidate,
  ],
  lines: LINES,
  coverage: { compared: ["1,260 merged changes", "1 rule", resolved], not_covered: ["production", "CI results", "reviews"] },
  known: [],
});

// What a model wrote from the facts, one note per role and comparison (kind briefing.today).
const row = (text, tag, source = null) => ({ text, note: source?.id ?? null, tag });
const tile = (candidates, title, rows, why, fields = {}) => ({ type: candidates[0], candidates, title, rows, why, ...fields });

function briefingToday(pair, facts, role, fields) {
  // As the thinker briefing.today sorts them: every candidate type of the role in no tile goes into "usual" when all its
  // candidates are inside the usual range, else into "left_out". The page reads neither: it splits by the facts.
  const mine = facts.payload.candidates.filter((entry) => entry.roles.includes(role));
  const inTiles = new Set(fields.tiles.flatMap((entry) => entry.candidates));
  const left = [...new Set(mine.map((entry) => entry.type))].filter((type) => !inTiles.has(type));
  const unusual = new Set(mine.filter((entry) => entry.unusual).map((entry) => entry.type));
  const item = note("briefing.today", `${pair.label}|${role}`, {
    level: 4,
    summary: `Briefing of the day for ${role === "cto" ? "CTO" : "Engineer"} against ${facts.payload.compare}: ${fields.headline}`,
    subject: [subject("persona", role), subject("repo", REPO)],
    payload: {
      role,
      compare: facts.payload.compare,
      facts: facts.id,
      ...fields,
      usual: left.filter((type) => !unusual.has(type)),
      left_out: left.filter((type) => unusual.has(type)),
      model: "llm-large",
      input_key: createHash("sha1").update(`${facts.id}|${role}`).digest("hex").slice(0, 16),
    },
    frame: pair.frame,
    thinker: "briefing.today",
  });
  relate(item, facts, "derived_from");
}

const cycleTile = tile(["structure"], "exam and lecture now depend on each other", [
  row("exam started to use lecture at 3 places.", "watch", prevDrift.usage),
  row("The two modules form 1 cycle. No module was in a cycle on Thursday.", "watch", prevDrift.cycle),
  row("#412 was merged the same day. It has 2 files in exam and lecture.", "same", hookChange),
], "Two modules in a cycle can no longer change apart.");

briefingToday(PAIR_PREV, factsPrev, "cto", {
  mood: "attentive",
  mood_reason: "The module graph has 1 new cycle since Thursday.",
  headline: "No written rule broke since Thursday. exam and lecture now depend on each other.",
  detail: "I compared the commit of Thursday with the newest one: 6 merged changes and 1 rule. One change is very large: #409 has 212 files.",
  tiles: [
    cycleTile,
    tile(["large-change"], "#409 moved the export services in one step", [
      row("#409 changed 212 files in 6 modules.", "watch", largeChange),
      row(hotspotFact, "watch"),
      row("It added no dependency between modules.", "same"),
    ], "99 of 100 changes of the last 90 days are smaller, so a review of this one takes longer."),
    tile(["ai-marker"], "More new pull requests carry an AI marker", [
      row("3 of 7 pull requests opened since Thursday carry a visible AI marker.", "watch"),
      row("In the 30 days before it was 9 of 148.", "same"),
      row("1 of the 3 is merged: #415.", "same", markedPull),
    ], "The share is higher than usual. A marker is a lower bound, so the real share can be higher."),
  ],
});

briefingToday(PAIR_PREV, factsPrev, "engineer", {
  mood: "attentive",
  mood_reason: "The module graph has 1 new cycle since Thursday.",
  headline: "exam and lecture form a cycle since Thursday. One finding is new.",
  detail: "I compared the commit of Thursday with the newest one. #412 made exam use lecture, and #409 moved 212 files, among them both hotspot files.",
  tiles: [
    cycleTile,
    tile(["large-change", "hotspot-change"], "#409 touched both hotspot files", [
      row("#409 changed 212 files in 6 modules.", "watch", largeChange),
      row("2 of 6 merged changes touched a hotspot file.", "watch"),
      row("Both touched ExamService.java.", "same", hookChange),
    ], "A rebase onto #409 will touch many open branches."),
    tile(["findings", "endpoints"], "One new finding and one new endpoint in exam", [
      row(`Rank ${unstable.rank} is new: ${unstable.title}.`, "watch", unstable.ranked),
      row("GET /api/exams/{id}/lecture is new in the module exam.", "same"),
    ], "Both come from the new use of lecture in exam."),
  ],
});

briefingToday(PAIR_D30, factsD30, "cto", {
  mood: "alarmed",
  mood_reason: "1 dependency breaks a written rule that held 30 days ago.",
  headline: "One written rule broke in the last 30 days: admin now depends on exam.",
  detail: "I compared the commit of 20 Oct with the newest one: 148 merged changes and 1 rule. 3 dependencies between modules are new, and exam forms a cycle with lecture.",
  tiles: [
    tile(["rule-break"], "admin depends on exam against a written rule", [
      row("admin uses exam at 4 places. The rule admin-not-on-exam forbids it.", "watch", ruleFinding.candidate),
      row("The snapshot of 20 Oct has no break of this rule.", "watch"),
    ], "A written rule is broken for the first time in this window."),
    tile(["structure"], "Three new dependencies and one new cycle", [
      row("admin started to use exam: 4 references.", "watch", d30Drift.adminExam),
      row("exam started to use lecture: 3 references.", "watch", d30Drift.usage),
      row("exam and lecture now form 1 cycle of 2 modules.", "watch", d30Drift.cycle),
      row("lecture no longer uses assessment.", "better"),
    ], "The module graph moved more than in the 30 days before."),
    tile(["ai-marker"], "More pull requests carry an AI marker", [
      row("12 of 155 pull requests opened in the last 30 days carry a visible AI marker.", "watch"),
      row("In the 31 days before it was 4 of 139.", "same"),
      row("7 of the 12 are merged.", "same"),
    ], "The share is about three times the share before. A marker is a lower bound."),
  ],
});

briefingToday(PAIR_D30, factsD30, "engineer", {
  mood: "alarmed",
  mood_reason: "1 dependency breaks a written rule that held 30 days ago.",
  headline: "A written rule broke in the last 30 days, and exam joined a cycle with lecture.",
  detail: "I compared the commit of 20 Oct with the newest one. 3 findings are new, 2 endpoints were added, and 19 of 148 merged changes touched a hotspot file.",
  tiles: [
    // The program adds this tile when the model leaves a new rule break out: its title and rows are the facts.
    tile(["rule-break"], `1 dependency breaks the rule admin-not-on-exam. It did not on ${ON_D30}.`, [
      row("admin depends on exam against the rule admin-not-on-exam: 4 references.", "watch"),
      row(`The snapshot of ${ON_D30} has no break of this rule.`, "watch"),
      row("1 rule checked.", "watch"),
    ], "A written rule is broken.", { measured: true }),
    tile(["structure", "endpoints"], "Three new dependencies, one new cycle, three endpoints", [
      row("admin started to use exam: 4 references.", "watch", d30Drift.adminExam),
      row("exam started to use lecture: 3 references.", "watch", d30Drift.usage),
      row("exam and lecture now form 1 cycle of 2 modules.", "watch", d30Drift.cycle),
      row("2 endpoints were added and 1 changed in the last 30 days.", "same"),
    ], "A new use of your module by another module shows up here first."),
    tile(["findings", "hotspot-change"], "Three new findings, one gone", [
      row(`Rank ${ruleFinding.rank} is new: ${ruleFinding.title}.`, "watch", ruleFinding.ranked),
      row(`Rank ${unstable.rank} is new: ${unstable.title}.`, "watch", unstable.ranked),
      row("1 finding of 20 Oct is gone: a duplicate in the lecture module.", "better"),
      row("19 of 148 merged changes touched a hotspot file.", "same"),
    ], "The new findings sit in exam, lecture and admin."),
  ],
});

// ---------------------------------------------------------------------------
// The balance against the time before the cutoff (verdict.balance, internal/kind/compare.go)
// ---------------------------------------------------------------------------

// Pull request #412 says the exam hook in lecture was wanted, so the decision model reads the cycle it closed as
// intended: the one change for the worse of the verdict.balance note below that was intended.
const cycleVerdict = note("drift.verdict", "cycle_added|exam+lecture", {
  level: 3,
  summary: "The cycle between exam and lecture is intended: pull request #412 adds the exam hook to lecture on purpose",
  subject: modules("exam", "lecture"),
  confidence: 0.68,
  payload: { drift_item: drift.cycle.id, verdict: "intended", confidence: 0.68, basis: [hookChange.id], against_derived_adr: false, model: "llm-large" },
  frame: PAIR.frame,
  thinker: "classify.drift",
});
relate(cycleVerdict, drift.cycle, "derived_from");
relate(cycleVerdict, hookChange, "evidence");

{
  const loc = { from: graphs.t0.moduleRows.reduce((sum, module) => sum + module.loc, 0), to: graphs.head.moduleRows.reduce((sum, module) => sum + module.loc, 0) };
  const perKloc = (count, lines) => round((count * 1000) / lines, 6);
  const side = (count, value, atLeast = false) => ({ count, value, at_least: atLeast });
  const verdictOf = (item, judged, value) => ({ note: judged.id, drift_item: item.id, title: item.payload.title, verdict: value });
  // Written as internal/thinkers/facts/verdict_balance.go writes it: labels, row order, the reasons, and verdicts on a
  // worse cycle row only from cycle drift items, largest first. scripts/verdict.test.mjs holds the sample to that.
  // The thinker takes the last snapshot before the cutoff; the sample's t0 is dated on the cutoff day itself, so
  // from.date equals cutoff here, which a real export would not write.
  const balance = note("verdict.balance", PAIR.label, {
    level: 3,
    summary: "Better on 1 count, worse on 2, unchanged on 1 between t0 and head.",
    subject: [subject("repo", REPO)],
    payload: {
      from: { label: T0.label, commit: T0.commit, date: T0.date.slice(0, 10) },
      to: { label: HEAD.label, commit: HEAD.commit, date: HEAD.date.slice(0, 10) },
      cutoff: "2025-03-01",
      loc,
      same_band: 0.02,
      verdict: "mixed",
      counts: { better: 1, same: 1, worse: 2, not_comparable: 0, not_measured: 1 },
      worse_with_decision: 1,
      rows: [
        {
          id: "rule_violations", label: "Rule violations", basis: "per_kloc", good: "lower",
          from: side(0, 0), to: side(1, perKloc(1, loc.to)),
          status: "worse", reason: "", detector: "rule_violation", verdicts: [],
        },
        {
          id: "untested_hotspots", label: "Hotspots without a test", basis: "per_kloc", good: "lower",
          from: side(3, perKloc(3, loc.from)), to: side(4, perKloc(4, loc.to)),
          status: "same", reason: "", detector: "untested_hotspot", verdicts: [],
        },
        {
          // The duplicate search stopped at its cap at t0, so that count is a lower bound. It is the worse side, so "better" stands.
          id: "duplicated_lines", label: "Duplicated lines", basis: "per_kloc", good: "lower",
          from: side(2000, perKloc(2000, loc.from), true), to: side(1597, perKloc(1597, loc.to)),
          status: "better", reason: "", detector: "duplicates", verdicts: [],
        },
        {
          id: "modules_in_cycle", label: "Modules inside a cycle", basis: "share", good: "lower",
          from: side(0, 0), to: side(2, round(2 / 14, 6)),
          status: "worse", reason: "", detector: "cycle.module",
          verdicts: [verdictOf(drift.cycle, cycleVerdict, "intended")],
        },
        {
          id: "files_per_change", label: "Files touched per change, median", basis: "raw", good: "lower",
          from: side(null, null), to: side(null, null),
          status: "not_measured", reason: "Only 12 changes were merged before the cutoff, too few for a median.", detector: null, verdicts: [],
        },
      ],
    },
    frame: PAIR.frame,
    thinker: "verdict.balance",
  });
  relate(balance, cycleVerdict, "derived_from");
}

// ---------------------------------------------------------------------------
// Team harmony (team.harmony, internal/kind/harmony.go)
// ---------------------------------------------------------------------------

{
  // Team-level only: no login and no name anywhere in the payload, as the thinker writes it.
  const LEVEL_BAND = 0.05;
  const QUARTER_SPANS = [
    ["2024-Q4", "2024-11-12", "2025-01-01", true],
    ["2025-Q1", "2025-01-01", "2025-04-01", false],
    ["2025-Q2", "2025-04-01", "2025-07-01", false],
    ["2025-Q3", "2025-07-01", "2025-10-01", false],
    ["2025-Q4", "2025-10-01", "2026-01-01", false],
    ["2026-Q1", "2026-01-01", "2026-04-01", false],
    ["2026-Q2", "2026-04-01", "2026-07-01", false],
    ["2026-Q3", "2026-07-01", "2026-10-01", false],
    ["2026-Q4", "2026-10-01", "2026-11-20", true],
  ];
  // 2024-Q4 is cut by the start of the history and had two active people: it states nothing.
  const FEW_PEOPLE = new Set(["2024-Q4"]);
  const MERGED = [9, 41, 48, 52, 47, 55, 61, 58, 29];
  const SIGNALS = [
    ["reviewers_per_pr", "Reviewers per pull request", "collaboration", "per pull request", [null, 1.4, 1.5, 1.5, 1.6, 1.6, 1.7, 1.9, 1.8], "pr"],
    ["share_people_reviewing", "Share of active people who review others", "collaboration", "share", [null, 0.5, 0.56, 0.6, 0.6, 0.63, 0.64, 0.73, 0.7], "people"],
    ["effective_reviewers", "Effective number of reviewers", "collaboration", "people", [null, 2.1, 2.3, 2.4, 2.4, 2.6, 2.5, 3.1, 2.9], "pr"],
    ["share_changes_requested", "Pull requests with a change request", "collaboration", "share", [null, 0.12, 0.1, 0.13, 0.11, 0.12, 0.12, 0.12, 0.14], "pr"],
    ["threads_per_pr", "Review threads per pull request", "collaboration", "per pull request", [null, 2.8, 2.6, 2.9, 2.5, 2.4, 2.3, 1.9, 2.1], "pr"],
    ["comments_per_100_lines", "Inline review comments per 100 changed lines", "collaboration", "per 100 lines", [null, 1.9, 1.7, 1.8, 1.6, 1.6, 1.5, 1.2, 1.3], "pr"],
    ["share_self_merged", "Merged by their author", "collaboration", "share", [null, 0.34, 0.31, 0.3, 0.29, 0.28, 0.27, 0.26, 0.24], "pr"],
    ["share_without_approval", "Merged without an approval", "collaboration", "share", [null, 0.15, 0.13, 0.12, 0.1, 0.12, 0.11, 0.17, 0.14], "pr"],
    ["share_thin", "Thinly reviewed", "collaboration", "share", [null, 0.22, 0.2, 0.19, 0.2, 0.18, 0.21, 0.2, 0.19], "pr"],
    ["median_minutes_to_merge", "Time from opening to merge, median", "collaboration", "minutes", [null, 1490, 1320, 1240, 1180, 1100, 1010, 640, 700], "pr"],
    ["share_positive_signs", "Positive among reactions and emoji", "tone", "share", [null, 0.91, 0.93, 0.92, 0.9, 0.94, 0.92, null, null], "signs"],
    ["share_warm", "Comments read as warm", "tone", "share", [null, 0.21, 0.24, 0.22, 0.25, 0.23, 0.26, 0.31, 0.3], "judged"],
    ["share_tense", "Comments read as tense", "tone", "share", [null, 0.04, 0.03, 0.05, 0.03, 0.04, 0.04, 0.04, 0.05], "judged"],
    ["share_thanks", "Comments that thank or praise", "tone", "share", [null, 0.14, 0.15, 0.13, 0.16, 0.15, 0.14, 0.13, 0.16], "judged"],
  ];
  const SIGNS = [0, 44, 51, 39, 47, 58, 42, 14, 6];
  const JUDGED = [0, 120, 140, 150, 138, 160, 172, 166, 84];
  const nOf = (base, index) => (base === "pr" ? MERGED[index] : base === "people" ? 11 : base === "signs" ? SIGNS[index] : JUDGED[index]);
  const median = (values) => {
    const sorted = [...values].sort((a, b) => a - b);
    const middle = Math.floor(sorted.length / 2);
    return sorted.length % 2 ? sorted[middle] : round((sorted[middle - 1] + sorted[middle]) / 2, 4);
  };
  const full = QUARTER_SPANS.map(([, , , partial], index) => !partial && !FEW_PEOPLE.has(QUARTER_SPANS[index][0]));
  const signals = SIGNALS.map(([id, label, group, unit, values, base]) => {
    // The latest full quarter with a value, against the median of up to four full quarters before it.
    const at = values.findLastIndex((value, index) => full[index] && value !== null);
    const latestQuarter = QUARTER_SPANS.at(-2)[0];
    const lastFull = QUARTER_SPANS.findLastIndex((_, index) => full[index]);
    if (at !== lastFull) {
      return {
        id, label, group, unit,
        latest: { quarter: latestQuarter, value: null, n: nOf(base, lastFull) },
        baseline: null, movement: "not_enough_data",
        reason: `Only ${nOf(base, lastFull)} reactions and emoji in ${latestQuarter.replace(/^(\d{4})-(Q\d)$/, "$2 $1")}, fewer than the 20 needed.`,
      };
    }
    const earlier = values.slice(0, at).map((value, index) => (full[index] ? value : null)).filter((value) => value !== null).slice(-4);
    const baseline = earlier.length > 0 ? median(earlier) : null;
    const value = values[at];
    const movement = harmonyMovement(value, baseline, LEVEL_BAND);
    return { id, label, group, unit, latest: { quarter: QUARTER_SPANS[at][0], value, n: nOf(base, at) }, baseline, movement, reason: "" };
  });
  const quarters = QUARTER_SPANS.map(([quarter, from, to, partial], index) => {
    const enough = !FEW_PEOPLE.has(quarter);
    return {
      quarter, from, to, partial,
      enough_people: enough,
      // A quarter with too few people states no count either: a count would give away the headcount.
      merged_pull_requests: enough ? MERGED[index] : 0,
      values: Object.fromEntries(SIGNALS.map(([id, , , , values]) => [id, enough ? values[index] : null])),
      n: enough ? Object.fromEntries(SIGNALS.map(([id, , , , , base]) => [id, nOf(base, index)])) : {},
    };
  });
  // The themes by the rules of the thinker team.harmony, through the port that the shared cases keep in step with it.
  const themes = readThemes(signals);
  const headline = harmonyHeadline(themes);
  const comments = 3940;
  const judged = JUDGED.reduce((sum, count) => sum + count, 0);
  note("team.harmony", REPO, {
    level: 3,
    summary: `Team signals of ${QUARTER_SPANS.at(-2)[0]} against earlier quarters: ${["up", "down", "level", "not_enough_data"].map((word) => `${signals.filter((entry) => entry.movement === word).length} ${word.replace(/_/g, " ")}`).join(", ")}.`,
    subject: [subject("repo", REPO)],
    payload: {
      window_from: "2024-11-12",
      window_to: "2026-11-20",
      rule: "Each signal is computed per calendar quarter over the merged pull requests opened by people that have a review record. The latest full quarter is set against the median of up to four earlier full quarters; a change of less than 5% is level. A quarter with fewer than 3 active people states nothing.",
      caveats: [
        "These measures describe recorded review and comment activity, not how the team feels.",
        "A tone is one model's reading of one comment, without the context of the discussion.",
        "Chat, calls and pair work leave no trace here.",
        `Tone was judged for ${judged.toLocaleString("en-US")} of ${comments.toLocaleString("en-US")} comments, a stable sample per quarter.`,
        "Reactions include those of readers outside the team.",
      ],
      tone_model: "decision-small",
      coverage: { pull_requests: MERGED.reduce((sum, count) => sum + count, 0), with_discussion: 312, comments, comments_judged: judged, bot_comments: 418 },
      signals,
      quarters,
      headline,
      themes,
    },
    frame: "repo",
    thinker: "team.harmony",
  });
}

// ---------------------------------------------------------------------------
// Manifest
// ---------------------------------------------------------------------------

const TYPES = {
  "feeder.git": "feeder",
  "feeder.rules": "feeder",
  "feeder.adr": "feeder",
  "triage.findings": "decision_model",
  "judge.findings": "llm",
  "classify.drift": "llm",
  "topic.compose": "llm",
  "feed.github": "feeder",
  "adr.retro": "llm",
  "briefing.today": "llm",
};
const MODEL = { decision_model: "decision-small", llm: "llm-large" };
const TOKENS = {
  "triage.findings": [4532, 11, 0.0044],
  "judge.findings": [15900, 1320, 0.0675],
  "classify.drift": [2210, 140, 0.0087],
  "topic.compose": [1420, 96, 0.0057],
  "adr.retro": [3880, 210, 0.0148],
  "briefing.today": [6240, 520, 0.0265],
};
// In the order of the commits, as the runner lists them.
const SNAPSHOTS = [T0, ...QUARTERS, D30, ...DAILY, PREV, HEAD];
const KEY_PAIRS = [{ ...PAIR, from: T0 }, PAIR_D30, PAIR_PREV];
const FRAME_LABEL = Object.fromEntries([["repo", "repo"], ...[...SNAPSHOTS, ...KEY_PAIRS].map((frame) => [frame.frame, frame.label])]);

const runKeys = new Map();
for (const item of notes) {
  const key = `${item.thinker}|${item.frame}`;
  runKeys.set(key, (runKeys.get(key) ?? 0) + 1);
}
const runs = [...runKeys.entries()]
  .sort(([a], [b]) => a.localeCompare(b))
  .map(([key, count]) => {
    const [thinker, frame] = key.split("|");
    const type = TYPES[thinker] ?? "deterministic";
    const [input, output, cost] = TOKENS[thinker] ?? [0, 0, 0];
    return {
      thinker,
      version: "1",
      type,
      frame: FRAME_LABEL[frame],
      frame_key: frame,
      status: "done",
      input_tokens: input,
      output_tokens: output,
      cost_usd: cost,
      model: MODEL[type] ?? null,
      notes: count,
      rejected: 0,
      rejections: [],
      error: null,
      current: true,
    };
  });
// A run the write gate refused, replaced by the current run of the same thinker.
runs.push({
  thinker: "judge.findings",
  version: "1",
  type: "llm",
  frame: "head",
  frame_key: HEAD.frame,
  status: "done",
  input_tokens: 2950,
  output_tokens: 240,
  cost_usd: 0.0124,
  model: "llm-large",
  notes: 0,
  rejected: 1,
  rejections: [{ what: "note", reason: "quote not found in the cited note", kind: "judgment", summary: "" }],
  error: null,
  current: false,
});

const usage = { input_tokens: 0, output_tokens: 0, cost_usd: 0, by_thinker: {}, by_model: {} };
for (const run of runs) {
  usage.input_tokens += run.input_tokens;
  usage.output_tokens += run.output_tokens;
  usage.cost_usd = round(usage.cost_usd + run.cost_usd, 6);
  const buckets = [[usage.by_thinker, run.thinker]];
  if (run.model && run.input_tokens + run.output_tokens > 0) buckets.push([usage.by_model, run.model]);
  for (const [bucket, key] of buckets) {
    const slice = (bucket[key] ??= { runs: 0, input_tokens: 0, output_tokens: 0, cost_usd: 0 });
    slice.runs += 1;
    slice.input_tokens += run.input_tokens;
    slice.output_tokens += run.output_tokens;
    slice.cost_usd = round(slice.cost_usd + run.cost_usd, 6);
  }
}

const kinds = {};
for (const item of notes) kinds[item.kind] = (kinds[item.kind] ?? 0) + 1;
const sortKeys = (object) => Object.fromEntries(Object.entries(object).sort(([a], [b]) => a.localeCompare(b)));

// The yardstick of the Runs page, as internal/export writes it: the source at head, and the catalogue.
const headSource = (payload) => {
  const languages = Object.fromEntries(Object.entries(payload.by_language).sort(([a], [b]) => a.localeCompare(b)).map(([language, stats]) => [language, { files: stats.files, bytes: stats.bytes }]));
  const bytes = Object.values(languages).reduce((sum, stats) => sum + stats.bytes, 0);
  const files = Object.values(languages).reduce((sum, stats) => sum + stats.files, 0);
  return { label: payload.label, commit: payload.commit, files, bytes, tokens_estimate: Math.floor(bytes / 4), languages };
};
const MODEL_USE = {
  "triage.findings": "Answers two typed questions per top finding: is it a plausible problem, and how severe. That takes judgment, and the answer never moves the rank.",
  "judge.findings": "Reads the code and history behind each top finding and writes a judgment that quotes them. Whether a finding is a real problem cannot be counted, it takes reading the code.",
  "classify.drift": "Answers yes or no per large difference between two snapshots: did a merged change intend it, or go against a stated goal? That depends on what the texts mean, so a rule cannot decide it.",
  "topic.compose": "Groups the judgments of a snapshot under a few named headings. Grouping free text by meaning has no fixed rule.",
  "adr.retro": "Drafts the architecture decision nobody wrote down behind a large restructuring, from the pull requests of that time. What the team wanted is only in those texts, and a rule cannot read them.",
  "answer.agent": "Picks the views that answer a free question, and asks the decision model to route it. A question in plain words has no fixed form for a rule to parse. The numbers shown come from the analysis.",
};
const catalogue = (runs) =>
  [...new Map(runs.map((run) => [run.thinker, run.type])).entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([id, type]) => ({ id, type, model_use: type === "llm" || type === "decision_model" ? MODEL_USE[id] : null }));

const manifest = {
  repo: REPO,
  display_name: "Sample",
  github: GITHUB,
  default_ref: "main",
  cutoff: "2025-03-01",
  generated_at: RECORDED,
  snapshots: SNAPSHOTS,
  // The first pair stays first: the drift page opens with it.
  pairs: KEY_PAIRS.map((pair) => ({ label: pair.label, from: pair.from.commit, to: HEAD.commit, frame: pair.frame, from_label: pair.from.label, to_label: "head" })),
  kinds: sortKeys(kinds),
  board_kinds: sortKeys({ ...kinds, "git.commit": 7917, "code.symbols": 2, change: 1260 }),
  runs,
  usage: { ...usage, by_thinker: sortKeys(usage.by_thinker), by_model: sortKeys(usage.by_model) },
  head_source: headSource(snapshotNotes.head.payload),
  thinkers: catalogue(runs),
  resolution: { [T0.frame]: graphs.t0.resolution, [HEAD.frame]: graphs.head.resolution },
};

// ---------------------------------------------------------------------------
// Write
// ---------------------------------------------------------------------------

function sorted(value) {
  if (Array.isArray(value)) return value.map(sorted);
  if (value && typeof value === "object") return Object.fromEntries(Object.keys(value).sort().map((key) => [key, sorted(value[key])]));
  return value;
}
const dump = (file, value) => {
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, `${JSON.stringify(sorted(value), null, 1)}\n`);
};

const ids = new Set();
for (const item of notes) {
  if (ids.has(item.id)) throw new Error(`duplicate note id for ${item.kind}: ${item.summary}`);
  ids.add(item.id);
}
for (const relation of relations) {
  if (!ids.has(relation.from) || !ids.has(relation.to)) throw new Error("relation without note");
}

rmSync(OUT, { recursive: true, force: true });
const byKind = new Map();
for (const item of [...notes].sort((a, b) => a.id.localeCompare(b.id))) {
  const list = byKind.get(item.kind) ?? [];
  list.push(item);
  byKind.set(item.kind, list);
}
for (const [kind, list] of byKind) dump(path.join(OUT, "notes", `${kind}.json`), { kind, notes: list });

const seen = new Set();
const uniqueRelations = relations.filter((relation) => {
  const key = `${relation.from}|${relation.to}|${relation.type}|${relation.selector}`;
  if (seen.has(key)) return false;
  seen.add(key);
  return true;
});
uniqueRelations.sort((a, b) => a.from.localeCompare(b.from) || a.to.localeCompare(b.to) || a.type.localeCompare(b.type) || a.selector.localeCompare(b.selector));
dump(path.join(OUT, "relations.json"), uniqueRelations);

for (const [id, value] of attachments) {
  mkdirSync(path.join(OUT, "attachments"), { recursive: true });
  writeFileSync(path.join(OUT, "attachments", `${id}.json`), JSON.stringify(value));
}
dump(path.join(OUT, "manifest.json"), manifest);

console.log(`${notes.length} notes, ${uniqueRelations.length} relations, ${attachments.size} attachments -> ${OUT}`);

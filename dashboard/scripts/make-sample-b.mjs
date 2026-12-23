// Writes the sample export "sample-b" for the drift, decisions, ask, bonus and topics views.
// Run: node scripts/make-sample-b.mjs   (from dashboard/). The output is deterministic.
// The layout and every payload follow internal/export and internal/kind.

import { createHash } from "node:crypto";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.resolve(here, "../sample-results/sample-b");

const REPO = "sample-b";
const GITHUB = "example/campus";
const RECORDED = "2026-11-28T02:00:00Z";
const T0 = { label: "t0", commit: "1c9e4b7a2f6d8053b1a4c7e9d2f5a8b3c6e0d1f4", date: "2025-02-28T08:00:00Z" };
const HEAD = { label: "head", commit: "e7a3d05c9b1f4862a0d3c6f9b2e5a8d1c4f7b0e3", date: "2026-11-20T15:20:00Z" };
const frameOf = (snapshot) => `snap:${snapshot.commit.slice(0, 12)}`;
const PAIR = { label: "t0..head", frame: `pair:${T0.commit.slice(0, 12)}..${HEAD.commit.slice(0, 12)}` };

const id = (key) => `n_${createHash("sha256").update(key).digest("hex").slice(0, 16)}`;
const notes = [];
const relations = [];
const attachments = new Map();

function note(key, kind, level, summary, subject, payload, extra = {}) {
  const item = {
    id: id(key),
    kind,
    schema_version: 1,
    level,
    summary,
    subject: subject.map(([type, ref]) => ({ type, ref })),
    time_model: extra.time_model ?? "state",
    valid_from: extra.valid_from ?? HEAD.date,
    valid_to: null,
    recorded_at: RECORDED,
    status: extra.status ?? "active",
    confidence: extra.confidence ?? 1.0,
    payload,
    locator: extra.locator ?? null,
    frame: extra.frame ?? "repo",
    finding_key: extra.finding_key ?? null,
    thinker: extra.thinker ?? "",
    has_attachment: extra.attachment !== undefined,
  };
  if (extra.attachment !== undefined) attachments.set(item.id, extra.attachment);
  notes.push(item);
  return item.id;
}

function relate(from, to, type, selector = "", confidence = null) {
  relations.push({ from, to, type, selector, confidence });
}

const blob = (snapshot, file, start, end) =>
  `https://github.com/${GITHUB}/blob/${snapshot.commit}/${file}${start ? `#L${start}${end && end !== start ? `-L${end}` : ""}` : ""}`;

// ---------------------------------------------------------------------------
// Snapshots and dependency graphs
// ---------------------------------------------------------------------------

const snapshotNote = {};
for (const snapshot of [T0, HEAD]) {
  const files = snapshot === T0 ? 1184 : 1562;
  snapshotNote[snapshot.label] = note(
    `snapshot:${snapshot.label}`,
    "repo.snapshot",
    0,
    `Snapshot ${snapshot.label}: commit ${snapshot.commit.slice(0, 8)} of ${snapshot.date.slice(0, 10)} with ${files} files`,
    [["repo", REPO], ["commit", snapshot.commit]],
    {
      label: snapshot.label,
      commit: snapshot.commit,
      date: snapshot.date,
      files,
      by_language: snapshot === T0
        ? { java: { files: 792, bytes: 5120400 }, typescript: { files: 392, bytes: 1830200 } }
        : { java: { files: 1041, bytes: 6904100 }, typescript: { files: 521, bytes: 2511900 } },
      by_role: snapshot === T0 ? { production: 861, test: 301, other: 22 } : { production: 1120, test: 414, other: 28 },
    },
    {
      frame: frameOf(snapshot),
      valid_from: snapshot.date,
      thinker: "feeder.git",
      locator: { commit: snapshot.commit, path: null, start: null, end: null, url: `https://github.com/${GITHUB}/tree/${snapshot.commit}` },
    },
  );
}

const MODULES_T0 = [
  ["core", "platform", 96, 18200],
  ["auth", "platform", 48, 7400],
  ["course", "teaching", 142, 31800],
  ["exam", "teaching", 171, 42600],
  ["grading", "teaching", 88, 19900],
  ["notification", "platform", 37, 6100],
  ["search", "platform", 41, 8800],
  ["legacy-report", "teaching", 29, 9300],
  ["web", "client", 209, 38700],
];
const MODULES_HEAD = [
  ["core", "platform", 104, 19700],
  ["auth", "platform", 52, 8100],
  ["course", "teaching", 163, 36900],
  ["exam", "teaching", 228, 58300],
  ["grading", "teaching", 131, 30200],
  ["notification", "platform", 49, 8600],
  ["search", "platform", 57, 12400],
  ["billing", "platform", 74, 14100],
  ["web", "client", 262, 49800],
];
const EDGES_T0 = [
  ["web", "course", 42], ["web", "exam", 31], ["web", "auth", 18], ["web", "search", 9], ["web", "legacy-report", 4],
  ["course", "core", 55], ["course", "notification", 8],
  ["exam", "core", 61], ["exam", "course", 24], ["exam", "notification", 5],
  ["grading", "exam", 37], ["grading", "core", 20],
  ["notification", "core", 12],
  ["auth", "core", 15], ["core", "auth", 3],
  ["search", "core", 11], ["search", "course", 14],
  ["legacy-report", "grading", 9], ["legacy-report", "exam", 6],
];
const EDGES_HEAD = [
  ["web", "course", 47], ["web", "exam", 36], ["web", "auth", 18], ["web", "search", 12], ["web", "billing", 7],
  ["course", "core", 58], ["course", "notification", 8],
  ["exam", "core", 66], ["exam", "course", 27], ["exam", "notification", 19], ["exam", "grading", 6],
  ["grading", "exam", 41], ["grading", "core", 22], ["grading", "notification", 4],
  ["notification", "core", 12],
  ["auth", "core", 15],
  ["search", "core", 11], ["search", "course", 14], ["search", "exam", 6],
  ["billing", "core", 9], ["billing", "auth", 5], ["billing", "course", 3],
];

const javaFile = (module, name) => `src/main/java/campus/${module.replace("-", "")}/${name}.java`;
const SAMPLE_FILES = {
  "web->billing": ["web/src/billing/invoice-list.component.ts", javaFile("billing", "api/InvoiceApi"), 4],
  "exam->grading": [javaFile("exam", "service/ExamSubmissionService"), javaFile("grading", "service/GradeCalculator"), 12],
  "search->exam": [javaFile("search", "index/ExamIndexer"), javaFile("exam", "repository/ExamRepository"), 7],
  "grading->notification": [javaFile("grading", "service/GradeReleaseService"), javaFile("notification", "api/NotificationApi"), 9],
  "billing->core": [javaFile("billing", "service/InvoiceService"), javaFile("core", "util/Money"), 5],
  "billing->auth": [javaFile("billing", "web/InvoiceResource"), javaFile("auth", "api/CurrentUser"), 6],
  "billing->course": [javaFile("billing", "service/CourseFeeService"), javaFile("course", "api/CourseApi"), 8],
  "exam->notification": [javaFile("exam", "service/ExamSessionService"), javaFile("notification", "service/MailSender"), 14],
};

const graphNote = {};
for (const [snapshot, modules, edges] of [[T0, MODULES_T0, EDGES_T0], [HEAD, MODULES_HEAD, EDGES_HEAD]]) {
  const references = edges.reduce((sum, edge) => sum + edge[2], 0);
  graphNote[snapshot.label] = note(
    `graph:${snapshot.label}`,
    "code.dependency_graph",
    1,
    `Dependency graph of ${snapshot.label}: ${modules.length} modules, ${edges.length} module edges, ${references} references between modules`,
    [["repo", REPO]],
    {
      commit: snapshot.commit,
      modules: modules.map(([name, group, files, loc]) => ({ name, group, files, loc })),
      module_edges: edges.map(([src, dst, weight]) => {
        const sample = SAMPLE_FILES[`${src}->${dst}`];
        return { src, dst, weight, samples: sample ? [{ src_file: sample[0], dst_file: sample[1], line: sample[2] }] : [] };
      }),
      resolution: snapshot === T0
        ? { resolved: 6120, external: 14880, unresolved: 141, heuristic: 302, rate: 0.977 }
        : { resolved: 8344, external: 19210, unresolved: 173, heuristic: 391, rate: 0.98 },
    },
    {
      frame: frameOf(snapshot),
      valid_from: snapshot.date,
      thinker: "model.dependencies",
      attachment: {
        files: [javaFile("exam", "service/ExamSubmissionService"), javaFile("grading", "service/GradeCalculator"), javaFile("search", "index/ExamIndexer"), javaFile("exam", "repository/ExamRepository")],
        file_module: [3, 4, 6, 3],
        modules: modules.map(([name]) => name),
        edges: [[0, 1, 12, 0], [2, 3, 7, 0]],
        test_edges: [],
      },
    },
  );
  relate(graphNote[snapshot.label], snapshotNote[snapshot.label], "derived_from");
}

// ---------------------------------------------------------------------------
// Metrics
// ---------------------------------------------------------------------------

const METRICS = {
  t0: {
    repo: { "repo.modules": 9, "repo.module_edges": 19, "repo.cross_module_refs": 384, "repo.cycle_count": 1, "repo.file_cycle_count": 14, "repo.files": 1184 },
    instability: { core: 0.14, auth: 0.33, course: 0.4, exam: 0.5, grading: 0.67, notification: 0.33, search: 0.67, web: 1.0, "legacy-report": 0.67 },
    fan_in: { core: 6, auth: 2, course: 3, exam: 3, grading: 1, notification: 2, search: 1, web: 0, "legacy-report": 1 },
  },
  head: {
    repo: { "repo.modules": 9, "repo.module_edges": 22, "repo.cross_module_refs": 446, "repo.cycle_count": 1, "repo.file_cycle_count": 9, "repo.files": 1562 },
    instability: { core: 0.0, auth: 0.33, course: 0.33, exam: 0.57, grading: 0.75, notification: 0.25, search: 0.75, web: 1.0, billing: 0.75 },
    fan_in: { core: 7, auth: 2, course: 4, exam: 3, grading: 1, notification: 3, search: 1, web: 0, billing: 1 },
  },
};
const metricNote = {};
for (const snapshot of [T0, HEAD]) {
  const data = METRICS[snapshot.label];
  const common = { frame: frameOf(snapshot), valid_from: snapshot.date, thinker: "model.metrics" };
  for (const [metric, value] of Object.entries(data.repo)) {
    const metricId = note(`metric:${snapshot.label}:${metric}`, "metric.value", 2, `${metric} at ${snapshot.label}: ${value}`, [["repo", REPO]], { metric, scope: "repo", value, unit: "", details: {} }, common);
    relate(metricId, graphNote[snapshot.label], "derived_from");
  }
  for (const [name, table] of [["module.instability", data.instability], ["module.fan_in", data.fan_in]]) {
    for (const [module, value] of Object.entries(table)) {
      const metricId = metricNote[`${snapshot.label}:${name}:${module}`] = note(`metric:${snapshot.label}:${name}:${module}`, "metric.value", 2, `${name} of ${module} at ${snapshot.label}: ${value}`, [["module", module]], { metric: name, scope: "module", value, unit: "", details: {} }, common);
      relate(metricId, graphNote[snapshot.label], "derived_from");
    }
  }
}

// ---------------------------------------------------------------------------
// Changes with their pull requests
// ---------------------------------------------------------------------------

const CHANGES = [
  [398, "Remove the user lookup from core", "2025-07-14T10:12:00Z", ["core", "auth"], 14, ["M. Okafor"], "Core must not know the auth module. The lookup moves behind an interface that auth implements.", ["CAMP-812"]],
  [405, "Retire the legacy report module", "2025-08-04T13:40:00Z", ["legacy-report", "web", "grading"], 41, ["L. Brandt", "M. Okafor"], "The legacy report is replaced by the grading export. This removes the module and its page.", ["CAMP-790"]],
  [412, "Add billing as its own module", "2025-08-19T09:05:00Z", ["billing", "web", "core", "auth", "course"], 96, ["S. Ito"], "Invoices for course fees. Billing gets its own module and uses course only through CourseApi.", ["CAMP-640"]],
  [431, "Recalculate grades when a submission is reopened", "2026-05-06T16:22:00Z", ["exam", "grading"], 23, ["T. Nguyen"], "A reopened submission must trigger a new grade. The exam service calls the grade calculator directly.", ["CAMP-1104"]],
  [439, "Send exam reminders by mail", "2026-05-27T11:48:00Z", ["exam", "notification"], 31, ["T. Nguyen", "L. Brandt"], "Students get a reminder one day before an exam. Uses the mail sender of the notification module.", ["CAMP-1120"]],
  [447, "Index exams for the global search", "2026-06-18T08:31:00Z", ["search", "exam"], 18, ["A. Rossi"], "Exams show up in the global search. The indexer reads the exam repository.", ["CAMP-1131"]],
];
const changeNote = {};
for (const [pr, title, mergedAt, modules, files, authors, intent, refs] of CHANGES) {
  changeNote[pr] = note(
    `change:pr:${pr}`,
    "change",
    1,
    `Pull request #${pr}: ${title}`,
    [["pr", String(pr)], ...modules.map((module) => ["module", module])],
    {
      change_id: `pr:${pr}`,
      title,
      pr_number: pr,
      issue_numbers: [],
      external_refs: refs,
      commits: [createHash("sha1").update(`commit:${pr}`).digest("hex")],
      authors,
      merged_at: mergedAt,
      labels: pr === 405 ? ["cleanup"] : pr === 412 ? ["feature"] : [],
      intent,
      files,
      modules,
      ci: { runs: 3, failed: pr === 431 ? 1 : 0 },
      release: pr < 420 ? "2025.3" : "2026.2",
    },
    { time_model: "event", valid_from: mergedAt, thinker: "link.changes", frame: "repo" },
  );
}

// ---------------------------------------------------------------------------
// Drift items of the pair
// ---------------------------------------------------------------------------

const driftNote = {};
function drift(key, type, title, direction, magnitude, measures, modules, extra = {}) {
  const subject = modules.length > 0 ? modules.map((module) => ["module", module]) : [["repo", REPO]];
  const selectors = extra.selectors ?? [];
  driftNote[key] = note(
    `drift:${key}`,
    "drift.item",
    2,
    title,
    subject,
    {
      type,
      title,
      from_commit: T0.commit,
      to_commit: HEAD.commit,
      direction,
      magnitude,
      measures,
      modules,
      graph_selectors: selectors,
      locations: extra.locations ?? [],
      changes: (extra.changes ?? []).map((pr) => `pr:${pr}`),
    },
    { frame: PAIR.frame, valid_from: HEAD.date, thinker: "drift.diff" },
  );
  relate(driftNote[key], graphNote.head, "derived_from");
  relate(driftNote[key], graphNote.t0, "derived_from");
  for (const selector of selectors) relate(driftNote[key], type === "edge_removed" ? graphNote.t0 : graphNote.head, "evidence", selector);
  for (const pr of extra.changes ?? []) relate(driftNote[key], changeNote[pr], "relates_to", "", 0.9);
  return driftNote[key];
}
const loc = (file, start, end, role) => ({ path: file, start, end, role });

const NEW_USAGES = [
  ["web", "billing", 7, 0.36, [412], [loc("web/src/billing/invoice-list.component.ts", 4, 4, "import of the billing client"), loc("web/src/billing/invoice-detail.component.ts", 3, 5, "import of the billing client")]],
  ["billing", "core", 9, 0.41, [412], [loc(javaFile("billing", "service/InvoiceService"), 5, 6, "import of core.util.Money")]],
  ["billing", "auth", 5, 0.27, [412], [loc(javaFile("billing", "web/InvoiceResource"), 6, 6, "import of auth.api.CurrentUser")]],
  ["billing", "course", 3, 0.2, [412], [loc(javaFile("billing", "service/CourseFeeService"), 8, 8, "import of course.api.CourseApi")]],
  ["exam", "grading", 6, 0.74, [431], [loc(javaFile("exam", "service/ExamSubmissionService"), 12, 13, "import of grading.service.GradeCalculator"), loc(javaFile("exam", "service/ExamSubmissionService"), 88, 96, "call that closes the cycle")]],
  ["search", "exam", 6, 0.58, [447], [loc(javaFile("search", "index/ExamIndexer"), 7, 8, "import of exam.repository.ExamRepository")]],
  ["grading", "notification", 4, 0.22, [], [loc(javaFile("grading", "service/GradeReleaseService"), 9, 9, "import of notification.api.NotificationApi")]],
];
for (const [src, dst, weight, magnitude, changes, locations] of NEW_USAGES) {
  drift(`new_usage:${src}->${dst}`, "new_usage", `${src} now uses ${dst} at ${weight} places`, "neutral", magnitude, { src, dst, weight_after: weight }, [src, dst], { selectors: [`${src}->${dst}`], locations, changes });
}
const REMOVED = [
  ["core", "auth", 3, 0.31, [398], [loc(javaFile("core", "user/UserLookup"), 4, 4, "import that existed at t0")]],
  ["legacy-report", "grading", 9, 0.38, [405], []],
  ["legacy-report", "exam", 6, 0.3, [405], []],
  ["web", "legacy-report", 4, 0.24, [405], []],
];
for (const [src, dst, weight, magnitude, changes, locations] of REMOVED) {
  drift(`edge_removed:${src}->${dst}`, "edge_removed", `${src} no longer uses ${dst}`, src === "core" ? "better" : "neutral", magnitude, { src, dst, weight_before: weight }, [src, dst], { selectors: [`${src}->${dst}`], locations, changes });
}
drift("edge_weight:exam->notification", "edge_weight", "exam uses notification at 19 places, up from 5", "neutral", 0.46, { src: "exam", dst: "notification", weight_before: 5, weight_after: 19 }, ["exam", "notification"], {
  selectors: ["exam->notification"],
  locations: [loc(javaFile("exam", "service/ExamSessionService"), 14, 16, "imports of notification.service"), loc(javaFile("exam", "service/ExamReminderJob"), 6, 7, "import of notification.service.MailSender")],
  changes: [439],
});
drift("cycle_added:exam|grading", "cycle_added", "New cycle between exam and grading", "worse", 0.88, { modules: ["exam", "grading"] }, ["exam", "grading"], {
  selectors: ["exam->grading", "grading->exam"],
  locations: [loc(javaFile("exam", "service/ExamSubmissionService"), 88, 96, "call that closes the cycle")],
  changes: [431],
});
drift("cycle_removed:auth|core", "cycle_removed", "The cycle between auth and core is gone", "better", 0.62, { modules: ["auth", "core"] }, ["auth", "core"], { selectors: ["core->auth"], changes: [398] });
drift("metric_delta:repo.cross_module_refs", "metric_delta", "References between modules rose from 384 to 446", "neutral", 0.33, { metric: "repo.cross_module_refs", before: 384, after: 446, delta: 62, relative: 0.161 }, []);
drift("metric_delta:repo.file_cycle_count", "metric_delta", "File cycles fell from 14 to 9", "better", 0.4, { metric: "repo.file_cycle_count", before: 14, after: 9, delta: -5, relative: -0.357 }, []);
drift("metric_delta:module.instability:grading", "metric_delta", "Instability of grading rose from 0.67 to 0.75", "worse", 0.29, { metric: "module.instability", before: 0.67, after: 0.75, delta: 0.08, relative: 0.119 }, ["grading"]);
drift("metric_delta:module.instability:core", "metric_delta", "Instability of core fell from 0.14 to 0.00", "better", 0.35, { metric: "module.instability", before: 0.14, after: 0.0, delta: -0.14, relative: -1.0 }, ["core"]);
const HOTSPOTS = [
  [javaFile("exam", "service/ExamSessionService"), 0.41, 0.93, "exam", 0.81],
  [javaFile("grading", "service/GradeCalculator"), 0.22, 0.81, "grading", 0.77],
  ["web/src/exam/exam-page.component.ts", 0.35, 0.78, "web", 0.6],
];
for (const [file, before, after, module, magnitude] of HOTSPOTS) {
  const name = file.split("/").at(-1);
  drift(`hotspot_emerging:${file}`, "hotspot_emerging", `${name} became a hotspot: ${before.toFixed(2)} to ${after.toFixed(2)}`, "worse", magnitude, { path: file, before, after }, [module], { locations: [loc(file, 1, 40, "file with the rising hotspot value")] });
}
const API_DRIFT = [
  ["api_added", "POST", "/api/billing/invoices", "InvoiceResource.create", javaFile("billing", "web/InvoiceResource"), 41, "billing", 0.3, [412]],
  ["api_added", "GET", "/api/billing/invoices/{id}", "InvoiceResource.get", javaFile("billing", "web/InvoiceResource"), 58, "billing", 0.3, [412]],
  ["api_added", "GET", "/api/exams/{id}/grades", "ExamGradeResource.list", javaFile("exam", "web/ExamGradeResource"), 33, "exam", 0.28, [431]],
  ["api_removed", "GET", "/api/reports/legacy", "LegacyReportResource.export", javaFile("legacy-report", "web/LegacyReportResource"), 27, "legacy-report", 0.34, [405]],
  ["api_removed", "DELETE", "/api/exams/{id}/sessions", "ExamSessionResource.deleteAll", javaFile("exam", "web/ExamSessionResource"), 112, "exam", 0.34, []],
  ["api_changed", "PUT", "/api/exams/{id}", "ExamAdminResource.update", javaFile("exam", "web/ExamAdminResource"), 64, "exam", 0.25, []],
  ["api_path_changed", "POST", "/api/auth/login", "LoginResource.login", javaFile("auth", "web/LoginResource"), 97, "auth", 0.25, [], "/api/login"],
];
for (const [type, method, route, handler, file, line, module, magnitude, changes, pathBefore] of API_DRIFT) {
  const verb = type === "api_added" ? "New endpoint" : type === "api_removed" ? "Removed endpoint" : "Changed endpoint";
  const measures = { method, path: route, handler, file, line };
  if (type === "api_changed") measures.change = "handler moved from ExamResource.update to ExamAdminResource.update";
  if (pathBefore) Object.assign(measures, { path_before: pathBefore, file_before: file });
  const title = pathBefore ? `Endpoint path changed: ${method} ${pathBefore} to ${route}` : `${verb} ${method} ${route}`;
  drift(`${type}:${method} ${route}`, type, title, "neutral", magnitude, measures, [module], { locations: [loc(file, line, line + 6, "handler method")], changes });
}

// ---------------------------------------------------------------------------
// Changepoints
// ---------------------------------------------------------------------------

const changepointNote = {};
const CHANGEPOINTS = [
  ["cp1", "2025-07-01", "2025-09-30", 0.82, "Billing split off and the legacy report removed", ["billing", "web", "core", "auth", "legacy-report"],
    ["new_usage:web->billing", "new_usage:billing->core", "new_usage:billing->auth", "new_usage:billing->course", "edge_removed:core->auth", "edge_removed:legacy-report->grading", "edge_removed:legacy-report->exam", "edge_removed:web->legacy-report", "cycle_removed:auth|core"]],
  ["cp2", "2026-04-01", "2026-06-30", 0.64, "Exam, grading and search grow together", ["exam", "grading", "notification", "search"],
    ["new_usage:exam->grading", "cycle_added:exam|grading", "edge_weight:exam->notification", "new_usage:search->exam"]],
];
for (const [key, from, to, score, title, modules, items] of CHANGEPOINTS) {
  changepointNote[key] = note(
    `changepoint:${key}`,
    "drift.changepoint",
    2,
    `${title} (${from} to ${to})`,
    modules.map((module) => ["module", module]),
    { window_from: from, window_to: to, from_commit: T0.commit, to_commit: HEAD.commit, score, modules, items: items.map((item) => driftNote[item]), title },
    { frame: PAIR.frame, valid_from: `${to}T00:00:00Z`, thinker: "drift.changepoints" },
  );
  for (const item of items) relate(changepointNote[key], driftNote[item], "derived_from");
}

// ---------------------------------------------------------------------------
// Decisions and rules
// ---------------------------------------------------------------------------

const adrNote = {};
function adr(key, adrId, title, origin, status, date, context, decision, consequences, sources, file) {
  const derived = origin === "derived";
  adrNote[key] = note(
    `adr:${adrId}`,
    "adr",
    derived ? 3 : 0,
    `${adrId}: ${title}`,
    [["adr", adrId]],
    { adr_id: adrId, title, origin, adr_status: status, date, context, decision, consequences, sources, path: file, model: derived ? "llm-large" : "" },
    {
      time_model: "decision",
      valid_from: `${date}T00:00:00Z`,
      frame: "repo",
      thinker: derived ? "adr.retro" : "feeder.adr",
      confidence: derived ? 0.6 : 1.0,
      locator: derived ? null : { commit: HEAD.commit, path: file, start: 1, end: 40, url: blob(HEAD, file, 1, 40) },
    },
  );
  for (const source of sources) relate(adrNote[key], source, "derived_from");
  return adrNote[key];
}
adr("a1", "ADR-0001", "Layered packages: web, service, data", "documented", "superseded", "2023-05-10",
  "The first version of campus was one deployable with a handful of features. Every feature was written by the same four people.",
  "Code is ordered by technical layer. The packages are web, service and data. A layer may only use the layer below it.",
  "Features are spread over three packages. Adding a feature touches all layers.", [], "docs/adr/0001-layered-packages.md");
adr("a2", "ADR-0002", "Modules by domain with an api package", "documented", "accepted", "2024-02-14",
  "With twelve developers, changes to exams and courses kept colliding in the service layer.",
  "The code is ordered by domain module. Another module may use a module only through its api, domain and dto packages. Grading depends on exam, never the other way.",
  "Each module can change its internals freely. Calls across modules need an api method first.", [], "docs/adr/0002-modules-by-domain.md");
adr("d1", "D-01", "Billing is its own module", "derived", "proposed", "2025-08-19",
  "Pull request #412 added invoices for course fees. It created the module billing instead of extending course.",
  "Billing is a separate module. It reads course data only through CourseApi and has no access to exam or grading.",
  "Course does not know about money. Billing can be released on its own schedule.", [changeNote[412], changeNote[405], changepointNote.cp1], null);
adr("d2", "D-02", "Exam may call the grade calculator", "derived", "proposed", "2026-05-06",
  "Pull request #431 lets the exam service start a new grade calculation when a submission is reopened.",
  "The exam module calls GradeCalculator directly. This lifts the direction rule of ADR-0002 for this one call.",
  "Exam and grading now depend on each other. The two modules can no longer be built or released separately.", [changeNote[431], changeNote[439], changepointNote.cp2], null);
adr("d3", "D-03", "Search reads other modules through their api only", "derived", "proposed", "2025-09-02",
  "After the billing split, the search indexers were the last code that read repositories of other modules.",
  "Indexers of the search module use the api package of the module they index. They do not read its repositories.",
  "A module can change its tables without breaking search. Each new index needs an api method.", [changeNote[412], changepointNote.cp1], null);
relate(adrNote.a2, adrNote.a1, "supersedes");
relate(adrNote.d2, adrNote.a2, "patches", "", 0.7);
relate(adrNote.d1, adrNote.a2, "relates_to", "", 0.8);
relate(adrNote.d3, adrNote.a2, "relates_to", "", 0.75);
relate(adrNote.d3, adrNote.d1, "relates_to", "", 0.5);

const ruleNote = {};
ruleNote.access = note(
  "rule:module-access",
  "rule",
  0,
  "Other modules use a module only through api, domain and dto",
  [["rule", "module-access"]],
  {
    rule_id: "module-access",
    title: "Other modules use a module only through api, domain and dto",
    type: "allowed_access",
    description: "Classes outside a module may only use its packages api, domain and dto.",
    origin: "architecture_test",
    source_path: "src/test/java/campus/architecture/ModuleAccessArchitectureTest.java",
    approximation: "The test checks dependencies in the bytecode. This check reads imports only, so access through reflection and generated code is not seen.",
    params: { modules_under: "src/main/java/campus", allowed_subpackages: ["api", "domain", "dto"], ignored: { exam: ["ExamSessionCache"] } },
  },
  { time_model: "decision", valid_from: "2024-03-01T00:00:00Z", thinker: "feeder.rules", frame: "repo" },
);
ruleNote.search = note(
  "rule:search-no-exam",
  "rule",
  0,
  "Search must not depend on exam",
  [["rule", "search-no-exam"]],
  {
    rule_id: "search-no-exam",
    title: "Search must not depend on exam",
    type: "forbidden_dependency",
    description: "Exam data is confidential until an exam is published. The search module must not import the exam module.",
    origin: "documented",
    source_path: "docs/architecture/modules.md",
    approximation: "",
    params: { from: "search", to: "exam" },
  },
  { time_model: "decision", valid_from: "2024-06-12T00:00:00Z", thinker: "feeder.rules", frame: "repo" },
);

// ---------------------------------------------------------------------------
// Code spans, findings, ranking, judgments
// ---------------------------------------------------------------------------

const spanNote = {};
function span(key, file, start, text, role, language = "java") {
  const end = start + text.replace(/\n$/, "").split("\n").length - 1;
  spanNote[key] = note(
    `span:${key}`,
    "code.span",
    0,
    `${role} in ${file.split("/").at(-1)}`,
    [["file", file]],
    { path: file, start, end, text, language, commit: HEAD.commit, url: blob(HEAD, file, start, end), role },
    { frame: frameOf(HEAD), thinker: "evidence.spans", locator: { commit: HEAD.commit, path: file, start, end, url: blob(HEAD, file, start, end) } },
  );
  return spanNote[key];
}
span("exam-grading-import", javaFile("exam", "service/ExamSubmissionService"), 10,
  "import campus.exam.domain.Submission;\nimport campus.exam.repository.SubmissionRepository;\nimport campus.grading.service.GradeCalculator;\nimport campus.grading.service.GradeResult;\nimport org.springframework.stereotype.Service;\n",
  "Import of the grading service");
span("exam-grading-call", javaFile("exam", "service/ExamSubmissionService"), 88,
  "    public Submission reopen(long submissionId) {\n        Submission submission = submissions.getReferenceById(submissionId);\n        submission.setState(SubmissionState.OPEN);\n        // a reopened submission needs a fresh grade\n        GradeResult result = gradeCalculator.recalculate(submission);\n        submission.setGrade(result.grade());\n        return submissions.save(submission);\n    }\n",
  "Call that closes the cycle");
span("search-exam-import", javaFile("search", "index/ExamIndexer"), 5,
  "import campus.core.search.Indexer;\nimport campus.exam.domain.Exam;\nimport campus.exam.repository.ExamRepository;\nimport org.springframework.stereotype.Component;\n",
  "Import of the exam repository");
span("web-exam-internal", javaFile("web", "ExamPageController"), 6,
  "import campus.exam.api.ExamApi;\nimport campus.exam.service.ExamSessionService;\nimport campus.exam.service.internal.SessionLock;\n",
  "Import of an internal exam package");
// The thinly reviewed pull requests of the year before head that added lines to exam, as review.depth writes them
// and detector.review sums them: [number, title, merged, approvals, review comments, changed lines, self-merge,
// minutes to merge, lines added to exam, lines added to other modules]. #431, #439 and #447 are the changes above.
const THIN = [
  [431, "Recalculate grades when a submission is reopened", "2026-05-06T16:22:00Z", 0, 0, 612, true, 34, 431, { grading: 96 }],
  [439, "Send exam reminders by mail", "2026-05-27T11:48:00Z", 1, 0, 488, false, 51, 402, { notification: 22 }],
  [447, "Index exams for the global search", "2026-06-18T08:31:00Z", 1, 1, 530, false, 190, 311, { search: 168 }],
  [452, "Let examiners extend a running session", "2026-07-02T09:14:00Z", 1, 1, 420, false, 75, 68, {}],
  [418, "Close sessions left open after the end time", "2025-12-03T14:40:00Z", 0, 0, 176, true, 22, 61, {}],
  [456, "Store the seat number with the session", "2026-07-21T10:05:00Z", 1, 0, 150, false, 140, 55, {}],
  [423, "Reject submissions after the deadline", "2026-01-14T08:51:00Z", 1, 0, 144, true, 48, 52, {}],
  [460, "Show the remaining time in the exam header", "2026-08-04T15:30:00Z", 1, 0, 138, false, 260, 49, { web: 20 }],
  [427, "Lock a submission while it is graded", "2026-02-02T11:12:00Z", 0, 0, 132, true, 15, 46, {}],
  [463, "Copy exam settings from the last term", "2026-08-19T13:47:00Z", 1, 1, 460, false, 95, 43, { course: 30 }],
  [434, "Allow a second attempt for excused students", "2026-05-12T09:33:00Z", 1, 0, 120, false, 310, 40, {}],
  [466, "Log every state change of a submission", "2026-09-01T08:20:00Z", 1, 0, 116, true, 44, 38, {}],
  [442, "Rename exam rooms in the planner", "2026-06-02T16:05:00Z", 0, 0, 110, true, 12, 35, {}],
  [469, "Cache the exam list per course", "2026-09-15T10:41:00Z", 1, 0, 106, false, 180, 33, {}],
  [444, "Send the session summary to the examiner", "2026-06-09T12:18:00Z", 1, 0, 102, false, 205, 31, { notification: 8 }],
  [472, "Validate the time zone of an exam date", "2026-10-06T09:02:00Z", 1, 0, 98, true, 39, 29, {}],
  [449, "Export the submission list as CSV", "2026-06-23T14:55:00Z", 0, 0, 94, false, 27, 27, {}],
  [475, "Hide unpublished exams from students", "2026-10-20T11:36:00Z", 1, 0, 90, false, 125, 25, {}],
  [454, "Count late submissions per exam", "2026-07-14T08:44:00Z", 1, 0, 86, true, 58, 23, {}],
  [478, "Keep the draft of an answer on reconnect", "2026-11-03T15:12:00Z", 1, 0, 70, false, 230, 13, {}],
  [481, "Fix the order of questions in a printout", "2026-11-10T10:27:00Z", 0, 0, 64, false, 19, 12, {}],
  [458, "Trim spaces in exam titles", "2026-07-28T09:09:00Z", 1, 0, 58, false, 66, 9, {}],
  [484, "Round the session length to minutes", "2026-11-17T13:58:00Z", 1, 0, 52, false, 88, 7, {}],
];
const SESSION_FILE = javaFile("exam", "service/ExamSessionService");
const SUBMISSION_FILE = javaFile("exam", "service/ExamSubmissionService");
const sessionLines = (exam) => Math.round(exam * 0.6);
const thinTotals = THIN.reduce(
  (sum, [, , , approvals, comments, , selfMerge, , exam]) => ({
    lines: sum.lines + exam, session: sum.session + sessionLines(exam), submission: sum.submission + exam - sessionLines(exam),
    noApproval: sum.noApproval + (approvals === 0), selfMerged: sum.selfMerged + selfMerge, comments: sum.comments + comments,
  }),
  { lines: 0, session: 0, submission: 0, noApproval: 0, selfMerged: 0, comments: 0 },
);
span("thin-exam-session", SESSION_FILE, 1,
  "package campus.exam.service;\n\nimport campus.core.time.Clock;\nimport campus.exam.domain.Exam;\nimport campus.exam.domain.ExamSession;\nimport campus.exam.repository.ExamRepository;\nimport campus.exam.repository.ExamSessionRepository;\nimport campus.notification.service.MailSender;\nimport org.springframework.stereotype.Service;\n",
  `took ${thinTotals.session.toLocaleString("en-US")} of these lines`);
span("thin-exam-submission", SUBMISSION_FILE, 1,
  "package campus.exam.service;\n\nimport campus.exam.domain.Submission;\nimport campus.exam.domain.SubmissionState;\n",
  `took ${thinTotals.submission.toLocaleString("en-US")} of these lines`);
span("hotspot-session", javaFile("exam", "service/ExamSessionService"), 120,
  "    public ExamSession start(long examId, long studentId) {\n        Exam exam = exams.getReferenceById(examId);\n        if (exam.isClosed() || !exam.isVisibleTo(studentId)) {\n            throw new ExamNotAvailableException(examId);\n        }\n        ExamSession session = sessions.findOpen(examId, studentId).orElseGet(() -> create(exam, studentId));\n        if (session.isExpired(clock.now())) {\n            session = extendOrClose(session, exam);\n        }\n        mailSender.sendStarted(session);\n        return session;\n    }\n",
  "Most complex function of the hotspot");

// How the thinly reviewed exam pull requests were reviewed (review.depth, kind change.review)
const reviewNote = {};
for (const [pr, title, mergedAt, approvals, comments, lines, selfMerge, minutes, exam, other] of THIN) {
  const modules = ["exam", ...Object.keys(other)];
  const perHundred = Math.round((comments * 100 / lines) * 1000) / 1000;
  const openedAt = new Date(Date.parse(mergedAt) - minutes * 60000).toISOString().replace(".000Z", "Z");
  const author = `dev${pr % 7}`;
  reviewNote[pr] = note(
    `review:pr:${pr}`,
    "change.review",
    1,
    `Pull request #${pr} was merged with ${approvals} approval${approvals === 1 ? "" : "s"} and ${comments} review comment${comments === 1 ? "" : "s"} on ${lines} changed lines, ${minutes} minutes after it was opened; it counts as thinly reviewed.`,
    [["pr", String(pr)], ...modules.map((module) => ["module", module])],
    {
      change_id: `pr:${pr}`, pr_number: pr, title, merged_at: mergedAt, opened_at: openedAt,
      author, merged_by: selfMerge ? author : "maintainer", bot: false,
      self_merge: selfMerge, approvals, changes_requested: 0, reviewers: approvals, review_comments: comments,
      review_threads: comments, conversation_comments: 2, changed_lines: lines, lines_source: "github",
      comments_per_100_lines: perHundred, minutes_to_merge: minutes, thin: true, reviews_complete: true,
      modules, module_added: Object.fromEntries(Object.entries({ exam, ...other }).sort(([x], [y]) => x.localeCompare(y))),
      file_added: { [SESSION_FILE]: sessionLines(exam), [SUBMISSION_FILE]: exam - sessionLines(exam) },
    },
    { time_model: "event", valid_from: mergedAt, thinker: "review.depth", frame: "repo" },
  );
  if (changeNote[pr]) relate(reviewNote[pr], changeNote[pr], "derived_from");
}
// detector.review keeps the 20 largest by lines added to the module, then by number (maxReviewEvidence in internal/thinkers/findings/review.go)
const thinShown = [...THIN].sort((x, y) => y[8] - x[8] || x[0] - y[0]).slice(0, 20).map(([pr]) => pr);
const largestThin = THIN.find(([pr]) => pr === thinShown[0]);
const THIN_ADDED = 2710;
const thinTitle = `exam took ${thinTotals.lines.toLocaleString("en-US")} lines through ${THIN.length} thinly reviewed pull requests`;

const findingNote = {};
const rankedNote = {};
const judgmentNote = {};
const FINDINGS = [
  ["rule_violation:search|exam", "rule_violation", "architecture", "search imports exam against the rule", ["search", "exam"], { references: 6, rule: "search-no-exam" }, ["search->exam"], ["search-exam-import"], 0.83, { severity: 1.0, reach: 0.88, activity: 0.94, confidence: 1.0 }],
  ["rule_violation:exam|grading", "rule_violation", "architecture", "exam calls grading against ADR-0002", ["exam", "grading"], { references: 6, decision: "ADR-0002" }, ["exam->grading"], ["exam-grading-import", "exam-grading-call"], 0.79, { severity: 1.0, reach: 0.86, activity: 0.92, confidence: 1.0 }],
  ["cycle.module:exam|grading", "cycle.module", "architecture", "Cycle between exam and grading", ["exam", "grading"], { references: 47, modules: 2, weakest_edge: "exam->grading", weakest_edge_references: 6 }, ["exam->grading", "grading->exam"], ["exam-grading-call"], 0.71, { severity: 0.9, reach: 0.86, activity: 0.92, confidence: 1.0 }],
  ["rule_violation:web|exam", "rule_violation", "architecture", "web uses internal packages of exam", ["web", "exam"], { references: 2, rule: "module-access" }, ["web->exam"], ["web-exam-internal"], 0.52, { severity: 1.0, reach: 0.61, activity: 0.86, confidence: 0.98 }],
  ["hotspot:ExamSessionService", "hotspot", "change_risk", "ExamSessionService changes often and is complex", ["exam"], { churn_12m: 64, complexity: 211, hotspot: 0.93 }, [], ["hotspot-session"], 0.49, { severity: 0.7, reach: 0.78, activity: 0.99, confidence: 0.9 }],
  ["thin_review:exam", "thin_review", "change_risk", thinTitle, ["exam"],
    { thin_lines: thinTotals.lines, added_lines: THIN_ADDED, thin_share: Math.round((thinTotals.lines / THIN_ADDED) * 10000) / 10000, thin_pull_requests: THIN.length, without_approval: thinTotals.noApproval, self_merged: thinTotals.selfMerged, review_comments: thinTotals.comments, fan_in: 3, fan_in_rank: 3, modules: 9, reach_percentile: 0.625, window_from: "2025-11-20T15:20:00Z", window_to: HEAD.date },
    [], ["thin-exam-session", "thin-exam-submission"], 0.29, { severity: 0.5, reach: 0.625, activity: 0.94, confidence: 1.0 },
    {
      summary: `${thinTitle} in the 365 days up to 2026-11-20. That is ${Math.round((thinTotals.lines / THIN_ADDED) * 100)}% of the 2,710 lines added to exam by pull requests with a review record in that time. Of these pull requests ${thinTotals.noApproval} had no approval and ${thinTotals.selfMerged} were merged by the author; together they drew ${thinTotals.comments} review comments. exam ranks 3 of 9 modules by fan-in (modules that depend on it). Thinly reviewed means at most 1 approval and at most 0.25 review comments per 100 changed lines, on a pull request of at least 50 changed lines.`,
      payload: {
        impact: `${thinTotals.lines.toLocaleString("en-US")} lines that at most one person approved and that drew ${thinTotals.comments} inline review comments in all landed in exam, which 3 of the 8 other modules depend on. A mistake in them can reach those 3 modules, and the review record shows next to no discussion of them.`,
        action: `Read the largest of these pull requests after the fact, starting with #${largestThin[0]} (${largestThin[8]} lines added to exam), or require a second approval for changes to exam.`,
        files: [SESSION_FILE, SUBMISSION_FILE], details: { pull_requests: thinShown },
      },
      evidence: thinShown,
      metrics: [metricNote["head:module.fan_in:exam"]],
    }],
];
FINDINGS.forEach(([key, detector, category, title, modules, measures, selectors, spans, score, factors, extra = {}], index) => {
  const subject = modules.map((module) => ["module", module]);
  findingNote[key] = note(
    `finding:${key}`,
    "finding.candidate",
    2,
    extra.summary ?? title,
    subject,
    {
      detector,
      category,
      title,
      measures,
      locations: spans.map((spanKey) => {
        const item = notes.find((entry) => entry.id === spanNote[spanKey]);
        return { path: item.payload.path, start: item.payload.start, end: item.payload.end, role: item.payload.role };
      }),
      graph_selectors: selectors,
      modules,
      files: [],
      analysis_status: "analysed",
      details: {},
      ...extra.payload,
    },
    { frame: frameOf(HEAD), finding_key: key, thinker: { rule_violation: "detector.rules", hotspot: "detector.change", thin_review: "detector.review" }[detector] ?? "detector.structure" },
  );
  for (const pr of extra.evidence ?? []) relate(findingNote[key], reviewNote[pr], "evidence", `pr:${pr}`);
  for (const metricId of extra.metrics ?? []) relate(findingNote[key], metricId, "evidence", modules[0]);
  relate(findingNote[key], graphNote.head, "derived_from");
  for (const selector of selectors) relate(findingNote[key], graphNote.head, "evidence", selector);
  for (const spanKey of spans) relate(findingNote[key], spanNote[spanKey], "evidence");
  rankedNote[key] = note(
    `ranked:${key}`,
    "finding.ranked",
    2,
    `Rank ${index + 1} of ${FINDINGS.length}: ${title}, score ${score.toFixed(2)}`,
    subject,
    { finding: findingNote[key], finding_key: key, detector, title, rank: index + 1, score, factors, missing: [] },
    { frame: frameOf(HEAD), finding_key: key, thinker: "rank.findings", confidence: factors.confidence },
  );
  relate(rankedNote[key], findingNote[key], "derived_from");
});
relate(findingNote["rule_violation:search|exam"], ruleNote.search, "violates");
relate(findingNote["rule_violation:web|exam"], ruleNote.access, "violates");
relate(findingNote["rule_violation:exam|grading"], adrNote.a2, "violates");

const JUDGMENTS = [
  ["rule_violation:search|exam", "confirmed", "The search indexer reads the exam repository, which the rule in docs/architecture/modules.md forbids.", "Unpublished exams can reach the search index.", "Add an api method to exam that returns published exams only, and let the indexer use it.", "high", "search-exam-import", "import campus.exam.repository.ExamRepository;"],
  ["cycle.module:exam|grading", "confirmed", "Exam calls the grade calculator, and grading already depends on exam, so the two modules form a cycle.", "A change in grading can break exam and the other way round. The modules cannot be released separately.", "Publish a SubmissionReopened event in exam and let grading react to it.", "high", "exam-grading-call", "GradeResult result = gradeCalculator.recalculate(submission);"],
  ["hotspot:ExamSessionService", "needs_context", "ExamSessionService holds session start, expiry and mail in one class and changed 64 times in twelve months.", "Each change to sessions risks the mail and expiry logic.", "Move the mail call out of start() before the next feature in this class.", "medium", "hotspot-session", "mailSender.sendStarted(session);"],
];
for (const [key, verdict, claim, impact, action, confidence, spanKey, quote] of JUDGMENTS) {
  const finding = notes.find((entry) => entry.id === findingNote[key]);
  judgmentNote[key] = note(
    `judgment:${key}`,
    "judgment",
    3,
    `${claim.split(",")[0].replace(/\.$/, "")}. ${action}`,
    finding.subject.map((subject) => [subject.type, subject.ref]),
    { finding: rankedNote[key], verdict, claim, impact, action, confidence, evidence: [{ note: spanNote[spanKey], quote }], model: "llm-large" },
    { frame: frameOf(HEAD), finding_key: key, thinker: "judge.findings", confidence: confidence === "high" ? 0.85 : 0.6 },
  );
  relate(judgmentNote[key], rankedNote[key], "derived_from");
  relate(judgmentNote[key], spanNote[spanKey], "evidence", quote);
}

// ---------------------------------------------------------------------------
// Drift verdicts (decision model)
// ---------------------------------------------------------------------------

const verdictNote = {};
const VERDICTS = [
  ["new_usage:web->billing", "intended", 0.93, [changeNote[412], adrNote.d1], false],
  ["new_usage:billing->course", "intended", 0.88, [changeNote[412], adrNote.d1], false],
  ["new_usage:exam->grading", "against_goal", 0.86, [changeNote[431], adrNote.a2], false],
  ["cycle_added:exam|grading", "against_goal", 0.9, [changeNote[431], adrNote.a2], false],
  ["new_usage:search->exam", "against_goal", 0.71, [changeNote[447], adrNote.d3], true],
  ["edge_removed:core->auth", "intended", 0.95, [changeNote[398]], false],
  ["cycle_removed:auth|core", "intended", 0.95, [changeNote[398]], false],
  ["edge_removed:web->legacy-report", "intended", 0.91, [changeNote[405]], false],
  ["edge_weight:exam->notification", "incidental", 0.64, [changeNote[439]], false],
  ["new_usage:grading->notification", "goal_unknown", 0.4, [], false],
];
const VERDICT_TEXT = { intended: "intended", incidental: "incidental", against_goal: "against the goal", goal_unknown: "goal unknown" };
for (const [key, verdict, confidence, basis, againstDerived] of VERDICTS) {
  const item = notes.find((entry) => entry.id === driftNote[key]);
  verdictNote[key] = note(
    `verdict:${key}`,
    "drift.verdict",
    3,
    `${item.payload.title}: ${VERDICT_TEXT[verdict]}`,
    item.subject.map((subject) => [subject.type, subject.ref]),
    { drift_item: driftNote[key], verdict, confidence, basis, against_derived_adr: againstDerived, model: "decision-small" },
    { frame: PAIR.frame, thinker: "classify.drift", confidence },
  );
  relate(verdictNote[key], driftNote[key], "derived_from");
  for (const source of basis) relate(verdictNote[key], source, "evidence");
}

// ---------------------------------------------------------------------------
// API surface
// ---------------------------------------------------------------------------

const ENDPOINTS_T0 = [
  ["GET", "/api/courses", "CourseResource.list", "course"], ["GET", "/api/courses/{id}", "CourseResource.get", "course"], ["POST", "/api/courses", "CourseResource.create", "course"],
  ["GET", "/api/exams", "ExamResource.list", "exam"], ["GET", "/api/exams/{id}", "ExamResource.get", "exam"], ["PUT", "/api/exams/{id}", "ExamResource.update", "exam"],
  ["DELETE", "/api/exams/{id}/sessions", "ExamSessionResource.deleteAll", "exam"], ["POST", "/api/exams/{id}/sessions", "ExamSessionResource.start", "exam"],
  ["GET", "/api/grades/{examId}", "GradeResource.list", "grading"], ["GET", "/api/reports/legacy", "LegacyReportResource.export", "legacy-report"],
  ["GET", "/api/search", "SearchResource.query", "search"], ["POST", "/api/login", "LoginResource.login", "auth"],
];
const ENDPOINTS_HEAD = [
  ...ENDPOINTS_T0.filter(([method, route]) => !(route === "/api/reports/legacy" || route === "/api/login" || (method === "DELETE" && route === "/api/exams/{id}/sessions") || (method === "PUT" && route === "/api/exams/{id}"))),
  ["POST", "/api/auth/login", "LoginResource.login", "auth"],
  ["PUT", "/api/exams/{id}", "ExamAdminResource.update", "exam"],
  ["GET", "/api/exams/{id}/grades", "ExamGradeResource.list", "exam"],
  ["POST", "/api/billing/invoices", "InvoiceResource.create", "billing"],
  ["GET", "/api/billing/invoices/{id}", "InvoiceResource.get", "billing"],
];
const surfaceNote = {};
for (const [snapshot, endpoints] of [[T0, ENDPOINTS_T0], [HEAD, ENDPOINTS_HEAD]]) {
  const byModule = {};
  for (const endpoint of endpoints) byModule[endpoint[3]] = (byModule[endpoint[3]] ?? 0) + 1;
  surfaceNote[snapshot.label] = note(
    `surface:${snapshot.label}`,
    "api.surface",
    1,
    `API surface of ${snapshot.label}: ${endpoints.length} endpoints in ${Object.keys(byModule).length} modules`,
    [["repo", REPO]],
    { commit: snapshot.commit, endpoints: endpoints.length, by_module: Object.fromEntries(Object.entries(byModule).sort()), by_source: { annotation: endpoints.length } },
    {
      frame: frameOf(snapshot),
      valid_from: snapshot.date,
      thinker: "model.api",
      attachment: {
        endpoints: endpoints.map(([method, route, handler, module], index) => ({
          method, path: route, file: javaFile(module, `web/${handler.split(".")[0]}`), line: 20 + index * 7, handler, module, source: "annotation",
        })),
      },
    },
  );
  relate(surfaceNote[snapshot.label], snapshotNote[snapshot.label], "derived_from");
}
for (const [type, method, route] of API_DRIFT) {
  const key = `${type}:${method} ${route}`;
  relate(driftNote[key], surfaceNote.head, "derived_from");
  relate(driftNote[key], surfaceNote.t0, "derived_from");
}

// ---------------------------------------------------------------------------
// Cohort report
// ---------------------------------------------------------------------------

const cutoff = "2025-03-01";
const windowFrom = "2023-07-01";
const meanMonthMs = 365.2425 * 24 * 60 * 60 * 1000 / 12;
function period(from, to, changes, medianFiles, multiModuleShare, metrics, findings, notAnalysed = []) {
  return {
    changes,
    changes_per_month: changes * meanMonthMs / (Date.parse(to) - Date.parse(from)),
    median_files_per_change: medianFiles,
    share_multi_module: multiModuleShare,
    metrics,
    per_1000_files: Object.fromEntries(Object.entries(metrics).map(([name, value]) => [name, value * 1000 / metrics["repo.files"]])),
    findings_by_detector: findings,
    detectors_analysed: Object.keys(findings).filter((detector) => findings[detector] !== null).sort(),
    detectors_not_analysed: notAnalysed,
  };
}

// Review activity per quarter from window_from to the later snapshot: more pull requests and lines, about as many
// review comments, so fewer comments per 100 lines and a growing share of thinly reviewed changes.
const QUARTERS = [
  ["2023-Q3", 182, 41200, 902, 610, 0.17, 0.21, 0.04, 4, 0], ["2023-Q4", 191, 44800, 915, 590, 0.18, 0.22, 0.04, 5, 0],
  ["2024-Q1", 205, 47900, 931, 575, 0.19, 0.22, 0.05, 6, 1], ["2024-Q2", 198, 46300, 897, 560, 0.19, 0.23, 0.05, 5, 0],
  ["2024-Q3", 214, 51700, 940, 548, 0.2, 0.24, 0.05, 7, 1], ["2024-Q4", 221, 54100, 952, 530, 0.21, 0.25, 0.06, 6, 0],
  ["2025-Q1", 229, 58800, 948, 505, 0.23, 0.26, 0.06, 8, 2], ["2025-Q2", 246, 69400, 961, 455, 0.27, 0.29, 0.07, 9, 2],
  ["2025-Q3", 262, 78900, 955, 410, 0.3, 0.31, 0.08, 11, 3], ["2025-Q4", 271, 86200, 949, 372, 0.32, 0.33, 0.09, 12, 3],
  ["2026-Q1", 284, 93800, 941, 341, 0.34, 0.34, 0.1, 13, 4], ["2026-Q2", 293, 99100, 938, 318, 0.35, 0.36, 0.1, 12, 3],
  ["2026-Q3", 301, 104600, 930, 296, 0.36, 0.37, 0.11, 14, 4], ["2026-Q4", 160, 57200, 488, 284, 0.37, 0.38, 0.11, 7, 2],
].map(([quarter, prs, lines, comments, minutes, thin, self, noApproval, bots, lone]) => {
  const [year, q] = quarter.split("-Q").map(Number);
  const from = `${year}-${String(3 * (q - 1) + 1).padStart(2, "0")}-01T00:00:00Z`;
  const last = quarter === "2026-Q4";
  const to = last ? HEAD.date : q === 4 ? `${year + 1}-01-01T00:00:00Z` : `${year}-${String(3 * q + 1).padStart(2, "0")}-01T00:00:00Z`;
  return {
    quarter, from, to, partial: last,
    changes: prs + bots + lone + 6, with_record: prs + bots, bot_pull_requests: bots, merged_pull_requests: prs,
    changed_lines: lines, review_comments: comments, review_comments_per_100_lines: comments * 100 / lines,
    median_minutes_to_merge: minutes, share_thin: thin, share_self_merged: self, share_without_approval: noApproval,
  };
});

const cohortNote = note(
  "cohort:report",
  "cohort.report",
  2,
  "After the cutoff, 38 changes had a visible AI marker and 1378 had no visible marker. 397 of the 1218 changes with a review record were thinly reviewed.",
  [["repo", REPO]],
  {
    cutoff,
    window_from: windowFrom,
    window_to: HEAD.date,
    commit_from: T0.commit,
    commit: HEAD.commit,
    periods: {
      before: period(windowFrom, cutoff, 1902, 6, 0.21, {
        "repo.files": 1184, "repo.loc": 182800, "repo.modules": 9, "repo.module_edges": 19,
        "repo.cross_module_refs": 384, "repo.cycle_count": 1,
      }, { "cycle.module": 1, hotspot: 6, hub: 2, rule_violation: 1, hidden_coupling: 4, knowledge_island: 4, thin_review: 0, scanner: null }),
      after: period(cutoff, HEAD.date, 1416, 8, 0.34, {
        "repo.files": 1562, "repo.loc": 238100, "repo.modules": 9, "repo.module_edges": 22,
        "repo.cross_module_refs": 446, "repo.cycle_count": 1,
      }, { "cycle.module": 1, hotspot: 9, hub: 2, rule_violation: 3, hidden_coupling: 7, knowledge_island: 0, thin_review: 1, scanner: null }, ["scanner"]),
    },
    cohorts: {
      marked: {
        n: 38, share: 38 / 1416, first_change: "2025-09-02T10:00:00Z", last_change: "2026-11-16T10:00:00Z",
        median_files_per_change: 12, share_multi_module: 18 / 38, share_hotspot: 14 / 38,
        rework_share: 9 / 35, rework_eligible: 35,
      },
      unmarked: {
        n: 1378, share: 1378 / 1416, first_change: "2025-03-01T09:00:00Z", last_change: HEAD.date,
        median_files_per_change: 8, share_multi_module: 463 / 1378, share_hotspot: 400 / 1378,
        rework_share: 227 / 1337, rework_eligible: 1337,
      },
      unmarked_same_period: {
        n: 1010, share: 1010 / 1416, first_change: "2025-09-02T11:00:00Z", last_change: "2026-11-16T09:00:00Z",
        median_files_per_change: 9, share_multi_module: 360 / 1010, share_hotspot: 320 / 1010,
        rework_share: 193 / 980, rework_eligible: 980,
      },
      thin_review: {
        n: 397, base: 1218, share: 397 / 1218, first_change: "2025-03-03T08:14:00Z", last_change: "2026-11-18T17:02:00Z",
        median_files_per_change: 9, share_multi_module: 151 / 397, share_hotspot: 139 / 397,
        rework_share: 88 / 381, rework_eligible: 381,
      },
      reviewed: {
        n: 821, base: 1218, share: 821 / 1218, first_change: "2025-03-01T09:00:00Z", last_change: HEAD.date,
        median_files_per_change: 7, share_multi_module: 255 / 821, share_hotspot: 238 / 821,
        rework_share: 115 / 795, rework_eligible: 795,
      },
    },
    review: {
      rule: { min_lines: 50, max_approvals: 1, max_comments_per_100_lines: 0.25 },
      coverage: { changes: 1416, pull_request_changes: 1390, with_record: 1302, bot_pull_requests: 84, base: 1218, share_with_record: 1302 / 1416 },
      quarters: QUARTERS,
    },
    caveats: [
      "Visible AI markers give a lower bound on use.",
      "A change without a visible marker can still involve an AI tool.",
      "Group sizes are 38 marked and 1378 unmarked.",
      "The full comparison is not adjusted for time. Hotspots are measured at the later snapshot.",
      "File-based shares use the paths recorded in commit notes.",
      "Rework shares include only changes with 14 days of follow-up by the later snapshot.",
      "Detector counts require a completed check. Finding notes can also say that a check was unavailable.",
      "Review measures describe the review activity GitHub recorded, not what caused it and not its quality.",
      "Inline review comments are not the only form of review: an approval after reading, a talk or pair work leave no comment.",
      "Thinly reviewed means at least 50 changed lines, at most 1 approval and at most 0.25 inline review comments per 100 changed lines. Bots do not count as reviewers.",
      "1302 of the 1416 changes after the cutoff have a review record. Lone commits and pull requests missing from the cache are in neither review group, so a missing record never counts as unreviewed.",
      "Changed lines are the additions and deletions GitHub reports for the whole pull request, tests and generated files included.",
      "84 pull requests opened by bots are left out of the review groups.",
      "The last quarter ends at the later snapshot and is partial.",
    ],
  },
  { frame: PAIR.frame, thinker: "cohort.ai", valid_from: HEAD.date },
);
relate(cohortNote, graphNote.t0, "derived_from");
relate(cohortNote, graphNote.head, "derived_from");

// ---------------------------------------------------------------------------
// Topics
// ---------------------------------------------------------------------------

const topicNote = {};
const TOPICS = [
  ["exam-grading", "Exam and grading are growing into one module", "One pull request joined the two modules in both directions. The cycle, the lifted direction rule and the hotspot in the exam session service all come from the same place.", "architecture",
    [judgmentNote["cycle.module:exam|grading"], judgmentNote["hotspot:ExamSessionService"], adrNote.a2, adrNote.d2], ["exam", "grading"]],
  ["search-boundary", "Search reaches into other modules", "The search indexer reads the exam repository. A written rule forbids this, and a derived decision says indexers use api packages only.", "architecture",
    [judgmentNote["rule_violation:search|exam"], adrNote.d3], ["search", "exam"]],
  ["billing-split", "Billing was split off cleanly", "Billing arrived as its own module with access through api packages. No finding points at it.", "architecture", [adrNote.d1], ["billing"]],
];
for (const [key, title, description, dimension, members, modules] of TOPICS) {
  topicNote[key] = note(
    `topic:${key}`,
    "topic",
    4,
    title,
    modules.map((module) => ["module", module]),
    { title, description, members, dimension, model: "llm-large" },
    { frame: frameOf(HEAD), thinker: "topic.compose", confidence: 0.75 },
  );
  for (const member of members) relate(topicNote[key], member, "derived_from");
}

// ---------------------------------------------------------------------------
// Questions and answers
// ---------------------------------------------------------------------------

const questionNote = {};
const answerNote = {};
function question(key, text, persona, askedAt, saved = false) {
  questionNote[key] = note(
    `question:${key}`,
    "question",
    0,
    text,
    [["persona", persona], ["repo", REPO]],
    { text, persona, scope: `repo:${REPO}`, as_of: askedAt, intent: "question", saved },
    { time_model: "event", valid_from: askedAt, frame: "repo", thinker: "feeder.questions" },
  );
  return questionNote[key];
}
function answer(key, title, persona, answeredAt, blocks, shown) {
  answerNote[key] = note(
    `answer:${key}`,
    "answer",
    4,
    title,
    [["persona", persona], ["repo", REPO]],
    { question: questionNote[key], title, blocks, persona, intent: "question", model: "llm-large" },
    { frame: "repo", valid_from: answeredAt, thinker: "answer.agent", confidence: 0.8 },
  );
  relate(answerNote[key], questionNote[key], "answers");
  for (const shownId of shown) relate(answerNote[key], shownId, "derived_from");
  return answerNote[key];
}

question("coupling", "Which modules started to depend on each other since March 2025?", "engineer", "2026-11-21T09:14:00Z", true);
answer("coupling", "New dependencies between modules since March 2025", "engineer", "2026-11-28T02:00:00Z", [
  { component: "Text", text: "Seven module edges are new. Four of them belong to the billing split. Two close a cycle or break a rule.", notes: [driftNote["new_usage:exam->grading"], driftNote["new_usage:search->exam"], changepointNote.cp1] },
  { component: "DiffGraph", pair: PAIR.label },
  { component: "Table", query: { kind: "drift.item", where: { type: "new_usage" }, frame: PAIR.label }, columns: ["summary", "measures.weight_after", "magnitude", "direction"] },
], [driftNote["new_usage:exam->grading"], driftNote["new_usage:search->exam"], changepointNote.cp1]);

question("fix-first", "What should I fix first in exam?", "engineer", "2026-11-24T14:02:00Z");
answer("fix-first", "Fix first in exam", "engineer", "2026-11-24T14:02:30Z", [
  { component: "MascotCallout", note: rankedNote["rule_violation:exam|grading"], text: "Start with the call from exam into grading. It breaks ADR-0002 and closes a cycle." },
  { component: "FindingList", notes: [rankedNote["rule_violation:exam|grading"], rankedNote["cycle.module:exam|grading"], rankedNote["hotspot:ExamSessionService"]] },
  {
    component: "Tabs",
    tabs: [
      { title: "Scores", blocks: [{ component: "Chart", mark: "bar", query: { kind: "finding.ranked", frame: "head" }, x: "title", y: "score" }] },
      { title: "Factors", blocks: [{ component: "Table", query: { kind: "finding.ranked", frame: "head", where: { subject: "module:exam" } }, columns: ["rank", "title", "factors.severity", "factors.reach", "factors.activity", "score"] }] },
      { title: "Code", blocks: [{ component: "CodeExcerpt", note: spanNote["exam-grading-call"] }] },
    ],
  },
  { component: "Text", text: "The three findings share one cause: pull request #431 made exam call the grade calculator.", notes: [changeNote[431], judgmentNote["cycle.module:exam|grading"]] },
], [rankedNote["rule_violation:exam|grading"], rankedNote["cycle.module:exam|grading"], rankedNote["hotspot:ExamSessionService"], spanNote["exam-grading-call"], changeNote[431], judgmentNote["cycle.module:exam|grading"]]);

question("decisions", "Which decisions were derived from the history, and what are they based on?", "engineer", "2026-11-25T10:40:00Z");
answer("decisions", "Decisions derived from the history", "engineer", "2026-11-25T10:40:40Z", [
  { component: "AdrTimeline", notes: [adrNote.a2, adrNote.d1, adrNote.d2, adrNote.d3] },
  { component: "Timeline", query: { kind: "change" }, at: "merged_at" },
], [adrNote.a2, adrNote.d1, adrNote.d2, adrNote.d3]);

question("overview", "Show me how the structure moved since March 2025, in numbers and as a picture.", "cto", "2026-11-26T08:20:00Z");
answer("overview", "Structure since March 2025", "cto", "2026-11-26T08:20:50Z", [
  { component: "Text", text: "The module graph gained seven edges and lost four. One cycle is new, one is gone.", notes: [driftNote["cycle_added:exam|grading"], driftNote["cycle_removed:auth|core"]] },
  {
    component: "Stack",
    blocks: [
      { component: "Chart", mark: "line", query: { kind: "metric.value", where: { metric: "module.instability" } }, x: "valid_from", y: "value", color: "subject.ref" },
      { component: "Chart", mark: "bar", query: { kind: "metric.value", where: { metric: "module.fan_in" }, frame: "head" }, x: "subject.ref", y: "value" },
    ],
  },
  {
    component: "Tabs",
    tabs: [
      { title: "Changes", blocks: [{ component: "Table", query: { kind: "change", from: "2025-03-01", to: "2026-11-20" }, columns: ["pr_number", "title", "merged_at", "files", "modules"] }] },
      { title: "Time line", blocks: [{ component: "Timeline", query: { kind: "drift.changepoint" }, at: "window_from" }] },
      { title: "Verdicts", blocks: [{ component: "Graph", query: { kind: "drift.verdict", where: { verdict: "against_goal" } } }] },
    ],
  },
  { component: "Graph", query: { kind: "adr" } },
  { component: "Sparkline", query: { kind: "metric.value" } },
], [driftNote["cycle_added:exam|grading"], driftNote["cycle_removed:auth|core"]]);

question("owners", "Who owns the billing module?", "engineer", "2026-11-27T17:55:00Z");

// ---------------------------------------------------------------------------
// Manifest and files
// ---------------------------------------------------------------------------

const RUNS = [
  ["feeder.git", "feeder", "repo", "repo", 0, 0, 0, null],
  ["feeder.adr", "feeder", "repo", "repo", 0, 0, 0, null],
  ["feeder.rules", "feeder", "repo", "repo", 0, 0, 0, null],
  ["feeder.questions", "feeder", "repo", "repo", 0, 0, 0, null],
  ["link.changes", "deterministic", "repo", "repo", 0, 0, 0, null],
  ["model.dependencies", "deterministic", "t0", frameOf(T0), 0, 0, 0, null],
  ["model.dependencies", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["model.metrics", "deterministic", "t0", frameOf(T0), 0, 0, 0, null],
  ["model.metrics", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["model.api", "deterministic", "t0", frameOf(T0), 0, 0, 0, null],
  ["model.api", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["detector.structure", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["detector.change", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["detector.rules", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["detector.review", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["review.depth", "deterministic", "repo", "repo", 0, 0, 0, null],
  ["evidence.spans", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["rank.findings", "deterministic", "head", frameOf(HEAD), 0, 0, 0, null],
  ["drift.diff", "deterministic", PAIR.label, PAIR.frame, 0, 0, 0, null],
  ["drift.changepoints", "deterministic", PAIR.label, PAIR.frame, 0, 0, 0, null],
  ["cohort.ai", "deterministic", PAIR.label, PAIR.frame, 0, 0, 0, null],
  ["classify.drift", "decision_model", PAIR.label, PAIR.frame, 5210, 10, 0.0052, "decision-small"],
  ["judge.findings", "llm", "head", frameOf(HEAD), 9840, 812, 0.0417, "llm-large"],
  ["adr.retro", "llm", "repo", "repo", 14220, 1130, 0.0596, "llm-large"],
  ["topic.compose", "llm", "head", frameOf(HEAD), 3980, 301, 0.0165, "llm-large"],
  ["answer.agent", "llm", "repo", "repo", 11640, 944, 0.0491, "llm-large"],
];

const byKind = {};
for (const item of [...notes].sort((a, b) => a.id.localeCompare(b.id))) (byKind[item.kind] ??= []).push(item);
const kinds = Object.fromEntries(Object.keys(byKind).sort().map((kind) => [kind, byKind[kind].length]));
const usage = { input_tokens: 0, output_tokens: 0, cost_usd: 0, by_thinker: {}, by_model: {} };
const runs = RUNS.map(([thinker, type, frame, frameKey, input, output, cost, model]) => {
  usage.input_tokens += input;
  usage.output_tokens += output;
  usage.cost_usd = Math.round((usage.cost_usd + cost) * 1e6) / 1e6;
  for (const [bucket, key] of [[usage.by_thinker, thinker], [usage.by_model, model]]) {
    if (!key) continue;
    const slot = (bucket[key] ??= { runs: 0, input_tokens: 0, output_tokens: 0, cost_usd: 0 });
    slot.runs += 1;
    slot.input_tokens += input;
    slot.output_tokens += output;
    slot.cost_usd = Math.round((slot.cost_usd + cost) * 1e6) / 1e6;
  }
  return {
    thinker, version: { "cohort.ai": "1.5.0", "detector.review": "1.1.0", "review.depth": "1.1.0" }[thinker] ?? "1.0.0", type, frame, frame_key: frameKey, status: "done", input_tokens: input, output_tokens: output, cost_usd: cost, model,
    notes: notes.filter((item) => item.thinker === thinker && (item.frame === frameKey || frameKey === "repo")).length,
    rejected: 0, rejections: [], error: null, current: true,
  };
});

const driftCounts = (field) => {
  const counts = {};
  for (const item of byKind["drift.item"]) {
    const value = item.payload[field];
    counts[value] = (counts[value] ?? 0) + 1;
  }
  return { [PAIR.frame]: counts };
};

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
  display_name: "Sample B",
  github: GITHUB,
  default_ref: "main",
  cutoff: "2025-03-01",
  generated_at: RECORDED,
  snapshots: [T0, HEAD].map((snapshot) => ({ label: snapshot.label, commit: snapshot.commit, date: snapshot.date, frame: frameOf(snapshot) })),
  pairs: [{ label: PAIR.label, from: T0.commit, to: HEAD.commit, frame: PAIR.frame, from_label: T0.label, to_label: HEAD.label }],
  kinds,
  drift_totals: driftCounts("type"),
  drift_directions: driftCounts("direction"),
  board_kinds: { ...kinds, "git.commit": 3318, "github.pull_request": 2907, change: 3318, "code.symbols": 2, "change.ai_signal": 41, "github.review": 2611, "change.review": 2611 },
  runs,
  usage,
  head_source: headSource(notes.find((item) => item.id === snapshotNote.head).payload),
  thinkers: catalogue(runs),
  resolution: { [frameOf(T0)]: byKind["code.dependency_graph"].find((item) => item.frame === frameOf(T0)).payload.resolution, [frameOf(HEAD)]: byKind["code.dependency_graph"].find((item) => item.frame === frameOf(HEAD)).payload.resolution },
};

const sortKeys = (value) =>
  Array.isArray(value)
    ? value.map(sortKeys)
    : value && typeof value === "object"
      ? Object.fromEntries(Object.keys(value).sort().map((key) => [key, sortKeys(value[key])]))
      : value;
const dump = (file, value) => {
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, `${JSON.stringify(sortKeys(value), null, 1)}\n`);
};

rmSync(out, { recursive: true, force: true });
for (const [kind, items] of Object.entries(byKind)) dump(path.join(out, "notes", `${kind}.json`), { kind, notes: items });
relations.sort((a, b) => `${a.from}|${a.to}|${a.type}|${a.selector}`.localeCompare(`${b.from}|${b.to}|${b.type}|${b.selector}`));
dump(path.join(out, "relations.json"), relations);
dump(path.join(out, "manifest.json"), manifest);
for (const [noteId, value] of attachments) {
  mkdirSync(path.join(out, "attachments"), { recursive: true });
  writeFileSync(path.join(out, "attachments", `${noteId}.json`), JSON.stringify(value));
}

console.log(`${notes.length} notes, ${relations.length} relations, ${attachments.size} attachments written to ${out}`);

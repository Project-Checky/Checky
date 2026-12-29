import "server-only";

import { promises as fs } from "node:fs";
import path from "node:path";
import { promisify } from "node:util";
import { gunzip } from "node:zlib";

import { cache } from "react";

import { authEnabled, ownedBy } from "./auth";
import { LEVELS } from "./levels";
import type {
  Level,
  LevelCount,
  Manifest,
  Note,
  NoteQuery,
  Relation,
  RepoRef,
  TraceChain,
  TraceLayer,
  TraceStep,
} from "./types";

// Reads the JSON export of `checky run` (internal/export). Every function returns an empty
// value when a file is missing or unreadable, so pages can show an empty state.

/** Directory that holds index.json and one folder per repo. */
export function resultsDir(): string {
  const fromEnv = process.env.CHECKY_RESULTS_DIR;
  // The export lives outside the app, so the bundler must not trace this path.
  return path.resolve(/* turbopackIgnore: true */ process.cwd(), fromEnv && fromEnv.length > 0 ? fromEnv : "../results");
}

// ---------------------------------------------------------------------------
// File access with a cache per process, keyed by path, checked by mtime and size
// ---------------------------------------------------------------------------

interface FileEntry {
  stamp: string;
  value: unknown;
}

const fileCache = new Map<string, FileEntry>();
const inFlight = new Map<string, Promise<FileEntry | null>>();
const warned = new Set<string>();

const SAFE_SEGMENT = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

/** True for a text that is safe as one path segment. Names of repos and kinds and ids of notes from the address pass through here. */
export function safe(segment: string): boolean {
  return SAFE_SEGMENT.test(segment) && !segment.includes("..");
}

async function exists(file: string): Promise<boolean> {
  return fs.stat(file).then(
    () => true,
    () => false,
  );
}

/**
 * An export swaps the folder of a repo with two renames: the old folder to `.<repo>.old`, the new one in its place
 * (internal/export/publish.go). Between the two the folder is missing for a moment. A file of the repo that is missing then is read
 * again once the new folder is there, so a page does not render empty. Waits at most about half a second.
 */
async function waitForSwap(file: string): Promise<void> {
  const repo = path.relative(resultsDir(), file).split(path.sep)[0];
  if (!repo || !safe(repo)) return;
  const folder = path.join(resultsDir(), repo);
  const old = path.join(resultsDir(), `.${repo}.old`);
  for (let i = 0; i < 20 && !(await exists(folder)) && (await exists(old)); i++) {
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
}

function detectorCaps(byFrame: Record<string, unknown>): Record<string, Record<string, number | null>> {
  const out: Record<string, Record<string, number | null>> = {};
  for (const [frame, caps] of Object.entries(byFrame)) {
    if (!isRecord(caps)) continue;
    out[frame] = Object.fromEntries(Object.entries(caps).map(([detector, cap]) => [detector, typeof cap === "number" ? cap : null]));
  }
  return out;
}

/**
 * The cap a detector wrote its findings under at one snapshot frame: from the cap per frame and detector, else the
 * one cap of older exports. null: not known, so a count of it is a lower bound (docs/adr/0224, 0246).
 */
export function detectorCap(manifest: Manifest | null, frame: string, detector: string): number | null {
  if (!manifest) return null;
  const caps = manifest.detector_caps?.[frame];
  if (caps) return caps[detector] ?? (detector in caps ? null : manifest.detector_cap);
  return manifest.detector_cap;
}

async function stampOf(file: string): Promise<string | null> {
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      const stat = await fs.stat(file);
      return stat.isFile() ? `${stat.mtimeMs}:${stat.size}` : null;
    } catch {
      if (attempt === 0) await waitForSwap(file);
    }
  }
  return null;
}

const gunzipAsync = promisify(gunzip);

async function loadFile(file: string, retry = true): Promise<FileEntry | null> {
  const stamp = await stampOf(file);
  if (stamp === null) {
    fileCache.delete(file);
    return null;
  }
  const hit = fileCache.get(file);
  if (hit && hit.stamp === stamp) return hit;

  const key = `${file}|${stamp}`;
  const running = inFlight.get(key);
  if (running) return running;

  const task = (async (): Promise<FileEntry | null> => {
    try {
      const raw = await fs.readFile(file);
      const text = (file.endsWith(".gz") ? await gunzipAsync(raw) : raw).toString("utf8");
      const entry: FileEntry = { stamp, value: JSON.parse(text) as unknown };
      fileCache.set(file, entry);
      return entry;
    } catch (error) {
      // the folder was swapped between the stat and the read: read the file of the new export
      if (retry && (error as NodeJS.ErrnoException).code === "ENOENT") {
        await waitForSwap(file);
        inFlight.delete(key);
        return loadFile(file, false);
      }
      if (!warned.has(key)) {
        warned.add(key);
        console.warn(`[board] cannot read ${file}: ${error instanceof Error ? error.message : String(error)}`);
      }
      return null;
    } finally {
      inFlight.delete(key);
    }
  })();
  inFlight.set(key, task);
  return task;
}

async function readJson(file: string): Promise<unknown> {
  return (await loadFile(file))?.value;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asArray(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function asNumber(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function asString(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}

// ---------------------------------------------------------------------------
// Repos and manifest
// ---------------------------------------------------------------------------

export async function listRepos(): Promise<RepoRef[]> {
  const data = await readJson(path.join(resultsDir(), "index.json"));
  if (!isRecord(data)) return [];
  return asArray(data.repos)
    .filter(isRecord)
    .map((repo) => ({
      name: asString(repo.name),
      display_name: asString(repo.display_name, asString(repo.name)),
      github: asString(repo.github),
    }))
    .filter((repo) => safe(repo.name));
}

/** Thinkers whose errors and refusals can quote a typed question. */
export const QUESTION_THINKERS = new Set(["answer.agent", "ask.cli"]);

/**
 * The manifest of a repo. On the public dashboard only admins see the error and refusal texts of the runs
 * that answer questions: they can quote a typed question of another login (docs/adr/0228).
 */
export async function getManifest(repo: string): Promise<Manifest | null> {
  const manifest = await loadManifest(repo);
  if (!manifest || !authEnabled()) return manifest;
  const { currentViewer } = await import("./viewer");
  if ((await currentViewer())?.role === "admin") return manifest;
  return {
    ...manifest,
    // the reason can hold a path of the server or what the program printed
    broken_plugins: manifest.broken_plugins.map((plugin) => ({ ...plugin, reason: "the reason is shown to admins" })),
    runs: manifest.runs.map((run) =>
      QUESTION_THINKERS.has(run.thinker)
        ? {
            ...run,
            error: run.error ? "failed (the details are shown to admins)" : null,
            rejections: run.rejections.map((item) => ({ ...item, reason: "refused (the details are shown to admins)", summary: "" })),
          }
        : run,
    ),
  };
}

async function loadManifest(repo: string): Promise<Manifest | null> {
  if (!safe(repo)) return null;
  const data = await readJson(path.join(resultsDir(), repo, "manifest.json"));
  if (!isRecord(data)) return null;

  const usage = isRecord(data.usage) ? data.usage : {};
  const counts = (value: unknown): Record<string, number> => {
    const result: Record<string, number> = {};
    if (isRecord(value)) {
      for (const [kind, count] of Object.entries(value)) result[kind] = asNumber(count);
    }
    return result;
  };

  const pairCounts = (value: unknown) =>
    isRecord(value) ? Object.fromEntries(Object.entries(value).map(([frame, entries]) => [frame, counts(entries)])) : null;

  return {
    repo: asString(data.repo, repo),
    display_name: asString(data.display_name, repo),
    github: asString(data.github),
    default_ref: asString(data.default_ref),
    detector_cap: isRecord(data.limits) && typeof data.limits.max_candidates_per_detector === "number" ? data.limits.max_candidates_per_detector : null,
    detector_caps: isRecord(data.limits) && isRecord(data.limits.by_frame) ? detectorCaps(data.limits.by_frame) : null,
    idle: asArray(data.idle).filter(isRecord) as unknown as Manifest["idle"],
    generated_at: asString(data.generated_at),
    reviews_waiting: {
      pending: isRecord(data.reviews) ? asNumber(data.reviews.pending) : 0,
      since: isRecord(data.reviews) && typeof data.reviews.since === "string" ? data.reviews.since : null,
    },
    // Views switch between key snapshots and pairs. Light ones (key false) carry only metrics and
    // drift, so they are listed apart for charts over time. Relative ones (counted back from the head
    // commit) are left out too: they change with every new head, and the briefing of the day reads them.
    snapshots: (asArray(data.snapshots).filter(isRecord) as unknown as Manifest["snapshots"]).filter(
      (snapshot) => snapshot.key !== false && snapshot.relative !== true,
    ),
    pairs: (asArray(data.pairs).filter(isRecord) as unknown as Manifest["pairs"]).filter((pair) => pair.key !== false),
    all_snapshots: asArray(data.snapshots).filter(isRecord) as unknown as Manifest["snapshots"],
    all_pairs: asArray(data.pairs).filter(isRecord) as unknown as Manifest["pairs"],
    kinds: counts(data.kinds),
    board_kinds: counts(data.board_kinds),
    drift_totals: pairCounts(data.drift_totals),
    drift_directions: pairCounts(data.drift_directions),
    runs: asArray(data.runs)
      .filter(isRecord)
      .map((run) => ({
        thinker: asString(run.thinker),
        version: asString(run.version),
        type: asString(run.type, "deterministic") as Manifest["runs"][number]["type"],
        frame: asString(run.frame),
        frame_key: asString(run.frame_key),
        status: asString(run.status),
        input_tokens: asNumber(run.input_tokens),
        output_tokens: asNumber(run.output_tokens),
        cost_usd: asNumber(run.cost_usd),
        model: typeof run.model === "string" && run.model.length > 0 ? run.model : null,
        notes: asNumber(run.notes),
        rejected: asNumber(run.rejected),
        error: typeof run.error === "string" && run.error.length > 0 ? run.error : null,
        rejections: asArray(run.rejections)
          .filter(isRecord)
          .map((item) => ({ what: asString(item.what), reason: asString(item.reason), kind: asString(item.kind), summary: asString(item.summary) })),
        current: run.current !== false,
        started_at: asString(run.started_at),
        finished_at: asString(run.finished_at),
        round: typeof run.round === "string" ? run.round : null,
      })),
    rounds: asArray(data.rounds)
      .filter(isRecord)
      .map((round) => ({ id: asString(round.id), source: asString(round.source), started_at: asString(round.started_at), finished_at: asString(round.finished_at) })),
    levels: parseCatalogue(data).levels,
    sources: parseCatalogue(data).sources,
    demo: data.demo === true,
    backups: asArray(data.backups)
      .filter(isRecord)
      .map((item) => ({ id: asString(item.id), set_aside_at: asString(item.set_aside_at) })),
    budget: Object.fromEntries(
      Object.entries(isRecord(data.budget) ? data.budget : {})
        .filter((entry): entry is [string, Record<string, unknown>] => isRecord(entry[1]))
        .map(([provider, item]) => [
          provider,
          {
            budget_usd: asNumber(item.budget_usd),
            limit_usd: asNumber(item.limit_usd),
            per_day_usd: typeof item.per_day_usd === "number" ? item.per_day_usd : null,
            spent_usd: asNumber(item.spent_usd),
            spent_today_usd: asNumber(item.spent_today_usd),
          },
        ]),
    ),
    usage: {
      input_tokens: asNumber(usage.input_tokens),
      output_tokens: asNumber(usage.output_tokens),
      cost_usd: asNumber(usage.cost_usd),
      by_thinker: (isRecord(usage.by_thinker) ? usage.by_thinker : {}) as Manifest["usage"]["by_thinker"],
      by_model: (isRecord(usage.by_model) ? usage.by_model : {}) as Manifest["usage"]["by_model"],
    },
    usage_analysis: isRecord(data.usage_analysis)
      ? {
          input_tokens: asNumber(data.usage_analysis.input_tokens),
          output_tokens: asNumber(data.usage_analysis.output_tokens),
          cost_usd: asNumber(data.usage_analysis.cost_usd),
          runs: asNumber(data.usage_analysis.runs),
        }
      : null,
    head_source: headSource(data.head_source),
    switched_off: asArray(data.switched_off)
      .filter(isRecord)
      .map((item) => ({ id: asString(item.id), label: asString(item.label, asString(item.id)), reason: asString(item.reason) })),
    broken_plugins: asArray(data.broken_plugins)
      .filter(isRecord)
      .map((item) => ({ name: asString(item.name), reason: asString(item.reason) })),
    thinkers: Array.isArray(data.thinkers) ? catalogThinkers(data.thinkers) : null,
    resolution: isRecord(data.resolution) ? data.resolution : {},
  };
}

const THINKER_TYPES = new Set<string>(["deterministic", "decision_model", "llm", "feeder"]);

function headSource(value: unknown): Manifest["head_source"] {
  if (!isRecord(value)) return null;
  const languages: NonNullable<Manifest["head_source"]>["languages"] = {};
  if (isRecord(value.languages)) {
    for (const [language, stats] of Object.entries(value.languages)) {
      if (isRecord(stats)) languages[language] = { files: asNumber(stats.files), bytes: asNumber(stats.bytes) };
    }
  }
  return {
    label: asString(value.label),
    commit: asString(value.commit),
    files: asNumber(value.files),
    bytes: asNumber(value.bytes),
    tokens_estimate: asNumber(value.tokens_estimate),
    languages,
  };
}

/** The catalogue as the export or `checky catalog --pipeline` states it: thinkers, levels, first inputs. */
export function parseCatalogue(data: Record<string, unknown>): Pick<Manifest, "levels" | "sources"> & { thinkers: NonNullable<Manifest["thinkers"]> } {
  return {
    thinkers: catalogThinkers(asArray(data.thinkers)),
    levels: asArray(data.levels)
      .filter(isRecord)
      .map((level) => ({ level: asNumber(level.level), name: asString(level.name) })),
    sources: asArray(data.sources)
      .filter(isRecord)
      .map((source) => ({ name: asString(source.name), thinkers: asArray(source.thinkers).filter((id): id is string => typeof id === "string") })),
  };
}

function catalogThinkers(value: unknown[]): NonNullable<Manifest["thinkers"]> {
  return value
    .filter(isRecord)
    .filter((item) => typeof item.id === "string" && typeof item.type === "string" && THINKER_TYPES.has(item.type))
    .map((item) => ({
      id: item.id as string,
      type: item.type as NonNullable<Manifest["thinkers"]>[number]["type"],
      model_use: typeof item.model_use === "string" && item.model_use.length > 0 ? item.model_use : null,
      level: asNumber(item.level),
      frame: asString(item.frame),
      detail: asString(item.detail),
      version: asString(item.version),
      plugin: asString(item.plugin),
      consumes: asArray(item.consumes)
        .filter(isRecord)
        .map((need) => ({ kind: asString(need.kind), optional: need.optional === true })),
      produces: asArray(item.produces).filter((kind): kind is string => typeof kind === "string"),
    }));
}

// ---------------------------------------------------------------------------
// Notes
// ---------------------------------------------------------------------------

function toNote(raw: unknown, kind: string): Note | null {
  if (!isRecord(raw) || typeof raw.id !== "string") return null;
  const level = asNumber(raw.level);
  return {
    id: raw.id,
    kind: asString(raw.kind, kind),
    schema_version: asNumber(raw.schema_version),
    level: (level >= 0 && level <= 4 ? Math.trunc(level) : 0) as Level,
    summary: asString(raw.summary),
    subject: asArray(raw.subject)
      .filter(isRecord)
      .map((subject) => ({ type: asString(subject.type), ref: asString(subject.ref) })),
    time_model: asString(raw.time_model, "state") as Note["time_model"],
    valid_from: asString(raw.valid_from),
    valid_to: typeof raw.valid_to === "string" ? raw.valid_to : null,
    recorded_at: asString(raw.recorded_at),
    status: asString(raw.status, "active") as Note["status"],
    confidence: typeof raw.confidence === "number" ? raw.confidence : null,
    payload: isRecord(raw.payload) ? raw.payload : {},
    locator: isRecord(raw.locator) ? (raw.locator as Note["locator"]) : null,
    frame: asString(raw.frame),
    finding_key: typeof raw.finding_key === "string" ? raw.finding_key : null,
    thinker: asString(raw.thinker),
    has_attachment: raw.has_attachment === true,
    current: raw.current !== false,
    payload_omitted: raw.payload_omitted === true,
    omitted_sources: isRecord(raw.omitted_sources)
      ? Object.fromEntries(Object.entries(raw.omitted_sources).map(([kind, count]) => [kind, asNumber(count)]))
      : null,
  };
}

const notesCache = new Map<string, { stamp: string; notes: Note[] }>();

const currentCache = new WeakMap<Note[], Note[]>();

/**
 * The current notes of one kind, in the order of the export. Views read these.
 * A replaced note stays reachable by id for a trace, see getNote.
 */
export async function getNotes(repo: string, kind: string): Promise<Note[]> {
  const all = await getAllNotes(repo, kind);
  let current = currentCache.get(all);
  if (!current) {
    current = all.filter((note) => note.current && !note.payload_omitted);
    currentCache.set(all, current);
  }
  return current;
}

/** Every exported note of one kind, replaced ones included. Typed questions of other logins are left out. */
export async function getAllNotes(repo: string, kind: string): Promise<Note[]> {
  const notes = await loadAllNotes(repo, kind);
  if (kind !== "question" && kind !== "answer") return notes;
  const viewer = await restrictedViewer();
  if (viewer === undefined) return notes;
  const questions = byId(kind === "question" ? notes : await loadAllNotes(repo, "question"));
  return notes.filter((note) => visibleNote(viewer, note, questions)).map(redacted);
}

// ---------------------------------------------------------------------------
// What one login may see (docs/adr/0228). Each note is judged from the records being returned, so a
// note whose question cannot be found (for example while an export replaces the folder) stays hidden.
// ---------------------------------------------------------------------------

type Restricted = import("./auth").Viewer | null;

/** The viewer when login is on and it is not an admin; undefined when everything may be shown. */
async function restrictedViewer(): Promise<Restricted | undefined> {
  if (!authEnabled()) return undefined;
  const { currentViewer } = await import("./viewer");
  const viewer = await currentViewer();
  return viewer?.role === "admin" ? undefined : viewer;
}

function byId(notes: Iterable<Note>): Map<string, Note> {
  const map = new Map<string, Note>();
  for (const note of notes) if (note.kind === "question") map.set(note.id, note);
  return map;
}

const ownerOf = (note: Note): string => (typeof note.payload.owner === "string" ? note.payload.owner : "");

function visibleNote(viewer: Restricted, note: Note, questions: Map<string, Note>): boolean {
  if (note.kind === "question") return mayAsk(viewer, note.id, note.payload.saved === true, ownerOf(note));
  if (note.kind !== "answer") return true;
  const asked = questions.get(typeof note.payload.question === "string" ? note.payload.question : "");
  if (asked) return mayAsk(viewer, asked.id, asked.payload.saved === true, ownerOf(asked));
  return mayAsk(viewer, note.id, false, "");
}

/** Saved questions for everyone, typed ones for the login that asked them. */
function mayAsk(viewer: Restricted, id: string, saved: boolean, owner: string): boolean {
  if (saved) return true;
  if (!viewer) return false;
  return (owner !== "" && owner === viewer.sub) || ownedBy(id, viewer.sub);
}

const REDACTED = "failed (the details are shown to admins)";

/** A failed answer without its error text: the reason can name server details. */
function redacted(note: Note): Note {
  if (note.kind !== "answer" || !note.payload.error) return note;
  return { ...note, summary: `Answer ${REDACTED}`, payload: { ...note.payload, error: REDACTED } };
}

/** Every exported note of one kind, for every viewer. Only this file uses it. */
async function loadAllNotes(repo: string, kind: string): Promise<Note[]> {
  if (!safe(repo) || !safe(kind)) return [];
  const file = path.join(resultsDir(), repo, "notes", `${kind}.json`);
  const entry = await loadFile(file);
  if (!entry) {
    notesCache.delete(file);
    return [];
  }
  const hit = notesCache.get(file);
  if (hit && hit.stamp === entry.stamp) return hit.notes;

  const list = isRecord(entry.value) ? asArray(entry.value.notes) : asArray(entry.value);
  const notes = list.map((raw) => toNote(raw, kind)).filter((note): note is Note => note !== null);
  notesCache.set(file, { stamp: entry.stamp, notes });
  return notes;
}

/** Kinds that have a notes file, read from the directory and not from the manifest. */
export async function listKinds(repo: string): Promise<string[]> {
  if (!safe(repo)) return [];
  const folder = path.join(resultsDir(), repo, "notes");
  try {
    const names = await fs.readdir(folder).catch(async () => {
      await waitForSwap(folder);
      return fs.readdir(folder);
    });
    return names
      .filter((name) => name.endsWith(".json"))
      .map((name) => name.slice(0, -".json".length))
      .filter(safe)
      .sort();
  } catch {
    return [];
  }
}

const indexCache = new Map<string, { stamp: string; index: Map<string, Note> }>();

// One login per request: the index and the relations this login may see are cut once per request and reused
// by every call in it, so the caches keyed by the index (findings, level counts) hit. Outside a request React's
// cache does not memoize, which is still correct.
const visibleIndexes = cache(() => new WeakMap<Map<string, Note>, Map<string, Note>>());
const visibleRelations = cache(() => new WeakMap<RelationIndex, RelationIndex>());

/** All notes of a repo by id that the viewer of this request may see. */
export async function getNoteIndex(repo: string): Promise<Map<string, Note>> {
  const index = await loadNoteIndex(repo);
  const viewer = await restrictedViewer();
  if (viewer === undefined) return index;
  const memo = visibleIndexes();
  const hit = memo.get(index);
  if (hit) return hit;
  const questions = byId(index.values());
  const visible = new Map<string, Note>();
  for (const [id, note] of index) if (visibleNote(viewer, note, questions)) visible.set(id, redacted(note));
  memo.set(index, visible);
  return visible;
}

/** All notes of a repo by id. Rebuilt when a notes file changes. */
async function loadNoteIndex(repo: string): Promise<Map<string, Note>> {
  const kinds = await listKinds(repo);
  if (kinds.length === 0) return new Map();

  const dir = path.join(resultsDir(), repo, "notes");
  const stamps = await Promise.all(kinds.map((kind) => stampOf(path.join(dir, `${kind}.json`))));
  const stamp = kinds.map((kind, i) => `${kind}=${stamps[i] ?? "-"}`).join("|");
  const hit = indexCache.get(repo);
  if (hit && hit.stamp === stamp) return hit.index;

  const index = new Map<string, Note>();
  const lists = await Promise.all(kinds.map((kind) => loadAllNotes(repo, kind)));
  for (const notes of lists) {
    for (const note of notes) index.set(note.id, note);
  }
  indexCache.set(repo, { stamp, index });
  return index;
}

export async function getNote(repo: string, id: string): Promise<Note | null> {
  return (await getNoteIndex(repo)).get(id) ?? null;
}

/** Several notes by id, in the given order. Ids without a note are skipped. */
export async function getNotesById(repo: string, ids: readonly string[]): Promise<Note[]> {
  const index = await getNoteIndex(repo);
  return ids.map((id) => index.get(id)).filter((note): note is Note => note !== undefined);
}

const levelCache = new WeakMap<Map<string, Note>, LevelCount[]>();

/**
 * Notes per level and kind, E4 first. Counted from the notes themselves,
 * because a kind such as "adr" can sit on more than one level.
 */
export async function getLevelCounts(repo: string): Promise<LevelCount[]> {
  const index = await getNoteIndex(repo);
  const hit = levelCache.get(index);
  if (hit) return hit;

  const perLevel = new Map<Level, Map<string, number>>();
  for (const note of index.values()) {
    if (!note.current || note.payload_omitted) continue;
    let kinds = perLevel.get(note.level);
    if (!kinds) {
      kinds = new Map();
      perLevel.set(note.level, kinds);
    }
    kinds.set(note.kind, (kinds.get(note.kind) ?? 0) + 1);
  }
  const result = LEVELS.map((level) => {
    const kinds = [...(perLevel.get(level) ?? new Map<string, number>()).entries()]
      .map(([kind, count]) => ({ kind, count }))
      .sort((a, b) => b.count - a.count || a.kind.localeCompare(b.kind));
    return { level, total: kinds.reduce((sum, entry) => sum + entry.count, 0), kinds };
  });
  levelCache.set(index, result);
  return result;
}

// ---------------------------------------------------------------------------
// Relations
// ---------------------------------------------------------------------------

export interface RelationIndex {
  all: Relation[];
  /** Relations that start at the note: what it points to. */
  outgoing(id: string): Relation[];
  /** Relations that end at the note: what points to it. */
  incoming(id: string): Relation[];
}

const NO_RELATIONS: Relation[] = [];
const relationCache = new Map<string, { stamp: string; index: RelationIndex }>();

function buildRelationIndex(all: Relation[]): RelationIndex {
  const out = new Map<string, Relation[]>();
  const into = new Map<string, Relation[]>();
  for (const relation of all) {
    const a = out.get(relation.from);
    if (a) a.push(relation);
    else out.set(relation.from, [relation]);
    const b = into.get(relation.to);
    if (b) b.push(relation);
    else into.set(relation.to, [relation]);
  }
  return {
    all,
    outgoing: (id) => out.get(id) ?? NO_RELATIONS,
    incoming: (id) => into.get(id) ?? NO_RELATIONS,
  };
}

/**
 * Relations of a repo without those that touch a question or answer the viewer may not see. A relation
 * whose end is not in the loaded notes is left out too, so nothing private shows while an export runs.
 */
export async function getRelations(repo: string): Promise<RelationIndex> {
  const relations = await loadRelations(repo);
  const viewer = await restrictedViewer();
  if (viewer === undefined) return relations;
  const memo = visibleRelations();
  const hit = memo.get(relations);
  if (hit) return hit;
  const [all, visible] = await Promise.all([loadNoteIndex(repo), getNoteIndex(repo)]);
  const shown = (id: string) => {
    const note = all.get(id);
    if (!note) return false;
    return (note.kind !== "question" && note.kind !== "answer") || visible.has(id);
  };
  const filtered = buildRelationIndex(relations.all.filter((relation) => shown(relation.from) && shown(relation.to)));
  memo.set(relations, filtered);
  return filtered;
}

async function loadRelations(repo: string): Promise<RelationIndex> {
  if (!safe(repo)) return buildRelationIndex([]);
  const file = path.join(resultsDir(), repo, "relations.json");
  const entry = await loadFile(file);
  if (!entry) {
    relationCache.delete(file);
    return buildRelationIndex([]);
  }
  const hit = relationCache.get(file);
  if (hit && hit.stamp === entry.stamp) return hit.index;

  const all: Relation[] = [];
  for (const raw of asArray(entry.value)) {
    if (!isRecord(raw) || typeof raw.from !== "string" || typeof raw.to !== "string") continue;
    all.push({
      from: raw.from,
      to: raw.to,
      type: asString(raw.type, "relates_to") as Relation["type"],
      selector: asString(raw.selector),
      confidence: typeof raw.confidence === "number" ? raw.confidence : null,
    });
  }
  const index = buildRelationIndex(all);
  relationCache.set(file, { stamp: entry.stamp, index });
  return index;
}

// ---------------------------------------------------------------------------
// Attachments
// ---------------------------------------------------------------------------

/** Large structure of one note, for example the file-level dependency graph. */
export async function getAttachment(repo: string, id: string): Promise<unknown | null> {
  if (!safe(repo) || !safe(id)) return null;
  // the exporter writes attachments compressed; a plain file is read too
  const base = path.join(resultsDir(), repo, "attachments", `${id}.json`);
  return (await readJson(`${base}.gz`)) ?? (await readJson(base)) ?? null;
}

// ---------------------------------------------------------------------------
// Query
// ---------------------------------------------------------------------------

function payloadField(payload: Record<string, unknown>, key: string): unknown {
  if (key in payload) return payload[key];
  let current: unknown = payload;
  for (const part of key.split(".")) {
    if (!isRecord(current)) return undefined;
    current = current[part];
  }
  return current;
}

function timeBound(value: string | undefined, endOfDay: boolean): number | null {
  if (!value) return null;
  const time = Date.parse(value);
  if (Number.isNaN(time)) return null;
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(value);
  return endOfDay && dateOnly ? time + 24 * 60 * 60 * 1000 - 1 : time;
}

/** Notes that match all given filters, in the order of the export. */
export async function query(repo: string, q: NoteQuery): Promise<Note[]> {
  // a query reads the current state; a replaced note is reachable only by id
  const notes = q.kind
    ? await getNotes(repo, q.kind)
    : [...(await getNoteIndex(repo)).values()].filter((note) => note.current && !note.payload_omitted);
  const from = timeBound(q.from, false);
  const to = timeBound(q.to, true);
  const where = Object.entries(q.where ?? {});

  return notes.filter((note) => {
    if (q.frame !== undefined && note.frame !== q.frame) return false;
    if (from !== null || to !== null) {
      const time = Date.parse(note.valid_from);
      if (Number.isNaN(time)) return false;
      if (from !== null && time < from) return false;
      if (to !== null && time > to) return false;
    }
    for (const [key, expected] of where) {
      if (key === "subject") {
        if (!note.subject.some((subject) => `${subject.type}:${subject.ref}` === expected)) return false;
      } else if (payloadField(note.payload, key) !== expected) {
        return false;
      }
    }
    return true;
  });
}

// ---------------------------------------------------------------------------
// Trace
// ---------------------------------------------------------------------------

export interface TraceLimits {
  /** Highest number of neighbours followed from one note. */
  perNote?: number;
  /** Highest number of notes in the whole chain. */
  total?: number;
}

const TRACE_TYPES: ReadonlySet<string> = new Set(["derived_from", "evidence"]);

async function walk(
  repo: string,
  id: string,
  direction: TraceChain["direction"],
  limits: TraceLimits,
): Promise<TraceChain> {
  const perNote = limits.perNote ?? 24;
  const total = limits.total ?? 300;
  const [index, relations] = await Promise.all([getNoteIndex(repo), getRelations(repo)]);

  const root = index.get(id) ?? null;
  const steps = new Map<string, TraceStep>();
  let rootOmitted = 0;
  let truncated = false;
  let frontier: string[] = [id];

  for (let depth = 1; frontier.length > 0 && !truncated; depth++) {
    const next: string[] = [];
    for (const current of frontier) {
      // Observations are the bottom of the board: nothing is followed below E0.
      if (direction === "sources" && current !== id && index.get(current)?.level === 0) continue;

      const edges = direction === "sources" ? relations.outgoing(current) : relations.incoming(current);
      const neighbours = new Map<string, Relation[]>();
      for (const edge of edges) {
        if (!TRACE_TYPES.has(edge.type)) continue;
        const other = direction === "sources" ? edge.to : edge.from;
        if (other === id) continue;
        const list = neighbours.get(other);
        if (list) list.push(edge);
        else neighbours.set(other, [edge]);
      }

      let followed = 0;
      let omitted = 0;
      for (const [other, via] of neighbours) {
        const known = steps.get(other);
        if (known) {
          known.via.push(...via);
          continue;
        }
        if (followed >= perNote) {
          omitted++;
          continue;
        }
        if (steps.size >= total) {
          truncated = true;
          omitted++;
          continue;
        }
        steps.set(other, { id: other, note: index.get(other) ?? null, depth, via: [...via], omitted: 0 });
        next.push(other);
        followed++;
      }
      if (omitted > 0) {
        const step = steps.get(current);
        if (step) step.omitted = omitted;
        else rootOmitted = omitted;
      }
    }
    frontier = next;
  }

  const byLevel = new Map<Level | null, TraceStep[]>();
  for (const step of steps.values()) {
    const level = step.note ? step.note.level : null;
    const list = byLevel.get(level);
    if (list) list.push(step);
    else byLevel.set(level, [step]);
  }
  const layers: TraceLayer[] = [...byLevel.entries()]
    .sort(([a], [b]) => (b ?? -1) - (a ?? -1))
    .map(([level, list]) => ({ level, steps: list.sort((a, b) => a.depth - b.depth) }));

  return { root, direction, layers, size: steps.size, truncated, rootOmitted };
}

/**
 * Follows derived_from and evidence from a note down to the observations (E0)
 * and returns the notes grouped by level, highest level first.
 */
export function traceChain(repo: string, id: string, limits: TraceLimits = {}): Promise<TraceChain> {
  return walk(repo, id, "sources", limits);
}

/** The opposite walk: every note that was derived from this note or uses it as evidence. */
export function traceDependents(repo: string, id: string, limits: TraceLimits = {}): Promise<TraceChain> {
  return walk(repo, id, "dependents", limits);
}

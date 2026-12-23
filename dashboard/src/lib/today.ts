import "server-only";

import { getManifest, getNotes } from "./board";
import { toItem } from "./drift";
import { headSnapshot } from "./format";
import { isBriefingMood, type BriefingMood } from "./mascot";
import { num, rec, recList, str, strList, type Dict } from "./payload";
import type { Persona } from "./persona";
import type { Manifest, Note } from "./types";

// The briefing of the day (docs/adr/0254): the measured facts of one comparison (news.facts) and what a
// model wrote from them for one role (briefing.today). The payload contract is in internal/kind/news.go and briefing.go.

export type RowTag = "better" | "same" | "watch";

/** What a count is compared with. `basis` says over which time. */
export interface Usual {
  value: number | null;
  of: number | null;
  basis: string;
}

export interface SeriesPoint {
  date: string;
  value: number;
}

export interface Figure {
  id: string;
  label: string;
  /** null: not measured. The hint says why. */
  value: number | null;
  /** The base of a share, for "3 of 10". */
  of: number | null;
  unit: string;
  usual: Usual | null;
  state: "better" | "same" | "watch" | "none";
  /** One point per day of the last 14 days, or empty. */
  series: SeriesPoint[];
  hint: string;
}

export interface FactEntry {
  /** "pr:14808", "issue:14834", "file:<path>", "module:<name>", "rule:<id>", "endpoint:<METHOD path>" or "adr:<id>". */
  ref: string;
  note: string | null;
  title: string;
  date: string;
  labels: string[];
  modules: string[];
  files: number | null;
  url: string;
  detail: string;
}

export interface Candidate {
  type: string;
  /** 1 target broken, 2 one change needs a look, 3 unusual rate, 4 standing. */
  tier: number;
  unusual: boolean;
  direction: "worse" | "better" | "neutral";
  roles: string[];
  title: string;
  value: number | null;
  of: number | null;
  unit: string;
  usual: Usual | null;
  facts: string[];
  modules: string[];
  entries: FactEntry[];
  more: number;
}

export interface LinePoint {
  date: string;
  label: string;
  value: number;
}

export interface Facts {
  note: Note;
  /** Label of the comparison snapshot: "prev", "d30", "t0". An internal name for the address: the page never prints it. */
  compare: string;
  window: {
    /** The day of the earlier commit as a reader names it: "Thursday 26 Nov 2026". */
    fromDay: string;
    /** The day of the newer commit: "Friday 27 Nov 2026". */
    toDay: string;
    fromDate: string;
    toDate: string;
    eventsFrom: string;
    eventsTo: string;
    days: number | null;
    changes: number | null;
  };
  figures: Figure[];
  candidates: Candidate[];
  lines: Record<string, LinePoint[]>;
  compared: string[];
  notCovered: string[];
  known: string[];
}

export interface TileRow {
  text: string;
  note: string | null;
  tag: RowTag;
}

export interface Tile {
  /** The candidate type that leads the tile. */
  type: string;
  candidates: string[];
  title: string;
  /** The whole topic in one sentence, written for the role. Empty in a tile the program built, and in an earlier note. */
  statement: string;
  rows: TileRow[];
  why: string;
  /** True when the program built the tile from the facts because the model left a new rule break out. */
  measured: boolean;
}

export interface TodayBriefing {
  note: Note;
  mood: BriefingMood;
  moodReason: string;
  headline: string;
  detail: string;
  tiles: Tile[];
}

export interface Today {
  /** The facts of the chosen comparison. */
  facts: Facts;
  /** null: no briefing was written for this role and comparison. The page then shows the earlier briefing. */
  briefing: TodayBriefing | null;
  /** The facts of every comparison that ends at the newest snapshot, in the order of the switch. */
  comparisons: Facts[];
  /** The labels of the comparisons that have a briefing for this role, in the order of the switch. */
  written: string[];
  /** The comparison shown without the search param "since": the first one with a briefing for this role, else the first. */
  byDefault: string;
  manifest: Manifest;
}

function usual(value: unknown): Usual | null {
  if (typeof value !== "object" || value === null) return null;
  const entry = rec(value);
  return { value: num(entry.value), of: num(entry.of), basis: str(entry.basis) };
}

function figure(entry: Dict): Figure {
  const state = str(entry.state);
  return {
    id: str(entry.id),
    label: str(entry.label),
    value: num(entry.value),
    of: num(entry.of),
    unit: str(entry.unit),
    usual: usual(entry.usual),
    state: state === "better" || state === "same" || state === "watch" ? state : "none",
    series: recList(entry.series).flatMap((point) => {
      const value = num(point.value);
      return value === null ? [] : [{ date: str(point.date), value }];
    }),
    hint: str(entry.hint),
  };
}

function candidate(entry: Dict): Candidate {
  const direction = str(entry.direction);
  return {
    type: str(entry.type),
    tier: num(entry.tier) ?? 4,
    unusual: entry.unusual === true,
    direction: direction === "worse" || direction === "better" ? direction : "neutral",
    roles: strList(entry.roles),
    title: str(entry.title),
    value: num(entry.value),
    of: num(entry.of),
    unit: str(entry.unit),
    usual: usual(entry.usual),
    facts: strList(entry.facts),
    modules: strList(entry.modules),
    entries: recList(entry.entries).map((item) => ({
      ref: str(item.ref),
      note: str(item.note) || null,
      title: str(item.title),
      date: str(item.date),
      labels: strList(item.labels),
      modules: strList(item.modules),
      files: num(item.files),
      url: str(item.url),
      detail: str(item.detail),
    })),
    more: num(entry.more) ?? 0,
  };
}

function facts(note: Note): Facts {
  const payload = note.payload;
  const window = rec(payload.window);
  const coverage = rec(payload.coverage);
  return {
    note,
    compare: str(payload.compare),
    window: {
      // Facts written before the fields from_day and to_day existed get the same words from the dates.
      fromDay: str(window.from_day) || longDay(str(window.from_date)),
      toDay: str(window.to_day) || longDay(str(window.to_date)),
      fromDate: str(window.from_date),
      toDate: str(window.to_date),
      eventsFrom: str(window.events_from),
      eventsTo: str(window.events_to),
      days: num(window.days),
      changes: num(window.changes),
    },
    figures: recList(payload.figures).map(figure),
    candidates: recList(payload.candidates).map(candidate),
    lines: Object.fromEntries(
      Object.entries(rec(payload.lines)).map(([name, points]) => [
        name,
        recList(points).flatMap((point) => {
          const value = num(point.value);
          return value === null ? [] : [{ date: str(point.date), label: str(point.label), value }];
        }),
      ]),
    ),
    compared: strList(coverage.compared),
    notCovered: strList(coverage.not_covered),
    known: strList(payload.known),
  };
}

function briefing(note: Note): TodayBriefing {
  const payload = note.payload;
  return {
    note,
    mood: isBriefingMood(payload.mood) ? payload.mood : "calm",
    moodReason: str(payload.mood_reason),
    headline: str(payload.headline) || note.summary,
    detail: str(payload.detail),
    tiles: recList(payload.tiles).map((tile) => ({
      type: str(tile.type) || (strList(tile.candidates)[0] ?? ""),
      candidates: strList(tile.candidates),
      title: str(tile.title),
      statement: str(tile.statement),
      rows: recList(tile.rows).map((row) => {
        const tag = str(row.tag);
        return { text: str(row.text), note: str(row.note) || null, tag: tag === "better" || tag === "watch" ? tag : "same" };
      }),
      why: str(tile.why),
      measured: tile.measured === true,
    })),
  };
}

const shown = (note: Note): boolean => note.status !== "rejected" && note.status !== "superseded";

/** "prev" first, then "d30", then the rest with the newest comparison snapshot first. */
function switchOrder(a: Facts, b: Facts): number {
  const place = (entry: Facts) => (entry.compare === "prev" ? 0 : entry.compare === "d30" ? 1 : 2);
  return place(a) - place(b) || b.window.fromDate.localeCompare(a.window.fromDate) || a.compare.localeCompare(b.compare);
}

/**
 * The briefing of the day of one role. `compare` is the label of the comparison snapshot (search param
 * "since"); without it, or with an unknown one, the first comparison that has a briefing for the role is
 * used, and the first comparison when none has. null: the export holds no facts for a comparison that ends
 * at the newest snapshot.
 */
export async function getToday(repo: string, role: Persona, compare?: string | null): Promise<Today | null> {
  const [manifest, factNotes, briefingNotes] = await Promise.all([getManifest(repo), getNotes(repo, "news.facts"), getNotes(repo, "briefing.today")]);
  const head = headSnapshot(manifest);
  if (!manifest || !head) return null;

  const endsAtHead = new Set(manifest.all_pairs.filter((pair) => pair.to === head.commit).map((pair) => pair.frame));
  const comparisons = factNotes
    .filter((note) => shown(note) && endsAtHead.has(note.frame))
    .map(facts)
    .sort(switchOrder);
  const briefingOf = (facts: Facts) =>
    briefingNotes.find(
      (entry) =>
        shown(entry) &&
        entry.frame === facts.note.frame &&
        entry.payload.role === role &&
        entry.payload.compare === facts.compare &&
        entry.payload.facts === facts.note.id,
    );
  const written = comparisons.filter(briefingOf);
  const byDefault = written[0] ?? comparisons[0];
  const chosen = comparisons.find((entry) => entry.compare === compare) ?? byDefault;
  if (!chosen || !byDefault) return null;

  const note = briefingOf(chosen);
  return { facts: chosen, briefing: note ? briefing(note) : null, comparisons, written: written.map((entry) => entry.compare), byDefault: byDefault.compare, manifest };
}

// ---------------------------------------------------------------------------
// The candidates next to the tiles
// ---------------------------------------------------------------------------

export interface BesideTiles {
  /** Measured as unusual, and shown in no tile. */
  news: Candidate[];
  /** Not unusual. Only these stand under "Within the usual range". */
  usual: Candidate[];
}

/**
 * The candidates the tiles do not show, for the strip under them, in the order of the facts: every candidate
 * of a type that is in no tile, and each later candidate of a type that is in a tile. The facts can hold two
 * candidates of one type (structure worse and structure better, a new rule break and one that is gone), and a
 * tile shows the number of the first one only. The flag `unusual` of the facts decides the list. This is the
 * one source of the strip: the page reads neither `usual` nor `left_out` of the briefing.
 */
export function besideTiles(candidates: readonly Candidate[], tiles: readonly Tile[]): BesideTiles {
  const inTile = new Set(tiles.flatMap((tile) => [tile.type, ...tile.candidates]));
  const seen = new Set<string>();
  const rest = candidates.filter((candidate) => {
    const later = seen.has(candidate.type);
    seen.add(candidate.type);
    return !inTile.has(candidate.type) || later;
  });
  return { news: rest.filter((candidate) => candidate.unusual), usual: rest.filter((candidate) => !candidate.unusual) };
}

// ---------------------------------------------------------------------------
// One module of the Engineer page
// ---------------------------------------------------------------------------

/** The types of the drift items behind a structure candidate, by its direction (structure in internal/thinkers/news/news_candidates.go). */
const STRUCTURE_TYPES: Record<string, readonly string[]> = {
  worse: ["cycle_merged", "cycle_added", "new_usage"],
  better: ["cycle_removed", "cycle_split", "edge_removed"],
};

/**
 * The candidates with every change of the module graph as an entry of its structure candidate. The facts keep
 * 8 entries per candidate, the largest changes. The cut to one module needs all of them: a module whose changes
 * are small would else show fewer changes than it has. The missing entries are the drift items of the pair
 * (`drift`: the drift.item notes of the export), largest first. `more` then counts what the export does not hold.
 */
export function withAllStructure(candidates: readonly Candidate[], drift: readonly Note[], frame: string): Candidate[] {
  return candidates.map((candidate) => {
    const types = candidate.type === "structure" ? STRUCTURE_TYPES[candidate.direction] : undefined;
    if (!types || candidate.more === 0) return candidate;
    const named = new Set(candidate.entries.map((entry) => entry.note));
    const added = drift
      .filter((note) => note.frame === frame && types.includes(str(note.payload.type)) && !named.has(note.id))
      .map(toItem)
      .sort((a, b) => b.magnitude - a.magnitude || a.title.localeCompare(b.title) || a.note.id.localeCompare(b.note.id))
      .map((item): FactEntry => ({
        ref: `module:${str(item.measures.src) || (item.modules[0] ?? "")}`,
        note: item.note.id,
        title: item.title,
        date: "",
        labels: [],
        modules: item.modules,
        files: null,
        url: "",
        detail: item.sentence === item.title ? "" : item.sentence,
      }));
    return { ...candidate, entries: [...candidate.entries, ...added], more: Math.max(0, candidate.more - added.length) };
  });
}

export interface ModuleCut {
  /** The candidates that name the module, each with only its entries of the module. */
  candidates: Candidate[];
  /** The tiles with a candidate left, without the rows about other modules. */
  tiles: Tile[];
}

/**
 * The candidates and tiles cut to one module (search param "module" of the Engineer page).
 * An entry stays when its `modules` hold the module. A candidate without an entry left is dropped, and a tile
 * is dropped when none of its candidates is left. A row is dropped when its note belongs only to entries that
 * were cut. Every other row stays as the model wrote it for the repository: no text and no number is changed.
 * The statement of a tile is about the whole repository, so a cut tile has none: the row states what was measured.
 */
export function cutToModule(candidates: readonly Candidate[], tiles: readonly Tile[], module: string): ModuleCut {
  const kept = candidates.flatMap((candidate) => {
    const entries = candidate.entries.filter((entry) => entry.modules.includes(module));
    return entries.length > 0 ? [{ ...candidate, entries }] : [];
  });
  const notes = (list: readonly Candidate[]) => new Set(list.flatMap((candidate) => candidate.entries.flatMap((entry) => (entry.note ? [entry.note] : []))));
  const here = notes(kept);
  const elsewhere = new Set([...notes(candidates)].filter((id) => !here.has(id)));
  return {
    candidates: kept,
    tiles: tiles.flatMap((tile) => {
      const types = new Set([tile.type, ...tile.candidates]);
      if (!kept.some((candidate) => types.has(candidate.type))) return [];
      return [{ ...tile, statement: "", rows: tile.rows.filter((row) => !row.note || !elsewhere.has(row.note)) }];
    }),
  };
}

// ---------------------------------------------------------------------------
// Words for a comparison
// ---------------------------------------------------------------------------

// The names of the months as internal/isotime writes them. Intl writes "Sept" for en-GB, so no locale is read here either.
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const;
const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"] as const;

/** The parts of a date in UTC, or null when the value is not a date. */
function utcParts(value: string): { weekday: string; day: number; month: string; year: number } | null {
  const time = Date.parse(value);
  if (Number.isNaN(time)) return null;
  const date = new Date(time);
  return { weekday: WEEKDAYS[date.getUTCDay()]!, day: date.getUTCDate(), month: MONTHS[date.getUTCMonth()]!, year: date.getUTCFullYear() };
}

/** "26 Nov 2026": a day as the sentences of the facts write it. Empty when the value is not a date. */
export function fullDay(value: string): string {
  const parts = utcParts(value);
  return parts ? `${parts.day} ${parts.month} ${parts.year}` : "";
}

/** "Thursday 26 Nov 2026": a day as the facts write it in `window.from_day` and `window.to_day`. */
export function longDay(value: string): string {
  const parts = utcParts(value);
  return parts ? `${parts.weekday} ${fullDay(value)}` : "";
}

/** "13 Nov": a day of the last weeks, without the year. */
export function shortDay(value: string): string {
  const parts = utcParts(value);
  return parts ? `${parts.day} ${parts.month}` : "";
}

/** "Feb 2025". */
export function monthLabel(value: string): string {
  const parts = utcParts(value);
  return parts ? `${parts.month} ${parts.year}` : "";
}

/** "Friday 27 Nov": the day of the newest commit, in UTC. */
export function dayLabel(value: string): string {
  const parts = utcParts(value);
  return parts ? `${parts.weekday} ${parts.day} ${parts.month}` : "";
}

/**
 * The entry of the comparison switch: "Since Thursday", "30 days", "Feb 2025", else the day of the earlier
 * commit ("Sunday 28 Jun 2026"). The label of the snapshot in the repo file is an internal name and never shown.
 */
export function comparisonLabel(entry: Facts): string {
  const from = utcParts(entry.window.fromDate);
  if (entry.compare === "prev") return from ? `Since ${from.weekday}` : "Since the day before";
  if (entry.compare === "d30") return "30 days";
  if (entry.compare === "t0") return monthLabel(entry.window.fromDate) || entry.window.fromDay;
  return entry.window.fromDay;
}

/** The comparison inside a sentence: "since Thursday", "the last 30 days", "since Feb 2025", "since Sunday 28 Jun 2026". */
export function comparisonPhrase(entry: Facts): string {
  const label = comparisonLabel(entry);
  if (entry.compare === "prev") return label.charAt(0).toLowerCase() + label.slice(1);
  if (entry.compare === "d30") return "the last 30 days";
  return `since ${label}`;
}

/** The text a pointer or a screen reader gets for an entry of the switch: "Compared with the commit of Thursday 26 Nov 2026". */
export function comparisonTitle(entry: Facts): string {
  return `Compared with the commit of ${entry.window.fromDay}`;
}

/** The units the facts write for a count, and their form for a count of one. */
const UNIT_FOR_ONE: Record<string, string> = {
  changes: "change",
  drafts: "draft",
  endpoints: "endpoint",
  findings: "finding",
  issues: "issue",
  "pull requests": "pull request",
  "rule breaks": "rule break",
};

/**
 * The unit of a measured number next to it: "1 issue", "3 issues". The facts write one word for every count.
 * `count` is the number the unit belongs to: the base of a share ("1 of 17 changes"), else the value.
 */
export function unitFor(unit: string, count: number): string {
  return count === 1 ? (UNIT_FOR_ONE[unit] ?? unit) : unit;
}

// ---------------------------------------------------------------------------
// Repo measures over all snapshots
// ---------------------------------------------------------------------------

export interface MeasurePoint {
  label: string;
  date: string;
  /** False for a light snapshot. */
  key: boolean;
  /** True for a snapshot counted back from the head commit: the daily ones of the last two weeks. */
  relative: boolean;
  value: number;
  noteId: string;
}

/** The measures of the trend tile, in the order of its switch. `id` is the value of the search param "trend". */
export const MEASURES = [
  { id: "dependencies", metric: "repo.module_edges", label: "Dependencies", title: "Dependencies between modules" },
  { id: "file-cycles", metric: "repo.file_cycle_count", label: "File cycles", title: "File cycles" },
  { id: "modules", metric: "repo.modules", label: "Modules", title: "Modules" },
  { id: "files", metric: "repo.files", label: "Files", title: "Files" },
] as const;

export type MeasureId = (typeof MEASURES)[number]["id"];

/** One point per snapshot for each measure, oldest first. The same join as repoTrend in drift.ts. */
export async function measureSeries(repo: string): Promise<Record<MeasureId, MeasurePoint[]>> {
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "metric.value")]);
  const snapshots = new Map((manifest?.all_snapshots ?? []).map((snapshot) => [snapshot.frame, snapshot]));
  const byMetric = new Map<string, MeasurePoint[]>(MEASURES.map((measure) => [measure.metric, []]));
  for (const note of notes) {
    if (note.payload.scope !== "repo") continue;
    const points = byMetric.get(str(note.payload.metric));
    const snapshot = snapshots.get(note.frame);
    const value = num(note.payload.value);
    if (!points || !snapshot || value === null) continue;
    points.push({ label: snapshot.label, date: snapshot.date, key: snapshot.key !== false, relative: snapshot.relative === true, value, noteId: note.id });
  }
  const sorted = (metric: string) => (byMetric.get(metric) ?? []).sort((a, b) => a.date.localeCompare(b.date) || a.label.localeCompare(b.label));
  return Object.fromEntries(MEASURES.map((measure) => [measure.id, sorted(measure.metric)])) as Record<MeasureId, MeasurePoint[]>;
}

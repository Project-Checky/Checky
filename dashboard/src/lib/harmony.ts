import { formatInt, formatPercent } from "./format";
import { isRecord, num, rec, recList, str, strList } from "./payload";
import { formatMinutes, formatQuarter } from "./reviewDepth";
import type { Note } from "./types";

// Team harmony: how the team works together in review and in the tone of its discussion, read from the one
// team.harmony note per repository. A ledger of signals, never a score: a signal alone has no agreed good
// direction (a fast merge can be a rubber stamp), so its movement is worded as up, down or level and nothing here
// ranks, weights or adds them. The judgement lives only in the themes, which the thinker reads from several
// signals together by fixed rules; this module words them and computes none. Everything is team-level; no field
// names a person. Like verdict.ts this module imports nothing server-only, so the node test can run it.

export type SignalGroup = "collaboration" | "tone";
export type SignalMovement = "up" | "down" | "level" | "not_enough_data";
export type ThemeId = "spread" | "depth" | "flow" | "tone";
export type ThemeFlag = "look" | "good" | "none";

const GROUPS: readonly SignalGroup[] = ["collaboration", "tone"];
const MOVEMENTS: readonly SignalMovement[] = ["up", "down", "level", "not_enough_data"];
const FLAGS: readonly ThemeFlag[] = ["look", "good", "none"];

export interface HarmonyLatest {
  /** "2026-Q3": the latest full quarter the signal has a value for. */
  quarter: string;
  value: number | null;
  /** How many pull requests, comments or signs the value rests on. */
  n: number | null;
}

export interface HarmonySignal {
  id: string;
  label: string;
  group: SignalGroup;
  unit: string;
  latest: HarmonyLatest | null;
  /** The median of up to four earlier full quarters. */
  baseline: number | null;
  movement: SignalMovement;
  /** One sentence, given when a value is missing. */
  reason: string;
}

export interface HarmonyQuarter {
  quarter: string;
  from: string;
  to: string;
  partial: boolean;
  /** Below the floor of active people a quarter states nothing, so a small team is not pointed at. */
  enoughPeople: boolean;
  merged: number | null;
  /** By signal id. null: no value for that quarter. */
  values: Record<string, number | null>;
  n: Record<string, number | null>;
}

export interface HarmonyCoverage {
  pullRequests: number | null;
  withDiscussion: number | null;
  comments: number | null;
  commentsJudged: number | null;
  botComments: number | null;
}

/** Several signals read together by a fixed rule of the thinker: the only part of the note that judges. */
export interface HarmonyTheme {
  id: ThemeId;
  label: string;
  /** One or two words: "Broadening", "Getting shallower", "Not enough data". */
  reading: string;
  flag: ThemeFlag;
  /** One sentence naming what moved, with the figures. */
  sentence: string;
  /** A question about the practice, only when the flag is look. */
  question: string;
  /** The ids of the signals the theme is read from. */
  signals: string[];
}

export interface Harmony {
  note: Pick<Note, "id" | "thinker" | "frame">;
  /** One sentence counting the flags of the themes. Empty in an older note. */
  headline: string;
  /** spread, depth, flow and tone, in that order. Empty when the note has none (an older export). */
  themes: HarmonyTheme[];
  windowFrom: string;
  windowTo: string;
  rule: string;
  caveats: string[];
  /** The model that judged the tone of comments, or null when none did. */
  toneModel: string | null;
  coverage: HarmonyCoverage;
  /** Collaboration first, then tone; every known signal is there, measured or not. */
  signals: HarmonySignal[];
  quarters: HarmonyQuarter[];
}

/** The signals the thinker writes, in its order. Their labels and units stand in when a payload lacks them. */
export const KNOWN_SIGNALS: readonly { id: string; group: SignalGroup; label: string; unit: string }[] = [
  { id: "reviewers_per_pr", group: "collaboration", label: "Reviewers per pull request", unit: "per pull request" },
  { id: "share_people_reviewing", group: "collaboration", label: "Share of active people who review others", unit: "share" },
  { id: "effective_reviewers", group: "collaboration", label: "Effective number of reviewers", unit: "people" },
  { id: "share_changes_requested", group: "collaboration", label: "Pull requests with a change request", unit: "share" },
  { id: "threads_per_pr", group: "collaboration", label: "Review threads per pull request", unit: "per pull request" },
  { id: "comments_per_100_lines", group: "collaboration", label: "Inline review comments per 100 changed lines", unit: "per 100 lines" },
  { id: "share_self_merged", group: "collaboration", label: "Merged by their author", unit: "share" },
  { id: "share_without_approval", group: "collaboration", label: "Merged without an approval", unit: "share" },
  { id: "share_thin", group: "collaboration", label: "Thinly reviewed", unit: "share" },
  { id: "median_minutes_to_merge", group: "collaboration", label: "Time from opening to merge, median", unit: "minutes" },
  { id: "share_positive_signs", group: "tone", label: "Positive among reactions and emoji", unit: "share" },
  { id: "share_warm", group: "tone", label: "Comments read as warm", unit: "share" },
  { id: "share_tense", group: "tone", label: "Comments read as tense", unit: "share" },
  { id: "share_thanks", group: "tone", label: "Comments that thank or praise", unit: "share" },
];

/** The themes the thinker writes, in its order, with the signals each is read from (internal/thinkers/team/harmony.json). */
export const KNOWN_THEMES: readonly { id: ThemeId; label: string; signals: readonly string[] }[] = [
  { id: "spread", label: "Review spread", signals: ["reviewers_per_pr", "share_people_reviewing", "effective_reviewers"] },
  { id: "depth", label: "Review depth", signals: ["comments_per_100_lines", "threads_per_pr", "share_thin", "share_without_approval", "share_self_merged", "share_changes_requested"] },
  { id: "flow", label: "Flow", signals: ["median_minutes_to_merge"] },
  { id: "tone", label: "Tone", signals: ["share_warm", "share_tense", "share_thanks", "share_positive_signs"] },
];

const KNOWN = new Map(KNOWN_SIGNALS.map((signal) => [signal.id, signal]));
const KNOWN_THEME = new Map(KNOWN_THEMES.map((theme) => [theme.id, theme]));
const MISSING = "The note does not state this signal.";

const oneOf = <T extends string>(allowed: readonly T[], value: unknown): T | null => (allowed.includes(value as T) ? (value as T) : null);

function latest(value: unknown): HarmonyLatest | null {
  if (!isRecord(value)) return null;
  const quarter = str(value.quarter);
  if (!quarter) return null;
  return { quarter, value: num(value.value), n: num(value.n) };
}

function signal(value: Record<string, unknown>): HarmonySignal | null {
  const id = str(value.id);
  const known = KNOWN.get(id);
  const group = oneOf(GROUPS, value.group) ?? known?.group ?? null;
  if (!id || !group) return null;
  const last = latest(value.latest);
  const baseline = num(value.baseline);
  // A direction needs both ends: without a value or a baseline the note cannot back it.
  const movement = !last || last.value === null || baseline === null ? "not_enough_data" : (oneOf(MOVEMENTS, value.movement) ?? "not_enough_data");
  return {
    id,
    label: str(value.label) || known?.label || id,
    group,
    unit: str(value.unit) || known?.unit || "",
    latest: last,
    baseline,
    movement,
    reason: str(value.reason),
  };
}

function absent(id: string): HarmonySignal {
  const known = KNOWN.get(id)!;
  return { id, label: known.label, group: known.group, unit: known.unit, latest: null, baseline: null, movement: "not_enough_data", reason: MISSING };
}

function numbers(value: unknown): Record<string, number | null> {
  return Object.fromEntries(Object.entries(rec(value)).map(([key, entry]) => [key, num(entry)]));
}

function quarter(value: Record<string, unknown>): HarmonyQuarter | null {
  const name = str(value.quarter);
  if (!name) return null;
  // Only an explicit true lets a quarter speak: a missing flag must not reveal a quarter of two people.
  const enoughPeople = value.enough_people === true;
  const values = numbers(value.values);
  return {
    quarter: name,
    from: str(value.from),
    to: str(value.to),
    partial: value.partial === true,
    enoughPeople,
    // The thinker writes 0 and no counts for such a quarter; a count would give away its headcount.
    merged: enoughPeople ? num(value.merged_pull_requests) : null,
    values: enoughPeople ? values : Object.fromEntries(Object.keys(values).map((key) => [key, null])),
    n: enoughPeople ? numbers(value.n) : {},
  };
}

function theme(value: Record<string, unknown>): HarmonyTheme | null {
  const id = oneOf(KNOWN_THEMES.map((entry) => entry.id), value.id);
  const reading = str(value.reading);
  if (!id || !reading) return null;
  const known = KNOWN_THEME.get(id)!;
  const flag = oneOf(FLAGS, value.flag) ?? "none";
  const signals = strList(value.signals).filter(Boolean);
  return {
    id,
    label: str(value.label) || known.label,
    reading,
    flag,
    sentence: str(value.sentence),
    // The thinker asks only about a concern; a question on any other theme would read as one.
    question: flag === "look" ? str(value.question) : "",
    signals: signals.length > 0 ? signals : [...known.signals],
  };
}

/** The themes of a payload in the thinker's order, each once. Empty when there are none to read. */
function themes(value: unknown): HarmonyTheme[] {
  const read = new Map<ThemeId, HarmonyTheme>();
  for (const entry of recList(value)) {
    const parsed = theme(entry);
    if (parsed && !read.has(parsed.id)) read.set(parsed.id, parsed);
  }
  return KNOWN_THEMES.flatMap((entry) => read.get(entry.id) ?? []);
}

/** The harmony of one team.harmony note. null only when there is no note or its payload is not an object. */
export function toHarmony(note: Note | null | undefined): Harmony | null {
  if (!note || !isRecord(note.payload)) return null;
  const payload = note.payload;
  const read = new Map<string, HarmonySignal>();
  for (const entry of recList(payload.signals)) {
    const parsed = signal(entry);
    if (parsed && !read.has(parsed.id)) read.set(parsed.id, parsed);
  }
  const known = KNOWN_SIGNALS.map((entry) => read.get(entry.id) ?? absent(entry.id));
  const extra = [...read.values()].filter((entry) => !KNOWN.has(entry.id));
  const signals = GROUPS.flatMap((group) => [...known, ...extra].filter((entry) => entry.group === group));
  const coverage = rec(payload.coverage);
  // The charts join neighbours and key by quarter name, so the order and the uniqueness are theirs to rely on.
  // "2026-Q3" sorts by time as text.
  const quarters = new Map<string, HarmonyQuarter>();
  for (const entry of recList(payload.quarters)) {
    const parsed = quarter(entry);
    if (parsed && !quarters.has(parsed.quarter)) quarters.set(parsed.quarter, parsed);
  }
  return {
    note: { id: note.id, thinker: note.thinker, frame: note.frame },
    headline: str(payload.headline),
    themes: themes(payload.themes),
    windowFrom: str(payload.window_from),
    windowTo: str(payload.window_to),
    rule: str(payload.rule),
    caveats: strList(payload.caveats).filter((caveat) => caveat.trim() !== ""),
    toneModel: str(payload.tone_model) || null,
    coverage: {
      pullRequests: num(coverage.pull_requests),
      withDiscussion: num(coverage.with_discussion),
      comments: num(coverage.comments),
      commentsJudged: num(coverage.comments_judged),
      botComments: num(coverage.bot_comments),
    },
    signals,
    quarters: [...quarters.values()].sort((a, b) => a.quarter.localeCompare(b.quarter)),
  };
}

/** The note to show: the newest live one. The thinker writes one per repository, so this is a guard. */
export function pickHarmony(notes: readonly Note[]): Note | null {
  const live = notes.filter((note) => note.status !== "rejected" && note.status !== "superseded");
  return [...live].sort((a, b) => str(b.valid_from).localeCompare(str(a.valid_from)) || a.id.localeCompare(b.id))[0] ?? null;
}

// ---------------------------------------------------------------------------
// Wording
// ---------------------------------------------------------------------------

/** The word of the movement pill of a signal. Plain direction, never "better" or "worse": only themes judge. */
export const MOVEMENT_WORD: Record<SignalMovement, string> = {
  up: "up",
  down: "down",
  level: "level",
  not_enough_data: "not enough data",
};

export const GROUP_TITLE: Record<SignalGroup, string> = {
  collaboration: "Review collaboration",
  tone: "Tone of the discussion",
};

/** How a signal's values read: a share from 0 to 1, a duration in minutes, or a plain number. */
export function signalScale(signal: Pick<HarmonySignal, "id" | "unit">): "share" | "minutes" | "number" {
  if (signal.unit === "share" || (signal.unit === "" && signal.id.startsWith("share_"))) return "share";
  if (signal.unit === "minutes" || signal.id.endsWith("_minutes_to_merge")) return "minutes";
  return "number";
}

/** A value in the unit of its signal: "36%", "4.9 h", "2.4". */
export function formatSignal(signal: Pick<HarmonySignal, "id" | "unit">, value: number | null): string {
  if (value === null) return "";
  const scale = signalScale(signal);
  if (scale === "share") return formatPercent(value);
  if (scale === "minutes") return formatMinutes(value);
  if (Number.isInteger(value)) return formatInt(value);
  return value < 10 ? value.toFixed(2) : value.toFixed(1);
}

/** The unit under a label, short. Empty when the value carries its unit (a percentage, a time) or the label names it. */
export function unitLine(signal: Pick<HarmonySignal, "id" | "unit" | "label">): string {
  if (signalScale(signal) !== "number") return "";
  const unit = signal.unit.replace(/_/g, " ");
  return signal.label.toLowerCase().includes(unit.toLowerCase()) ? "" : unit;
}

/** The quarter most signals have their latest value in, for the column head. Empty when none has one. */
export function headQuarter(signals: readonly Pick<HarmonySignal, "latest">[]): string {
  const counts = new Map<string, number>();
  for (const entry of signals) if (entry.latest && entry.latest.value !== null) counts.set(entry.latest.quarter, (counts.get(entry.latest.quarter) ?? 0) + 1);
  let best = "";
  for (const [name, count] of counts) if (count > (counts.get(best) ?? 0) || (count === counts.get(best) && name > best)) best = name;
  return best;
}

/** "3 up, 2 down, 6 level. 3 without enough data." Parts with no signal are left out. */
export function countSentence(signals: readonly Pick<HarmonySignal, "movement">[]): string {
  const of = (movement: SignalMovement) => signals.filter((entry) => entry.movement === movement).length;
  const moved = (["up", "down", "level"] as const).filter((movement) => of(movement) > 0).map((movement) => `${formatInt(of(movement))} ${movement}`);
  const open = of("not_enough_data");
  const parts = [moved.length > 0 ? `${moved.join(", ")}.` : ""];
  if (open > 0) parts.push(`${formatInt(open)} ${open === 1 ? "signal" : "signals"} without enough data.`);
  const text = parts.filter(Boolean).join(" ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** Whether any tone signal has a value. With no model the pipeline writes none, and the card says so once. */
export function toneMeasured(harmony: Pick<Harmony, "signals">): boolean {
  return harmony.signals.some((entry) => entry.group === "tone" && entry.latest !== null && entry.latest.value !== null);
}

/** The line that stands in for the tone rows when none of them has a value. */
export function toneLine(harmony: Pick<Harmony, "toneModel" | "signals">): string {
  if (toneMeasured(harmony)) return "";
  if (harmony.toneModel === null) return "Tone was not measured: no model judged the comments in this run, and reactions and emoji were too few or not fetched.";
  const reasons = new Set(harmony.signals.filter((entry) => entry.group === "tone").map((entry) => entry.reason).filter(Boolean));
  return reasons.size === 1 ? [...reasons][0]! : "No tone signal had enough comments or signs to state a value.";
}

// What the base `n` of a signal counts (internal/thinkers/team/harmony_quarter.go): pull requests unless listed here.
const BASE_WORD: Record<string, readonly [one: string, many: string]> = {
  share_people_reviewing: ["active person", "active people"],
  effective_reviewers: ["review", "reviews"],
  share_positive_signs: ["reaction or emoji", "reactions and emoji"],
  share_warm: ["judged comment", "judged comments"],
  share_tense: ["judged comment", "judged comments"],
  share_thanks: ["judged comment", "judged comments"],
};

/** "58 pull requests", "166 judged comments": what the latest value rests on. Empty for a signal this module does not know, whose base it cannot name. */
export function baseLine(signal: Pick<HarmonySignal, "id" | "latest">): string {
  const n = signal.latest?.n;
  if (n === null || n === undefined || !KNOWN.has(signal.id)) return "";
  const [one, many] = BASE_WORD[signal.id] ?? ["pull request", "pull requests"];
  return `${formatInt(n)} ${n === 1 ? one : many}`;
}

/** "up from 1.60", "level with 20%": the movement against the baseline, short, for a column that names the baseline in its head. */
export function movementShort(signal: HarmonySignal): string {
  if (signal.movement === "not_enough_data" || signal.baseline === null) return MOVEMENT_WORD.not_enough_data;
  const base = formatSignal(signal, signal.baseline);
  return signal.movement === "level" ? `level with ${base}` : `${signal.movement} from ${base}`;
}

/** "2.4 against a baseline of 2.1": the tooltip and the screen reader text of one row. */
export function rowTitle(signal: HarmonySignal): string {
  if (!signal.latest || signal.latest.value === null) return signal.reason || "Not enough data";
  const at = `${formatSignal(signal, signal.latest.value)} in ${formatQuarter(signal.latest.quarter)}`;
  const on = signal.latest.n !== null ? `, from ${formatInt(signal.latest.n)}` : "";
  const base = signal.baseline !== null ? ` against a baseline of ${formatSignal(signal, signal.baseline)}` : ", no baseline";
  return `${at}${on}${base}`;
}

/** "up from a baseline of 2.1", for the line over a quarter chart. */
export function movementPhrase(signal: HarmonySignal): string {
  if (signal.movement === "not_enough_data" || signal.baseline === null) return "not enough earlier quarters to compare";
  const base = formatSignal(signal, signal.baseline);
  if (signal.movement === "level") return `level with a baseline of ${base}`;
  return `${signal.movement} from a baseline of ${base}`;
}

/** "1,240 pull requests, 812 with discussion; tone judged for 400 of 3,100 comments." Parts the note lacks are left out. */
export function coverageSentence(coverage: HarmonyCoverage): string {
  const { pullRequests, withDiscussion, comments, commentsJudged, botComments } = coverage;
  const parts: string[] = [];
  if (pullRequests !== null) parts.push(`${formatInt(pullRequests)} merged pull ${pullRequests === 1 ? "request" : "requests"}${withDiscussion !== null ? `, ${formatInt(withDiscussion)} with discussion` : ""}`);
  if (comments !== null) {
    const judged = commentsJudged !== null && commentsJudged > 0 ? `, tone judged for ${formatInt(commentsJudged)} of them` : "";
    parts.push(`${formatInt(comments)} ${comments === 1 ? "comment" : "comments"} by people${judged}`);
  }
  if (botComments !== null && botComments > 0) parts.push(`${formatInt(botComments)} by bots left out`);
  return parts.length > 0 ? `${parts.join("; ")}.` : "";
}

/** The word of a theme's pill. A theme without a flag has none. */
export const FLAG_WORD: Record<Exclude<ThemeFlag, "none">, string> = {
  look: "worth a look",
  good: "going well",
};

// The readings with which a theme states no direction (internal/thinkers/team/harmony_themes.go; docs/adr/0314).
const UNREADABLE: readonly string[] = ["Not enough data", "Not measured", "First reading"];

/** Whether a theme reads a direction. Without one it is neither fine nor a concern. */
export function themeReadable(entry: Pick<HarmonyTheme, "reading">): boolean {
  return !UNREADABLE.includes(entry.reading);
}

/** The line that says what judges and what does not, on the card and the page. */
export const JUDGEMENT_LINE = "The themes read several signals together by fixed rules and may flag a concern or a positive. A single signal only moves up, down or level, which says nothing about good or bad.";

/** The signals of a theme as they stand in the harmony, in the theme's order. Unknown ids are left out. */
export function themeSignals(harmony: Pick<Harmony, "signals">, entry: Pick<HarmonyTheme, "signals">): HarmonySignal[] {
  const byId = new Map(harmony.signals.map((signal) => [signal.id, signal]));
  return entry.signals.flatMap((id) => byId.get(id) ?? []);
}

/** The signals no theme names, in the harmony's order. */
export function unthemedSignals(harmony: Pick<Harmony, "signals" | "themes">): HarmonySignal[] {
  const named = new Set(harmony.themes.flatMap((entry) => entry.signals));
  return harmony.signals.filter((signal) => !named.has(signal.id));
}

/** What Checky reads of the themes (docs/adr/0301): the headline, then the flagged themes with their reading, then the rest. */
export function themeSummary(harmony: Pick<Harmony, "headline" | "themes">): string[] {
  const of = (flag: ThemeFlag) => harmony.themes.filter((entry) => entry.flag === flag);
  const word = (entry: HarmonyTheme) => `${entry.label.toLowerCase()} ${entry.reading.toLowerCase()}`;
  return [
    harmony.headline.replace(/\.$/, ""),
    of("look").length > 0 ? `to look at: ${of("look").map(word).join(", ")}` : "",
    of("good").length > 0 ? `going well: ${of("good").map(word).join(", ")}` : "",
    of("none").length > 0 ? of("none").map(word).join(", ") : "",
  ];
}

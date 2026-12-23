import { joinClauses } from "./chartSummary";
import { formatDate, formatInt } from "./format";
import { num, rec, str, type Dict } from "./payload";

// The numbers of a cohort.report note (cohort.ai, docs/adr/0157) turned into what the page
// "Before/after" draws and says. Pure: the page loads the notes, this only reads payloads, so the tests
// run it in Node.

/** A month as cohort.ai counts it (averageMonth in internal/thinkers/facts/cohort_ai.go), so a period length here matches its rates. */
const MONTH_MS = (365.2425 / 12) * 24 * 60 * 60 * 1000;

/** Below this many changes a period is too thin for a rate, median or share to say anything. */
export const MIN_PERIOD_CHANGES = 30;
/** A group below this size gets a remark: its shares move a lot with a few changes. */
export const SMALL_GROUP = 100;
/** Below this relative change in either direction a measure counts as about level. */
const LEVEL = 0.05;
/** Below this difference of a share, in parts of one, a share counts as about level: 2 points. */
const LEVEL_POINTS = 0.02;

const counted = (count: number, one: string, many = `${one}s`) => `${formatInt(count)} ${count === 1 ? one : many}`;

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

/** "2025-03-01" -> "March 2025". */
export function monthOf(date: string): string {
  const match = /^(\d{4})-(\d{2})/.exec(date);
  if (!match) return date || "the cutoff";
  return `${MONTHS[Number(match[2]) - 1] ?? ""} ${match[1]}`.trim();
}

/** What pickReport needs of a pair: a structural type, so this module stays free of drift.ts and its file access. */
export interface ReportPair {
  frame: string;
  from: { date: string } | null;
  to: { date: string } | null;
}

/** What pickReport needs of a note. */
export interface ReportNote {
  id: string;
  frame: string;
  valid_from: string;
  payload: Dict;
}

/**
 * The cohort.report the page shows: the newest one whose cutoff lies inside its snapshot pair. A note
 * whose pair is not in the export cannot be checked and is taken as it is.
 */
export function pickReport<T extends ReportNote>(reports: readonly T[], pairs: readonly ReportPair[]): T | null {
  const byFrame = new Map(pairs.map((pair) => [pair.frame, pair]));
  return (
    [...reports]
      .sort((a, b) => b.valid_from.localeCompare(a.valid_from) || a.id.localeCompare(b.id))
      .find((note) => {
        const pair = byFrame.get(note.frame);
        if (!pair?.from || !pair.to) return true;
        const cutoff = Date.parse(str(note.payload.cutoff));
        return Date.parse(pair.from.date) < cutoff && cutoff <= Date.parse(pair.to.date);
      }) ?? null
  );
}

/** "+29%", "-17%", "0%", or "new" when it grew from zero. Empty when a side is missing. */
export function changeText(before: number | null, after: number | null): string {
  if (before === null || after === null) return "";
  if (before === 0) return after === 0 ? "0%" : "new";
  const rounded = Math.round(((after - before) / Math.abs(before)) * 100);
  return `${rounded > 0 ? "+" : ""}${rounded}%`;
}

/** Months from one date to the other, in cohort.ai's month; null when a date does not parse or the order is wrong. */
export function periodMonths(from: string, to: string): number | null {
  const start = Date.parse(from);
  const end = Date.parse(to);
  if (Number.isNaN(start) || Number.isNaN(end) || end < start) return null;
  return (end - start) / MONTH_MS;
}

/**
 * Whether the two periods can be set against each other. A before period with fewer than
 * MIN_PERIOD_CHANGES changes, or an earlier snapshot without files (a repository that did not exist
 * yet), makes every delta a statement about one or two commits. The same holds for a thin after period.
 */
export function comparable(before: Dict, after: Dict): { ok: boolean; reason: string } {
  const nBefore = num(before.changes);
  const nAfter = num(after.changes);
  const files = num(rec(before.metrics)["repo.files"]);
  if (nBefore === null || nAfter === null) return { ok: false, reason: "the report does not state how many changes each period holds" };
  if (nBefore < MIN_PERIOD_CHANGES) return { ok: false, reason: `the period before holds ${counted(nBefore, "change")}, at least ${MIN_PERIOD_CHANGES} are needed` };
  if (files === 0) return { ok: false, reason: "the earlier snapshot holds no files" };
  if (nAfter < MIN_PERIOD_CHANGES) return { ok: false, reason: `the period after holds ${counted(nAfter, "change")}, at least ${MIN_PERIOD_CHANGES} are needed` };
  return { ok: true, reason: "" };
}

/**
 * One measure before and after the cutoff, with how its difference is told:
 * - relative: a rate or size, as a percent change;
 * - points: a share, as the difference in percentage points (26% to 47% is +21 points, never +78%);
 * - absolute: a small integer like a median, as "4 to 6", never as a percent.
 */
export interface Shift {
  id: string;
  label: string;
  /** The label inside a sentence: "the median files per change". */
  noun: string;
  before: number | null;
  after: number | null;
  kind: "relative" | "points" | "absolute";
  /** The values are shares of one, drawn on a fixed 0..1 scale. */
  share: boolean;
}

const PERIOD_MEASURES: readonly Omit<Shift, "before" | "after">[] = [
  { id: "changes_per_month", label: "Changes per month", noun: "changes per month", kind: "relative", share: false },
  { id: "median_files_per_change", label: "Median files per change", noun: "the median files per change", kind: "absolute", share: false },
  { id: "share_multi_module", label: "Changes that touch several modules", noun: "the share of changes that touch several modules", kind: "points", share: true },
];

const SIZE_MEASURES: readonly Omit<Shift, "before" | "after">[] = [
  { id: "repo.loc", label: "Lines of code", noun: "lines of code", kind: "relative", share: false },
  { id: "repo.files", label: "Files", noun: "files", kind: "relative", share: false },
  { id: "repo.cross_module_refs", label: "References between modules", noun: "references between modules", kind: "relative", share: false },
];

/** The three change measures of the periods, in this order, a missing value kept as null. */
export function periodShifts(before: Dict, after: Dict): Shift[] {
  return PERIOD_MEASURES.map((measure) => ({ ...measure, before: num(before[measure.id]), after: num(after[measure.id]) }));
}

/** Size of the code at the two snapshots, for an export with too few snapshots to draw it over time. */
export function sizeShifts(before: Dict, after: Dict): Shift[] {
  return SIZE_MEASURES.map((measure) => ({ ...measure, before: num(rec(before.metrics)[measure.id]), after: num(rec(after.metrics)[measure.id]) }));
}

/** Whole percents: points are computed from these, so "26% to 47%" and "+21 points" never disagree by a rounding. */
const wholePercent = (share: number) => Math.round(share * 100);

/** One value of a shift as the page prints it: "47%", "118.9", "6", "716,475". Empty for null. */
export function valueText(shift: Shift, value: number | null): string {
  if (value === null) return "";
  if (shift.share) return `${wholePercent(value)}%`;
  if (Math.abs(value) >= 1000) return formatInt(value);
  if (shift.id === "changes_per_month") return value.toFixed(1);
  return Number.isInteger(value) ? String(value) : value.toFixed(1);
}

/** "+29%", "+21 points", "4 to 6", or "new". Empty when a side is missing. */
export function deltaText(shift: Shift): string {
  const { before, after } = shift;
  if (before === null || after === null) return "";
  if (shift.kind === "points") {
    const points = wholePercent(after) - wholePercent(before);
    return `${points > 0 ? "+" : ""}${points} ${Math.abs(points) === 1 ? "point" : "points"}`;
  }
  if (shift.kind === "absolute") return `${valueText(shift, before)} to ${valueText(shift, after)}`;
  return changeText(before, after);
}

/** Whether a shift is about level: under 5% relative, under 2 points for a share. False when a side is missing. */
export function isLevel(shift: Shift): boolean {
  const { before, after } = shift;
  if (before === null || after === null) return false;
  if (shift.kind === "points") return Math.abs(after - before) < LEVEL_POINTS;
  if (before === 0) return after === 0;
  return Math.abs((after - before) / before) < LEVEL;
}

/** How large a movement is, to put the largest first: the relative change for every kind, infinite from zero. */
function magnitude(shift: Shift): number {
  const { before, after } = shift;
  if (before === null || after === null) return -1;
  if (before === 0) return after === 0 ? 0 : Number.POSITIVE_INFINITY;
  return Math.abs((after - before) / before);
}

const moved = (shifts: readonly Shift[]) => shifts.filter((shift) => shift.before !== null && shift.after !== null && !isLevel(shift)).sort((a, b) => magnitude(b) - magnitude(a));

/** "the median files per change went from 4 to 6", "changes per month rose by 29% (118.9 to 153.0)". */
function movementOf(shift: Shift): string {
  const before = shift.before ?? 0;
  const after = shift.after ?? 0;
  const values = `${valueText(shift, before)} to ${valueText(shift, after)}`;
  if (shift.kind === "absolute") return `${shift.noun} went from ${values}`;
  const verb = after > before ? "rose" : "fell";
  if (shift.kind === "points") {
    const points = Math.abs(wholePercent(after) - wholePercent(before));
    return `${shift.noun} ${verb} by ${points} ${points === 1 ? "point" : "points"} (${values})`;
  }
  if (before === 0) return `${shift.noun} rose from zero to ${valueText(shift, after)}`;
  return `${shift.noun} ${verb} by ${Math.round(Math.abs((after - before) / before) * 100)}% (${values})`;
}

function series(parts: readonly string[]): string {
  if (parts.length <= 1) return parts[0] ?? "";
  return `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}`;
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const percentOf = (share: number) => `${(share * 100).toFixed(share * 100 >= 10 ? 0 : 1)}%`;

/**
 * The two sentences over the page. `sentence` names the movements across the cutoff, largest first,
 * and the measures that stayed about level, or says why the periods are not compared. `marker`
 * states the visible AI marker facts and that they are a lower bound. Both only describe: a movement
 * since a date is not its cause, so no wording here may say what caused it.
 */
export function headline(input: { month: string; shifts: readonly Shift[]; comparable: { ok: boolean; reason: string }; marked: Dict }): { sentence: string; marker: string } {
  const { month, shifts, marked } = input;
  let sentence: string;
  if (!input.comparable.ok) {
    sentence = `The periods before and after ${month} are not compared: ${input.comparable.reason}.`;
  } else {
    const known = shifts.filter((shift) => shift.before !== null && shift.after !== null);
    const top = moved(known);
    const level = known.filter(isLevel);
    if (known.length === 0) sentence = `The report states no measure of the periods before and after ${month}.`;
    else if (top.length === 0) sentence = `Since ${month}, ${series(level.map((shift) => shift.noun))} stayed about level.`;
    else {
      const rest = level.length > 0 ? `; ${series(level.map((shift) => shift.noun))} stayed about level` : "";
      sentence = `Since ${month}, ${series(top.map(movementOf))}${rest}.`;
    }
  }
  return { sentence, marker: markerSentence(marked) };
}

function markerSentence(marked: Dict): string {
  const n = num(marked.n);
  const lower = "That is a lower bound: many changes made with an AI tool carry no marker.";
  if (n === null) return "The report does not state how many changes carry a visible AI marker.";
  if (n === 0) return `No change after the cutoff carries a visible AI marker. ${lower}`;
  const share = num(marked.share);
  const first = formatDate(str(marked.first_change));
  const of = share !== null ? `, ${percentOf(share)} of the changes after the cutoff` : "";
  const since = first ? `, the first on ${first}` : "";
  return `${capital(counted(n, "change"))} carr${n === 1 ? "ies" : "y"} a visible AI marker${of}${since}. ${lower}`;
}

/** The group the marked changes are set against: the unmarked ones of the same span of time when the report has them, which leaves out the months before the first marker. */
export function comparator(cohorts: Dict): { id: "unmarked_same_period" | "unmarked"; group: Dict } | null {
  const same = rec(cohorts.unmarked_same_period);
  if (num(same.n) !== null) return { id: "unmarked_same_period", group: same };
  const unmarked = rec(cohorts.unmarked);
  if (num(unmarked.n) !== null) return { id: "unmarked", group: unmarked };
  return null;
}

export interface CohortMeasure {
  key: string;
  label: string;
  hint: string;
  share: boolean;
}

/** Measures of a group of changes after the cutoff. Every one is a share of the group, except the median. */
export const COHORT_MEASURES: readonly CohortMeasure[] = [
  { key: "median_files_per_change", label: "Median files per change", hint: "half of the changes touch this many files or fewer", share: false },
  { key: "share_multi_module", label: "Changes that touch several modules", hint: "share of the group", share: true },
  { key: "share_hotspot", label: "Changes that touch a hotspot file", hint: "hotspots of the later snapshot", share: true },
  { key: "rework_share", label: "Changes reworked within 14 days", hint: "a later change touched a file within 14 days", share: true },
];

/** A group as groupBars takes it: `label` names it next to its bar. */
export interface BarGroup {
  id: string;
  label: string;
  group: Dict;
}

/** One bar. `fraction` is its length in 0..1 of the row's scale; null with `value`: not measured, drawn without a bar. */
export interface GroupBar {
  id: string;
  label: string;
  value: number | null;
  fraction: number | null;
  /** "47%", "12.5%" for rework, "9", or "not measured". */
  text: string;
  /** "124 changes", "112 eligible changes", "group size not stated". */
  size: string;
  /** The base of the value is under SMALL_GROUP, or not stated. */
  small: boolean;
}

export interface GroupBarRow {
  key: string;
  label: string;
  hint: string;
  share: boolean;
  /** The value at full length: 1 for shares, the largest value of the row for the median. */
  max: number;
  bars: GroupBar[];
}

/**
 * Paired bars of the group measures, one row per measure and one bar per group in the order given.
 * Shares sit on a fixed 0..1 scale so a small difference does not look large; the median is scaled to
 * its largest group. The rework share is of the changes with 14 days of follow-up (`rework_eligible`),
 * not of the whole group, so its size and small flag use that base.
 */
export function groupBars(measures: readonly CohortMeasure[], groups: readonly BarGroup[]): GroupBarRow[] {
  return measures.map((measure) => {
    const rework = measure.key === "rework_share";
    const values = groups.map((entry) => num(entry.group[measure.key]));
    const largest = Math.max(0, ...values.filter((value): value is number => value !== null));
    const max = measure.share ? 1 : largest;
    const bars = groups.map((entry, index): GroupBar => {
      const value = values[index] ?? null;
      const base = num(rework ? entry.group.rework_eligible : entry.group.n);
      let text = "not measured";
      if (value !== null) text = rework ? `${(value * 100).toFixed(1)}%` : measure.share ? percentOf(value) : Number.isInteger(value) ? String(value) : value.toFixed(1);
      const size = base === null ? (rework ? "eligible count not stated" : "group size not stated") : rework ? counted(base, "eligible change") : counted(base, "change");
      const fraction = value === null ? null : max > 0 ? Math.min(1, Math.max(0, value / max)) : 0;
      return { id: entry.id, label: entry.label, value, fraction, text, size, small: base === null || base < SMALL_GROUP };
    });
    return { key: measure.key, label: measure.label, hint: measure.hint, share: measure.share, max, bars };
  });
}

/** The shifts for data-checky-data, largest movement first: "Changes that touch several modules 26% to 47%, +21 points; ...". */
export function shiftSummary(shifts: readonly Shift[]): string {
  const known = shifts.filter((shift) => shift.before !== null && shift.after !== null);
  const ordered = [...known].sort((a, b) => magnitude(b) - magnitude(a));
  return joinClauses(
    ordered.map((shift) => {
      const values = `${valueText(shift, shift.before)} to ${valueText(shift, shift.after)}`;
      if (shift.kind === "absolute") return `${shift.label} ${values}${isLevel(shift) ? ", about level" : ""}`;
      return `${shift.label} ${values}, ${isLevel(shift) ? "about level" : deltaText(shift)}`;
    }),
  );
}

/** The group bars for data-checky-data: "Median files per change: marked 9, unmarked 6; ...". */
export function groupSummary(rows: readonly GroupBarRow[]): string {
  return joinClauses(rows.filter((row) => row.bars.some((bar) => bar.value !== null)).map((row) => `${row.label}: ${row.bars.map((bar) => `${bar.label} ${bar.text}`).join(", ")}`));
}

/**
 * Where the cutoff and the first marked change sit on a strip from the window start to its end, as
 * fractions 0..1 (null when a date is missing or the window is empty), and the length of each period
 * in months. A first marked change outside the window is clamped to its edge.
 */
export function periodRibbon(input: { windowFrom: string; cutoff: string; windowTo: string; firstMarked?: string }): {
  cutoff: number | null;
  firstMarked: number | null;
  beforeMonths: number | null;
  afterMonths: number | null;
} {
  const start = Date.parse(input.windowFrom);
  const end = Date.parse(input.windowTo);
  const span = end - start;
  const at = (date: string | undefined) => {
    const time = date ? Date.parse(date) : Number.NaN;
    if (Number.isNaN(time) || !(span > 0)) return null;
    return Math.min(1, Math.max(0, (time - start) / span));
  };
  return {
    cutoff: at(input.cutoff),
    firstMarked: at(input.firstMarked),
    beforeMonths: periodMonths(input.windowFrom, input.cutoff),
    afterMonths: periodMonths(input.cutoff, input.windowTo),
  };
}

/** A measure the risk sentence compares, with how it is printed: rework with one decimal, as the bars and the table print it. */
const RISK_MEASURES = [
  { key: "share_hotspot", base: "n", verb: "touched a hotspot file", digits: 0, missing: "Whether they touched a hotspot file was not measured." },
  { key: "rework_share", base: "rework_eligible", verb: "were reworked within 14 days", digits: 1, missing: "Rework within 14 days was not measured." },
] as const;

/**
 * What the marker groups say about risk, as one sentence: whether changes with a visible AI marker touched
 * a hotspot file and were reworked within 14 days more or less often than the group they are set against.
 * Within 2 points counts as about as often. A group or a rework base under SMALL_GROUP gives no comparison
 * of that measure, and the sentence says so instead. null when the report has no group to compare with.
 * Like reworkHeadline of the review groups, it only describes: the groups differ in more than the marker.
 * `footnote` is the part of `detail` a reader must see next to the sentence (what was left out, and why the
 * difference is no cause); the group sizes in the rest of `detail` are on the legend of the bars already.
 */
export function riskHeadline(marked: Dict, against: { id: "unmarked_same_period" | "unmarked"; group: Dict } | null): { sentence: string; detail: string; footnote: string } | null {
  if (!against) return null;
  const other = against.group;
  const others = against.id === "unmarked_same_period" ? "changes without one in the same period" : "changes without one";
  const nMarked = num(marked.n);
  const nOther = num(other.n);
  if (nMarked === null || nOther === null || nMarked < SMALL_GROUP || nOther < SMALL_GROUP) {
    const detail = `${nMarked !== null ? capital(counted(nMarked, "change")) : "An unstated number of changes"} with a marker and ${nOther !== null ? counted(nOther, "change") : "an unstated number"} without one; each group needs at least ${formatInt(SMALL_GROUP)}.`;
    return { sentence: "Too few changes with a visible AI marker to compare how often they touched a hotspot file or were reworked.", detail, footnote: detail };
  }

  const clauses: { text: string; higher: boolean | null }[] = [];
  const left: string[] = [];
  for (const measure of RISK_MEASURES) {
    const a = num(marked[measure.key]);
    const b = num(other[measure.key]);
    const baseA = num(marked[measure.base]);
    const baseB = num(other[measure.base]);
    if (a === null || b === null) {
      left.push(measure.missing);
      continue;
    }
    if (baseA === null || baseB === null || baseA < SMALL_GROUP || baseB < SMALL_GROUP) {
      left.push(`Too few changes with 14 days of follow-up to compare rework (${baseA !== null ? formatInt(baseA) : "?"} and ${baseB !== null ? formatInt(baseB) : "?"}).`);
      continue;
    }
    const show = (share: number) => (measure.digits === 0 ? `${wholePercent(share)}%` : `${(share * 100).toFixed(1)}%`);
    const values = `(${show(a)} against ${show(b)})`;
    if (Math.abs(a - b) < LEVEL_POINTS) clauses.push({ text: `${measure.verb} about as often ${values}`, higher: null });
    else clauses.push({ text: `${measure.verb} ${a > b ? "more" : "less"} often ${values}`, higher: a > b });
  }

  let sentence: string;
  if (clauses.length === 0) sentence = "The report gives no hotspot or rework comparison of the changes with and without a visible AI marker.";
  else {
    // A level clause goes first: "about as often" cannot be followed by "than", and the sentence ends on one comparison word.
    clauses.sort((x, y) => Number(x.higher !== null) - Number(y.higher !== null));
    const [first, second] = clauses;
    // "but" only where the two measures point different ways, so the sentence does not hide a split.
    const join = second && first && first.higher !== null && second.higher !== null && first.higher !== second.higher ? " but " : " and ";
    sentence = `Changes with a visible AI marker ${clauses.map((clause) => clause.text).join(join)} ${clauses.at(-1)?.higher === null ? "as" : "than"} ${others}.`;
  }

  const reworkA = num(marked.rework_eligible);
  const reworkB = num(other.rework_eligible);
  const bases = `${formatInt(nMarked)} changes with a marker and ${formatInt(nOther)} without${reworkA !== null && reworkB !== null ? `; rework of the ${formatInt(reworkA)} and ${formatInt(reworkB)} with 14 days of follow-up` : ""}.`;
  const caveat = "An observed difference, not its cause: the groups differ in more than the marker, and the marker is a lower bound.";
  return {
    sentence,
    detail: [`Touching a hotspot file and being reworked soon are the two risk signals the report measures, here over ${bases}`, ...left, caveat].join(" "),
    footnote: [...left, caveat].join(" "),
  };
}

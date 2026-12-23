import { num, rec, recList, str, strList, type Dict } from "./payload";

// The data of the charts on the page "Insights" that the page cannot count from the export: the insights.facts
// note of a comparison (docs/adr/0326). The payload contract is in internal/kind/news.go. This file reads
// the payload and builds the sentences of the charts; it loads nothing, so a test can run it.

/** The kinds of warning signs, as the thinker writes them, with the words the page uses. */
export const SIGN_WORDS: Record<string, string> = {
  large: "large change",
  unapproved: "merged without an approval",
  hotspot: "changed a hotspot file",
  "ai-marker": "AI marker",
};

export interface WidestRow {
  /** "pr:14808" or "commit:<sha12>". */
  ref: string;
  title: string;
  url: string;
  files: number;
  /** The modules the merge changed. */
  changed: string[];
  /** The other modules with a file that imports a file the merge changed. */
  uses: string[];
  reach: number;
  signs: string[];
}

export interface ModuleGroup {
  /** "server", "client", or "" when the repository has no groups. */
  name: string;
  modules: string[];
}

export interface Widest {
  groups: ModuleGroup[];
  /** The kinds of warning signs that are measured for this comparison. */
  signKinds: string[];
  rows: WidestRow[];
  rest: { merges: number; reaching: number; reachMin: number | null; reachMax: number | null; noModule: number };
}

export interface AreaCell {
  /** "2026-11". */
  month: string;
  merges: number;
  /** The share of the person with the most merges of the month, 0..1. null: too few merges for a share. */
  share: number | null;
  /** That person is the top author of the area in the recent months. */
  same: boolean;
}

export interface AreaRow {
  area: string;
  merges: number;
  /** From the CODEOWNERS file of the newest snapshot. null: no such file, or no owner for the area. */
  owner: "one person" | "team" | null;
  cells: AreaCell[];
}

export interface Areas {
  months: string[];
  /** The first of the recent months: "2026-08". */
  recentFrom: string;
  minMonthMerges: number;
  busyMerges: number;
  rows: AreaRow[];
  /** Of the areas with enough recent merges, how many have one and the same top author. */
  sameTop: { areas: number; of: number } | null;
  /** The rows whose only owner in CODEOWNERS is the top author of the area. null without a CODEOWNERS file. */
  ownerIsTop: { areas: number; of: number } | null;
}

/** One merged change in the list of a module. */
export interface ModuleChange {
  /** "pr:14808" or "commit:<sha12>". */
  ref: string;
  title: string;
  /** The address of the pull request, or empty for a change without one. */
  url: string;
  /** "2026-11-27": the UTC day it was merged. */
  day: string;
  /** The modules the change names. */
  modules: string[];
}

export interface ByModule {
  /** How many of its newest changes the note keeps for a module. */
  perModule: number;
  /** Newest first, each change once. */
  rows: ModuleChange[];
}

export interface Insights {
  compare: string;
  /** The modules of the newest snapshot in their groups. Empty without the dependency graph. */
  groups: ModuleGroup[];
  widest: Widest | null;
  /** null: the note was written before the field existed. */
  byModule: ByModule | null;
  areas: Areas | null;
}

/** The modules of the field "widest" in their groups, in the order of the note. */
function groupsOf(value: unknown): ModuleGroup[] {
  const groups: ModuleGroup[] = [];
  for (const item of recList(rec(value).modules)) {
    const name = str(item.name);
    if (!name) continue;
    const group = str(item.group);
    const last = groups.at(-1);
    if (last && last.name === group) last.modules.push(name);
    else groups.push({ name: group, modules: [name] });
  }
  return groups;
}

function widest(value: unknown): Widest | null {
  const entry = rec(value);
  const groups = groupsOf(value);
  const rows = recList(entry.rows).flatMap((row): WidestRow[] => {
    const ref = str(row.ref);
    const reach = num(row.reach);
    if (!ref || reach === null) return [];
    return [{ ref, title: str(row.title), url: str(row.url), files: num(row.files) ?? 0, changed: strList(row.changed), uses: strList(row.uses), reach, signs: strList(row.signs) }];
  });
  if (groups.length === 0 || rows.length === 0) return null;
  const rest = rec(entry.rest);
  return {
    groups,
    signKinds: strList(entry.sign_kinds),
    rows,
    rest: { merges: num(rest.merges) ?? 0, reaching: num(rest.reaching) ?? 0, reachMin: num(rest.reach_min), reachMax: num(rest.reach_max), noModule: num(rest.no_module) ?? 0 },
  };
}

function ratio(value: unknown): { areas: number; of: number } | null {
  const entry = rec(value);
  const areas = num(entry.areas);
  const of = num(entry.of);
  return areas === null || of === null || of <= 0 ? null : { areas, of };
}

function areas(value: unknown): Areas | null {
  const entry = rec(value);
  const months = strList(entry.months);
  const rows = recList(entry.rows).flatMap((row): AreaRow[] => {
    const area = str(row.area);
    const cells = recList(row.cells);
    // A row that does not hold one cell per month cannot be drawn under the month axis.
    if (!area || cells.length !== months.length) return [];
    const owner = str(row.owner);
    return [
      {
        area,
        merges: num(row.merges) ?? 0,
        owner: owner === "one person" || owner === "team" ? owner : null,
        cells: cells.map((cell, index) => ({ month: months[index]!, merges: num(cell.merges) ?? 0, share: num(cell.share), same: cell.same === true })),
      },
    ];
  });
  if (months.length === 0 || rows.length === 0) return null;
  return {
    months,
    recentFrom: str(entry.recent_from) || months[Math.max(0, months.length - 4)]!,
    minMonthMerges: num(entry.min_month_merges) ?? 3,
    busyMerges: num(entry.busy_merges) ?? 20,
    rows,
    sameTop: ratio(entry.same_top),
    ownerIsTop: ratio(entry.owner_is_top),
  };
}

function byModule(value: unknown): ByModule | null {
  const entry = rec(value);
  const perModule = num(entry.per_module);
  if (perModule === null || perModule <= 0) return null;
  const rows = recList(entry.rows).flatMap((row): ModuleChange[] => {
    const ref = str(row.ref);
    return ref ? [{ ref, title: str(row.title), url: str(row.url), day: str(row.day), modules: strList(row.modules) }] : [];
  });
  return { perModule, rows };
}

/** The payload of an insights.facts note. A missing or empty part is null: its chart is then not drawn. */
export function parseInsights(payload: Dict): Insights {
  return { compare: str(payload.compare), groups: groupsOf(payload.widest), widest: widest(payload.widest), byModule: byModule(payload.by_module), areas: areas(payload.areas) };
}

/** The newest merged changes of the window that name a module, newest first: at most `perModule` of them. */
export function changesOf(by: ByModule, module: string): ModuleChange[] {
  return by.rows.filter((row) => row.modules.includes(module)).slice(0, by.perModule);
}

/**
 * The area of a module in the chart of the areas: a module whose name starts with the name of its group and a
 * hyphen is the area without that start, so "client-exam" of the group "client" is the area "exam". The rule
 * of internal/thinkers/news/insights_areas.go. A module the groups do not hold is its own area.
 */
export function areaOf(module: string, groups: readonly ModuleGroup[]): string {
  const group = groups.find((entry) => entry.modules.includes(module))?.name ?? "";
  return group && module.startsWith(`${group}-`) ? module.slice(group.length + 1) : module;
}

/**
 * How the chosen module stands in the rows of the widest merges: "exam is outlined: 2 of these 6 merges changed
 * it, 1 more changed a file it imports." A row counts once: a merge that changed the module does not import it.
 */
export function outlinedSentence(module: string, rows: readonly WidestRow[]): string {
  const changed = rows.filter((row) => row.changed.includes(module)).length;
  const uses = rows.filter((row) => row.uses.includes(module)).length;
  const start = `${module} is outlined: `;
  if (rows.length === 1) return `${start}the merge ${changed > 0 ? "changed it" : uses > 0 ? "changed a file it imports" : "does not reach it"}.`;
  const all = `these ${rows.length} merges`;
  if (changed === 0 && uses === 0) return `${start}none of ${all} reaches it.`;
  if (changed === 0) return `${start}${uses} of ${all} changed a file it imports.`;
  return `${start}${changed} of ${all} changed it${uses > 0 ? `, ${uses} more changed a file it imports` : ""}.`;
}

const many = (count: number, one: string, more = `${one}s`) => `${count.toLocaleString("en")} ${count === 1 ? one : more}`;

/** "#14808" for a pull request, "commit 1a2b3c4" for a change without one. */
export function changeName(ref: string): string {
  const [kind, id = ""] = ref.split(":");
  return kind === "pr" ? `#${id}` : `commit ${id.slice(0, 7)}`;
}

/** "10 more merges: 5 reach 1 to 4 modules, 5 change no module code." Empty when every merge has a row. */
export function restSentence(rest: Widest["rest"]): string {
  if (rest.merges <= 0) return "";
  const parts: string[] = [];
  if (rest.reaching > 0 && rest.reachMin !== null && rest.reachMax !== null) {
    const span = rest.reachMin === rest.reachMax ? many(rest.reachMax, "module") : `${rest.reachMin} to ${many(rest.reachMax, "module")}`;
    parts.push(`${rest.reaching.toLocaleString("en")} ${rest.reaching === 1 ? "reaches" : "reach"} ${span}`);
  }
  if (rest.noModule > 0) parts.push(`${rest.noModule.toLocaleString("en")} ${rest.noModule === 1 ? "changes" : "change"} no module code`);
  return `${many(rest.merges, "more merge")}${parts.length > 0 ? `: ${parts.join(", ")}` : ""}.`;
}

/** One row in words, for a screen reader: what it changed, what imports it, and its warning signs. */
export function rowSentence(row: WidestRow): string {
  const parts = [`${changeName(row.ref)} reaches ${many(row.reach, "module")}`, `it changed ${many(row.changed.length, "module")}`];
  if (row.uses.length > 0) parts.push(`${many(row.uses.length, "more module")} ${row.uses.length === 1 ? "imports" : "import"} a file it changed`);
  const signs = row.signs.map((sign) => SIGN_WORDS[sign] ?? sign);
  parts.push(signs.length > 0 ? `${many(signs.length, "warning sign")}: ${signs.join(", ")}` : "no warning sign");
  return `${parts.join("; ")}.`;
}

// The names of the months as internal/isotime writes them. No locale is read.
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"] as const;

/** "Aug" for "2026-08", and "Aug 2026" with the year. */
export function monthName(month: string, year = false): string {
  const name = MONTHS[Number(month.slice(5, 7)) - 1] ?? month;
  return year ? `${name} ${month.slice(0, 4)}` : name;
}

/** The steps of the heat, by the share of the top author: the lowest share of each step, and its words. */
export const SHARE_STEPS = [
  { from: 0, words: "under 40%" },
  { from: 0.4, words: "40 to 59%" },
  { from: 0.6, words: "60 to 79%" },
  { from: 0.8, words: "80% or more" },
] as const;

/** The step of a share, 0 to 3. */
export function shareStep(share: number): number {
  return SHARE_STEPS.findLastIndex((step) => share >= step.from);
}

const percent = (share: number) => `${Math.round(share * 100)}%`;

/** One cell in words: "Nov 2026: 104 merges, 76% by the top author, the same person as since Aug 2026". */
export function cellWords(cell: AreaCell, areas: Pick<Areas, "recentFrom" | "minMonthMerges">): string {
  const when = monthName(cell.month, true);
  if (cell.share === null) return cell.merges === 0 ? `${when}: no merge` : `${when}: ${many(cell.merges, "merge")}, too few for a share`;
  return `${when}: ${many(cell.merges, "merge")}, ${percent(cell.share)} by the top author${cell.same ? `, the same person as since ${monthName(areas.recentFrom, true)}` : ""}`;
}

/** From this share on one person carries an area; from the lower one mostly one person does. The steps of the cells. */
export const CARRIED_BY_ONE = 0.6;
export const CARRIED_MOSTLY = 0.4;

export interface Carried {
  /** The share of the top author of the recent months among the merges of the area in those months. */
  share: number;
  label: "one person" | "mostly one person" | "several people";
}

/**
 * Who carries an area in the recent months, read from the merges alone: the merges of the recent top author
 * (the months with the dot) over all merges of those months. A month where another person was on top counts
 * with nothing for the top author, so the share is a lower bound. null: no recent month states a share.
 */
export function carried(row: AreaRow, areas: Pick<Areas, "recentFrom">): Carried | null {
  const stated = row.cells.filter((cell) => cell.month >= areas.recentFrom && cell.share !== null);
  const all = stated.reduce((sum, cell) => sum + cell.merges, 0);
  if (all === 0) return null;
  const share = stated.reduce((sum, cell) => sum + (cell.same ? (cell.share ?? 0) * cell.merges : 0), 0) / all;
  return { share, label: share >= CARRIED_BY_ONE ? "one person" : share >= CARRIED_MOSTLY ? "mostly one person" : "several people" };
}

/** One row in words, for a screen reader: the merges, the recent months and who carries the area. */
export function areaSentence(row: AreaRow, areas: Pick<Areas, "recentFrom" | "minMonthMerges">): string {
  const recent = row.cells.filter((cell) => cell.month >= areas.recentFrom);
  const stated = recent.filter((cell) => cell.share !== null);
  const parts = [`${row.area}: ${many(row.merges, "merge")} since ${monthName(row.cells[0]?.month ?? "", true)}`];
  if (stated.length > 0) {
    const same = stated.filter((cell) => cell.same).length;
    parts.push(`since ${monthName(areas.recentFrom, true)} the top author of a month made ${stated.map((cell) => percent(cell.share ?? 0)).join(", ")} of the merges`);
    parts.push(same === stated.length ? "every time the same person" : `${same} of ${stated.length} times the same person`);
  } else {
    parts.push(`too few merges since ${monthName(areas.recentFrom, true)} for a share`);
  }
  const by = carried(row, areas);
  if (by) parts.push(`${by.label} carries it, with ${percent(by.share)} of the merges`);
  return `${parts.join("; ")}.`;
}

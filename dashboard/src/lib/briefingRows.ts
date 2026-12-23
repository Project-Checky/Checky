import type { Candidate, Facts, Tile, TileRow } from "./today";

// The briefing as a list of topics under three questions (docs/adr/0325): what is wrong, what to keep an eye
// on, and what happened since the reader last looked. A topic is one candidate of the facts. The model's tile
// gives it its sentences when the model wrote one; every number and every chart comes from the facts.
// The sentences read here ("New usage: a uses b", "3 endpoints added, 1 removed and 2 moved") are written by
// the thinker news.facts (internal/thinkers/news). A sentence that does not match gives no chart, never a wrong one.

export type Section = "wrong" | "watch" | "happened";

export interface Topic {
  /** The id in the address of the topic page: the type, with "-better" for the good side of a type. */
  key: string;
  section: Section;
  candidate: Candidate;
  /** The tile of the model, when it wrote one for this candidate. */
  tile: Tile | null;
  statement: string;
  why: string;
  /** The model's rows that are not the statement. */
  rows: TileRow[];
  good: boolean;
}

export interface Topics {
  wrong: Topic[];
  watch: Topic[];
  happened: Topic[];
  /** Candidates within the usual range that got no row. */
  usual: Candidate[];
}

const count = (text: string): number => Number(text.replace(/,/g, ""));
const clean = (text: string): string => text.replace(/`/g, "").trim();

/** A sentence with a capital letter in front and a full stop at the end. */
export function sentence(text: string): string {
  const value = clean(text);
  if (!value) return "";
  const first = value.charAt(0).toUpperCase() + value.slice(1);
  return /[.!?]$/.test(first) ? first : `${first}.`;
}

/** The measured title of a candidate as a statement: without "Since 28 Oct 2026: " and without what follows a semicolon. */
function measuredStatement(candidate: Candidate): string {
  return sentence((clean(candidate.title).replace(/^Since [^:]+: /, "").split(";")[0] ?? "").trim());
}

export function topicKey(candidate: Candidate): string {
  return candidate.direction === "better" ? `${candidate.type}-better` : candidate.type;
}

/** Under which question a candidate stands. `tile` is the model's tile for it, when there is one. */
export function sectionOf(candidate: Candidate, tile: Tile | null): Section {
  if (candidate.direction === "worse" && (candidate.tier === 1 || candidate.type === "rule-break")) return "wrong";
  if (candidate.type === "bug-reports" && candidate.unusual) return "wrong";
  if (candidate.direction === "better" || candidate.type === "endpoints") return "happened";
  if (tile && tile.rows.length > 0 && tile.rows.every((row) => row.tag !== "watch")) return "happened";
  return "watch";
}

// The model was told that tier 1 means "a written target is broken", so it writes that for a structure change
// too. Without a new rule break the sentence is false: the row then says what the program measured.
const FALSE_RULE = /written (rule|target|structure target)[^.]*\bbroken/i;

const ROOM: Record<Section, number> = { wrong: 3, watch: 3, happened: 4 };

/**
 * The topics of one role. `candidates` are the candidates the role sees, `tiles` what the model chose, `all` the candidates of every role.
 * First the tiles, in the model's order. Then every unusual candidate without a tile, and the first good
 * news when no tile told one. The rest is the usual range. `standing` are the candidate types that answer a
 * standing question of the role: they get a row inside the usual range too (docs/adr/0333).
 */
export function topicsOf(candidates: readonly Candidate[], tiles: readonly Tile[], all: readonly Candidate[] = candidates, standing: ReadonlySet<string> = new Set()): Topics {
  const out: Topics = { wrong: [], watch: [], happened: [], usual: [] };
  const ruleBroken = candidates.some((candidate) => candidate.type === "rule-break" && candidate.direction === "worse");
  const used = new Set<Candidate>();
  let goodTold = false;

  for (const tile of tiles) {
    // The model can write a tile about a candidate the role does not list: then the facts of all roles have it.
    const mine = candidates.filter((candidate) => candidate.type === tile.type);
    const options = mine.length > 0 ? mine : all.filter((candidate) => candidate.type === tile.type);
    if (options.length === 0) continue;
    // A type can have a good and a bad candidate. The tags of the rows say which one the tile is about.
    const better = tile.rows.filter((row) => row.tag === "better").length > tile.rows.filter((row) => row.tag === "watch").length;
    const candidate = options.find((option) => (option.direction === "better") === better && !used.has(option)) ?? options.find((option) => !used.has(option));
    if (!candidate) continue;
    used.add(candidate);
    goodTold ||= candidate.direction === "better";

    const worseStructure = candidate.type === "structure" && candidate.direction === "worse";
    let why = sentence(tile.why);
    if (worseStructure && FALSE_RULE.test(why) && !ruleBroken) why = "The structure of the modules got worse.";

    const first = tile.rows[0];
    const stated = new Set(first?.text.match(/\d[\d,]*/g) ?? []);
    // The model states the topic for the role (docs/adr/0333). A tile without a statement is one the program built
    // or one of an earlier note. There the first row often names one item of many: the measured title then states
    // the figure and all rows stay evidence.
    const written = sentence(tile.statement ?? "");
    const own = written && !(worseStructure && FALSE_RULE.test(written) && !ruleBroken) ? written : "";
    const useMeasured = !first || worseStructure || (candidate.value !== null && !stated.has(candidate.value.toLocaleString("en")));
    out[sectionOf(candidate, tile)].push({
      key: topicKey(candidate),
      section: sectionOf(candidate, tile),
      candidate,
      tile,
      statement: own || (useMeasured ? measuredStatement(candidate) : sentence(first.text)),
      why,
      rows: own || useMeasured ? [...tile.rows] : tile.rows.slice(1),
      good: candidate.direction === "better",
    });
  }

  const inTile = new Set([...used].map((candidate) => candidate.type));
  for (const candidate of candidates) {
    if (used.has(candidate) || candidate.type === "decision") continue;
    const good = candidate.direction === "better";
    if ((good && goodTold) || (inTile.has(candidate.type) && !good)) continue;
    if (!candidate.unusual && !good && !standing.has(candidate.type)) {
      out.usual.push(candidate);
      continue;
    }
    const section = sectionOf(candidate, null);
    if (out[section].length >= ROOM[section]) continue;
    const statement = measuredStatement(candidate);
    const facts = candidate.facts.map(clean).filter((fact) => fact && !statement.includes(fact));
    goodTold ||= good;
    out[section].push({ key: topicKey(candidate), section, candidate, tile: null, statement, why: sentence(facts[0] ?? ""), rows: [], good });
  }
  return out;
}

/** A candidate as a topic in the program's words, for the page of a topic the model wrote no tile for. */
export function measuredTopic(candidate: Candidate): Topic {
  const statement = measuredStatement(candidate);
  const facts = candidate.facts.map(clean).filter((fact) => fact && !statement.includes(fact));
  return { key: topicKey(candidate), section: sectionOf(candidate, null), candidate, tile: null, statement, why: sentence(facts[0] ?? ""), rows: [], good: candidate.direction === "better" };
}

// ---------------------------------------------------------------------------
// Numbers the charts read from the measured sentences
// ---------------------------------------------------------------------------

export interface CycleCounts {
  now: [number, number];
  before: [number, number];
  /** The day of the earlier count, as the facts write it. */
  when: string;
}

/** "64 of 68 modules sit in a dependency cycle (65 of 67 on 28 Oct 2026)" from the standing facts. */
export function cycleCounts(known: readonly string[]): CycleCounts | null {
  for (const line of known) {
    const match = /(\d+) of (\d+) modules sit in a dependency cycle \((\d+) of (\d+) on ([^)]+)\)/.exec(line);
    if (match) return { now: [Number(match[1]), Number(match[2])], before: [Number(match[3]), Number(match[4])], when: match[5]! };
  }
  return null;
}

/** "New usage: a uses b" of the entries of a structure candidate, as pairs. */
export function newUsages(candidate: Candidate): [string, string][] {
  return candidate.entries.flatMap((entry) => {
    const match = /^New usage: (\S+) uses (\S+)/.exec(clean(entry.title));
    return match ? [[match[1]!, match[2]!] as [string, string]] : [];
  });
}

/** The size from which a change counts as large: "5 merged changes touched 345 file paths or more". */
export function largeLimit(candidate: Candidate | undefined): number | null {
  const match = candidate ? /touched ([\d,]+) file paths or more/.exec(candidate.title) : null;
  return match ? count(match[1]!) : null;
}

/** "12 changes touched <path>" of a hotspot candidate. */
export function hotFiles(candidate: Candidate): { path: string; changes: number }[] {
  return candidate.facts.flatMap((fact) => {
    const match = /^([\d,]+) changes? touched (.+)$/.exec(clean(fact));
    return match ? [{ path: match[2]!.trim(), changes: count(match[1]!) }] : [];
  });
}

/** "118 endpoints added, 12 removed and 13 moved". */
export function endpointCounts(candidate: Candidate): { added: number; removed: number; moved: number } | null {
  const match = /([\d,]+) endpoints? added, ([\d,]+) removed and ([\d,]+) moved/.exec(candidate.title);
  return match ? { added: count(match[1]!), removed: count(match[2]!), moved: count(match[3]!) } : null;
}

/** "18 findings are new since 28 Oct 2026, 14 are gone". */
export function findingCounts(candidate: Candidate): { fresh: number; gone: number } | null {
  const match = /([\d,]+) findings? (?:is|are) new [^,]+, ([\d,]+) (?:is|are) gone/.exec(candidate.title);
  return match ? { fresh: count(match[1]!), gone: count(match[2]!) } : null;
}

/** "200 on 28 Feb 2025, 0 now" of a rule-break candidate. */
export function ruleBreakCounts(candidate: Candidate): { before: number; now: number } | null {
  const match = /([\d,]+) on [^,]+, ([\d,]+) now/.exec(candidate.facts.join(" "));
  return match ? { before: count(match[1]!), now: count(match[2]!) } : null;
}

/** The title of a pull request without the area in front of the colon: "Development: Add x" gives "Add x". */
export function changeTitle(title: string): string {
  return clean(title).replace(/^[A-Za-z ]{3,30}:\s+/, "");
}

// ---------------------------------------------------------------------------
// Look first
// ---------------------------------------------------------------------------

export interface LookFirst {
  /** "pr:14808". */
  ref: string;
  number: string;
  title: string;
  url: string;
  why: string;
  files: number;
  /** The size from which a change counts as large. */
  limit: number | null;
  modules: number | null;
  modulesOf: number | null;
  hot: number | null;
  hotOf: number | null;
  unapproved: boolean;
  /** The merges of the period without an approval, and all merges. */
  unapprovedShare: [number, number] | null;
  aiMarker: boolean;
}

interface Signals {
  kinds: Set<string>;
  title: string;
  url: string;
  files: number;
  modules: number | null;
  hot: number | null;
  hotOf: number | null;
}

/**
 * The one pull request to look at first: the one that collects the most warning signs of the period, when it
 * is large and has no approval, or shows three signs. The signs are the candidates that name it: a large
 * change, a merge without an approval, a change to hotspot files, an AI marker. null on most days.
 */
export function lookFirst(facts: Facts): LookFirst | null {
  const found = new Map<string, Signals>();
  for (const candidate of facts.candidates) {
    for (const entry of candidate.entries) {
      if (!entry.ref.startsWith("pr:")) continue;
      const one = found.get(entry.ref) ?? { kinds: new Set<string>(), title: changeTitle(entry.title), url: entry.url, files: entry.files ?? 0, modules: null, hot: null, hotOf: null };
      found.set(entry.ref, one);
      one.files ||= entry.files ?? 0;
      one.url ||= entry.url;
      if (candidate.type === "large-change") {
        one.kinds.add("large");
        const modules = /in ([\d,]+) modules/.exec(entry.detail);
        if (modules) one.modules = count(modules[1]!);
        const hot = /touched ([\d,]+) of the ([\d,]+) ranked hotspot/.exec(entry.detail);
        if (hot) {
          one.hot = count(hot[1]!);
          one.hotOf = count(hot[2]!);
          one.kinds.add("hot");
        }
      } else if (candidate.type === "review") {
        one.kinds.add("unapproved");
      } else if (candidate.type === "hotspot-change") {
        one.kinds.add("hot");
      } else if (candidate.type === "ai-marker") {
        one.kinds.add("ai");
      }
    }
  }
  const best = [...found.entries()].sort((a, b) => b[1].kinds.size - a[1].kinds.size || b[1].files - a[1].files)[0];
  if (!best) return null;
  const [ref, one] = best;
  if (!(one.kinds.has("large") && one.kinds.has("unapproved")) && one.kinds.size < 3) return null;

  const review = facts.candidates.find((candidate) => candidate.type === "review");
  const parts = [`It changed ${one.files.toLocaleString("en")} file paths${one.modules ? ` in ${one.modules} modules` : ""}`];
  if (one.hot && one.hotOf) parts.push(`touched ${one.hot} of the ${one.hotOf} hotspot files`);
  if (one.kinds.has("unapproved")) parts.push("was merged without an approval");
  if (one.kinds.has("ai")) parts.push("names an AI tool");
  const why = `${parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}` : parts[0]}.`;
  return {
    ref,
    number: ref.replace("pr:", "#"),
    title: one.title,
    url: one.url,
    why,
    files: one.files,
    limit: largeLimit(facts.candidates.find((candidate) => candidate.type === "large-change")),
    modules: one.modules,
    modulesOf: cycleCounts(facts.known)?.now[1] ?? null,
    hot: one.hot,
    hotOf: one.hotOf,
    unapproved: one.kinds.has("unapproved"),
    unapprovedShare: review && review.value !== null && review.of !== null ? [review.value, review.of] : null,
    aiMarker: one.kinds.has("ai"),
  };
}

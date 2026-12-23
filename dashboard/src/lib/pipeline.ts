// The pipeline of the thinkers, worked out from the manifest alone: which thinker stands where, what feeds
// what, and how the last attempt of each thinker on each frame ended. Nothing here names a thinker, a level
// or a kind, so a new thinker shows up without a change (docs/adr/0294).

import type { CatalogThinker, Manifest, PipelineSource, Round, Run } from "./types";

/** How the last attempt ended, or what a run does right now. An unknown status of the export passes through. */
export type DotStatus = "done" | "partial" | "failed" | "waits" | "never" | "running" | "pending" | (string & {});

export interface FrameDot {
  /** Key of the frame, "repo" for the whole repository. */
  frame: string;
  label: string;
  status: DotStatus;
  /** The last attempt. null: the thinker never ran on this frame. */
  run: Run | null;
}

export interface ThinkerState {
  thinker: CatalogThinker;
  /** One dot per frame with full detail the thinker runs on. */
  dots: FrameDot[];
  /** The light frames in one figure: how many, and the worst status among them. null: it runs on none. */
  light: { frames: number; status: DotStatus } | null;
  /** The kinds it writes, with the notes of each on the board. */
  produces: { kind: string; notes: number }[];
  /** Runs of this thinker, every attempt, oldest first. */
  runs: Run[];
}

export interface PipelineEdge {
  id: string;
  from: string;
  to: string;
  /** The kinds that flow along the edge. Empty for the edge of a first input. */
  kinds: string[];
  /** True when the reader can do without every kind of this edge. */
  optional: boolean;
}

export const dotKey = (thinker: string, frame: string): string => `${thinker}|${frame}`;
export const sourceId = (name: string): string => `source:${name}`;

/** Worst first. A status that is not listed ranks between "waits" and "done": it is unknown, not bad. */
const RANK: readonly string[] = ["failed", "partial", "waits", "running", "pending", "never", "done"];
const rank = (status: DotStatus): number => (RANK.includes(status) ? RANK.indexOf(status) : RANK.indexOf("waits") + 0.5);
export const worst = (statuses: readonly DotStatus[]): DotStatus => [...statuses].sort((a, b) => rank(a) - rank(b))[0] ?? "never";

/** The status of a run as a dot. "skipped" and a run whose input is gone both wait for something. */
export function statusOf(run: Run | null): DotStatus {
  if (!run) return "never";
  if (run.status === "skipped" || (run.status === "done" && run.error !== null)) return "waits";
  return run.status || "unknown";
}

/** The last attempt per thinker and frame. The runs of the manifest are in the order they were made. */
export function lastAttempts(runs: readonly Run[]): Map<string, Run> {
  const last = new Map<string, Run>();
  for (const run of runs) last.set(dotKey(run.thinker, run.frame_key), run);
  return last;
}

/** What the state of the thinkers needs. A repo without a run has the catalogue and nothing else. */
export type StateSource = Pick<Manifest, "thinkers" | "runs" | "all_snapshots" | "all_pairs" | "board_kinds">;

export function thinkerStates(manifest: StateSource): ThinkerState[] {
  const last = lastAttempts(manifest.runs);
  const frames: Record<string, { frame: string; label: string; key?: boolean }[]> = {
    repo: [{ frame: "repo", label: "repo" }],
    snapshot: manifest.all_snapshots,
    pair: manifest.all_pairs,
  };
  return (manifest.thinkers ?? []).map((thinker) => {
    const dot = (frame: { frame: string; label: string }): FrameDot => {
      const run = last.get(dotKey(thinker.id, frame.frame)) ?? null;
      return { frame: frame.frame, label: frame.label, status: statusOf(run), run };
    };
    const mine = frames[thinker.frame] ?? [];
    const light = thinker.detail === "all" ? mine.filter((frame) => frame.key === false).map(dot) : [];
    return {
      thinker,
      dots: mine.filter((frame) => frame.key !== false).map(dot),
      light: light.length > 0 ? { frames: light.length, status: worst(light.map((item) => item.status)) } : null,
      produces: thinker.produces.map((kind) => ({ kind, notes: manifest.board_kinds[kind] ?? 0 })),
      runs: manifest.runs.filter((run) => run.thinker === thinker.id),
    };
  });
}

/** An edge from every writer of a kind to every reader of it, one per pair of thinkers, plus the first inputs. */
export function pipelineEdges(thinkers: readonly CatalogThinker[], sources: readonly PipelineSource[]): PipelineEdge[] {
  const writers = new Map<string, string[]>();
  for (const thinker of thinkers) for (const kind of thinker.produces) writers.set(kind, [...(writers.get(kind) ?? []), thinker.id]);
  const edges = new Map<string, PipelineEdge>();
  for (const reader of thinkers) {
    for (const need of reader.consumes) {
      for (const writer of writers.get(need.kind) ?? []) {
        if (writer === reader.id) continue;
        const id = `${writer}->${reader.id}`;
        const edge = edges.get(id) ?? { id, from: writer, to: reader.id, kinds: [], optional: true };
        edge.kinds.push(need.kind);
        edge.optional &&= need.optional;
        edges.set(id, edge);
      }
    }
  }
  const known = new Set(thinkers.map((thinker) => thinker.id));
  for (const source of sources) {
    for (const reader of source.thinkers) {
      if (known.has(reader)) edges.set(`${sourceId(source.name)}->${reader}`, { id: `${sourceId(source.name)}->${reader}`, from: sourceId(source.name), to: reader, kinds: [], optional: false });
    }
  }
  return [...edges.values()];
}

// ---- layout ---------------------------------------------------------------------------------------

export const NODE_WIDTH = 224;
export const SOURCE_WIDTH = 168;
const GUTTER = 64; // room between two columns, where the edges run
const ROW_GAP = 14;
const HEADER = 44; // the name of the level above its column
/** A level with more thinkers than this gets a second column, so the picture does not grow without end downward. */
const PER_COLUMN = 16;

export interface Placed {
  id: string;
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface PipelineLayout {
  nodes: Map<string, Placed>;
  /** One label per level, above its first column. */
  labels: { level: number; x: number; width: number }[];
  width: number;
  height: number;
}

/** Height of a thinker card: name, dots, and one line per kind it writes (at most three, then "+n more"). */
export const thinkerHeight = (produces: number): number => 70 + 16 * Math.min(Math.max(produces, 1), 4);
export const SOURCE_HEIGHT = 40;

/**
 * Columns from left to right: the first inputs, then one column per level in the order of the levels.
 * Inside a column the thinkers keep the run order of the catalogue. The same catalogue gives the same picture.
 */
/** Room on a card for the line that says why its thinker stopped or failed. */
export const PROBLEM_HEIGHT = 40;

export function layoutPipeline(thinkers: readonly CatalogThinker[], sources: readonly PipelineSource[], troubled: ReadonlySet<string> = new Set()): PipelineLayout {
  const nodes = new Map<string, Placed>();
  const labels: PipelineLayout["labels"] = [];
  let x = 0;
  let height = 0;
  const column = (items: { id: string; height: number }[], width: number) => {
    let y = HEADER;
    for (const item of items) {
      nodes.set(item.id, { id: item.id, x, y, width, height: item.height });
      y += item.height + ROW_GAP;
    }
    height = Math.max(height, y - ROW_GAP);
    x += width + GUTTER;
  };
  if (sources.length > 0) column(sources.map((source) => ({ id: sourceId(source.name), height: SOURCE_HEIGHT })), SOURCE_WIDTH);
  for (const level of [...new Set(thinkers.map((thinker) => thinker.level))].sort((a, b) => a - b)) {
    const mine = thinkers.filter((thinker) => thinker.level === level);
    const columns = Math.ceil(mine.length / PER_COLUMN);
    const each = Math.ceil(mine.length / columns);
    const start = x;
    for (let index = 0; index < columns; index += 1) {
      column(mine.slice(index * each, (index + 1) * each).map((thinker) => ({ id: thinker.id, height: thinkerHeight(thinker.produces.length) + (troubled.has(thinker.id) ? PROBLEM_HEIGHT : 0) })), NODE_WIDTH);
    }
    labels.push({ level, x: start, width: x - GUTTER - start });
  }
  return { nodes, labels, width: Math.max(0, x - GUTTER), height };
}

// ---- rounds and cost ------------------------------------------------------------------------------

export interface RoundSum {
  /** Id of the round, or "day:<date>" for the runs of a day from before rounds were recorded. */
  id: string;
  /** null for a group by day. */
  round: Round | null;
  label: string;
  started_at: string;
  finished_at: string;
  runs: Run[];
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  /** Runs that did not end with the status done, or carry an error remark. */
  trouble: number;
}

export const inTrouble = (run: Run): boolean => run.error !== null || run.status !== "done";

/** Seconds a run took. null when the export does not state its times. */
export function runSeconds(run: { started_at: string; finished_at: string }): number | null {
  const seconds = (Date.parse(run.finished_at) - Date.parse(run.started_at)) / 1000;
  return Number.isFinite(seconds) && seconds >= 0 ? seconds : null;
}

/** The runs grouped by round, newest first. Runs without a round are grouped by the day they started. */
export function roundSums(manifest: Pick<Manifest, "runs" | "rounds">): RoundSum[] {
  const rounds = new Map(manifest.rounds.map((round) => [round.id, round]));
  const groups = new Map<string, RoundSum>();
  for (const run of manifest.runs) {
    const round = run.round ? (rounds.get(run.round) ?? null) : null;
    const day = run.started_at.slice(0, 10);
    const id = round ? round.id : `day:${day}`;
    let group = groups.get(id);
    if (!group) {
      group = {
        id,
        round,
        label: round ? round.source : day ? "before rounds were recorded" : "time not recorded",
        started_at: round?.started_at ?? run.started_at,
        finished_at: round?.finished_at ?? run.finished_at,
        runs: [],
        input_tokens: 0,
        output_tokens: 0,
        cost_usd: 0,
        trouble: 0,
      };
      groups.set(id, group);
    }
    group.runs.push(run);
    group.input_tokens += run.input_tokens;
    group.output_tokens += run.output_tokens;
    group.cost_usd += run.cost_usd;
    if (inTrouble(run)) group.trouble += 1;
    if (!round) {
      if (run.started_at < group.started_at) group.started_at = run.started_at;
      if (run.finished_at > group.finished_at) group.finished_at = run.finished_at;
    }
  }
  return [...groups.values()].sort((a, b) => b.started_at.localeCompare(a.started_at));
}

const REPLAY_GAP_MS = 10 * 60 * 1000;

/** The runs a replay plays: those of the newest round or day that have both times, in the order they started. */
export function replayRuns(manifest: Pick<Manifest, "runs" | "rounds">): { label: string; runs: Run[] } | null {
  for (const group of roundSums(manifest)) {
    let runs = group.runs.filter((run) => runSeconds(run) !== null).sort((a, b) => a.started_at.localeCompare(b.started_at));
    if (runs.length === 0) continue;
    if (group.round) return { label: `${group.round.source} round`, runs };
    // No round was recorded: take the last stretch of the day in which no two runs lie far apart.
    const gap = runs.findLastIndex((run, index) => index > 0 && Date.parse(run.started_at) - Date.parse(runs[index - 1]!.finished_at) > REPLAY_GAP_MS);
    if (gap > 0) runs = runs.slice(gap);
    return { label: "last runs", runs };
  }
  return null;
}

// ---- why a thinker stopped -------------------------------------------------------------------------

export interface StopReason {
  /** What stopped it, in a few words for the card: "token budget of the thinker", "USD limit of anthropic". */
  limit: string;
  /** Where the limit is set, for a reader who wants to raise it. */
  setting: string | null;
}

/**
 * Which limit stopped a run, read from the first line of its error as the runner and the gateway write it
 * (internal/runner/outcome.go, internal/thinker/models.go, internal/llm/usage/log.go). null for an error that is no limit, such as a bug.
 */
export function stopReason(error: string | null | undefined): StopReason | null {
  if (!error) return null;
  const token = /token budget of ([\w.]+) reached/.exec(error);
  if (token) return { limit: "token budget of the thinker", setting: token[1] === "adr.retro" ? "CHECKY_ADR_BUDGET_TOKENS or limits.adr_budget_tokens" : `budget_tokens of ${token[1]}` };
  const timeout = /timed out after .*, the time limit of ([\w.]+)/.exec(error);
  if (timeout) return { limit: "time limit of the thinker", setting: `timeout_seconds of ${timeout[1]}, or CHECKY_THINKER_TIMEOUT_SECONDS` };
  const provider = /\b(anthropic|typesafe): /.exec(error)?.[1];
  if (provider && /limit per day/.test(error)) return { limit: `USD limit per day of ${provider}`, setting: `CHECKY_BUDGET_${provider.toUpperCase()}_PER_DAY_USD` };
  if (provider && /the limit is|cross the limit/.test(error)) return { limit: `USD limit of ${provider}`, setting: `CHECKY_BUDGET_${provider.toUpperCase()}_USD` };
  if (/models are switched off/.test(error)) return { limit: "models are switched off", setting: "CHECKY_LLM_MODE or --llm" };
  if (/adr_ask is off/.test(error)) return { limit: "this command asks no model", setting: null };
  return null;
}

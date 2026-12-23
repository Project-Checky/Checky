import type { ProviderBudget } from "./types";

/** A run that ended in the round under way, as the runner wrote it to the status file. */
export interface LiveEvent {
  thinker: string;
  frame: string;
  frame_key: string;
  status: string;
  seconds: number;
  cost_usd: number;
  notes: number;
  rejected: number;
  /** First line of the error. A non-admin gets null for a question thinker: its error can quote a question. */
  error: string | null;
  ended_at: string;
}

/** The last answer a model gave in the run under way. */
export interface LiveCall {
  kind: "decision_model" | "llm";
  model: string;
  seconds: number;
  tokens: number;
  /** A decision model: its answers in a few words, "sort = feature (0.92)". */
  answer: string | null;
}

/** How fast a run works and when it ends, from the share it reports and the time it runs. null: not known. */
export function pace(done: number | null | undefined, total: number | null | undefined, startedAt: string, now: number): { perSecond: number; secondsLeft: number } | null {
  const seconds = (now - Date.parse(startedAt)) / 1000;
  if (!done || !total || !(seconds > 5)) return null;
  const perSecond = done / seconds;
  return { perSecond, secondsLeft: Math.max(0, (total - done) / perSecond) };
}

/** The status file of a repo, as the runner writes it (internal/status/status.go and internal/runner/live.go). */
export interface LiveStatus {
  /** failed: the round broke. The reader sees why until the next round starts. */
  state: "running" | "idle" | "failed";
  /** The command that started the round: run, watch, once, ask, review, rebuild. */
  source: string;
  round_started_at: string;
  finished_at: string | null;
  updated_at: string;
  /** Which pass over the thinkers this is. A second pass runs what the first one fed. */
  round: number;
  step: number;
  steps: number;
  /** Runs executed in this round so far, how many of them did not end done, and what they cost. */
  ran: number;
  failed?: number;
  cost_usd: number;
  /** What happens while no thinker runs, for example the fetch of a rebuild or the export. */
  phase?: string | null;
  /** The last line the phase printed, for example how many pull requests are read. */
  detail?: string | null;
  /** Why the round broke, in one line. */
  error?: string | null;
  /** The runs that ended in this round, newest last, at most 30. */
  events?: LiveEvent[];
  /** Seconds between two rounds of the watcher. */
  interval?: number | null;
  current: {
    thinker: string;
    frame: string;
    frame_key: string;
    started_at: string;
    done: number | null;
    total: number | null;
    cost_usd: number;
    /** Model answers of this run so far, and the last one. */
    calls?: number;
    last_call?: LiveCall;
  } | null;
  last?: { thinker: string; frame: string; frame_key: string; status: string };
  budget?: Record<string, ProviderBudget>;
}

/** The last command the page started, as runNow.ts writes it. Only an admin gets it. */
export interface LiveCommand {
  command: string;
  started_at: string;
  ended_at: string | null;
  code: number | null;
  problem: string | null;
  tail: string;
}

/** What one event of the stream holds. */
export interface LiveMessage {
  status: LiveStatus | null;
  command: LiveCommand | null;
}

/** A running round that wrote nothing for this long is taken for dead: the process was killed. */
export const SILENT_AFTER_MS = 10 * 60 * 1000;

const STATES = new Set(["running", "idle", "failed"]);

/**
 * The source of the command that works on the board right now, as a status file says ("watch", "rebuild"), or
 * null: no status, a round that ended, or one that wrote nothing for SILENT_AFTER_MS and so was stopped.
 */
export function busyWith(status: LiveStatus | null, now: number): string | null {
  if (status?.state !== "running" || !(now - Date.parse(status.updated_at) < SILENT_AFTER_MS)) return null;
  return status.source || "a command";
}

export function parseLiveStatus(data: unknown): LiveStatus | null {
  if (typeof data !== "object" || data === null) return null;
  const status = data as Partial<LiveStatus>;
  return typeof status.updated_at === "string" && STATES.has(String(status.state)) ? (status as LiveStatus) : null;
}

export function parseLiveMessage(text: string): LiveMessage {
  try {
    const data = JSON.parse(text) as { status?: unknown; command?: unknown };
    const command = data.command as LiveCommand | null | undefined;
    return { status: parseLiveStatus(data.status), command: command && typeof command.command === "string" ? command : null };
  } catch {
    return { status: null, command: null };
  }
}

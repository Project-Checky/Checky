// Shapes of the JSON files that internal/export writes into results/.
// This file holds types only, so client components can import it too.

export type Level = 0 | 1 | 2 | 3 | 4;

export type NoteStatus = "proposed" | "active" | "stale" | "superseded" | "rejected";

export type TimeModel = "event" | "state" | "decision";

export type RelationType =
  | "derived_from"
  | "evidence"
  | "supersedes"
  | "patches"
  | "violates"
  | "relates_to"
  | "answers";

export type ThinkerType = "deterministic" | "decision_model" | "llm" | "feeder";

export interface Subject {
  type: string;
  ref: string;
}

export interface Locator {
  commit?: string | null;
  path?: string | null;
  start?: number | null;
  end?: number | null;
  url?: string | null;
}

export type Payload = Record<string, unknown>;

export interface Note {
  id: string;
  kind: string;
  schema_version: number;
  level: Level;
  summary: string;
  subject: Subject[];
  time_model: TimeModel;
  valid_from: string;
  valid_to: string | null;
  recorded_at: string;
  status: NoteStatus;
  confidence: number | null;
  payload: Payload;
  locator: Locator | null;
  frame: string;
  finding_key: string | null;
  thinker: string;
  has_attachment: boolean;
  /** False for a replaced note that the export keeps only because a current note still points to it. */
  current: boolean;
  /** True for a note of a light snapshot that is exported without its payload, so a trace can pass through it. */
  payload_omitted: boolean;
  /** Sources the exporter left out because there are too many: kind to count. */
  omitted_sources: Record<string, number> | null;
}

export interface Relation {
  from: string;
  to: string;
  type: RelationType;
  selector: string;
  confidence: number | null;
}

export interface RepoRef {
  name: string;
  display_name: string;
  github: string;
}

export interface IdleThinker {
  thinker: string;
  type: ThinkerType;
  frame: string;
  missing: { kind: string; writers: { thinker: string; ran: boolean }[] }[];
}

export interface Snapshot {
  label: string;
  commit: string;
  date: string;
  frame: string;
  /** False for a light snapshot (a quarter start, or a day of the last two weeks): metrics only. */
  key?: boolean;
  /** True for a snapshot counted back from the head commit ("prev", "d30", a day). It moves with the head. */
  relative?: boolean;
}

export interface Pair {
  label: string;
  from: string;
  to: string;
  frame: string;
  key?: boolean;
}

export interface Run {
  thinker: string;
  version: string;
  type: ThinkerType;
  /** Label of the frame, for example "head". */
  frame: string;
  /** Key of the frame, for example "snap:<sha12>". Empty when the export does not state it. */
  frame_key: string;
  status: string;
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  model: string | null;
  notes: number;
  rejected: number;
  /** First line of the error of a failed run. */
  error: string | null;
  /** What the write gate refused in this run, at most the first 20. */
  rejections: Rejection[];
  /** False for a run that a later run of the same thinker and frame replaced. */
  current: boolean;
  /** When the run started and ended, ISO. Empty when the export does not state it. */
  started_at: string;
  finished_at: string;
  /** Id of the round the run belongs to. null for a run from before rounds were recorded. */
  round: string | null;
}

/** One `checky run`, round of the watcher, question or review that ran at least one thinker. */
export interface Round {
  id: string;
  /** The command that started it: run, watch, once, ask, review. */
  source: string;
  started_at: string;
  finished_at: string;
}

/** One thinker of the catalogue, whether it ran or not, with what it reads and writes. The pipeline is drawn from these alone. */
export interface CatalogThinker {
  id: string;
  type: ThinkerType;
  /** Model thinkers only: what the model does there and why a rule cannot do it. */
  model_use: string | null;
  level: number;
  /** repo | snapshot | pair */
  frame: string;
  /** "all": runs on light snapshots and pairs too. */
  detail: string;
  version: string;
  /** The plugin it comes from, "" for built-in thinkers. */
  plugin: string;
  consumes: { kind: string; optional: boolean }[];
  produces: string[];
}

/** What a thinker without input kinds reads, or what a command writes: a first input of the pipeline. */
export interface PipelineSource {
  name: string;
  thinkers: string[];
}

/** Limits and spend of one model provider, as of the export. One log for every board of the machine. */
export interface ProviderBudget {
  budget_usd: number;
  limit_usd: number;
  per_day_usd: number | null;
  spent_usd: number;
  spent_today_usd: number;
}

/** A note or relation the write gate refused, from the run record. */
export interface Rejection {
  what: string;
  reason: string;
  kind: string;
  summary: string;
}

export interface UsageSlice {
  input_tokens?: number;
  output_tokens?: number;
  cost_usd?: number;
}

export interface Usage {
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  by_thinker: Record<string, UsageSlice>;
  by_model: Record<string, UsageSlice>;
}

/** The source at the last key snapshot, from its repo.snapshot note: the files of the configured languages, tests and generated code included. */
export interface HeadSource {
  label: string;
  commit: string;
  files: number;
  bytes: number;
  /** Bytes divided by four: an estimate, no tokenizer was run (docs/adr/0264). */
  tokens_estimate: number;
  languages: Record<string, { files: number; bytes: number }>;
}

/** A feature or plugin that does not run in this installation. */
export interface SwitchedOff {
  id: string;
  label: string;
  /** "switched off", or what it needs. */
  reason: string;
}

export interface Manifest {
  repo: string;
  display_name: string;
  github: string;
  default_ref: string;
  /** The most findings a detector writes per snapshot. A detector at this count may have found more. null: not stated. */
  detector_cap: number | null;
  /** The cap per snapshot frame and detector that the findings there were written under (docs/adr/0246). null: unknown. */
  detector_caps: Record<string, Record<string, number | null>> | null;
  /** Thinkers of the catalogue that never ran on this board, with the needed kinds that no note has. */
  idle: IdleThinker[];
  generated_at: string;
  /**
   * Verdicts on decisions that the rest of the analysis has not followed yet: how many decisions, and the
   * time of the oldest such verdict. The decisions page shows the verdict itself already.
   */
  reviews_waiting: { pending: number; since: string | null };
  /** Key snapshots and pairs: the ones with full detail, which views switch between. No relative snapshots. */
  snapshots: Snapshot[];
  pairs: Pair[];
  /** All snapshots and pairs, light and relative ones included (metrics and drift over time). */
  all_snapshots: Snapshot[];
  all_pairs: Pair[];
  /** Exported notes per kind. */
  kinds: Record<string, number>;
  /** Notes per kind on the whole board, including kinds that are not exported. */
  board_kinds: Record<string, number>;
  /** Current drift items before detail limits, by pair frame and item type or direction. */
  drift_totals: Record<string, Record<string, number>> | null;
  drift_directions: Record<string, Record<string, number>> | null;
  runs: Run[];
  /** The rounds that ran something, oldest first. Empty on an export from before rounds were recorded. */
  rounds: Round[];
  /** The levels of the catalogue with their names. Empty on an older export: the pipeline cannot be drawn then. */
  levels: { level: number; name: string }[];
  sources: PipelineSource[];
  budget: Record<string, ProviderBudget>;
  /** Boards of this repo that a rebuild or a switch back set aside, oldest first. */
  backups: { id: string; set_aside_at: string }[];
  /** The repository is a demo that steps through its history one commit a time (docs/adr/0315). */
  demo: boolean;
  /** Everything ever spent on the board, with replaced runs and failed attempts. */
  usage: Usage;
  /** What the runs cost whose output is shown. null when the export does not state it. */
  usage_analysis: { input_tokens: number; output_tokens: number; cost_usd: number; runs: number } | null;
  /** The yardstick for the tokens sent: the source at the last key snapshot. null in older exports or without its snapshot note. */
  head_source: HeadSource | null;
  /** Features that do not run. Empty when everything is on. */
  switched_off: SwitchedOff[];
  /** Plugins that are installed and do not work, with the reason. */
  broken_plugins: { name: string; reason: string }[];
  /** Every thinker of the catalogue in run order. null in older exports, which list only the thinkers that ran. */
  thinkers: CatalogThinker[] | null;
  resolution: Record<string, unknown>;
}

/** One note reached while walking the relations, with the edges that led to it. */
export interface TraceStep {
  id: string;
  /** null when a relation points to a note that is not in the export. */
  note: Note | null;
  /** Number of edges between the start note and this note. */
  depth: number;
  /** Edges from notes that are closer to the start note. */
  via: Relation[];
  /** Edges of this note that were not followed because of the per-note limit. */
  omitted: number;
}

export interface TraceLayer {
  /** Level of the notes in this layer; null collects notes missing from the export. */
  level: Level | null;
  steps: TraceStep[];
}

export interface TraceChain {
  root: Note | null;
  direction: "sources" | "dependents";
  /** Layers ordered from the highest level down to E0. The start note is not included. */
  layers: TraceLayer[];
  /** Number of notes in all layers. */
  size: number;
  /** True when the walk stopped at the total limit. */
  truncated: boolean;
  /** Neighbours of the start note that were not followed because of the per-note limit. */
  rootOmitted: number;
}

/** Notes of one level, counted per kind. */
export interface LevelCount {
  level: Level;
  total: number;
  kinds: { kind: string; count: number }[];
}

export interface NoteQuery {
  kind?: string;
  /** Equality filters. Key "subject" matches "type:ref"; every other key is a payload field (dots reach nested fields). */
  where?: Record<string, string | number | boolean | null>;
  /** Lower bound for valid_from, inclusive. */
  from?: string;
  /** Upper bound for valid_from, inclusive. A date without time includes the whole day. */
  to?: string;
  frame?: string;
}

import type { ThinkerState } from "./pipeline";
import type { Note } from "./types";

/** The label from the plugin. null for built-in metrics. */
export function metricLabel(note: Note): string | null {
  const details = note.payload.details;
  const label = typeof details === "object" && details !== null ? (details as Record<string, unknown>).label : null;
  return typeof label === "string" && label ? label : null;
}

/** Fields in the details of a plugin metric that describe it. They are not measured values. */
export const DECLARED_DETAILS: ReadonlySet<string> = new Set(["label", "rising", "ratio", "not_compared"]);

export interface PluginMetric {
  /** Id of the note. */
  id: string;
  label: string;
  value: number;
  unit: string;
  /** Label of the pair of snapshots it compares, "" for a value of one snapshot or the repository. */
  pair: string;
}

/** The plugin metrics that do not belong to a module, by label. frames maps the frames to read to the label of the pair, or "". */
export function repoMetrics(notes: readonly Note[], frames: ReadonlyMap<string, string>): PluginMetric[] {
  const out: PluginMetric[] = [];
  for (const note of notes) {
    const { scope, value, unit } = note.payload;
    const label = metricLabel(note);
    if (label === null || scope === "module" || typeof value !== "number" || !note.current || note.payload_omitted || !frames.has(note.frame)) continue;
    out.push({ id: note.id, label, value, unit: typeof unit === "string" ? unit : "", pair: frames.get(note.frame) ?? "" });
  }
  return out.sort((a, b) => a.label.localeCompare(b.label) || a.pair.localeCompare(b.pair) || a.id.localeCompare(b.id));
}

export interface PluginRow {
  name: string;
  /** Runs that failed or were not finished. */
  open: number;
  /** false if none of its thinkers ran yet. */
  ran: boolean;
  /** Its detectors with findings, most findings first. */
  detectors: { id: string; count: number }[];
  /** How many different metrics it reported. */
  metrics: number;
  /** Why it does not work, "" when it does. */
  problem: string;
}

/** One row per plugin, broken ones first. findings are from the newest snapshot. open holds the states that count as unfinished. */
export function pluginRows(
  states: readonly ThinkerState[],
  findings: readonly { detector: string }[],
  metricNotes: readonly Note[],
  open: ReadonlySet<string>,
  broken: readonly { name: string; reason: string }[] = [],
): PluginRow[] {
  const names = [...new Set(states.map((state) => state.thinker.plugin).filter(Boolean))].sort();
  const failed = broken.map(({ name, reason }) => ({ name, open: 0, ran: false, detectors: [], metrics: 0, problem: reason || "no reason given" }));
  const running = names.map((name) => {
    const own = states.filter((state) => state.thinker.plugin === name);
    const counts = new Map<string, number>();
    for (const { detector } of findings) if (detector.startsWith(`${name}.`)) counts.set(detector, (counts.get(detector) ?? 0) + 1);
    const metrics = new Set(metricNotes.filter((note) => note.current).map((note) => String(note.payload.metric)).filter((metric) => metric.startsWith(`${name}.`)));
    return {
      name,
      open: own.reduce((sum, state) => sum + state.dots.filter((dot) => open.has(dot.status)).length, 0),
      ran: own.some((state) => state.runs.length > 0),
      detectors: [...counts].map(([id, count]) => ({ id, count })).sort((a, b) => b.count - a.count || a.id.localeCompare(b.id)),
      metrics: metrics.size,
      problem: "",
    };
  });
  return [...failed, ...running];
}

/** At most three decimals, so a share stays readable. Very small numbers keep three digits, so they are not shown as 0. */
export function formatMetric(value: number): string {
  return value.toLocaleString("en-US", Math.abs(value) < 0.001 ? { maximumSignificantDigits: 3 } : { maximumFractionDigits: 3 });
}

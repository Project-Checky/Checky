import type { ThinkerState } from "./pipeline";
import type { Note } from "./types";

/** What a plugin says about its metric. null for a metric of Checky, which has no label of its own. */
export function metricLabel(note: Note): string | null {
  const details = note.payload.details;
  const label = typeof details === "object" && details !== null ? (details as Record<string, unknown>).label : null;
  return typeof label === "string" && label ? label : null;
}

/** The fields of the details that say how to read a metric of a plugin. They are no measured values. */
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

/** The metrics of plugins that belong to no module, by label. frames holds the frames to read, with the label of a pair or "". */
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
  /** Runs whose last attempt did not get through. */
  open: number;
  /** false while none of its thinkers has a run. */
  ran: boolean;
  /** Its detectors with findings, the one with the most first. */
  detectors: { id: string; count: number }[];
  /** How many different metrics it reported. */
  metrics: number;
}

/** One row per plugin that runs. findings are those of the newest snapshot. open tells the states of a run with work left. */
export function pluginRows(
  states: readonly ThinkerState[],
  findings: readonly { detector: string }[],
  metricNotes: readonly Note[],
  open: ReadonlySet<string>,
): PluginRow[] {
  const names = [...new Set(states.map((state) => state.thinker.plugin).filter(Boolean))].sort();
  return names.map((name) => {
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
    };
  });
}

/** At most three decimals, so a share stays readable. A smaller number keeps three digits, because 0 would be wrong. */
export function formatMetric(value: number): string {
  return value.toLocaleString("en-US", Math.abs(value) < 0.001 ? { maximumSignificantDigits: 3 } : { maximumFractionDigits: 3 });
}

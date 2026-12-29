import type { Manifest, Note } from "./types";

/** The names of the plugins that run, sorted. */
export function pluginsOf(manifest: Pick<Manifest, "thinkers"> | null): string[] {
  return [...new Set((manifest?.thinkers ?? []).map((thinker) => thinker.plugin).filter(Boolean))].sort();
}

/** What navFor reads: the kinds of the export, and "plugin" with the number of plugins. No kind has that name. */
export function navKinds(manifest: Pick<Manifest, "kinds" | "thinkers"> | null | undefined): Record<string, number> {
  return manifest ? { ...manifest.kinds, plugin: pluginsOf(manifest).length } : {};
}

export interface PluginMetric {
  /** Id of the note. */
  id: string;
  label: string;
  /** "" for a metric of the whole repository. */
  module: string;
  value: number;
  unit: string;
  /** Label of the pair of snapshots it compares, "" for a value of one snapshot or the repository. */
  pair: string;
}

/** Whether a detector or metric belongs to a plugin: its name starts with the name of the plugin and a dot. */
export const ownedBy = (plugin: string, name: string): boolean => name.startsWith(`${plugin}.`);

/** The metrics of a plugin, by label, the largest value first. frames holds the frames to read, with the label of a pair or "". */
export function pluginMetrics(notes: readonly Note[], plugin: string, frames: ReadonlyMap<string, string>): PluginMetric[] {
  const out: PluginMetric[] = [];
  for (const note of notes) {
    const { metric, scope, value, unit, details } = note.payload;
    if (!note.current || note.payload_omitted || !frames.has(note.frame)) continue;
    if (typeof metric !== "string" || typeof value !== "number" || !ownedBy(plugin, metric)) continue;
    const label = typeof details === "object" && details !== null ? (details as Record<string, unknown>).label : null;
    out.push({
      id: note.id,
      label: typeof label === "string" && label ? label : metric,
      module: scope === "module" ? (note.subject.find((subject) => subject.type === "module")?.ref ?? "") : "",
      value,
      unit: typeof unit === "string" ? unit : "",
      pair: frames.get(note.frame) ?? "",
    });
  }
  return out.sort((a, b) => a.label.localeCompare(b.label) || b.value - a.value || a.module.localeCompare(b.module));
}

/** At most three decimals, so a share stays readable. A smaller number keeps three digits, because 0 would be wrong. */
export function formatMetric(value: number): string {
  return value.toLocaleString("en-US", Math.abs(value) < 0.001 ? { maximumSignificantDigits: 3 } : { maximumFractionDigits: 3 });
}

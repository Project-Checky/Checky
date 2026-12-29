import { joinClauses, topList } from "./chartSummary";
import { detectorName, detectorNoun, type DetectorNames } from "./detectors";
import { formatDate } from "./format";

// "Findings over time" on the findings page: the ranked findings of every key snapshot, counted per detector.
// Everything here is counted from the export, so the chart carries no model mark.

/** The detectors drawn in a colour of their own; the rest share one segment. */
export const NAMED_SERIES = 3;
/** The id of the shared segment of the smaller detectors. */
export const OTHER = "other";

export interface OverTimeSnapshot {
  label: string;
  date: string;
  frame: string;
  /** False for a light snapshot: metrics only, no findings. */
  key?: boolean;
}

export interface OverTimeInput {
  /** Every snapshot of the manifest, in the order of the analysis. */
  snapshots: readonly OverTimeSnapshot[];
  /** The ranked findings of every snapshot: their frame and their detector. */
  findings: readonly { frame: string; detector: string; names?: DetectorNames | null }[];
  /** The cap the detector wrote its findings under at a frame; null when not known (lib/board.ts detectorCap). */
  capOf: (frame: string, detector: string) => number | null;
  /** True when the page can list the findings of this snapshot label. */
  canOpen: (label: string) => boolean;
  /** The frame of the snapshot the page shows. */
  current?: string | null;
}

export interface Series {
  /** A detector, or OTHER. */
  id: string;
  name: string;
  /** Position in the colour order; the shared segment comes last. */
  index: number;
  total: number;
}

export interface Segment {
  series: string;
  count: number;
  /** The count may be cut by the cap of its detector, so it is a lower bound. */
  capped: boolean;
}

export interface Bar {
  label: string;
  frame: string;
  /** The date of the snapshot, "2026-11-28": the name of the bar. */
  name: string;
  /** "19:18 UTC" when another bar has the same date, else "". */
  time: string;
  total: number;
  capped: boolean;
  /** Bottom first, in the order of the series. Empty series are left out. */
  segments: Segment[];
  linked: boolean;
  current: boolean;
}

export interface DetectorRow {
  detector: string;
  name: string;
  /** One count per bar, in bar order. */
  counts: number[];
  capped: boolean[];
}

export interface FindingsOverTime {
  bars: Bar[];
  series: Series[];
  rows: DetectorRow[];
  /** The detectors with a lower bound at some snapshot, as plural nouns, with their caps. */
  cappedNote: string;
  /** The aria label of the chart: every bar and its total. */
  label: string;
  /** What Checky reads of the chart (docs/adr/0301). */
  data: string;
}

/** A count may be cut by the cap of its detector: at the cap, or the cap is not known (docs/adr/0246). */
export const atCap = (count: number, cap: number | null): boolean => count > 0 && (cap === null || count >= cap);

const plural = (count: number) => `${count} ${count === 1 ? "finding" : "findings"}`;

function listText(items: readonly string[]): string {
  if (items.length <= 1) return items[0] ?? "";
  return `${items.slice(0, -1).join(", ")} and ${items.at(-1)}`;
}

function timeOf(date: string): string {
  const time = Date.parse(date);
  return Number.isNaN(time) ? "" : `${new Date(time).toISOString().slice(11, 16)} UTC`;
}

/** The bars of the chart, oldest snapshot first. null with fewer than two snapshots that have ranked findings. */
export function findingsOverTime(input: OverTimeInput): FindingsOverTime | null {
  const byFrame = new Map<string, Map<string, number>>();
  const declared = new Map<string, DetectorNames | null | undefined>();
  for (const finding of input.findings) {
    const counts = byFrame.get(finding.frame) ?? new Map<string, number>();
    counts.set(finding.detector, (counts.get(finding.detector) ?? 0) + 1);
    byFrame.set(finding.frame, counts);
    declared.set(finding.detector, finding.names);
  }

  // One bar per key snapshot with ranked findings. A frame listed twice counts once. Two snapshots can share
  // a date, so equal dates keep the order of the manifest.
  const seen = new Set<string>();
  const snapshots = input.snapshots
    .map((snapshot, order) => ({ snapshot, order, time: Date.parse(snapshot.date) }))
    .filter(({ snapshot }) => {
      if (snapshot.key === false || seen.has(snapshot.frame) || !byFrame.has(snapshot.frame)) return false;
      seen.add(snapshot.frame);
      return true;
    })
    .sort((a, b) => (Number.isNaN(a.time) || Number.isNaN(b.time) ? 0 : a.time - b.time) || a.order - b.order)
    .map(({ snapshot }) => snapshot);
  if (snapshots.length < 2) return null;

  const totals = new Map<string, number>();
  for (const snapshot of snapshots) {
    for (const [detector, count] of byFrame.get(snapshot.frame)!) totals.set(detector, (totals.get(detector) ?? 0) + count);
  }
  const detectors = [...totals.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([detector]) => detector);
  // With one detector more than the named ones, a shared segment would hold one detector: it gets its own colour.
  const named = detectors.length <= NAMED_SERIES + 1 ? detectors : detectors.slice(0, NAMED_SERIES);
  const seriesOf = (detector: string) => (named.includes(detector) ? detector : OTHER);
  const series: Series[] = named.map((detector, index) => ({ id: detector, name: detectorName(detector, declared.get(detector)), index, total: totals.get(detector) ?? 0 }));
  if (named.length < detectors.length) {
    const rest = detectors.slice(named.length).reduce((sum, detector) => sum + (totals.get(detector) ?? 0), 0);
    series.push({ id: OTHER, name: "Other detectors", index: named.length, total: rest });
  }

  const rows: DetectorRow[] = detectors.map((detector) => {
    const counts = snapshots.map((snapshot) => byFrame.get(snapshot.frame)?.get(detector) ?? 0);
    return { detector, name: detectorName(detector, declared.get(detector)), counts, capped: counts.map((count, at) => atCap(count, input.capOf(snapshots[at]!.frame, detector))) };
  });

  const names = snapshots.map((snapshot) => formatDate(snapshot.date));
  const bars: Bar[] = snapshots.map((snapshot, at) => {
    const segments = series
      .map((entry) => {
        const members = rows.filter((row) => seriesOf(row.detector) === entry.id);
        return { series: entry.id, count: members.reduce((sum, row) => sum + row.counts[at]!, 0), capped: members.some((row) => row.capped[at]) };
      })
      .filter((segment) => segment.count > 0);
    const name = names[at]!;
    return {
      label: snapshot.label,
      frame: snapshot.frame,
      name,
      time: names.filter((other) => other === name).length > 1 ? timeOf(snapshot.date) : "",
      total: segments.reduce((sum, segment) => sum + segment.count, 0),
      capped: segments.some((segment) => segment.capped),
      segments,
      linked: input.canOpen(snapshot.label),
      current: snapshot.frame === input.current,
    };
  });

  // "hotspots and file cycles: 40": the detectors that sit at their cap somewhere, grouped by the cap.
  const byCap = new Map<string, string[]>();
  for (const row of rows) {
    const at = row.capped.findIndex(Boolean);
    if (at < 0) continue;
    const cap = input.capOf(snapshots[at]!.frame, row.detector);
    const key = cap === null ? "cap not stated in this export" : String(cap);
    byCap.set(key, [...(byCap.get(key) ?? []), detectorNoun(row.detector, 2, declared.get(row.detector))]);
  }
  const cappedNote = [...byCap.entries()].map(([cap, nouns]) => `${listText(nouns)}: ${cap}`).join("; ");

  const nameOf = (bar: Bar) => (bar.time ? `${bar.name} ${bar.time}` : bar.name);
  const first = bars[0]!;
  const last = bars.at(-1)!;
  const highest = bars.reduce((best, bar) => (bar.total > best.total ? bar : best), first);
  const label = [
    `Stacked bars of the ranked findings at ${bars.length} snapshots, oldest first: ${bars.map((bar) => `${bar.total} on ${nameOf(bar)}`).join(", ")}.`,
    `Each bar is split by detector: ${listText(series.map((entry) => `${entry.name} ${entry.total}`))} over all bars.`,
    cappedNote ? `A count at the cap of its detector is a lower bound (${cappedNote}).` : "",
  ]
    .filter(Boolean)
    .join(" ");
  const data = joinClauses([
    `highest ${plural(highest.total)} on ${nameOf(highest)}`,
    `newest ${last.total} on ${nameOf(last)}, oldest ${first.total} on ${nameOf(first)}`,
    `largest detectors: ${topList(series.filter((entry) => entry.id !== OTHER).map((entry) => ({ name: entry.name, value: entry.total })), 2)}`,
    cappedNote ? `lower bounds: ${cappedNote}` : "",
  ]);

  return { bars, series, rows, cappedNote, label, data };
}

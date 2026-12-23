// Visual vocabulary shared by every diagram: the React Flow canvases, their legends, and the
// server-drawn SVG pictures (MiniGraph, Graph). A legend swatch is drawn with the same class as
// the mark on the canvas, so the two cannot drift apart.

import { overlay } from "@/components/surface";
import { cn } from "@/lib/utils";

/** What an edge means. Each tone has a stroke and an arrowhead of the same colour. */
export type EdgeTone = "plain" | "near" | "cycle" | "selected" | "named" | "added" | "removed" | "changed" | "retargeted" | "same";

export const EDGE_STROKE: Record<EdgeTone, string> = {
  plain: "stroke-border-strong",
  // The edges of the module under the pointer: darker than plain but still grey, because ink means selected.
  near: "stroke-muted-foreground",
  cycle: "stroke-destructive",
  selected: "stroke-primary",
  // Edges a finding names, in the static pictures. Blue like the other data marks.
  named: "stroke-chart-1",
  // Drift: removed things are grey and dashed rather than red, so "added" takes the second data colour
  // instead of success green, which would pair with a red that is not there.
  added: "stroke-chart-2",
  removed: "stroke-faint [stroke-dasharray:5_4]",
  changed: "stroke-chart-1",
  retargeted: "stroke-chart-1 [stroke-dasharray:8_4]",
  // Unchanged edges are context only: the lightest line the theme has.
  same: "stroke-border",
};

export const ARROW_FILL: Record<EdgeTone, string> = {
  plain: "fill-border-strong",
  near: "fill-muted-foreground",
  cycle: "fill-destructive",
  selected: "fill-primary",
  named: "fill-chart-1",
  added: "fill-chart-2",
  removed: "fill-faint",
  changed: "fill-chart-1",
  retargeted: "fill-chart-1",
  same: "fill-border",
};

export const EDGE_TONES = Object.keys(EDGE_STROKE) as EdgeTone[];

/** Text colour of the small weight pill next to an edge, matching its stroke. */
export const EDGE_LABEL: Record<EdgeTone, string> = {
  plain: "text-muted-foreground",
  near: "text-foreground",
  cycle: "text-destructive",
  selected: "border-primary bg-primary text-primary-foreground",
  named: "text-chart-1",
  added: "text-foreground",
  removed: "text-faint",
  changed: "text-chart-1",
  retargeted: "text-chart-1",
  same: "text-muted-foreground",
};

/** Translucent band under an edge that closed a new cycle. */
export const EDGE_HALO = "stroke-destructive/25";

/** Opacity of everything that is not near the module or edge in focus. */
export const FADED = "opacity-15";

/** Thin by default; heavier edges grow gently and are clamped, so parallel edges do not pile up into a band. */
export function edgeWidth(weight: number, maxWeight: number): number {
  if (maxWeight <= 1) return 1.25;
  const share = Math.log(Math.max(1, weight)) / Math.log(Math.max(2, maxWeight));
  return Number((1.1 + 2 * Math.min(1, share)).toFixed(2));
}

// Module cards. One base, then one class per state; the legend uses the same strings.
export const NODE_BASE =
  "rounded-lg border border-border bg-card text-foreground transition-[border-color,box-shadow,opacity] duration-150";
export const NODE_CYCLE = "border-destructive bg-danger-bg";
export const NODE_HOVER = "border-primary";
export const NODE_SELECTED = "border-primary ring-1 ring-primary";
/** Modules named by the page (a finding, a cycle). They use a data colour because ink means selected. */
export const NODE_MARKED = "ring-4 ring-chart-1/20";
export const NODE_ADDED = "border-2 border-chart-2";
export const NODE_REMOVED = "border-dashed border-faint bg-muted text-faint";
export const NODE_CYCLE_ADDED = "border-2 border-destructive";
export const NODE_CYCLE_REMOVED = "border-2 border-success";

/** Findings counter on a module card, by the tone of its worst finding. */
export const COUNTER_TONE = {
  red: "bg-counter",
  warn: "bg-warning",
  muted: "bg-faint",
} as const;
export const COUNTER = "inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full px-1 font-sans text-[11px] leading-none font-bold text-card tabular-nums";

/** The dotted surface every diagram sits on, for the server-drawn pictures (the canvases use React Flow's Background). */
export const DOT_SURFACE = "bg-[radial-gradient(circle,color-mix(in_oklab,var(--border-strong)_45%,transparent)_1px,transparent_1.2px)] bg-size-[22px_22px]";

/** Group container on the canvas and its label chip. */
export const GROUP_BOX = "rounded-lg border border-border bg-muted";
export const GROUP_CHIP = "rounded-sm bg-card px-2 py-0.5 font-mono text-[11px] font-medium text-muted-foreground shadow-card";

/** A short notice that floats over a canvas ("Laying out", "No module matches"): one look in every diagram. */
export const FLOATING_NOTICE = cn(overlay, "px-3 py-1.5 text-[13px] text-muted-foreground");

import { categoryName } from "@/lib/detectors";
import type { Finding } from "@/lib/findings";

import { hundredths } from "./bands";

// A unit dot histogram: one dot per ranked finding, in the slot of its two-decimal score. Each hundredth owns
// a slot of equal width, so a cut-off such as 0.25 is a slot edge and the tint of a band holds exactly the
// dots of that band. When many findings share a score, the slot takes several columns or the dots shrink,
// so the stack never grows past MAX_PLOT.

/** Distance of the first and last bin from the edges of the drawing. */
export const INSET = 6;
const TOP = 8;
export const TICK = 5;
const MIN_PLOT = 56;
const DOT_MAX = 12;
const DOT_MIN = 3;

/**
 * The drawing is laid out twice: once for a wide screen, and once in a narrow viewBox for a phone, where it
 * is drawn at about its own size. Scaling the wide one down would shrink every dot below legibility.
 * `legible` is the smallest dot, in viewBox units, before the bins widen instead.
 */
export interface Frame {
  width: number;
  legible: number;
  maxPlot: number;
}
export const WIDE: Frame = { width: 960, legible: 6, maxPlot: 168 };
export const NARROW: Frame = { width: 340, legible: 4, maxPlot: 150 };
/** The axis reaches at least into the top band, so all four bands always have a bracket. */
const MIN_END = 60;

/** Fill and shape per category, so a category never differs by hue alone. The last one also takes "other". */
const GLYPHS = 6;

export interface CategoryEntry {
  /** The value of the category param, null for an entry that is no single category ("Other", none). */
  category: string | null;
  label: string;
  glyph: number;
  count: number;
}

/** Categories by count, the largest first, so the most common one gets the plainest mark: a full dot. */
export function categories(findings: readonly Finding[]): { entries: CategoryEntry[]; glyphOf: (finding: Finding) => number } {
  const counts = new Map<string, number>();
  for (const finding of findings) counts.set(finding.category, (counts.get(finding.category) ?? 0) + 1);
  // A finding without a category sorts last, whatever its count.
  const order = [...counts.entries()].sort((a, b) => Number(a[0] === "") - Number(b[0] === "") || b[1] - a[1] || a[0].localeCompare(b[0]));
  const glyphs = new Map(order.map(([category], index) => [category, Math.min(index, GLYPHS - 1)]));
  const entries: CategoryEntry[] = order.slice(0, GLYPHS - 1).map(([category, count], index) => ({ category: category || null, label: category ? categoryName(category) : "No category", glyph: index, count }));
  const rest = order.slice(GLYPHS - 1);
  if (rest.length === 1) entries.push({ category: rest[0]![0] || null, label: rest[0]![0] ? categoryName(rest[0]![0]) : "No category", glyph: GLYPHS - 1, count: rest[0]![1] });
  else if (rest.length > 1) entries.push({ category: null, label: "Other", glyph: GLYPHS - 1, count: rest.reduce((sum, [, count]) => sum + count, 0) });
  return { entries, glyphOf: (finding) => glyphs.get(finding.category) ?? GLYPHS - 1 };
}

export interface Placed {
  finding: Finding;
  cx: number;
  cy: number;
  glyph: number;
}

/**
 * Bin widths in hundredths. A bin never straddles a band cut-off, so only widths that divide 10, 25 and 50
 * qualify: one hundredth, the resolution of the printed score, or five when one score holds so many findings
 * that a stack at that resolution would need dots too small to see.
 */
const STEPS = [1, 5] as const;

function fit(width: number, tallest: number, smallest: number, maxPlot: number): { size: number; columns: number } | null {
  for (let size = Math.min(DOT_MAX, width); size >= smallest; size -= 0.25) {
    const columns = Math.max(1, Math.floor(width / size + 1e-9));
    if (Math.ceil(tallest / columns) * size <= maxPlot) return { size, columns };
  }
  return null;
}

export function place(findings: readonly Finding[], glyphOf: (finding: Finding) => number, frame: Frame) {
  const X0 = INSET;
  const X1 = frame.width - INSET;
  const scored = findings.filter((finding): finding is Finding & { score: number } => finding.score !== null && Number.isFinite(finding.score));
  const top = Math.max(0, ...scored.map((finding) => hundredths(finding.score)));
  const end = Math.max(MIN_END, Math.ceil(top / 10) * 10);

  const binned = (step: number) => {
    const bins = new Map<number, (Finding & { score: number })[]>();
    for (const finding of scored) {
      const bin = Math.floor(Math.min(end, Math.max(0, hundredths(finding.score))) / step);
      bins.set(bin, [...(bins.get(bin) ?? []), finding]);
    }
    const width = (X1 - X0) / (Math.floor(end / step) + 1);
    const tallest = Math.max(1, ...[...bins.values()].map((entries) => entries.length));
    return { step, bins, width, tallest };
  };
  let layout = binned(STEPS[0]);
  let dots = fit(layout.width, layout.tallest, frame.legible, frame.maxPlot);
  if (!dots) {
    layout = binned(STEPS[1]);
    dots = fit(layout.width, layout.tallest, DOT_MIN, frame.maxPlot) ?? { size: DOT_MIN, columns: Math.max(1, Math.floor(layout.width / DOT_MIN)) };
  }
  const { step, bins, width } = layout;
  const { size, columns } = dots;
  const plot = Math.max(MIN_PLOT, Math.ceil(layout.tallest / columns) * size);
  const base = TOP + plot;

  const placed: Placed[] = [];
  for (const [bin, entries] of bins) {
    const used = Math.min(columns, entries.length);
    const left = X0 + bin * width + (width - used * size) / 2;
    // Bottom up by category, so a tall stack reads as layers rather than confetti.
    entries
      .map((finding) => ({ finding, glyph: glyphOf(finding) }))
      .sort((a, b) => a.glyph - b.glyph || (a.finding.rank ?? 0) - (b.finding.rank ?? 0))
      .forEach((entry, index) => {
        placed.push({ ...entry, cx: left + size * ((index % used) + 0.5), cy: base - size * (Math.floor(index / used) + 0.5) });
      });
  }
  /** Left edge of the bin that starts at this score in hundredths. Every cut-off and tick is such a start. */
  const edge = (at: number) => X0 + Math.floor(at / step) * width;
  return {
    placed,
    width: frame.width,
    /** Width of one bin, and the side of the square cell each dot owns; the cells tile without overlap. */
    bin: width,
    cell: size,
    right: X1,
    unscored: findings.length - scored.length,
    radius: size * 0.4,
    step,
    end,
    base,
    height: base + TICK + 1,
    edge,
    /** Where a tick for this score sits: on the slot of a single hundredth, or at the start of a wider bin. */
    tick: (at: number) => (step === 1 ? edge(at) + width / 2 : edge(at)),
  };
}

import { joinClauses, seriesSummary } from "@/lib/chartSummary";
import { formatDate } from "@/lib/format";
import { formatQuarter } from "@/lib/reviewDepth";

import type { QuarterPoint } from "../QuarterChart";

interface QuarterSparkProps {
  title: string;
  points: readonly QuarterPoint[];
  format: (value: number) => string;
  /** The value the latest quarter is set against, drawn as a dashed line. */
  baseline?: number | null;
  /** The quarter the row states, drawn as the large dot. */
  latest?: string;
}

// Drawn at its own size, never stretched, so the dots stay round and a row of the ledger keeps its height.
const SIZE = { width: 264, height: 52 };
const PAD = { top: 6, bottom: 4, side: 2 };

/**
 * The quarters of one signal as a small line for a table row, in the idiom of QuarterChart: blue marks from
 * zero, so a small share stays small, a partial quarter hollow and dashed, a tooltip per quarter. No axis:
 * the row prints the two values that matter and the dashed line shows where the baseline lies.
 */
export function QuarterSpark({ title, points, format, baseline = null, latest }: QuarterSparkProps) {
  const values = points.map((point) => point.value).filter((value): value is number => value !== null);
  if (values.length === 0) return <span className="text-xs text-faint">no quarter with a value</span>;

  const top = Math.max(...values, baseline ?? 0) || 1;
  const bottom = SIZE.height - PAD.bottom;
  const y = (value: number) => bottom - (value / top) * (bottom - PAD.top);
  const band = (SIZE.width - 2 * PAD.side) / points.length;
  const center = (index: number) => PAD.side + (index + 0.5) * band;

  const tooltip = (point: QuarterPoint) =>
    `${formatQuarter(point.quarter)}${point.partial ? ` (partial, ${formatDate(point.from)} to ${formatDate(point.to)})` : ""}: ${point.value === null ? "nothing to measure" : format(point.value)}`;
  const first = points.find((point) => point.value !== null);
  const last = points.findLast((point) => point.value !== null);
  const label = first && last ? `${title}: ${format(first.value ?? 0)} in ${formatQuarter(first.quarter)}, ${format(last.value ?? 0)} in ${formatQuarter(last.quarter)}${last.partial ? " (partial)" : ""}` : title;

  // The same reading Checky gets of a QuarterChart: the whole quarters, then the partial one in its own clause.
  const full = points.flatMap((point) => (point.value === null || point.partial ? [] : [{ at: formatQuarter(point.quarter), value: point.value }]));
  const partial = points.filter((point) => point.value !== null && point.partial).map((point) => `${formatQuarter(point.quarter)} so far: ${format(point.value!)}, partial`);
  const data = joinClauses([seriesSummary(title, full, format, "in"), ...partial]);

  return (
    <svg className="block shrink-0 overflow-visible" width={SIZE.width} height={SIZE.height} viewBox={`0 0 ${SIZE.width} ${SIZE.height}`} role="img" aria-label={label} data-checky-data={data}>
      <line className="stroke-border" x1={0} x2={SIZE.width} y1={bottom} y2={bottom} />
      {baseline !== null ? <line className="stroke-border-strong [stroke-dasharray:3_3]" x1={0} x2={SIZE.width} y1={y(baseline)} y2={y(baseline)} /> : null}
      {points.slice(1).map((point, offset) => {
        const before = points[offset];
        if (!before || before.value === null || point.value === null) return null;
        return (
          <line
            key={point.quarter}
            className={`stroke-chart-1 [stroke-linecap:round] [stroke-width:1.5] ${point.partial || before.partial ? "[stroke-dasharray:3_2]" : ""}`}
            x1={center(offset)}
            y1={y(before.value)}
            x2={center(offset + 1)}
            y2={y(point.value)}
          />
        );
      })}
      {points.map((point, index) => {
        if (point.value === null) return null;
        const strong = point.quarter === latest;
        const className = point.partial ? "fill-card stroke-chart-1 [stroke-width:1.25]" : strong ? "fill-chart-1 stroke-card [stroke-width:1.5]" : "fill-chart-1";
        return <circle key={point.quarter} className={className} cx={center(index)} cy={y(point.value)} r={strong ? 3.5 : point.partial ? 2.75 : 1.75} />;
      })}
      {points.map((point, index) => (
        <rect key={`hit:${point.quarter}`} className="fill-transparent hover:fill-chart-1/10" x={PAD.side + index * band} y={0} width={band} height={SIZE.height}>
          <title>{tooltip(point)}</title>
        </rect>
      ))}
    </svg>
  );
}

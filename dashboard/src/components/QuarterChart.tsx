import { niceTicks } from "@/components/views/values";
import { joinClauses, seriesSummary } from "@/lib/chartSummary";
import { formatDate } from "@/lib/format";
import { formatQuarter, quarterYear } from "@/lib/reviewDepth";

export interface QuarterPoint {
  /** "2026-Q4". */
  quarter: string;
  from: string;
  to: string;
  partial: boolean;
  value: number | null;
}

/** The value a small chart leads with and how it moved, as on the drift charts: "301", "in Q3 2026", "+65% since Q3 2023". */
export interface QuarterFigure {
  value: string;
  at: string;
  change: string;
}

interface QuarterChartProps {
  title: string;
  mark: "column" | "line";
  points: readonly QuarterPoint[];
  format: (value: number) => string;
  /** Labels of the grid lines, when they need fewer decimals than the values. Default: `format`. */
  tickFormat?: (value: number) => string;
  /** The values are counts, so the grid lines sit on whole numbers. */
  whole?: boolean;
  /** What a value counts, for the tooltip of a quarter: "pull requests merged". */
  unit: string;
  /** Quarters marked on the chart, for example the two a sentence above compares. Their values are printed when there is no `figure`. */
  labelled?: readonly string[];
  /** The value over the chart. With it the marked quarters are not printed again inside the plot. */
  figure?: QuarterFigure;
  /** A date drawn as a dashed line, as the snapshots are on the drift charts. */
  cutoff?: string;
}

// Near the width a chart gets in a row of three on a wide screen, so the 11px labels render at about that size.
const SIZE = { width: 340, height: 176 };
const MARGIN = { top: 22, right: 10, bottom: 22, left: 36 };
const PLOT = { width: SIZE.width - MARGIN.left - MARGIN.right, height: SIZE.height - MARGIN.top - MARGIN.bottom };
const TICK = "fill-muted-foreground text-[11px] tabular-nums";
const VALUE = "fill-foreground text-[11px] font-semibold tabular-nums";

/** Where a date falls on the band axis of the quarters, or null outside them. */
function dateAt(points: readonly QuarterPoint[], date: string, band: number): number | null {
  const time = Date.parse(date);
  if (Number.isNaN(time)) return null;
  const index = points.findIndex((point) => Date.parse(point.from) <= time && time < Date.parse(point.to));
  const point = points[index];
  if (!point) return null;
  const from = Date.parse(point.from);
  const span = Date.parse(point.to) - from;
  return MARGIN.left + (index + (span > 0 ? (time - from) / span : 0.5)) * band;
}

/**
 * One value per calendar quarter, as columns or as a line, in the idiom of the drift charts: blue marks,
 * grid lines at round numbers, years under the axis and a tooltip per quarter. A partial quarter keeps the
 * hue but is drawn hollow and dashed, so it reads as unfinished rather than as a drop.
 */
export function QuarterChart({ title, mark, points, format, tickFormat = format, whole = false, unit, labelled = [], cutoff, figure }: QuarterChartProps) {
  const values = points.map((point) => point.value).filter((value): value is number => value !== null);
  const first = points[0];
  const last = points.at(-1);
  if (!first || !last || values.length === 0) {
    return (
      <figure className="m-0 flex min-w-0 flex-col gap-1">
        <figcaption className="text-[13px] text-muted-foreground">{title}</figcaption>
        <p className="text-sm text-muted-foreground">No quarter with a value.</p>
      </figure>
    );
  }

  // Counts and rates both start at zero, so the height of a mark is its size.
  let ticks = niceTicks(0, Math.max(...values), 3);
  if (whole && ticks.some((tick) => !Number.isInteger(tick))) {
    // A step of 2.5 would print as "3, 5, 8" once rounded: labels that are not where their lines are.
    const step = Math.max(1, Math.ceil((ticks[1] ?? 1) - (ticks[0] ?? 0)));
    ticks = [];
    for (let value = 0; value < Math.max(...values) + step; value += step) ticks.push(value);
  }
  const yMax = ticks.at(-1) || 1;
  const y = (value: number) => MARGIN.top + PLOT.height - (value / yMax) * PLOT.height;
  const band = PLOT.width / points.length;
  const center = (index: number) => MARGIN.left + (index + 0.5) * band;
  const bottom = MARGIN.top + PLOT.height;
  const shows = new Set(labelled);

  const years = new Map<number, number[]>();
  points.forEach((point, index) => {
    const year = quarterYear(point.quarter);
    if (year !== null) years.set(year, [...(years.get(year) ?? []), index]);
  });
  const cutoffAt = cutoff ? dateAt(points, cutoff, band) : null;
  const tooltip = (point: QuarterPoint) =>
    `${formatQuarter(point.quarter)}${point.partial ? ` (partial, ${formatDate(point.from)} to ${formatDate(point.to)})` : ""}: ${point.value === null ? "nothing to measure" : `${format(point.value)} ${unit}`}`;
  const firstValue = points.find((point) => point.value !== null);
  const lastValue = points.findLast((point) => point.value !== null);
  const label =
    firstValue && lastValue
      ? `${title}, ${formatQuarter(first.quarter)} to ${formatQuarter(last.quarter)}: ${format(firstValue.value ?? 0)} in ${formatQuarter(firstValue.quarter)}, ${format(lastValue.value ?? 0)} in ${formatQuarter(lastValue.quarter)}${lastValue.partial ? " (partial)" : ""}`
      : title;

  // What Checky reads of the chart: its highest quarter, the two ends, the lowest quarter and the average,
  // of the whole quarters only. A partial quarter is low because it is not over, so it gets its own clause.
  const full = points.flatMap((point) => (point.value === null || point.partial ? [] : [{ at: formatQuarter(point.quarter), value: point.value }]));
  const partial = points.filter((point) => point.value !== null && point.partial).map((point) => `${formatQuarter(point.quarter)} so far: ${format(point.value!)}, partial`);
  const data = joinClauses([seriesSummary(title, full, format, "in"), ...partial]);

  return (
    <figure className="m-0 flex min-w-0 flex-col gap-1" data-checky-data={data}>
      {figure ? (
        <figcaption className="flex flex-wrap items-baseline gap-x-2">
          <span className="basis-full text-[13px] text-muted-foreground">{title}</span>
          <span className="text-lg font-semibold text-foreground tabular-nums">{figure.value}</span>
          <span className="text-xs text-muted-foreground tabular-nums">
            in {figure.at}, {figure.change}
          </span>
        </figcaption>
      ) : (
        <figcaption className="text-[13px] text-muted-foreground">{title}</figcaption>
      )}
      <svg className="block h-auto w-full overflow-visible" viewBox={`0 0 ${SIZE.width} ${SIZE.height}`} role="img" aria-label={label}>
        {ticks.map((tick) => (
          <g key={tick}>
            <line className="stroke-border" x1={MARGIN.left} x2={SIZE.width - MARGIN.right} y1={y(tick)} y2={y(tick)} />
            <text className={TICK} x={MARGIN.left - 7} y={y(tick) + 3.5} textAnchor="end">
              {tickFormat(tick)}
            </text>
          </g>
        ))}
        {[...years].map(([year, indexes], position) => {
          const start = indexes[0] ?? 0;
          const end = indexes.at(-1) ?? start;
          const edge = MARGIN.left + start * band;
          return (
            <g key={year}>
              {position > 0 ? <line className="stroke-border-strong" x1={edge} x2={edge} y1={bottom} y2={bottom + 4} /> : null}
              <text className={TICK} x={(center(start) + center(end)) / 2} y={bottom + 15} textAnchor="middle">
                {year}
              </text>
            </g>
          );
        })}
        {cutoffAt !== null ? (
          <g>
            <line className="stroke-faint [stroke-dasharray:3_3]" x1={cutoffAt} x2={cutoffAt} y1={MARGIN.top - 4} y2={bottom} />
            <text className="fill-muted-foreground text-[11px]" x={cutoffAt + 4} y={MARGIN.top - 4}>
              cutoff
            </text>
          </g>
        ) : null}

        {mark === "column"
          ? points.map((point, index) =>
              point.value === null ? null : (
                <rect
                  key={point.quarter}
                  className={point.partial ? "fill-chart-1/15 stroke-chart-1 [stroke-dasharray:3_2]" : "fill-chart-1"}
                  x={center(index) - band * 0.32}
                  y={y(point.value)}
                  width={band * 0.64}
                  height={Math.max(0, bottom - y(point.value))}
                  rx={1.5}
                />
              ),
            )
          : points.slice(1).map((point, offset) => {
              const before = points[offset];
              if (!before || before.value === null || point.value === null) return null;
              return (
                <line
                  key={point.quarter}
                  className={`stroke-chart-1 [stroke-linecap:round] [stroke-width:2] ${point.partial || before.partial ? "[stroke-dasharray:3_2]" : ""}`}
                  x1={center(offset)}
                  y1={y(before.value)}
                  x2={center(offset + 1)}
                  y2={y(point.value)}
                />
              );
            })}
        {mark === "line"
          ? points.map((point, index) => {
              if (point.value === null) return null;
              const strong = shows.has(point.quarter);
              const className = point.partial ? "fill-card stroke-chart-1 [stroke-width:1.5]" : strong ? "fill-chart-1 stroke-card [stroke-width:2]" : "fill-chart-1";
              return <circle key={point.quarter} className={className} cx={center(index)} cy={y(point.value)} r={strong || point.partial ? 4 : 2.5} />;
            })
          : null}

        {points.map((point, index) =>
          point.value !== null && shows.has(point.quarter) && !figure ? (
            <text key={`value:${point.quarter}`} className={VALUE} x={Math.min(SIZE.width - 14, Math.max(MARGIN.left + 10, center(index)))} y={y(point.value) - (mark === "line" ? 9 : 5)} textAnchor="middle">
              {format(point.value)}
            </text>
          ) : null,
        )}
        {points.map((point, index) => (
          <rect key={`hit:${point.quarter}`} className="fill-transparent hover:fill-chart-1/10" x={MARGIN.left + index * band} y={MARGIN.top} width={band} height={PLOT.height}>
            <title>{tooltip(point)}</title>
          </rect>
        ))}
      </svg>
    </figure>
  );
}

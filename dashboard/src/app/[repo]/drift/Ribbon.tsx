import { AppLink } from "@/components/AppLink";
import { Fold } from "@/components/Fold";
import { compact } from "@/components/OverTime";
import { ReleaseLegend, ReleaseTicks } from "@/components/ReleaseTicks";
import { Segmented } from "@/components/Segmented";
import { surface, surfacePad } from "@/components/surface";
import { cardCaption, cardTitle } from "@/components/type";
import { formatNumber } from "@/components/views/values";
import { joinClauses } from "@/lib/chartSummary";
import type { Changepoint, PairInfo, TrendSeries } from "@/lib/drift";
import { shortCommit } from "@/lib/format";
import { marksBetweenSnapshots, releaseClause, releasesWithin, releaseSentence, type Release } from "@/lib/releaseMarks";
import type { Snapshot } from "@/lib/types";
import { cn } from "@/lib/utils";

import type { RibbonStep } from "./period";
import { RibbonHandles } from "./RibbonHandles";
import { counted, dayDate, monthDate } from "./shared";

interface RibbonProps {
  repo: string;
  /** All snapshots, light ones included, in the order of the manifest. */
  snapshots: readonly Snapshot[];
  /** steps[i] lies between snapshots[i] and snapshots[i + 1]. */
  steps: readonly RibbonStep[];
  /** Pairs that are not a plain step, offered as links under the ribbon. */
  periods: readonly PairInfo[];
  pair: PairInfo;
  /** The metric drawn as the area; the ribbon still draws the steps without it. */
  series: TrendSeries | null;
  changepoints: readonly Changepoint[];
  /** The `pair` value that shows the whole history. */
  everything: string;
  /** True when the page shows the whole history: no period is picked, nothing is muted. */
  isEverything: boolean;
  /** Releases of the repo, drawn as ticks on the axis; none are drawn without them. */
  releases?: readonly Release[];
}

/** Plain names of the repo metrics, for the sentence under the heading. */
const METRIC_NAME: Record<string, string> = {
  "repo.module_edges": "dependencies between modules",
  "repo.modules": "modules",
  "repo.cross_module_refs": "references between modules",
  "repo.cycle_count": "module cycles",
  "repo.loc": "lines of code",
};

/** viewBox widths: the wide chart from the sm breakpoint on, the narrow one on a phone. Text keeps its size in both, so the narrow one shows fewer labels. */
const WIDE = 1000;
const NARROW = 440;
const PAD = 24;
const TOP = 30;
const AREA_TOP = 48;
const BASE = 156;
const AXIS_1 = BASE + 18;
const AXIS_2 = BASE + 32;
const CP_LABEL = 220;
const BAR_BASE = 274;
const BAR_MAX = 34;
const H = 282;

const QUARTER = /^\d{4}-\d{2}$/;

/** A card-coloured outline behind label text: the handle lines run under the chart and must not cross a number. */
const halo = "stroke-card [paint-order:stroke] [stroke-width:4] [stroke-linejoin:round]";

/** Rough width of a label in the units of the viewBox; the font is about 12 units high. */
const textWidth = (text: string, size = 12) => text.length * size * 0.56;

interface Placed {
  left: number;
  right: number;
}

/** Keeps a label when it overlaps none of the labels placed before it. Callers order candidates by priority. */
function place(W: number, placed: Placed[], center: number, width: number, gap = 10): number | null {
  const half = width / 2;
  const x = Math.min(W - PAD / 2 - half, Math.max(PAD / 2 + half, center));
  if (placed.some((other) => x - half < other.right + gap && x + half > other.left - gap)) return null;
  placed.push({ left: x - half, right: x + half });
  return x;
}

function stepOf(point: Changepoint, snapshots: readonly Snapshot[]): number {
  // Older exports name the step only by its window, so a window inside a step counts too.
  const named = snapshots.findIndex((snapshot, index) => snapshot.label === point.labelFrom && snapshots[index + 1]?.label === point.labelTo);
  if (named >= 0 || point.labelFrom) return named;
  return snapshots.findIndex((snapshot, index) => {
    const next = snapshots[index + 1];
    return next !== undefined && snapshot.date.slice(0, 10) <= point.windowFrom.slice(0, 10) && point.windowTo.slice(0, 10) <= next.date.slice(0, 10);
  });
}

const pairHref = (repo: string, label: string) => `/${repo}/drift?pair=${encodeURIComponent(label)}`;

/** Name of a period for the row of links: what a reader would call it. */
function periodName(pair: PairInfo, snapshots: readonly Snapshot[]): string {
  const first = snapshots[0];
  const last = snapshots.at(-1);
  if (first && last && pair.fromCommit === first.commit && pair.toCommit === last.commit) return "Whole history";
  if (last && pair.toCommit === last.commit) return `Since ${pair.fromLabel}`;
  return `${pair.fromLabel} to ${pair.toLabel}`;
}

/**
 * The top of the drift page: one repo metric over all snapshots, and under it one bar per step
 * between neighbouring snapshots with the number of differences in that step. Snapshots sit at even
 * distances rather than on a time axis: two snapshots can share a day (before and after one pull request),
 * and the bars of their step would vanish on a time scale. Choosing a period is a plain link.
 */
export function Ribbon(props: RibbonProps) {
  const { repo, snapshots, periods, pair, series, changepoints, everything, isEverything } = props;
  if (snapshots.length < 2) return null;
  const metric = series ? (METRIC_NAME[series.metric] ?? series.title.toLowerCase()) : "";
  const marked = changepoints.some((point) => stepOf(point, snapshots) >= 0);
  // "Show everything" clears the handles. It stays in the row while everything is shown, as the selected entry:
  // the whole history is not one of the listed periods, so without it the row would show no selection at all.
  const options = [
    ...periods
      .filter((period) => period.label !== everything)
      .map((period) => ({
        label: periodName(period, snapshots),
        href: pairHref(repo, period.label),
        active: period.label === pair.label,
        title: `${period.fromLabel} (${dayDate(period.from?.date)}) to ${period.toLabel} (${dayDate(period.to?.date)})`,
      })),
    ...(!everything ? [] : [{ label: "Show everything", href: pairHref(repo, everything), active: isEverything, title: "Clear the period and show the whole history" }]),
  ];
  return (
    <section data-checky-box="" data-checky-title="Differences over time" aria-labelledby="ribbon-title" className={cn(surface, surfacePad, "flex min-w-0 flex-col gap-3")}>
      <div className="flex flex-col gap-0.5">
        <h2 id="ribbon-title" className={cardTitle}>
          Pick a period
        </h2>
        <p className={cardCaption}>
          {series ? `Line: ${metric} at every snapshot. ` : ""}Bars: how much changed between two neighbouring snapshots. Pick a bar to see that step.
        </p>
      </div>
      {/* Two drawings rather than one scaled one: scaled down to a phone, the wide chart's labels would be unreadably small. */}
      <div className="hidden sm:block">
        <Chart {...props} W={WIDE} />
      </div>
      <div className="sm:hidden">
        <Chart {...props} W={NARROW} />
      </div>
      {marked ? (
        <p className="flex items-center gap-2 text-xs text-muted-foreground">
          <svg className="size-2.5 shrink-0" viewBox="0 0 10 8" aria-hidden="true">
            <path className="fill-warning-strong" d="M0 0h10L5 8z" />
          </svg>
          Unusual step: the module graph changed much more than in the other steps
        </p>
      ) : null}
      <ReleaseLegend releases={releasesWithin(props.releases ?? [], Date.parse(snapshots[0]?.date ?? ""), Date.parse(snapshots.at(-1)?.date ?? ""))} note="each placed between its two snapshots by date" className="flex" />
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        {options.length > 0 ? (
          <Segmented label="Periods" options={options} />
        ) : (
          <span />
        )}
        <Fold summary="The two snapshots compared" className="text-[13px]" contentClassName="mt-2">
          <dl className="m-0 grid grid-cols-[auto_auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-xs text-muted-foreground">
            {[
              { label: pair.fromLabel, commit: pair.fromCommit, date: pair.from?.date },
              { label: pair.toLabel, commit: pair.toCommit, date: pair.to?.date },
            ].map((side, index) => (
              <div key={index} className="contents">
                <dt className="font-mono text-foreground">{side.label}</dt>
                <dd className="m-0 font-mono">{shortCommit(side.commit)}</dd>
                <dd className="m-0 tabular-nums">{dayDate(side.date)}</dd>
              </div>
            ))}
          </dl>
        </Fold>
      </div>
    </section>
  );
}

function Chart({ repo, snapshots, steps, pair, series, changepoints, isEverything, everything, releases, W }: RibbonProps & { W: number }) {
  const n = snapshots.length;
  const x = (index: number) => PAD + (index / (n - 1)) * (W - 2 * PAD);
  const releaseMarks = marksBetweenSnapshots(releases ?? [], snapshots.map((snapshot) => Date.parse(snapshot.date)), snapshots.map((_, index) => x(index)));
  const indexOf = (commit: string) => snapshots.findIndex((snapshot) => snapshot.commit === commit);
  const fromIndex = indexOf(pair.fromCommit);
  const toIndex = indexOf(pair.toCommit);
  const selected = !isEverything && fromIndex >= 0 && toIndex > fromIndex ? { from: fromIndex, to: toIndex } : null;

  const valueAt = new Map(series?.points.map((point) => [point.label, point.value]) ?? []);
  const points = snapshots.flatMap((snapshot, index) => {
    const value = valueAt.get(snapshot.label);
    return value === undefined ? [] : [{ index, value, snapshot }];
  });
  const top = Math.max(0, ...points.map((point) => point.value));
  // Zero based, so the height of the area reads as the size of the metric.
  const y = (value: number) => BASE - (top > 0 ? (value / top) * (BASE - AREA_TOP) : 0);
  const line = (list: typeof points) => list.map((point) => `${x(point.index).toFixed(1)},${y(point.value).toFixed(1)}`).join(" ");
  const area = (list: typeof points) =>
    list.length > 1 ? `${x(list[0]?.index ?? 0).toFixed(1)},${BASE} ${line(list)} ${x(list.at(-1)?.index ?? 0).toFixed(1)},${BASE}` : "";

  // Value labels: the two ends of the period first, then the newest and the oldest value, the peak last.
  const valuePlaced: Placed[] = [];
  const peak = points.reduce<(typeof points)[number] | undefined>((best, point) => (best === undefined || point.value > best.value ? point : best), undefined);
  const valueLabels: { index: number; x: number; anchor: "start" | "middle" | "end"; text: string; strong: boolean }[] = [];
  // With the whole history shown the handles park at the two ends, so those labels also make room for them.
  const ends = selected ?? { from: 0, to: n - 1 };
  for (const index of [selected?.to, selected?.from, points.at(-1)?.index, points[0]?.index, peak?.index]) {
    if (index === undefined || valueLabels.some((label) => label.index === index)) continue;
    const point = points.find((entry) => entry.index === index);
    if (!point) continue;
    const text = compact(point.value);
    const width = textWidth(text, 13);
    const strong = index === selected?.from || index === selected?.to;
    // The handle of the period runs through its end points, so their labels sit beside it, outside the band where there is room.
    const fitsLeft = x(index) - width - 8 >= PAD / 2;
    const fitsRight = x(index) + 8 + width <= W - PAD / 2;
    const beside = index === ends.from || index === ends.to;
    const side: "start" | "middle" | "end" = !beside ? "middle" : index === ends.to ? (fitsRight ? "start" : "end") : fitsLeft ? "end" : "start";
    const left = side === "middle" ? x(index) - width / 2 : side === "start" ? x(index) + 8 : x(index) - 8 - width;
    if (valuePlaced.some((other) => left < other.right + 8 && left + width > other.left - 8)) continue;
    valuePlaced.push({ left, right: left + width });
    valueLabels.push({ index, x: side === "middle" ? x(index) : side === "start" ? left : left + width, anchor: side, text, strong });
  }

  // Axis labels: the ends of the period, the newest and oldest snapshot, the named ones, then the rest while they fit.
  const axisPlaced: Placed[] = [];
  const axisOrder = [selected?.to, selected?.from, n - 1, 0, ...snapshots.map((snapshot, index) => (QUARTER.test(snapshot.label) ? -1 : index)), ...snapshots.map((_, index) => index)];
  const axisLabels: { index: number; x: number; name: string; date: string }[] = [];
  for (const index of axisOrder) {
    if (index === undefined || index < 0 || axisLabels.some((label) => label.index === index)) continue;
    const snapshot = snapshots[index];
    if (!snapshot) continue;
    // A quarter label already is a date; a name such as t0 or pre-13013 gets its month under it.
    const date = QUARTER.test(snapshot.label) ? "" : monthDate(snapshot.date);
    const at = place(W, axisPlaced, x(index), Math.max(textWidth(snapshot.label), textWidth(date, 11)));
    if (at !== null) axisLabels.push({ index, x: at, name: snapshot.label, date });
  }

  const totals = steps.map((step) => step.total ?? 0);
  const most = Math.max(0, ...totals);
  const barHeight = (total: number) => (most > 0 && total > 0 ? Math.max(2, (total / most) * BAR_MAX) : 0);
  const stepWidth = (W - 2 * PAD) / (n - 1);
  const barWidth = Math.min(36, stepWidth * 0.42);
  const marked = new Map<number, Changepoint>();
  for (const point of changepoints) {
    const index = stepOf(point, snapshots);
    if (index >= 0 && !marked.has(index)) marked.set(index, point);
  }
  // A label stays clear of the selected band and of the other labels; when no place is free the marker on the bar remains.
  const band = selected ? { left: x(selected.from) - 4, right: x(selected.to) + 4 } : null;
  const cpPlaced: Placed[] = band ? [band] : [];
  const cpLabels = [...marked.entries()].flatMap(([index, point]) => {
    const text = W < WIDE ? "Unusual step" : `Unusual step: ${counted(point.itemCount, "change", "changes")} in the module graph`;
    const width = textWidth(text);
    const center = (x(index) + x(index + 1)) / 2;
    const ownBand = band !== null && center > band.left && center < band.right;
    for (const left of [center - width / 2, center + barWidth / 2 + 6, center - barWidth / 2 - 6 - width]) {
      if (left < PAD / 2 || left + width > W - PAD / 2) continue;
      if (cpPlaced.some((other) => (!ownBand || other !== band) && left < other.right + 8 && left + width > other.left - 8)) continue;
      cpPlaced.push({ left, right: left + width });
      return [{ index, x: left, text }];
    }
    return [];
  });

  const largest = steps.reduce<number>((best, step, index) => ((step.total ?? 0) > (steps[best]?.total ?? 0) ? index : best), 0);
  const metric = series ? (METRIC_NAME[series.metric] ?? series.title.toLowerCase()) : "";
  const firstPoint = points[0];
  const lastPoint = points.at(-1);
  const from = selected ? snapshots[selected.from] : undefined;
  const to = selected ? snapshots[selected.to] : undefined;
  const label = [
    firstPoint && lastPoint && firstPoint !== lastPoint
      ? `${metric.charAt(0).toUpperCase()}${metric.slice(1)}: ${formatNumber(firstPoint.value)} at ${firstPoint.snapshot.label}, ${formatNumber(lastPoint.value)} at ${lastPoint.snapshot.label}.`
      : "",
    most > 0 ? `Most differences in one step: ${formatNumber(most)}, from ${snapshots[largest]?.label} to ${snapshots[largest + 1]?.label}.` : "",
    [...marked.keys()].map((index) => `Unusual step from ${snapshots[index]?.label} to ${snapshots[index + 1]?.label}.`).join(" "),
    from && to ? `Selected: ${from.label} to ${to.label}.` : "The whole history is shown.",
    releaseSentence(releaseMarks),
  ]
    .filter(Boolean)
    .join(" ");
  // What Checky reads of the ribbon: the largest step first, then the line and the unusual steps.
  const data = joinClauses([
    most > 0 ? `most differences in one step: ${formatNumber(most)}, from ${snapshots[largest]?.label} to ${snapshots[largest + 1]?.label}` : "no differences between the snapshots",
    firstPoint && lastPoint && firstPoint !== lastPoint ? `${metric} ${formatNumber(firstPoint.value)} at ${firstPoint.snapshot.label} to ${formatNumber(lastPoint.value)} at ${lastPoint.snapshot.label}` : "",
    marked.size > 0 ? `unusual: ${[...marked.keys()].map((index) => `${snapshots[index]?.label} to ${snapshots[index + 1]?.label}`).join(", ")}` : "",
    from && to ? `selected: ${from.label} to ${to.label}` : "",
    releaseClause(releaseMarks),
  ]);

  return (
    // The handles, the tinted period and the muting are drawn by the island on top, so they can follow a drag.
    <div className="relative mt-6" data-checky-data={data}>
        <svg className="relative z-10 block h-auto w-full overflow-visible" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={label}>

          <ReleaseTicks marks={releaseMarks} base={BASE} />
          {points.length > 1 ? (
            <>
              <polygon className="fill-chart-1/5" points={area(points)} />
              <polyline className="fill-none stroke-chart-1 [stroke-linejoin:round] [stroke-width:2]" points={line(points)} />
            </>
          ) : null}

          <line className="stroke-border-strong" x1={PAD} x2={W - PAD} y1={BASE} y2={BASE} />
          {snapshots.map((snapshot, index) => (
            <line key={snapshot.frame} className="stroke-border-strong" x1={x(index)} x2={x(index)} y1={BASE} y2={BASE + 5} />
          ))}
          {points.map((point) => {
            const key = point.snapshot.key !== false;
            return (
              <circle
                key={point.snapshot.frame}
                className={key ? "fill-chart-1 stroke-card [stroke-width:2]" : "fill-chart-1"}
                cx={x(point.index)}
                cy={y(point.value)}
                r={key ? 4.5 : 3}
              >
                <title>{`${point.snapshot.label} (${dayDate(point.snapshot.date)}): ${formatNumber(point.value)} ${metric}`}</title>
              </circle>
            );
          })}
          {valueLabels.map((entry) => {
            const point = points.find((candidate) => candidate.index === entry.index);
            return point ? (
              <text key={entry.index} className={cn("text-[13px] font-semibold tabular-nums", halo, entry.strong ? "fill-foreground" : "fill-muted-foreground")} x={entry.x} y={y(point.value) - 10} textAnchor={entry.anchor}>
                {entry.text}
              </text>
            ) : null;
          })}
          {axisLabels.map((entry) => {
            const strong = entry.index === selected?.from || entry.index === selected?.to;
            return (
              <g key={entry.index}>
                <text className={cn("text-xs", halo, strong ? "fill-foreground font-semibold" : "fill-muted-foreground")} x={entry.x} y={AXIS_1} textAnchor="middle">
                  {entry.name}
                </text>
                {entry.date ? (
                  <text className={cn("fill-muted-foreground text-[11px] tabular-nums", halo)} x={entry.x} y={AXIS_2} textAnchor="middle">
                    {entry.date}
                  </text>
                ) : null}
              </g>
            );
          })}

          <line className="stroke-border" x1={PAD} x2={W - PAD} y1={BAR_BASE} y2={BAR_BASE} />
          {steps.map((step, index) => {
            const center = (x(index) + x(index + 1)) / 2;
            const height = barHeight(step.total ?? 0);
            const changepoint = marked.get(index);
            const active = step.pair !== null && step.pair.label === pair.label;
            const bar = (
              <rect
                className={cn(
                  changepoint ? "fill-warning-strong" : "fill-border-strong",
                  step.pair && "group-hover:fill-primary",
                  active && !changepoint && "fill-primary",
                )}
                x={center - barWidth / 2}
                y={BAR_BASE - height}
                width={barWidth}
                height={height}
                rx={2}
              />
            );
            // A shape as well as the colour, since the label may have found no room.
            const mark = changepoint ? <path className="fill-warning-strong" d={`M${(center - 5).toFixed(1)} ${(BAR_BASE - height - 10).toFixed(1)}h10l-5 7z`} /> : null;
            const words = `${snapshots[index]?.label} to ${snapshots[index + 1]?.label}: ${step.total === null ? "not compared" : counted(step.total, "difference", "differences")}${changepoint ? ", an unusual step" : ""}`;
            if (!step.pair) {
              return (
                <g key={index}>
                  {bar}
                  {mark}
                  <title>{words}</title>
                </g>
              );
            }
            return (
              <AppLink key={index} href={pairHref(repo, step.pair.label)} scroll={false} className="group outline-none" aria-label={`Show ${words}`} aria-current={active ? "true" : undefined}>
                <rect className="fill-transparent stroke-ring/0 [stroke-width:2] group-hover:fill-primary/5 group-focus-visible:stroke-ring" x={x(index) + 2} y={CP_LABEL + 6} width={stepWidth - 4} height={BAR_BASE - CP_LABEL - 4} rx={3} />
                {bar}
                {mark}
                <title>{words}</title>
              </AppLink>
            );
          })}

          {cpLabels.map((entry) => (
            <text key={entry.index} className="fill-warning stroke-card text-xs font-semibold [paint-order:stroke] [stroke-width:4]" x={entry.x} y={CP_LABEL} textAnchor="start">
              {entry.text}
            </text>
          ))}
        </svg>
        <RibbonHandles
          geometry={{ W, H, PAD, TOP, BASE, BAR_BASE, xs: snapshots.map((_, index) => x(index)) }}
          labels={snapshots.map((snapshot) => snapshot.label)}
          dates={snapshots.map((snapshot) => dayDate(snapshot.date))}
          selected={selected}
          everything={everything}
        />
    </div>
  );
}

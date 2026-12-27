import { NoteLink } from "@/components/NoteLink";
import { Panel } from "@/components/Panel";
import { statValue } from "@/components/Tiles";
import { niceTicks } from "@/components/views/values";
import { readAiMonths, monthLabel, pickWorkFacts, type AiFigure, type AiMonth, type AiMonths } from "@/lib/aiMonths";
import { getNotes } from "@/lib/board";
import { joinClauses, seriesSummary } from "@/lib/chartSummary";
import { formatDate, formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";

import { percent as percentOf } from "./numbers";
import { FOOTNOTE } from "./parts";

const TITLE = "Changes with a visible AI marker per month";

/** "0%" for an empty month, not "0.0%". */
const percent = (share: number) => (share === 0 ? "0%" : percentOf(share));

/** The layers of the bars, the most frequent tool darkest: blue for data, one grey for the rest (dashboard/README.md). */
const LAYER = ["fill-chart-1", "fill-chart-1/65", "fill-chart-1/40", "fill-chart-1/20"] as const;
const LAYER_SWATCH = ["bg-chart-1", "bg-chart-1/65", "bg-chart-1/40", "bg-chart-1/20"] as const;
const REST = "fill-chart-5/60";

// Wide enough for two years of months; on a phone the chart scrolls inside the card, so its 11px labels stay readable.
const SIZE = { width: 640, height: 262 };
const MARGIN = { left: 36, right: 10 };
const BARS = { top: 22, height: 128 };
const SHARE = { top: 186, height: 46 };
const AXIS = SHARE.top + SHARE.height;
const TICK = "fill-muted-foreground text-[11px] tabular-nums";
const PLOT_LABEL = "fill-muted-foreground text-[11px]";
const PLOT_WIDTH = SIZE.width - MARGIN.left - MARGIN.right;

const FIGURE = "row-span-3 grid min-w-0 grid-rows-subgrid gap-y-0.5 border-l-2 border-border pl-3.5";
const FIGURE_VALUE = cn("m-0 whitespace-nowrap", statValue);

const shareText = (figure: AiFigure) => (figure.share !== null && figure.of !== null ? `${percent(figure.share)} of ${formatInt(figure.of)} merged changes` : "no merged change counted");
const toolList = (row: AiMonth) => row.byTool.map((entry) => `${entry.tool} ${formatInt(entry.count)}`).join(", ");

function tooltip(row: AiMonth, partial: boolean): string {
  const head = `${monthLabel(row.month)}${partial ? " (not over yet)" : ""}: ${formatInt(row.changes)} ${row.changes === 1 ? "change" : "changes"} with a visible AI marker`;
  const of = row.of !== null && row.share !== null ? ` of ${formatInt(row.of)} merged (${percent(row.share)})` : "";
  const tools = row.byTool.length > 0 ? `; ${toolList(row)}` : "";
  return `${head}${of}${tools}`;
}

/** Whole-number grid lines for the counts, as the quarter charts draw them. */
function countTicks(max: number): number[] {
  const ticks = niceTicks(0, Math.max(1, max), 3);
  if (ticks.every((tick) => Number.isInteger(tick))) return ticks;
  const step = Math.max(1, Math.ceil((ticks[1] ?? 1) - (ticks[0] ?? 0)));
  const whole: number[] = [];
  for (let value = 0; value < max + step; value += step) whole.push(value);
  return whole;
}

function Chart({ data }: { data: AiMonths }) {
  const { rows, partialLast } = data;
  const band = PLOT_WIDTH / rows.length;
  const center = (index: number) => MARGIN.left + (index + 0.5) * band;
  const barWidth = Math.max(2, band * 0.68);

  const counts = countTicks(Math.max(...rows.map((row) => row.changes)));
  const countMax = counts.at(-1) || 1;
  const barBottom = BARS.top + BARS.height;
  const yCount = (value: number) => barBottom - (value / countMax) * BARS.height;

  const shares = rows.map((row) => row.share).filter((share): share is number => share !== null);
  const shareTicks = niceTicks(0, Math.max(0.01, ...shares), 2);
  const shareMax = shareTicks.at(-1) || 1;
  const shareBottom = SHARE.top + SHARE.height;
  const yShare = (value: number) => shareBottom - (value / shareMax) * SHARE.height;
  const shareTick = (value: number) => `${Number((value * 100).toFixed(1)).toLocaleString("en-US")}%`;

  const years = new Map<string, number[]>();
  rows.forEach((row, index) => years.set(row.month.slice(0, 4), [...(years.get(row.month.slice(0, 4)) ?? []), index]));

  const first = rows[0];
  const last = rows.at(-1);
  const peak = rows.reduce((best, row) => (row.changes > best.changes ? row : best), rows[0] as AiMonth);
  const newest = data.newest;
  const label = [
    `${TITLE}, ${first ? monthLabel(first.month) : ""} to ${last ? monthLabel(last.month) : ""}`,
    `${formatInt(data.total)} marked changes in all`,
    `most in ${monthLabel(peak.month)} with ${formatInt(peak.changes)}`,
    newest ? `${formatInt(newest.changes)} in ${monthLabel(newest.month)}, ${shareText(newest)}` : "",
    partialLast && last ? `${monthLabel(last.month)} is not over: ${formatInt(last.changes)} so far` : "",
  ]
    .filter(Boolean)
    .join("; ");

  return (
    <div className="overflow-x-auto">
      <svg className="block h-auto w-full min-w-[34rem] overflow-visible" viewBox={`0 0 ${SIZE.width} ${SIZE.height}`} role="img" aria-label={label}>
        <text className={PLOT_LABEL} x={MARGIN.left} y={BARS.top - 10}>
          Marked changes
        </text>
        {counts.map((tick) => (
          <g key={`count:${tick}`}>
            <line className="stroke-border" x1={MARGIN.left} x2={SIZE.width - MARGIN.right} y1={yCount(tick)} y2={yCount(tick)} />
            <text className={TICK} x={MARGIN.left - 7} y={yCount(tick) + 3.5} textAnchor="end">
              {formatInt(tick)}
            </text>
          </g>
        ))}
        {rows.map((row, index) => {
          const partial = partialLast && index === rows.length - 1;
          const x = center(index) - barWidth / 2;
          if (row.changes === 0) return null;
          if (partial) {
            return (
              <rect
                key={row.month}
                className="fill-chart-1/15 stroke-chart-1 [stroke-dasharray:3_2]"
                x={x}
                y={yCount(row.changes)}
                width={barWidth}
                height={Math.max(0, barBottom - yCount(row.changes))}
                rx={1.5}
              />
            );
          }
          let base = 0;
          const parts = [...row.layers.map((value, layer) => ({ value, className: LAYER[layer] ?? REST })), { value: row.rest, className: REST }];
          return (
            <g key={row.month}>
              {parts.map((part, layer) => {
                if (part.value <= 0) return null;
                const top = yCount(base + part.value);
                const bottom = yCount(base);
                base += part.value;
                return <rect key={layer} className={part.className} x={x} y={top} width={barWidth} height={Math.max(0, bottom - top)} />;
              })}
            </g>
          );
        })}

        <text className={PLOT_LABEL} x={MARGIN.left} y={SHARE.top - 10}>
          Share of the merged changes of the month
        </text>
        {shareTicks.map((tick) => (
          <g key={`share:${tick}`}>
            <line className="stroke-border" x1={MARGIN.left} x2={SIZE.width - MARGIN.right} y1={yShare(tick)} y2={yShare(tick)} />
            <text className={TICK} x={MARGIN.left - 7} y={yShare(tick) + 3.5} textAnchor="end">
              {shareTick(tick)}
            </text>
          </g>
        ))}
        {rows.slice(1).map((row, offset) => {
          const before = rows[offset];
          if (!before || before.share === null || row.share === null) return null;
          const partial = partialLast && offset + 1 === rows.length - 1;
          return (
            <line
              key={`line:${row.month}`}
              className={cn("stroke-chart-1 [stroke-linecap:round] [stroke-width:2]", partial && "[stroke-dasharray:3_4]")}
              x1={center(offset)}
              y1={yShare(before.share)}
              x2={center(offset + 1)}
              y2={yShare(row.share)}
            />
          );
        })}
        {rows.map((row, index) =>
          row.share === null ? null : (
            <circle
              key={`dot:${row.month}`}
              className={partialLast && index === rows.length - 1 ? "fill-card stroke-chart-1 [stroke-width:1.5]" : "fill-chart-1"}
              cx={center(index)}
              cy={yShare(row.share)}
              r={partialLast && index === rows.length - 1 ? 3.5 : 2.5}
            />
          ),
        )}

        {[...years].map(([year, indexes], position) => {
          const start = indexes[0] ?? 0;
          const end = indexes.at(-1) ?? start;
          const edge = MARGIN.left + start * band;
          return (
            <g key={year}>
              {position > 0 ? <line className="stroke-border-strong" x1={edge} x2={edge} y1={AXIS} y2={AXIS + 4} /> : null}
              <text className={TICK} x={(center(start) + center(end)) / 2} y={AXIS + 15} textAnchor="middle">
                {indexes.length >= 3 || years.size === 1 ? year : `'${year.slice(2)}`}
              </text>
            </g>
          );
        })}

        {rows.map((row, index) => (
          <rect key={`hit:${row.month}`} className="fill-transparent hover:fill-chart-1/10" x={MARGIN.left + index * band} y={BARS.top} width={band} height={AXIS - BARS.top}>
            <title>{tooltip(row, partialLast && index === rows.length - 1)}</title>
          </rect>
        ))}
      </svg>
    </div>
  );
}

/**
 * How many merged changes carried a visible AI marker in each month, by tool, and their share of the month
 * (feature 14, docs/adr/0328). Deterministic: counted by the thinker work.facts. No note, or a note without
 * an "ai" block (the board has no change.ai_signal note), draws nothing.
 */
export async function AiMonthsPanel({ repo }: { repo: string }) {
  const note = pickWorkFacts(await getNotes(repo, "work.facts"));
  const data = note ? readAiMonths(note.payload) : null;
  if (!note || !data || data.rows.length === 0) return null;

  const { newest, earlier, top, rows, partialLast, tools, restTools } = data;
  const first = rows[0];
  const last = rows.at(-1);
  const partialRow = partialLast ? last : undefined;
  const full = partialLast ? rows.slice(0, -1) : rows;

  // What Checky reads of the chart: the marked changes of the full months, the newest share and the month not over yet.
  const checkyData = joinClauses([
    seriesSummary("Marked changes per month", full.map((row) => ({ at: monthLabel(row.month), value: row.changes })), formatInt, "in"),
    newest && newest.share !== null ? `${percent(newest.share)} of the merged changes in ${monthLabel(newest.month)}` : "",
    top ? `${top.tool} on ${percent(top.share)} of all markers` : "",
    partialRow ? `${monthLabel(partialRow.month)} so far: ${formatInt(partialRow.changes)}, partial` : "",
  ]);

  const figures: { id: string; value: string; label: string; detail: string }[] = [];
  if (newest) figures.push({ id: "newest", value: formatInt(newest.changes), label: `Marked changes in ${monthLabel(newest.month)}`, detail: `${shareText(newest)}, the newest full month` });
  if (earlier) {
    figures.push({
      id: "earlier",
      value: formatInt(earlier.changes),
      label: earlier.yearBefore ? `Twelve months earlier, in ${monthLabel(earlier.month)}` : `In ${monthLabel(earlier.month)}, the first month with a marker`,
      detail: shareText(earlier),
    });
  }
  if (top) figures.push({ id: "top", value: percent(top.share), label: `${top.tool}, the most frequent tool`, detail: `${formatInt(top.count)} of ${formatInt(top.markers)} marked changes` });

  return (
    <Panel
      data-checky-sources={note.id}
      title={TITLE}
      description={first && last ? `${monthLabel(first.month)} to ${monthLabel(last.month)}, from the first marked change` : "from the first marked change"}
      info={
        <>
          Merged changes per calendar month (UTC, by the date of the merge) that carry a visible AI marker: a tool credit or a recognised AI account in a commit or pull request. A change with
          markers of more than one tool counts once, under its first tool. The line is the share of all changes merged in that month. First marked change: {formatDate(data.first) || data.first}.
        </>
      }
      id="marker-months"
      level={3}
      bodyClassName="gap-5"
    >
      {figures.length > 0 ? (
        <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(min(100%,13rem),1fr))] gap-x-8 gap-y-5">
          {figures.map((figure) => (
            <div key={figure.id} className={FIGURE}>
              <dd className={FIGURE_VALUE}>{figure.value}</dd>
              <dt className="text-sm leading-snug font-medium text-foreground">{figure.label}</dt>
              <dd className="m-0 text-xs text-muted-foreground tabular-nums">{figure.detail}</dd>
            </div>
          ))}
        </dl>
      ) : null}

      <figure className="m-0 flex min-w-0 flex-col gap-2" data-checky-data={checkyData}>
        <Chart data={data} />
        <figcaption className="flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground [&>span]:inline-flex [&>span]:items-center [&>span]:gap-2">
          {tools.map((tool, index) => (
            <span key={tool}>
              <i className={cn("block size-2.5 rounded-sm", LAYER_SWATCH[index])} />
              {tool}
            </span>
          ))}
          {restTools > 0 || rows.some((row) => row.rest > 0) ? (
            <span>
              <i className="block size-2.5 rounded-sm bg-chart-5/60" />
              {restTools > 0 ? `${formatInt(restTools)} other ${restTools === 1 ? "tool" : "tools"}` : "no tool named"}
            </span>
          ) : null}
          <span>
            <i className="block h-0 w-3 border-t-2 border-chart-1" />
            share of the merged changes
          </span>
          {partialRow ? (
            <span>
              <i className="block size-2.5 rounded-sm border border-dashed border-chart-1 bg-chart-1/15" />
              {monthLabel(partialRow.month)} is not over
            </span>
          ) : null}
        </figcaption>
      </figure>

      <div className="flex flex-col gap-2.5">
        <p className={FOOTNOTE}>A visible AI marker is a lower bound: a change without one may still involve an AI tool, and many changes made with an AI tool carry none.</p>
        <p className="text-[13px]">
          <NoteLink repo={repo} id={note.id} title={`Open the note ${note.id} with its trace`}>
            Source note
          </NoteLink>
        </p>
      </div>
    </Panel>
  );
}

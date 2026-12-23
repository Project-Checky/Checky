import { Fold } from "@/components/Fold";
import { Panel } from "@/components/Panel";
import { statValue } from "@/components/Tiles";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { niceTicks } from "@/components/views/values";
import { getNotes } from "@/lib/board";
import { monthOf } from "@/lib/cohort";
import { formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";
import { bugShare, compareAtCutoff, kindTotals, mixLabel, mixSummary, monthLabel, OTHER, parseWorkMix, sharePercent, type MixComparison, type MixRow, type WorkMix } from "@/lib/workMix";

import { FOOTNOTE } from "./parts";

const TITLE = "What the merged changes were";

// A small ordered set of the chart tokens, the data blue first, then ink, then the pale blue; "other" stays quiet grey.
// Spelled out so Tailwind sees every class.
const FILLS = ["fill-chart-1", "fill-chart-1/55", "fill-chart-1/25", "fill-chart-3", "fill-chart-3/50", "fill-chart-2"] as const;
const SWATCHES = ["bg-chart-1", "bg-chart-1/55", "bg-chart-1/25", "bg-chart-3", "bg-chart-3/50", "bg-chart-2"] as const;
const OTHER_FILL = "fill-chart-5/35";
const OTHER_SWATCH = "bg-chart-5/35";

const fillOf = (kind: string, index: number) => (kind === OTHER ? OTHER_FILL : (FILLS[index] ?? OTHER_FILL));
const swatchOf = (kind: string, index: number) => (kind === OTHER ? OTHER_SWATCH : (SWATCHES[index] ?? OTHER_SWATCH));

// Wide enough for four years of months at a readable bar width; the svg scales down on a phone.
const WIDTH = 680;
const MARGIN = { top: 22, right: 10, left: 40 };
const BARS = 170;
const AXIS = 22;
const STRIP = 44;
const STRIP_GAP = 14;
const TICK = "fill-muted-foreground text-[11px] tabular-nums";
const FIGURE_VALUE = cn("m-0 whitespace-nowrap", statValue);

/** Where the cutoff date falls on the band axis of the months, or null outside them. */
function cutoffX(rows: readonly MixRow[], cutoff: string, band: number): number | null {
  const match = /^(\d{4})-(\d{2})-?(\d{2})?/.exec(cutoff);
  if (!match) return null;
  const index = rows.findIndex((row) => row.month === `${match[1]}-${match[2]}`);
  if (index < 0) return null;
  const days = new Date(Date.UTC(Number(match[1]), Number(match[2]), 0)).getUTCDate();
  const day = Number(match[3] ?? 1);
  return MARGIN.left + (index + (day - 1) / days) * band;
}

function tooltip(mix: WorkMix, row: MixRow): string {
  const parts = mix.kinds.filter((kind) => (row.counts[kind] ?? 0) > 0).map((kind) => `${kind} ${formatInt(row.counts[kind] ?? 0)}`);
  const share = bugShare(row);
  const bugs = share !== null ? `; bug fixes ${formatInt(row.bugFixes ?? 0)} (${sharePercent(share)})` : "";
  return `${monthLabel(row.month)}: ${formatInt(row.changes)} merged changes${parts.length > 0 ? `, ${parts.join(", ")}` : ""}${bugs}`;
}

function MixChart({ mix, cutoff }: { mix: WorkMix; cutoff: string }) {
  const rows = mix.rows;
  const shares = rows.map(bugShare);
  const withStrip = mix.bugsMeasured && shares.some((share) => share !== null);
  const plotWidth = WIDTH - MARGIN.left - MARGIN.right;
  const band = plotWidth / rows.length;
  const barsBottom = MARGIN.top + BARS;
  const stripTop = barsBottom + AXIS + STRIP_GAP;
  const height = withStrip ? stripTop + STRIP + 4 : barsBottom + AXIS;

  const ticks = niceTicks(0, Math.max(...rows.map((row) => row.changes)), 3).filter((tick) => Number.isInteger(tick));
  const yMax = ticks.at(-1) || 1;
  const y = (value: number) => barsBottom - (value / yMax) * BARS;
  const stripMax = niceTicks(0, Math.max(0, ...shares.filter((share): share is number => share !== null)), 2).at(-1) || 1;
  const yStrip = (share: number) => stripTop + STRIP - (share / stripMax) * STRIP;
  const center = (index: number) => MARGIN.left + (index + 0.5) * band;
  const at = cutoffX(rows, cutoff, band);

  const years = new Map<string, number[]>();
  rows.forEach((row, index) => years.set(row.month.slice(0, 4), [...(years.get(row.month.slice(0, 4)) ?? []), index]));

  return (
    <svg className="block h-auto w-full overflow-visible" viewBox={`0 0 ${WIDTH} ${height}`} role="img" aria-label={mixLabel(mix)}>
      {ticks.map((tick) => (
        <g key={tick}>
          <line className="stroke-border" x1={MARGIN.left} x2={WIDTH - MARGIN.right} y1={y(tick)} y2={y(tick)} />
          <text className={TICK} x={MARGIN.left - 7} y={y(tick) + 3.5} textAnchor="end">
            {formatInt(tick)}
          </text>
        </g>
      ))}
      {[...years].map(([year, indexes], position) => {
        const start = indexes[0] ?? 0;
        const end = indexes.at(-1) ?? start;
        const edge = MARGIN.left + start * band;
        return (
          <g key={year}>
            {position > 0 ? <line className="stroke-border-strong" x1={edge} x2={edge} y1={barsBottom} y2={barsBottom + 4} /> : null}
            {/* A year with a single month at the edge has no room for its label. */}
            {indexes.length >= 3 ? (
              <text className={TICK} x={(center(start) + center(end)) / 2} y={barsBottom + 15} textAnchor="middle">
                {year}
              </text>
            ) : null}
          </g>
        );
      })}

      {rows.map((row, index) => {
        let top = barsBottom;
        return (
          <g key={row.month}>
            {mix.kinds.map((kind, kindIndex) => {
              const value = row.counts[kind] ?? 0;
              if (value <= 0) return null;
              const h = (value / yMax) * BARS;
              top -= h;
              return <rect key={kind} className={fillOf(kind, kindIndex)} x={center(index) - band * 0.36} y={top} width={band * 0.72} height={h} />;
            })}
          </g>
        );
      })}

      {withStrip ? (
        <g>
          <line className="stroke-border" x1={MARGIN.left} x2={WIDTH - MARGIN.right} y1={yStrip(0)} y2={yStrip(0)} />
          <line className="stroke-border [stroke-dasharray:2_3]" x1={MARGIN.left} x2={WIDTH - MARGIN.right} y1={yStrip(stripMax)} y2={yStrip(stripMax)} />
          <text className={TICK} x={MARGIN.left - 7} y={yStrip(0) + 3.5} textAnchor="end">
            0%
          </text>
          <text className={TICK} x={MARGIN.left - 7} y={yStrip(stripMax) + 3.5} textAnchor="end">
            {sharePercent(stripMax)}
          </text>
          <text className="fill-muted-foreground text-[11px]" x={MARGIN.left} y={stripTop - 5}>
            bug fixes, share of the month
          </text>
          {shares.slice(1).map((share, offset) => {
            const previous = shares[offset];
            if (share === null || previous === null || previous === undefined) return null;
            return <line key={rows[offset + 1]?.month} className="stroke-foreground [stroke-linecap:round] [stroke-width:1.5]" x1={center(offset)} y1={yStrip(previous)} x2={center(offset + 1)} y2={yStrip(share)} />;
          })}
          {shares.map((share, index) =>
            share === null || (shares[index - 1] ?? null) !== null || (shares[index + 1] ?? null) !== null ? null : (
              <circle key={rows[index]?.month} className="fill-foreground" cx={center(index)} cy={yStrip(share)} r={1.75} />
            ),
          )}
        </g>
      ) : null}

      {at !== null ? (
        <g>
          <line className="stroke-faint [stroke-dasharray:3_3]" x1={at} x2={at} y1={MARGIN.top - 4} y2={withStrip ? stripTop + STRIP : barsBottom} />
          <text className="fill-muted-foreground text-[11px]" x={at + 4} y={MARGIN.top - 4}>
            cutoff
          </text>
        </g>
      ) : null}

      {rows.map((row, index) => (
        <rect key={`hit:${row.month}`} className="fill-transparent hover:fill-chart-1/10" x={MARGIN.left + index * band} y={MARGIN.top} width={band} height={(withStrip ? stripTop + STRIP : barsBottom) - MARGIN.top}>
          <title>{tooltip(mix, row)}</title>
        </rect>
      ))}
    </svg>
  );
}

function Figures({ comparison }: { comparison: MixComparison }) {
  // Full month names, as the page names the cutoff month in its title and headline.
  const month = monthOf(comparison.cutoffMonth);
  const { before, from } = comparison.changes;
  const figures: { id: string; value: string; label: string; detail: string }[] = [];
  const largest = comparison.largest;
  if (largest && largest.share.before !== null && largest.share.from !== null) {
    figures.push({
      id: "largest",
      value: sharePercent(largest.share.from),
      label: `${largest.kind}, share of the merged changes from ${month}`,
      detail: `${sharePercent(largest.share.before)} before, the largest kind over the whole history`,
    });
  }
  const bugs = comparison.bugs;
  if (bugs && bugs.before !== null && bugs.from !== null) {
    figures.push({ id: "bugs", value: sharePercent(bugs.from), label: `Bug fixes, share of the merged changes from ${month}`, detail: `${sharePercent(bugs.before)} before` });
  }
  if (figures.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <dl className="m-0 grid grid-cols-[repeat(auto-fit,minmax(min(100%,13rem),1fr))] gap-x-8 gap-y-5">
        {figures.map((figure) => (
          <div key={figure.id} className="flex min-w-0 flex-col gap-1">
            <dd className={FIGURE_VALUE}>{figure.value}</dd>
            <dt className="text-sm leading-snug font-medium text-foreground">{figure.label}</dt>
            <dd className="m-0 text-xs text-muted-foreground tabular-nums">{figure.detail}</dd>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground tabular-nums">
        {formatInt(before)} merged changes before {month}, {formatInt(from)} from {month} on.
      </p>
    </div>
  );
}

/**
 * What the merged changes were, per month, from the work.facts note: one layer per kind, the share of bug
 * fixes under it, and the months before the cutoff against those from it. Measured throughout; no note,
 * or a repository where no kind could be read, draws nothing.
 */
export async function WorkMixPanel({ repo, cutoff }: { repo: string; cutoff: string }) {
  const notes = await getNotes(repo, "work.facts");
  const note = notes.find((entry) => entry.frame === "repo") ?? notes[0];
  const mix = note ? parseWorkMix(note.payload) : null;
  if (!note || !mix) return null;

  const comparison = compareAtCutoff(mix, cutoff);
  const totals = kindTotals(mix);
  const first = mix.rows[0];
  const last = mix.rows.at(-1);
  const hasStrip = mix.bugsMeasured && mix.rows.some((row) => bugShare(row) !== null);
  const cutoffShown = cutoff && first && last && cutoff.slice(0, 7) >= first.month && cutoff.slice(0, 7) <= last.month;

  return (
    <Panel
      title={TITLE}
      description={first && last ? `merged changes per month by ${mix.by === "label" ? "label" : "title prefix"}, ${monthLabel(first.month)} to ${monthLabel(last.month)}` : "merged changes per month"}
      info={
        <>
          Every change merged in a month, sorted into a kind by {mix.by === "label" ? "its label" : "the prefix of its title"}. The six most frequent kinds are named, the rest is
          &quot;other&quot;. The figures set the months before the month of the cutoff against the months from it on. This counts what the changes say they are, not what they changed.
        </>
      }
      id="work-mix"
      level={3}
      data-checky-sources={note.id}
      bodyClassName="gap-4"
    >
      <figure className="m-0 flex min-w-0 flex-col gap-2" data-checky-data={mixSummary(mix, comparison)}>
        <MixChart mix={mix} cutoff={cutoff} />
        <figcaption className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground [&>span]:inline-flex [&>span]:items-center [&>span]:gap-2">
          {totals.map((entry, index) => (
            <span key={entry.kind}>
              <i className={cn("block size-2.5 rounded-sm", swatchOf(entry.kind, index))} />
              {entry.kind} <span className="text-faint tabular-nums">{sharePercent(entry.share)}</span>
            </span>
          ))}
          {hasStrip ? (
            <span>
              <i className="block h-0 w-3 border-t-[1.5px] border-foreground" />
              share of bug fixes
            </span>
          ) : null}
          {cutoffShown ? (
            <span>
              <i className="mx-1 block h-3 w-0 border-l border-dashed border-faint" />
              cutoff {cutoff}
            </span>
          ) : null}
        </figcaption>
      </figure>

      {comparison ? <Figures comparison={comparison} /> : null}

      <Fold summary="Show the data" count={mix.rows.length} className="text-[13px]" contentClassName="mt-2">
        <Table className="text-[13px]">
          <TableHeader>
            <TableRow>
              <TableHead scope="col" className="pl-0">
                Month
              </TableHead>
              <TableHead scope="col" className="text-right">
                Merged
              </TableHead>
              {mix.kinds.map((kind) => (
                <TableHead key={kind} scope="col" className="text-right">
                  {kind}
                </TableHead>
              ))}
              {mix.bugsMeasured ? (
                <TableHead scope="col" className="text-right last:pr-0">
                  Bug fixes
                </TableHead>
              ) : null}
            </TableRow>
          </TableHeader>
          <TableBody>
            {mix.rows.map((row) => (
              <TableRow key={row.month}>
                <TableCell className="pl-0 tabular-nums">{monthLabel(row.month)}</TableCell>
                <TableCell className="text-right tabular-nums">{formatInt(row.changes)}</TableCell>
                {mix.kinds.map((kind) => (
                  <TableCell key={kind} className="text-right tabular-nums">
                    {formatInt(row.counts[kind] ?? 0)}
                  </TableCell>
                ))}
                {mix.bugsMeasured ? <TableCell className="text-right tabular-nums last:pr-0">{row.bugFixes === null ? <span className="text-faint">none</span> : formatInt(row.bugFixes)}</TableCell> : null}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Fold>

      {mix.rule || mix.bugRule ? <p className={FOOTNOTE}>{[mix.rule, mix.bugRule].filter(Boolean).join(" ")}</p> : null}
    </Panel>
  );
}

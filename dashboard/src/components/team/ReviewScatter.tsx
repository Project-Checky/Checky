import { Panel } from "@/components/Panel";
import { statValue } from "@/components/Tiles";
import { subTitle } from "@/components/type";
import { getNotes } from "@/lib/board";
import { sourcesAttr } from "@/lib/checkySources";
import { formatDate, formatInt } from "@/lib/format";
import { formatMinutes } from "@/lib/reviewDepth";
import {
  bucketsLabel,
  commentScale,
  commentTicks,
  lineScale,
  lineTicks,
  pickFlowFacts,
  reviewSummary,
  scatterLabel,
  shortLines,
  thinShare,
  toReviewFacts,
  type ReviewFacts,
  type ReviewPoint,
} from "@/lib/reviewScatter";
import { cn } from "@/lib/utils";

// "Size and review of every pull request" on the Team page: one dot per merged pull request of people in the twelve
// months up to the newest merge, from the field "reviews" of the flow.facts note. A dot has no number, title or
// author and no link, so the chart names nobody (docs/adr/0314, 0326). Without the note or the field the panel is
// not drawn: an export from before the thinker ran, or a repository without review records.

const SIZE = { width: 640, height: 300 };
const MARGIN = { top: 14, right: 16, bottom: 44, left: 48 };
const PLOT = { width: SIZE.width - MARGIN.left - MARGIN.right, height: SIZE.height - MARGIN.top - MARGIN.bottom };

const minutesText = (point: ReviewPoint) => (point.minutes === null ? "" : `, merged after ${formatMinutes(point.minutes)}`);
const dotTitle = (point: ReviewPoint) =>
  `${formatInt(point.lines)} changed lines, ${formatInt(point.comments)} review ${point.comments === 1 ? "comment" : "comments"}${minutesText(point)}${point.thin ? ", thinly reviewed" : ""}`;

function Scatter({ facts }: { facts: ReviewFacts }) {
  const { points } = facts;
  const xTicks = lineTicks(Math.max(0, ...points.map((point) => point.lines)));
  const yTicks = commentTicks(Math.max(0, ...points.map((point) => point.comments)));
  const xTop = lineScale(xTicks.at(-1) ?? 10) || 1;
  const yTop = commentScale(yTicks.at(-1) ?? 1) || 1;
  const x = (lines: number) => MARGIN.left + (lineScale(lines) / xTop) * PLOT.width;
  const y = (comments: number) => MARGIN.top + PLOT.height - (commentScale(comments) / yTop) * PLOT.height;
  // The thin ones on top, so the warning dots are never hidden under the blue ones.
  const ordered = [...points.filter((point) => !point.thin), ...points.filter((point) => point.thin)];

  return (
    // Below about 480px the 11px labels would shrink out of reading size, so the picture scrolls instead.
    <div className="overflow-x-auto">
      <svg viewBox={`0 0 ${SIZE.width} ${SIZE.height}`} className="block h-auto w-full max-w-[760px] min-w-[480px]" role="img" aria-label={scatterLabel(facts)}>
        {yTicks.map((tick) => (
          <g key={`y${tick}`}>
            <line x1={MARGIN.left} x2={MARGIN.left + PLOT.width} y1={y(tick)} y2={y(tick)} className={cn(tick === 0 ? "stroke-border-strong" : "stroke-border")} />
            <text x={MARGIN.left - 8} y={y(tick) + 4} textAnchor="end" className="fill-muted-foreground text-[11px] tabular-nums">
              {formatInt(tick)}
            </text>
          </g>
        ))}
        {xTicks.map((tick) => (
          <g key={`x${tick}`}>
            <line x1={x(tick)} x2={x(tick)} y1={MARGIN.top} y2={MARGIN.top + PLOT.height} className="stroke-border [stroke-dasharray:3_3]" />
            <text x={x(tick)} y={MARGIN.top + PLOT.height + 16} textAnchor="middle" className="fill-muted-foreground text-[11px] tabular-nums">
              {shortLines(tick)}
            </text>
          </g>
        ))}
        <text x={MARGIN.left + PLOT.width / 2} y={SIZE.height - 6} textAnchor="middle" className="fill-muted-foreground text-[11px]">
          changed lines (log scale)
        </text>
        <text transform={`translate(12 ${MARGIN.top + PLOT.height / 2}) rotate(-90)`} textAnchor="middle" className="fill-muted-foreground text-[11px]">
          review comments (square root)
        </text>
        {ordered.map((point, index) => (
          <circle
            key={index}
            cx={x(point.lines)}
            cy={y(point.comments)}
            r={point.thin ? 3.75 : 3.25}
            className={point.thin ? "fill-warning-strong/85 stroke-card [stroke-width:0.75]" : "fill-chart-1/25"}
          >
            <title>{dotTitle(point)}</title>
          </circle>
        ))}
      </svg>
    </div>
  );
}

function MergeBars({ facts }: { facts: ReviewFacts }) {
  const top = Math.max(1, ...facts.buckets.map((bucket) => bucket.prs));
  return (
    <div role="img" aria-label={bucketsLabel(facts)} className="flex min-w-0 flex-col gap-2">
      {facts.buckets.map((bucket) => {
        const share = bucket.prs / top;
        return (
          <div key={bucket.label} aria-hidden="true" className="grid min-w-0 grid-cols-[minmax(0,6.5rem)_minmax(2rem,1fr)_auto] items-center gap-x-2.5 text-[13px]">
            <span className="truncate text-muted-foreground">{bucket.label}</span>
            <span className="block h-2 overflow-hidden rounded-full bg-muted">
              <i className={cn("block h-full rounded-full bg-chart-1", share > 0 && "min-w-0.5")} style={{ width: `${(share * 100).toFixed(2)}%` }} />
            </span>
            <span className="shrink-0 font-medium text-foreground tabular-nums">{formatInt(bucket.prs)}</span>
          </div>
        );
      })}
    </div>
  );
}

function Figure({ label, value, hint, warn = false }: { label: string; value: string; hint?: string; warn?: boolean }) {
  return (
    <dl className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className={cn(statValue, warn && "text-warning")}>{value}</dd>
      {hint ? <dd className="text-sm text-muted-foreground">{hint}</dd> : null}
    </dl>
  );
}

export async function ReviewScatter({ repo }: { repo: string }) {
  const facts = toReviewFacts(pickFlowFacts(await getNotes(repo, "flow.facts")));
  if (!facts || facts.prs === 0) return null;
  const span = facts.from && facts.to ? `${formatDate(facts.from)} to ${formatDate(facts.to)}` : `the ${facts.months} months up to the newest merge`;
  const timed = facts.buckets.length > 0 || facts.median !== null || facts.p90 !== null;

  return (
    <Panel
      title="Size and review of every pull request"
      description={`Merged pull requests of people with a review record, ${span}`}
      info="Changed lines are drawn on a log scale, so small and large changes both have room. Review comments are the inline comments of people, on a square-root scale, so 0 has its place and a few long discussions do not squeeze the rest. The flow.facts note marks a pull request as thinly reviewed. Bots are left out."
      id="pull-request-reviews"
      data-checky-sources={sourcesAttr(facts.note.id)}
      bodyClassName="gap-4"
    >
      <div className="flex flex-wrap gap-x-10 gap-y-4">
        <Figure label="Pull requests" value={formatInt(facts.prs)} hint="merged, with a review record" />
        <Figure label="Thinly reviewed" value={formatInt(facts.thin)} hint={`${thinShare(facts)} of them`} warn={facts.thin > 0} />
        {facts.median !== null ? <Figure label="Median time to merge" value={formatMinutes(facts.median)} hint="from opening" /> : null}
        {facts.p90 !== null ? <Figure label="90th percentile" value={formatMinutes(facts.p90)} hint="9 in 10 merged faster" /> : null}
      </div>
      <figure className="m-0 flex min-w-0 flex-col gap-4 xl:flex-row xl:items-start xl:gap-10" data-checky-data={reviewSummary(facts)}>
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          {facts.points.length > 0 ? <Scatter facts={facts} /> : <p className="text-sm text-muted-foreground">No pull request with its size in the note.</p>}
          <p className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5">
              <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
                <circle className="fill-chart-1/40" cx="5" cy="5" r="3.5" />
              </svg>
              a pull request; darker where many overlap
            </span>
            <span className="inline-flex items-center gap-1.5">
              <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
                <circle className="fill-warning-strong" cx="5" cy="5" r="3.75" />
              </svg>
              thinly reviewed
            </span>
          </p>
        </div>
        {timed ? (
          <div className="flex min-w-0 flex-col gap-2 xl:w-80 xl:shrink-0">
            <h3 className={subTitle}>Time from opening to merge</h3>
            {facts.buckets.length > 0 ? <MergeBars facts={facts} /> : null}
          </div>
        ) : null}
      </figure>
      <p className="max-w-[72ch] text-[13px] text-muted-foreground">One dot is one merged pull request. It names nobody and links nowhere. Point at a dot for its lines, comments and time to merge.</p>
    </Panel>
  );
}

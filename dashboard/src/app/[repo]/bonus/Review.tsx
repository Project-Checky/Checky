import { AppLink } from "@/components/AppLink";
import { Fold } from "@/components/Fold";
import { Panel } from "@/components/Panel";
import { surfaceInset } from "@/components/surface";
import { QuarterChart, type QuarterFigure, type QuarterPoint } from "@/components/QuarterChart";
import { ThinkerTypeChip } from "@/components/ThinkerChip";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatNumber } from "@/components/views/values";
import { offSentence } from "@/lib/features";
import type { Finding } from "@/lib/findings";
import { num, type Dict } from "@/lib/payload";
import { formatDate, formatInt, formatPercent } from "@/lib/format";
import type { SwitchedOff } from "@/lib/types";
import { findingHref, findingsHref } from "@/lib/links";
import { comparedQuarters, formatMinutes, formatQuarter, movement, type ReviewBlock, type ReviewQuarter } from "@/lib/reviewDepth";
import { cn } from "@/lib/utils";

import { FOOTNOTE, Lead } from "./parts";

const TITLE = "Review of merged pull requests";
const RATE = "Review comments per 100 changed lines";

/** The thin_review findings of the head snapshot, for the line under the charts. */
export interface ThinFindings {
  /** Label of the snapshot the findings belong to. */
  snapshot: string;
  /** Ranked first, then unranked. */
  findings: readonly Finding[];
  /** Label of the earlier snapshot when the detector found nothing there, so every finding here is new. */
  newSince: string;
  /** Ranked findings of all detectors at that snapshot, for "rank 6 of 9". */
  rankedTotal: number;
}

const rate = (value: number) => value.toLocaleString("en-US", { minimumFractionDigits: value < 10 && value !== 0 ? 2 : 0, maximumFractionDigits: 2 });
const count = (value: number) => formatInt(value);
// Grid lines of a small share fall between whole percents (2.5%), which the rounded value format would misstate.
const percentTick = (value: number) => `${Number((value * 100).toFixed(1)).toLocaleString("en-US")}%`;
const cell = (value: number | null, format: (value: number) => string) => (value === null ? <span className="text-faint">none</span> : format(value));

/** "rose from 17% to 36%", "stayed at about 17%": a share moves in points, so both ends are named. */
function shareMovement(before: number, after: number): string {
  if (formatPercent(before) === formatPercent(after)) return `stayed at about ${formatPercent(after)}`;
  return `${after > before ? "rose" : "fell"} from ${formatPercent(before)} to ${formatPercent(after)}`;
}

/** The sentences over the charts, from the data: they compare the first and the last full quarter. */
function headline(quarters: readonly ReviewQuarter[]): { sentence: string; detail: string } | null {
  const compared = comparedQuarters(quarters);
  if (!compared) return null;
  const { first, last } = compared;
  const sentences = [
    `Merged pull requests ${movement(first.merged ?? 0, last.merged ?? 0, count)}.`,
    `Review comments per 100 changed lines ${movement(first.commentsPer100 ?? 0, last.commentsPer100 ?? 0, rate)}.`,
  ];
  if (first.shareThin !== null && last.shareThin !== null) sentences.push(`The share thinly reviewed ${shareMovement(first.shareThin, last.shareThin)}.`);
  return {
    sentence: sentences.join(" "),
    detail: `${formatQuarter(first.quarter)} against ${formatQuarter(last.quarter)}, the first and last full quarters with pull requests.`,
  };
}

/** "+65%", "-59%", "about level": the change of a count or a rate between the compared quarters, for the line over a chart. */
function relativeChange(before: number, after: number): string {
  if (before === 0) return after === 0 ? "still zero" : "up from zero";
  const relative = (after - before) / Math.abs(before);
  if (Math.abs(relative) < 0.05) return "about level";
  const rounded = Math.round(relative * 100);
  return `${rounded > 0 ? "+" : ""}${rounded}%`;
}

/** The value of the last compared quarter and how it moved, as the drift charts show it over each small chart. */
function figure(
  compared: ReturnType<typeof comparedQuarters>,
  value: (quarter: ReviewQuarter) => number | null,
  format: (value: number) => string,
  share = false,
): QuarterFigure | undefined {
  if (!compared) return undefined;
  const before = value(compared.first);
  const after = value(compared.last);
  if (before === null || after === null) return undefined;
  const since = formatQuarter(compared.first.quarter);
  let change: string;
  if (!share) change = `${relativeChange(before, after)} since ${since}`;
  else if (formatPercent(before) === formatPercent(after)) change = `about the same as in ${since}`;
  else change = `${after > before ? "up" : "down"} from ${formatPercent(before)} in ${since}`;
  return { value: format(after), at: formatQuarter(compared.last.quarter), change };
}

const points = (quarters: readonly ReviewQuarter[], value: (quarter: ReviewQuarter) => number | null): QuarterPoint[] =>
  quarters.map((quarter) => ({ quarter: quarter.quarter, from: quarter.from, to: quarter.to, partial: quarter.partial, value: value(quarter) }));

const COLUMNS: readonly { header: string; value: (quarter: ReviewQuarter) => number | null; format: (value: number) => string }[] = [
  { header: "Pull requests merged", value: (quarter) => quarter.merged, format: count },
  { header: "Changed lines", value: (quarter) => quarter.changedLines, format: count },
  { header: "Review comments", value: (quarter) => quarter.reviewComments, format: count },
  { header: "Per 100 lines", value: (quarter) => quarter.commentsPer100, format: rate },
  { header: "Thinly reviewed", value: (quarter) => quarter.shareThin, format: formatPercent },
  { header: "Without approval", value: (quarter) => quarter.shareWithoutApproval, format: formatPercent },
  { header: "Merged by the author", value: (quarter) => quarter.shareSelfMerged, format: formatPercent },
  { header: "Median time to merge", value: (quarter) => quarter.medianMinutesToMerge, format: formatMinutes },
  { header: "Bot pull requests", value: (quarter) => quarter.botPullRequests, format: count },
];

function FindingLine({ repo, thin }: { repo: string; thin: ThinFindings }) {
  const top = thin.findings[0];
  if (!top) {
    return (
      <p className="border-t pt-3 text-sm text-muted-foreground">
        No <span className="font-mono">thin_review</span> finding at {thin.snapshot}: no module with a high fan-in took mostly thinly reviewed lines.
      </p>
    );
  }
  const more = thin.findings.length - 1;
  const lead = [thin.newSince ? "New finding" : "Finding", top.rank !== null ? `rank ${top.rank}${thin.rankedTotal > 0 ? ` of ${formatInt(thin.rankedTotal)}` : ""}` : null].filter(Boolean).join(", ");
  return (
    <p className="flex flex-wrap items-baseline gap-x-2 gap-y-1 border-t pt-3 text-[13px]">
      <span className="whitespace-nowrap text-muted-foreground">{lead}:</span>
      <AppLink href={findingHref(repo, top.id)} className="min-w-0 [overflow-wrap:anywhere]">
        {top.title}
      </AppLink>
      <ThinkerTypeChip type="deterministic" />
      {more > 0 ? (
        <AppLink href={findingsHref(repo, { snapshot: thin.snapshot, detector: "thin_review" })} className="whitespace-nowrap">
          and {plural(more, "more")}
        </AppLink>
      ) : null}
    </p>
  );
}

const plural = (value: number, word: string) => `${formatInt(value)} ${word}`;

interface ReviewTrendProps {
  repo: string;
  review: ReviewBlock | null;
  cutoff: string;
  thin: ThinFindings;
  /** Set when the feature that measures the reviews does not run. */
  off: SwitchedOff | null;
}

/**
 * How review of merged pull requests moved per quarter, the answer to the marker question that needs no
 * marker. Deterministic throughout: counts from GitHub review records (docs/adr/0282).
 */
export function ReviewTrend({ repo, review, cutoff, thin, off }: ReviewTrendProps) {
  if (!review && off) {
    return (
      <p id="review" className={cn(surfaceInset, "scroll-mt-24 text-[13px] text-muted-foreground")}>
        <span className="font-medium text-foreground">{off.label}.</span> {offSentence(off)}
      </p>
    );
  }
  if (!review) {
    // One line, not a panel: review records need a GitHub login, so most exports lack them, and a large empty card would outweigh the data around it.
    return (
      <p id="review" className={cn(surfaceInset, "scroll-mt-24 text-[13px] text-muted-foreground")}>
        <span className="font-medium text-foreground">No review data in this export.</span> Review depth can be measured for every pull request, with or without a marker: fetch the reviews with{" "}
        <code className="whitespace-nowrap">checky fetch {repo} --what reviews</code>, which needs a GitHub login, then run <code className="whitespace-nowrap">checky run {repo}</code>.
      </p>
    );
  }

  const quarters = review.quarters;
  const first = quarters[0];
  const last = quarters.at(-1);
  const partial = quarters.filter((quarter) => quarter.partial);
  const said = headline(quarters);
  const compared = comparedQuarters(quarters);
  const labelled = compared ? [compared.first.quarter, compared.last.quarter] : [];
  // The charts draw the line only inside the quarters they show, and the legend must not name a line that is not there.
  const cutoffAt = Date.parse(cutoff);
  const cutoffInRange = quarters.some((quarter) => Date.parse(quarter.from) <= cutoffAt && cutoffAt < Date.parse(quarter.to));

  return (
    <Panel
      title={TITLE}
      description={first && last ? `${formatQuarter(first.quarter)} to ${formatQuarter(last.quarter)}, per calendar quarter` : "per calendar quarter"}
      info={
        <>
          Pull requests merged in each quarter that people opened and that have a review record; bots are left out. Review comments are the inline comments of people other than the
          author, per 100 lines added or deleted, tests and generated files included. {ruleText(review)} This is observed review activity, not its cause or its quality: an approval
          after reading, a talk or pair work leave no comment.
        </>
      }
      id="review"
      level={3}
      bodyClassName="gap-5"
    >
      {said ? <Lead sentence={said.sentence} detail={said.detail} /> : <p className="text-[13px] text-muted-foreground">Fewer than two full quarters with pull requests, so there is no change to state.</p>}

      {quarters.length > 0 ? (
        <>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,16rem),1fr))] gap-x-8 gap-y-5">
            <QuarterChart title="Pull requests merged per quarter" mark="column" points={points(quarters, (quarter) => quarter.merged)} format={count} whole unit="pull requests merged" labelled={labelled} cutoff={cutoff} figure={figure(compared, (quarter) => quarter.merged, count)} />
            <QuarterChart
              title={RATE}
              mark="line"
              points={points(quarters, (quarter) => quarter.commentsPer100)}
              format={rate}
              tickFormat={formatNumber}
              unit="review comments per 100 changed lines"
              labelled={labelled}
              cutoff={cutoff}
              figure={figure(compared, (quarter) => quarter.commentsPer100, rate)}
            />
            <QuarterChart
              title="Share of pull requests thinly reviewed"
              mark="line"
              points={points(quarters, (quarter) => quarter.shareThin)}
              format={formatPercent}
              tickFormat={percentTick}
              unit="of the pull requests thinly reviewed"
              labelled={labelled}
              cutoff={cutoff}
              figure={figure(compared, (quarter) => quarter.shareThin, formatPercent, true)}
            />
          </div>
          <p className="flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground [&>span]:inline-flex [&>span]:items-center [&>span]:gap-2">
            <span>
              <i className="block size-2.5 rounded-sm bg-chart-1" />
              full quarter
            </span>
            {partial.length > 0 ? (
              <span>
                <i className="block size-2.5 rounded-sm border border-dashed border-chart-1 bg-chart-1/15" />
                partial: {partial.map((quarter) => `${formatQuarter(quarter.quarter)} from ${formatDate(quarter.from)} to ${formatDate(quarter.to)}`).join(", ")}
              </span>
            ) : null}
            {cutoffInRange ? (
              <span>
                <i className="mx-1 block h-3 w-0 border-l border-dashed border-faint" />
                cutoff {cutoff}
              </span>
            ) : null}
          </p>
          <Fold summary="Show the data" count={quarters.length} className="text-[13px]" contentClassName="mt-2">
            <Table className="text-[13px]">
              <TableHeader>
                <TableRow>
                  <TableHead scope="col" className="pl-0">
                    Quarter
                  </TableHead>
                  {COLUMNS.map((column) => (
                    <TableHead key={column.header} scope="col" className="text-right last:pr-0">
                      {column.header}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {quarters.map((quarter) => (
                  <TableRow key={quarter.quarter}>
                    <TableCell className="pl-0 tabular-nums">
                      {formatQuarter(quarter.quarter)}
                      {quarter.partial ? <span className="text-faint"> · partial</span> : null}
                    </TableCell>
                    {COLUMNS.map((column) => (
                      <TableCell key={column.header} className="text-right tabular-nums last:pr-0">
                        {cell(column.value(quarter), column.format)}
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Fold>
        </>
      ) : (
        <p className="text-[13px] text-muted-foreground">The report holds no quarter.</p>
      )}

      <div className="flex flex-col gap-2.5">
        <FindingLine repo={repo} thin={thin} />
        <p className={FOOTNOTE}>{ruleText(review)}</p>
      </div>
    </Panel>
  );
}

/** How many changes after the cutoff have a review record and how many are in the two groups, from the coverage block. */
export function coverageText(review: ReviewBlock): string {
  const { changes, withRecord, botPullRequests, base, pullRequestChanges } = review.coverage;
  const parts: string[] = [];
  if (changes !== null) {
    parts.push(`${plural(changes, changes === 1 ? "change was" : "changes were")} merged after the cutoff${pullRequestChanges !== null ? `, ${formatInt(pullRequestChanges)} of them from a pull request` : ""}.`);
  }
  if (withRecord !== null) {
    const share = changes ? ` (${formatPercent(withRecord / changes)})` : "";
    const bots = botPullRequests ? `; leaving out ${plural(botPullRequests, botPullRequests === 1 ? "pull request" : "pull requests")} opened by bots` : "";
    parts.push(`${formatInt(withRecord)}${share} have a review record${bots}${base !== null ? `, ${formatInt(base)} are in the two groups` : ""}.`);
  }
  parts.push("Lone commits and pull requests missing from the cache are in neither group, so a missing record never counts as unreviewed.");
  return parts.join(" ");
}

/** The rule of review.depth in words, from the thresholds the report states. */
export function ruleText(review: ReviewBlock): string {
  const { minLines, maxApprovals, maxCommentsPer100 } = review.rule;
  const lines = minLines !== null ? `changed at least ${formatInt(minLines)} lines` : "is large enough";
  const approvals = maxApprovals !== null ? `at most ${plural(maxApprovals, maxApprovals === 1 ? "approval" : "approvals")}` : "few approvals";
  const comments = maxCommentsPer100 !== null ? `at most ${formatNumber(maxCommentsPer100)} inline review comments per 100 changed lines` : "few inline review comments";
  return `A pull request counts as thinly reviewed when it ${lines} and got ${approvals} and ${comments}. One opened by a bot never counts as thin.`;
}

/** Below this many pull requests with 14 days of follow-up, as the marker groups' "small group", the rework shares are not compared. */
const SMALL_GROUP = 100;
/** A difference in rework of less than this many points reads as about the same. */
const SAME_REWORK = 0.02;

/**
 * The sentence that opens the panel of the two review groups: how their 14-day rework shares compare. It states an
 * observed difference, never a cause, and says so when a group is too small to compare.
 */
export function reworkHeadline(thin: Dict, reviewed: Dict): { sentence: string; detail: string } | null {
  const a = num(thin.rework_share);
  const b = num(reviewed.rework_share);
  const nA = num(thin.rework_eligible);
  const nB = num(reviewed.rework_eligible);
  if (nA === null && nB === null && a === null && b === null) return null;
  const counts = `${nA !== null ? formatInt(nA) : "?"} thinly reviewed and ${nB !== null ? formatInt(nB) : "?"} other pull requests`;
  const small = [nA, nB].some((n) => n === null || n < SMALL_GROUP);
  if (a === null || b === null || small) {
    return {
      sentence: "Too few pull requests with 14 days of follow-up to compare how often the two groups were reworked.",
      detail: `${counts} had 14 days of follow-up; each group needs at least ${formatInt(SMALL_GROUP)}.`,
    };
  }
  // one decimal, as the table under it prints rework, so the two never disagree by a rounding
  const pair = `${(a * 100).toFixed(1)}% against ${(b * 100).toFixed(1)}%`;
  let sentence: string;
  if (Math.abs(a - b) < SAME_REWORK) sentence = `Thinly reviewed pull requests were reworked within 14 days about as often as the others: ${pair}.`;
  else sentence = `Thinly reviewed pull requests were reworked within 14 days ${a > b ? "more" : "less"} often than the others: ${pair}.`;
  return {
    sentence,
    detail: `Share of the ${counts} with 14 days of follow-up that a later change touched again within 14 days. An observed difference, not its cause.`,
  };
}

/** One line for under the rule: how many of the changes after the cutoff are in the two groups, and who is left out. */
export function coverageLine(review: ReviewBlock): string {
  const { changes, base } = review.coverage;
  const left = "Bots and changes without a review record are left out, never counted as unreviewed.";
  if (changes === null || base === null) return `The two groups hold the merged pull requests with a review record. ${left}`;
  if (base >= changes) return `All ${plural(changes, changes === 1 ? "change" : "changes")} merged after the cutoff are in the two groups.`;
  return `${formatInt(base)} of the ${plural(changes, changes === 1 ? "change" : "changes")} merged after the cutoff are in the two groups. ${left}`;
}

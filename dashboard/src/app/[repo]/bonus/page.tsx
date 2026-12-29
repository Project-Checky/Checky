import type { Metadata } from "next";
import { TriangleAlert } from "lucide-react";

import { VerdictLedger } from "@/components/briefing/VerdictLedger";
import { EmptyState } from "@/components/EmptyState";
import { FeatureEmpty } from "@/components/FeatureEmpty";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { OpenOnHash } from "@/components/OpenOnHash";
import { PageGrid } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { Alert } from "@/components/ui/alert";
import { detectorCap, getManifest, getNoteIndex, getNotes } from "@/lib/board";
import { comparable as comparableOf, comparator, headline, monthOf, periodShifts, pickReport, riskHeadline, sizeShifts } from "@/lib/cohort";
import { detectorName } from "@/lib/detectors";
import { changepoints, driftCounts, driftItems, driftVerdicts, listPairs, repoTrend } from "@/lib/drift";
import { offSentence, switchedOff } from "@/lib/features";
import { getFindingIndex } from "@/lib/findings";
import { formatDate, formatInt, headSnapshot } from "@/lib/format";
import { readReview } from "@/lib/reviewDepth";
import { num, rec, str, strList, type Dict } from "@/lib/payload";
import { indexedLines, MIN_INDEX_LINES } from "@/lib/indexed";
import { fullDay } from "@/lib/today";
import { pickBalance, toLedger } from "@/lib/verdict";

import { AiMonthsPanel } from "./AiMonths";
import { CHANGES, CohortBars, Cohorts, CohortTable, MarkerFacts, PULL_REQUESTS, type CohortGroup } from "./Cohorts";
import { Headline } from "./Headline";
import { plural } from "./numbers";
import { FOLD_TABLE, FOOTNOTE, Lead, LEAD_BLOCK, PANEL_FOOT, SectionHead } from "./parts";
import { Growth, PeriodShifts, drawsOverTime } from "./PeriodShifts";
import { capsText, periodRows, PeriodsTable } from "./PeriodsTable";
import { coverageLine, coverageText, reworkHeadline, ReviewTrend, ruleText } from "./Review";
import { DriftPanel, HotspotsPanel } from "./Structure";
import { NoVerdict } from "./Verdict";
import { WorkMixPanel } from "./WorkMix";

export const metadata: Metadata = { title: "Before and after the cutoff" };

/** The size of the code over time: what grew across the cutoff, in absolute terms. */
const GROWTH_METRICS = [
  { metric: "repo.loc", title: "Lines of code" },
  { metric: "repo.files", title: "Files" },
  { metric: "repo.cross_module_refs", title: "References between modules" },
] as const;

/** What the indexed chart may set on one plot: the size of the code and its module structure. lib/indexed.ts drops a small count. */
const INDEX_METRICS = [...GROWTH_METRICS, { metric: "repo.module_edges", title: "Module edges" }, { metric: "repo.cycle_count", title: "Module cycles" }] as const;
const GROWTH_IDS = new Set<string>(GROWTH_METRICS.map((entry) => entry.metric));

const DESCRIPTION = "Compares the changes and the structure of the code before and after the cutoff date.";

const MARKER_BOUND = "A visible AI marker is a lower bound: a marker is a tool credit or a recognised AI account in a commit or pull request, and many changes made with an AI tool carry none.";

export default async function BonusPage(props: PageProps<"/[repo]/bonus">) {
  const { repo } = await props.params;
  const [manifest, reports, pairs] = await Promise.all([getManifest(repo), getNotes(repo, "cohort.report"), listPairs(repo)]);
  const name = manifest?.display_name ?? repo;
  const report = pickReport(reports, pairs);

  if (!report) {
    return (
      <PageGrid>
        <PageHeader title="Before and after the cutoff" description={DESCRIPTION} meta={name} />
        <FeatureEmpty manifest={manifest} feature="compare">
          <EmptyState title="No comparison of the two periods yet" command="checky run">
            <p>This page compares the time before and after the cutoff date of the repository. The export holds no cohort.report note.</p>
          </EmptyState>
        </FeatureEmpty>
        <AiMonthsPanel repo={repo} />
        <WorkMixPanel repo={repo} cutoff="" />
      </PageGrid>
    );
  }

  const pair = new Map(pairs.map((entry) => [entry.frame, entry])).get(report.frame) ?? null;
  const payload = report.payload;
  const cutoff = str(payload.cutoff);
  const month = monthOf(cutoff);
  const windowFrom = str(payload.window_from);
  const windowTo = str(payload.window_to);
  const before = rec(rec(payload.periods).before);
  const after = rec(rec(payload.periods).after);
  const cohorts = rec(payload.cohorts);
  const marked = rec(cohorts.marked);
  const unmarked = rec(cohorts.unmarked);
  const samePeriod = rec(cohorts.unmarked_same_period);
  const hasSamePeriod = num(samePeriod.n) !== null;
  const caveats = strList(payload.caveats);
  const labels = { before: pair?.fromLabel ?? "the earlier snapshot", after: pair?.toLabel ?? "the later snapshot" };
  // the snapshot of each period, as the cohort report names it: its frame key is "snap:" and 12 signs of the commit
  const frames = { before: `snap:${str(payload.commit_from).slice(0, 12)}`, after: `snap:${str(payload.commit).slice(0, 12)}` };
  const rows = periodRows(before, after, labels, (period, detector) => detectorCap(manifest, frames[period], detector));
  const anyCapped = rows.some((row) => row.capped);

  const comparable = comparableOf(before, after);
  const shifts = periodShifts(before, after);
  const said = headline({ month, shifts, comparable, marked });

  const [indexSeries, points, balances, items, verdicts, notes, findingIndex] = await Promise.all([
    repoTrend(repo, INDEX_METRICS),
    changepoints(repo),
    getNotes(repo, "verdict.balance"),
    pair ? driftItems(repo, pair) : Promise.resolve([]),
    driftVerdicts(repo),
    getNoteIndex(repo),
    getFindingIndex(repo),
  ]);
  // what a plugin calls its findings, by the id of the row
  const declared = new Map<string, string>(findingIndex.all.flatMap((finding) => (finding.names ? [[`findings.${finding.detector}`, detectorName(finding.detector, finding.names)] as const] : [])));
  const series = indexSeries.filter((entry) => GROWTH_IDS.has(entry.metric));
  const overTime = drawsOverTime(series);
  // Growth draws the indexed chart under these same conditions; the drift panel only links to it, so the chart is on the page once.
  const growthChart = overTime && comparable.ok && Boolean(pair?.fromLabel) && indexedLines(indexSeries, pair?.fromLabel ?? "").length >= MIN_INDEX_LINES;
  // The ledger only belongs here when it compares the same two snapshots as the report; another pair would answer another question.
  const balance = pickBalance(balances);
  const ledgerHere = balance !== null && balance.frame === report.frame;
  const ledger = ledgerHere ? toLedger(balance) : null;
  const answered = ledger !== null && ledger.verdict !== "not_measured";
  const driftOff = switchedOff(manifest, "drift");
  const counts = driftCounts(manifest, pair, items);
  const hotspotFindings = pair?.to ? findingIndex.all.filter((finding) => finding.frame === pair.to?.frame && (finding.detector === "hotspot" || finding.detector === "untested_hotspot") && !finding.notAnalysed) : [];

  const nBefore = num(before.changes);
  const nAfter = num(after.changes);

  const markerGroups: CohortGroup[] = [
    { id: "marked", title: "With a visible AI marker", short: "With marker", header: "With a visible AI marker", group: marked, shareOf: "of those after the cutoff" },
    { id: "unmarked", title: "Without a visible marker", header: "Without a visible marker", group: unmarked, shareOf: "of those after the cutoff" },
    ...(hasSamePeriod
      ? [{ id: "same-period", title: "Without a marker, same period", header: "Without a visible marker (same period)", group: samePeriod, shareOf: "of those after the cutoff" }]
      : []),
  ];
  const against = comparator(cohorts);
  const riskSaid = riskHeadline(marked, against);
  const compareGroup: CohortGroup | null = against
    ? {
        id: against.id,
        title: against.id === "unmarked_same_period" ? "Without a marker, same period" : "Without a visible marker",
        short: "Without",
        header: "",
        group: against.group,
        shareOf: "of those after the cutoff",
      }
    : null;

  const review = readReview(payload);
  const thinGroup = rec(cohorts.thin_review);
  const reviewedGroup = rec(cohorts.reviewed);
  const hasReviewGroups = review !== null && (num(thinGroup.n) !== null || num(reviewedGroup.n) !== null);
  // Every change in these groups has a change.review note, which review.depth writes only for a merged pull request.
  const withRecord = (group: Dict) => {
    const base = num(group.base);
    return base !== null ? `of the ${formatInt(base)} with a review record (bots left out)` : "of those with a review record (bots left out)";
  };
  const reviewGroups: [CohortGroup, CohortGroup] = [
    { id: "thin", title: "Thinly reviewed", short: "Thin", header: "Thinly reviewed", group: thinGroup, shareOf: withRecord(thinGroup), unit: "merged pull requests" },
    { id: "reviewed", title: "Not thinly reviewed", short: "Not thin", header: "Not thinly reviewed", group: reviewedGroup, shareOf: withRecord(reviewedGroup), unit: "merged pull requests" },
  ];
  const reworkSaid = review ? reworkHeadline(thinGroup, reviewedGroup) : null;
  const head = headSnapshot(manifest);
  const thinFindings = (review && head ? findingIndex.all : [])
    .filter((finding) => finding.frame === head?.frame && finding.detector === "thin_review" && !finding.notAnalysed)
    .sort((a, b) => (a.rank ?? Number.MAX_SAFE_INTEGER) - (b.rank ?? Number.MAX_SAFE_INTEGER));
  // The report counts the detector at the earlier snapshot of its pair; a checked zero there makes every head finding new.
  const thinBefore = num(rec(before.findings_by_detector).thin_review);
  const thinNewSince = thinBefore === 0 && head?.frame === pair?.to?.frame ? labels.before : "";
  const rankedAtHead = (review && head ? findingIndex.all : []).filter((finding) => finding.frame === head?.frame && finding.rank !== null && !finding.notAnalysed).length;

  return (
    <PageGrid>
      <PageHeader
        title={`Before and after ${month}`}
        description={DESCRIPTION}
        meta={
          <>
            <span>
              Cutoff <span className="text-foreground">{fullDay(cutoff) || cutoff || "unknown"}</span>
            </span>
            <span>
              History {fullDay(windowFrom) || "?"} to {fullDay(windowTo) || "?"}
            </span>
            {pair ? (
              <span>
                Snapshots <span className="font-mono">{pair.label}</span>
              </span>
            ) : null}
            <NoteLink repo={repo} id={report.id} title={`Open the cohort report ${report.id} with its trace`}>
              Source note
            </NoteLink>
          </>
        }
      />
      <Fold summary="How to read this page">
        <p className="m-0 max-w-[80ch] text-sm text-muted-foreground">
          The page also sets changes with a visible AI marker against those without{review ? ", and shows how merged pull requests were reviewed." : "."}
        </p>
      </Fold>

      <Headline
        month={month}
        shifts={comparable.ok ? shifts : []}
        sentence={said.sentence}
        marker={said.marker}
        marked={{ n: num(marked.n), share: num(marked.share) }}
        changes={{ before: nBefore, after: nAfter }}
        windowFrom={windowFrom}
        cutoff={cutoff}
        windowTo={windowTo}
        firstMarked={str(marked.first_change)}
        limits={caveats.length}
        source={report.id}
      />

      {/* One section per question of the challenge, in its order, then how the work changed. */}
      <SectionHead title="Better or worse" />
      {/* The Checky companion walks to the first data-checky-target of a page: the ledger, or the box that says there is no verdict. */}
      {answered ? (
        <div id="verdict" className="scroll-mt-24">
          <VerdictLedger repo={repo} />
        </div>
      ) : (
        <NoVerdict repo={repo} month={month} pairLabel={pair?.label ?? null} ledger={ledger} counts={pair && !driftOff ? counts : null} notComparable={comparable.ok ? "" : comparable.reason} report={report.id} />
      )}

      <SectionHead title="Architectural drift and emerging hotspots" />
      {driftOff ? (
        <Panel id="drift" title={driftOff.label} level={3}>
          <p className="text-[13px] text-muted-foreground">{offSentence(driftOff)}</p>
        </Panel>
      ) : (
        <>
          <DriftPanel repo={repo} pair={pair} items={items} counts={counts} verdicts={verdicts} notes={notes} growthChart={growthChart} />
          <HotspotsPanel repo={repo} manifest={manifest} pair={pair} items={items} counts={counts} findings={hotspotFindings} labels={labels} />
        </>
      )}

      <SectionHead title="AI-generated risk" />
      <AiMonthsPanel repo={repo} />
      <Panel
        data-checky-sources={report.id}
        title="With and without a visible AI marker"
        description="changes after the cutoff"
        info={
          <>
            A marker can be a tool credit or a recognised AI account in a commit or pull request.
            {hasSamePeriod ? " The same-period group uses the observed dates of changes with a visible AI marker, which limits the effect of comparing different times." : ""} The groups differ in
            more than the marker, so a difference between them is an observation, not a measured effect of the marker.
            {riskSaid && riskSaid.detail !== riskSaid.footnote ? ` ${riskSaid.detail}` : ""}
          </>
        }
        id="marker"
        level={3}
        flush
      >
        {riskSaid || num(marked.share) !== null || str(marked.first_change) ? (
          <Lead sentence={riskSaid?.sentence ?? null} detail={<MarkerFacts marked={marked} after={nAfter} month={month} />} className={LEAD_BLOCK} />
        ) : null}
        <div className="flex min-w-0 flex-col gap-4 px-5 pt-4 pb-5">
          {compareGroup ? (
            <CohortBars main={markerGroups[0] as CohortGroup} compare={compareGroup} noun={CHANGES} />
          ) : (
            <p className="text-[13px] text-muted-foreground">The report holds no group without a marker to set the marked changes against.</p>
          )}
          {/* The comparison's own caveat, or the group sizes when there is none; the sizes of a comparison are on the legend. */}
          <p className={FOOTNOTE}>{riskSaid && /lower bound/.test(riskSaid.footnote) ? riskSaid.footnote : `${riskSaid ? `${riskSaid.footnote} ` : ""}${MARKER_BOUND}`}</p>
        </div>
        <div className={PANEL_FOOT}>
          <Fold summary="All groups as a table" count={markerGroups.length} className="basis-full" contentClassName={FOLD_TABLE}>
            <CohortTable groups={markerGroups} />
          </Fold>
        </div>
      </Panel>

      <ReviewTrend repo={repo} review={review} off={switchedOff(manifest, "reviews")} cutoff={cutoff} thin={{ snapshot: head?.label ?? "head", findings: thinFindings, newSince: thinFindings[0]?.newSince || thinNewSince, rankedTotal: rankedAtHead }} />

      {review && hasReviewGroups ? (
        <Panel
          data-checky-sources={report.id}
          title="With and without thin review"
          description="after the cutoff, with a review record"
          info={
            <>
              The same measures as for the marker groups, for groups that need no marker. Rework still counts a later touch by any change. {ruleText(review)} {coverageText(review)}
            </>
          }
          id="review-groups"
          level={3}
          flush
        >
          <Cohorts
            groups={reviewGroups}
            noun={PULL_REQUESTS}
            lead={<Lead sentence={reworkSaid?.sentence ?? null} detail={reworkSaid ? `${reworkSaid.detail} ${coverageLine(review)}` : coverageLine(review)} className={LEAD_BLOCK} />}
          />
        </Panel>
      ) : null}

      <SectionHead title="How the work changed" />
      <Panel
        data-checky-target="periods"
        data-checky-sources={report.id}
        title="The two periods"
        description="every measure of the report, before and after the cutoff"
        info={
          <>
            Change activity is counted over the changes merged in each period ({formatDate(windowFrom) || "?"} to {cutoff}, and {cutoff} to {formatDate(windowTo) || "?"}). The periods differ in
            length, so the bars compare rates, medians and shares, never counts. Structure and findings are measured at one snapshot per period: {labels.before} stands for before,{" "}
            {labels.after} for after. 1k files means per 1000 files.
            {anyCapped
              ? ` A detector writes at most its cap of findings per snapshot, the strongest first (${capsText(rows)}). A count at the cap, or of a detector whose cap the export does not state, therefore means that many or more, and no change is computed for it.`
              : ""}
          </>
        }
        id="periods"
        level={3}
        flush
      >
        {comparable.ok ? null : <p className="px-5 pb-4 text-sm text-muted-foreground">No bars and no change are drawn: {comparable.reason}. Every number of the report is in the table.</p>}
        {/* The headline card gives these measures as its figures, so their bars wait in the fold with the table.
            It opens by itself when nothing is drawn, so the numbers are not hidden behind a click as well. */}
        <div className={PANEL_FOOT}>
          <Fold summary="All numbers" count={rows.length} open={!comparable.ok} className="basis-full" contentClassName={FOLD_TABLE}>
            {comparable.ok ? (
              <div className="px-5 pt-1 pb-5">
                <PeriodShifts shifts={shifts} month={month} />
              </div>
            ) : null}
            <PeriodsTable rows={rows.map((row) => ({ ...row, label: declared.get(row.id) ?? row.label }))} compared={comparable.ok} />
          </Fold>
        </div>
      </Panel>

      <WorkMixPanel repo={repo} cutoff={cutoff} />

      <Panel
        id="growth"
        data-checky-sources={report.id}
        title="Growth across the cutoff"
        description={overTime ? "size of the code at every snapshot, the cutoff dashed" : `size of the code at ${labels.before} and at ${labels.after}`}
        info={
          overTime
            ? "Lines of code, files and references between modules at each snapshot of the export, light quarterly ones included. The chart on top sets them and the module edges on one axis, each relative to its value at the snapshot of the period before (= 100), so measures of very different size can be compared; module cycles join only from 5 at that snapshot. Every axis starts at zero, so a few percent stay a few percent. A shaded band is a restructuring found in the history. The change in each caption is measured from the snapshot of the period before."
            : "Lines of code, files and references between modules at the two snapshots of the report. Each is a count at one point in time, so the bars start at zero and are not rates of the periods."
        }
        level={3}
      >
        <Growth repo={repo} series={series} indexSeries={indexSeries} changepoints={points} cutoff={cutoff} baseline={pair?.fromLabel} sizes={sizeShifts(before, after)} labels={labels} comparable={comparable.ok} />
      </Panel>

      <div id="caveats">
        <OpenOnHash prefix="caveats" />
        <Alert variant="warning" role="note" className="px-4 py-3">
          <TriangleAlert className="text-warning-strong" aria-hidden="true" />
          <Fold
            summary={
              <span>
                <span className="font-semibold text-foreground">Limits of this comparison</span>
                <span className="font-normal text-muted-foreground">
                  {" "}
                  · {caveats.length === 0 ? "the report states no caveat" : `${plural(caveats.length, "point", "points")} to keep in mind. The groups differ in more than the ${review ? "marker or the review" : "marker"}.`}
                </span>
              </span>
            }
            className="text-sm"
            contentClassName="text-[13px]"
          >
            {caveats.length > 0 ? (
              <ul className="flex list-disc flex-col gap-1.5 pl-4 marker:text-warning-strong">
                {caveats.map((caveat) => (
                  <li key={caveat}>{caveat}</li>
                ))}
              </ul>
            ) : null}
            <p className="text-muted-foreground">The comparison describes observed differences between the groups.</p>
          </Fold>
        </Alert>
      </div>
    </PageGrid>
  );
}

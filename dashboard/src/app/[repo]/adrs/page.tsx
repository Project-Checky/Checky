import type { Metadata } from "next";

import { AppLink } from "@/components/AppLink";
import { ApplyReviews } from "@/components/ApplyReviews";
import { sinceWord } from "@/components/briefing/BriefingToday";
import { Chip } from "@/components/Chip";
import { DataTable, type Column } from "@/components/DataTable";
import { DecisionListControls } from "@/components/DecisionListControls";
import { DecisionFunnel } from "@/components/decisions/DecisionFunnel";
import { HistoryChart } from "@/components/decisions/HistoryChart";
import { TeamAgenda } from "@/components/decisions/TeamAgenda";
import { decisionHref, DecisionRow, monthOf } from "@/components/DecisionRow";
import { DirectionMark, LocationList } from "@/components/DriftMarks";
import { EmptyState } from "@/components/EmptyState";
import { FeatureEmpty } from "@/components/FeatureEmpty";
import { Fold } from "@/components/Fold";
import { InfoTip } from "@/components/InfoTip";
import { ModelTag } from "@/components/ModelText";
import { noteHref, NoteLink } from "@/components/NoteLink";
import { NoteRef } from "@/components/NoteRef";
import { OpenOnHash } from "@/components/OpenOnHash";
import { PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { ReviewForm } from "@/components/ReviewForm";
import { Tiles } from "@/components/Tiles";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { VerdictCell } from "@/components/VerdictCell";
import { AGENDA_AGAINST, AGENDA_NEW, lead, newDecisions, said, type AgendaPoint } from "@/lib/agenda";
import { applyingReviews } from "@/lib/applyReviews";
import { detectorCap, getManifest, getNoteIndex, getNotes } from "@/lib/board";
import { joinClauses, topList } from "@/lib/chartSummary";
import { confidenceLevels } from "@/lib/decisionStrip";
import { loadCoverage, loadDecisions, loadRejected, loadRules, ruleTotals, type Decision, type RuleInfo, type RuleTotals } from "@/lib/decisions";
import { driftItems, driftVerdicts, listPairs, type DriftItem, type PairInfo, type Verdict } from "@/lib/drift";
import { switchedOff } from "@/lib/features";
import { formatDate, formatInt, headSnapshot } from "@/lib/format";
import { findingsHref } from "@/lib/links";
import { str } from "@/lib/payload";
import { parsePersona } from "@/lib/persona";
import { firstParam, withParams } from "@/lib/snapshots";
import { comparisonLabel, comparisonTitle, getToday, shortDay } from "@/lib/today";
import type { Note, Snapshot } from "@/lib/types";
import { cn } from "@/lib/utils";
import { canReview, currentViewer } from "@/lib/viewer";

export const metadata: Metadata = { title: "Decisions" };

/** Above this many decisions the list gets search and sort, and the time line drops its date labels. */
const MANY = 8;

interface Against {
  item: DriftItem;
  pair: PairInfo;
  verdict: Verdict;
  decisions: Note[];
}

// A figure that was not measured must not be the loudest thing in the row of tiles.
const notAvailable = <span className="text-lg font-medium text-faint">n/a</span>;

const plural = (count: number, one: string, many: string) => `${formatInt(count)} ${count === 1 ? one : many}`;

/** "at least 40" for a lower bound, else the number. */
const countText = (count: number, exact: boolean) => (exact ? formatInt(count) : `at least ${formatInt(count)}`);

/** A rule at every snapshot, oldest first. null: the rule was not checked there. */
interface RuleRow {
  rule: RuleInfo;
  totals: Array<{ snapshot: Snapshot; totals: RuleTotals | null }>;
}

/** Violations of one rule per snapshot as small bars, then the first and the last count. */
function RuleSpark({ row }: { row: RuleRow }) {
  const top = Math.max(1, ...row.totals.map((entry) => entry.totals?.pairs ?? 0));
  const checked = row.totals.filter((entry) => entry.totals !== null);
  const since = checked[0];
  const first = since?.totals;
  const last = checked.at(-1)?.totals;
  return (
    <span className="inline-flex items-center gap-3">
      <span
        className="inline-flex h-8 items-end gap-1"
        role="img"
        aria-label={row.totals.map((entry) => `${entry.snapshot.label} ${entry.totals ? entry.totals.pairs : "not checked"}`).join(", ")}
        data-checky-data={joinClauses([`violations per snapshot: ${row.totals.map((entry) => `${entry.snapshot.label} ${entry.totals ? formatInt(entry.totals.pairs) : "not checked"}`).join(", ")}`])}
      >
        {row.totals.map(({ snapshot, totals }) => (
          <i
            key={snapshot.frame}
            title={`${snapshot.label} (${formatDate(snapshot.date)}): ${totals ? countText(totals.pairs, totals.exact) : "not checked"}`}
            className={cn("block w-3 rounded-sm", !totals ? "border border-dashed border-border-strong" : totals.pairs > 0 ? "bg-destructive" : "bg-muted-foreground/30")}
            style={{ height: totals && totals.pairs > 0 ? `${Math.max(14, (totals.pairs / top) * 100)}%` : totals ? "3px" : "100%" }}
          />
        ))}
      </span>
      {first && last ? (
        <span className="w-24 font-mono text-xs text-muted-foreground tabular-nums">
          {since && (checked.length === 1 || first.pairs === last.pairs) ? `${formatInt(last.pairs)} since ${since.snapshot.label}` : `${formatInt(first.pairs)} → ${formatInt(last.pairs)}`}
        </span>
      ) : (
        <span className="w-24 text-xs text-faint">not checked</span>
      )}
    </span>
  );
}

/** What Checky reads of the history chart: how many decisions over which time, the busiest years, the drafts and the newest one. */
function historyData(decisions: readonly Decision[]): string {
  const dated = decisions.filter((decision) => !Number.isNaN(Date.parse(decision.date)));
  if (dated.length === 0) return "";
  const byDate = [...dated].sort((a, b) => Date.parse(a.date) - Date.parse(b.date));
  const years = new Map<string, number>();
  for (const decision of dated) years.set(decision.date.slice(0, 4), (years.get(decision.date.slice(0, 4)) ?? 0) + 1);
  const drafts = dated.filter((decision) => decision.origin === "derived").length;
  const newest = byDate.at(-1)!;
  return joinClauses([
    `${dated.length} ${dated.length === 1 ? "decision" : "decisions"} from ${monthOf(byDate[0]!.date)} to ${monthOf(newest.date)}`,
    Math.max(...years.values()) > 1 ? `most in a year: ${topList([...years].map(([year, count]) => ({ name: year, value: count })), 2)}` : "",
    `${drafts} of them drafts derived from the history`,
    `newest: ${newest.title}`,
  ]);
}

export default async function DecisionsPage(props: PageProps<"/[repo]/adrs">) {
  const [{ repo }, searchParams] = await Promise.all([props.params, props.searchParams]);
  const [today, manifest, { decisions: every }, coverage, rejected, rules, pairs, verdicts, index, changepoints] = await Promise.all([
    // The period of the agenda is the one of the briefing (search param "since").
    getToday(repo, parsePersona(searchParams.persona), firstParam(searchParams.since)),
    getManifest(repo),
    loadDecisions(repo),
    loadCoverage(repo),
    loadRejected(repo),
    loadRules(repo),
    listPairs(repo),
    driftVerdicts(repo),
    getNoteIndex(repo),
    getNotes(repo, "drift.changepoint"),
  ]);
  const name = manifest?.display_name ?? repo;
  // A draft that restates another decision (the same choice came from two occasions, or the team wrote it
  // down) is folded into that one: it is listed at the end and counts nowhere else.
  const restated = every.filter((decision) => decision.restates !== null);
  const decisions = every.filter((decision) => decision.restates === null);
  const off = switchedOff(manifest, "decisions");
  const reviewer = canReview((await currentViewer())?.role);
  const waiting = manifest?.reviews_waiting ?? { pending: 0, since: null };

  if (decisions.length === 0 && rules.length === 0 && rejected.length === 0) {
    return (
      <PageStack>
        <PageHeader title="Decisions" description="The team's decisions, and whether the code keeps to them." />
        <FeatureEmpty manifest={manifest} feature="decisions">
          <EmptyState title={`${name} has no decision record and no rule`}>
            <p>
              The repository holds no file that records an architecture decision, and the configuration of this analysis names no architecture rule for it. So
              there is nothing to check the code against.
            </p>
            <p>
              A draft of a decision is derived from the history: every change is sorted first, and a model reads the ones that may hold an architecture decision, in batches per quarter, and the steps between snapshots in which the module graph changed.{" "}
              {coverage
                ? `${formatInt(coverage.sorted)} of ${formatInt(coverage.changes)} changes are sorted, and no draft was written.`
                : changepoints.length === 0
                  ? "No draft was written for this repository."
                  : "The export holds such steps, but no draft for them."}
            </p>
          </EmptyState>
        </FeatureEmpty>
      </PageStack>
    );
  }

  const against: Against[] = [];
  for (const pair of pairs) {
    for (const item of await driftItems(repo, pair)) {
      const verdict = verdicts.get(item.note.id);
      if (!verdict || !(verdict.verdict === "against_goal" || verdict.againstDerivedAdr)) continue;
      const cited = verdict.basis.map((id) => index.get(id)).filter((note): note is Note => note !== undefined && (note.kind === "adr" || note.kind === "rule"));
      against.push({ item, pair, verdict, decisions: cited });
    }
  }

  const drafts = decisions.filter((decision) => decision.origin === "derived");

  // The agenda for the team meeting: drift against a decision first (against a stated goal before a draft), then the
  // decisions found in the code inside the period. Without a period the newest drafts stand there.
  const period = today?.facts ?? null;
  const fresh = period
    ? newDecisions(decisions, period.window.eventsFrom || period.window.fromDate)
    : newDecisions(decisions, null).sort((a, b) => b.date.localeCompare(a.date));
  const ranked = [...against].sort((a, b) => Number(a.verdict.againstDerivedAdr) - Number(b.verdict.againstDerivedAdr));
  const points: AgendaPoint[] = [
    ...ranked.slice(0, AGENDA_AGAINST).map((row): AgendaPoint => {
      const cited = row.decisions.map((note) => str(note.payload.title, note.summary)).filter(Boolean);
      return {
        id: row.item.note.id,
        type: "against",
        title: row.item.title,
        what: `${cited.length > 0 ? `Runs against “${lead(cited[0]!, 120)}”.` : "Runs against a stated goal."}${row.verdict.againstDerivedAdr ? " That decision is a draft, so this is a signal and no violation." : ""}`,
        reason: "",
        meta: row.pair.label,
        href: noteHref(repo, row.item.note.id),
      };
    }),
    ...fresh.slice(0, AGENDA_NEW).map(
      (decision): AgendaPoint => ({
        id: decision.note.id,
        type: "new",
        title: decision.title,
        what: lead(said(decision.decision || decision.context)),
        reason: lead(decision.reason, 180),
        meta: [decision.kind, shortDay(decision.date) || formatDate(decision.date)].filter(Boolean).join(" · "),
        href: decisionHref(repo, decision.note.id),
      }),
    ),
  ];
  const sinceText = period ? sinceWord(period) : "";
  const onRecord = decisions.length - drafts.length;
  const titles = new Map(every.map((decision) => [decision.note.id, decision]));
  const github = manifest?.github;
  const snapshots = manifest?.snapshots ?? [];
  const head = headSnapshot(manifest);

  // A violation is a module pair that breaks a rule at one snapshot. The detector states the true numbers per
  // rule and snapshot, because it writes only the largest pairs as findings.
  const ruleRows: RuleRow[] = rules.map((rule) => ({
    rule,
    totals: snapshots.map((snapshot) => ({ snapshot, totals: ruleTotals(rule, snapshot.frame, detectorCap(manifest, snapshot.frame, "rule_violation")) })),
  }));
  const sumAt = (frame: string | undefined) => {
    const at = ruleRows.map((row) => row.totals.find((entry) => entry.snapshot.frame === frame)?.totals ?? null).filter((totals) => totals !== null);
    return at.length === 0 ? null : { count: at.reduce((sum, totals) => sum + totals.pairs, 0), exact: at.length === rules.length && at.every((totals) => totals.exact) };
  };
  const atHead = sumAt(head?.frame);
  const start = snapshots[0];
  const atFirst = sumAt(start?.frame);
  const nowOf = (row: RuleRow) => row.totals.find((entry) => entry.snapshot.frame === head?.frame) ?? row.totals.at(-1);
  const kept = ruleRows.filter((row) => nowOf(row)?.totals?.pairs === 0).length;
  const checkedAtHead = ruleRows.filter((row) => nowOf(row)?.totals).length;
  const anyCapped = ruleRows.some((row) => row.totals.some((entry) => entry.totals && !entry.totals.exact));

  const tiles = [
    ...(rules.length > 0
      ? [
          {
            label: `Rule violations at ${head?.label ?? "head"}`,
            value: atHead ? countText(atHead.count, atHead.exact) : notAvailable,
            hint: !atHead
              ? "not checked"
              : start && atFirst && snapshots.length > 1 && atFirst.count !== atHead.count
                ? `${atHead.count < atFirst.count ? "down" : "up"} from ${countText(atFirst.count, atFirst.exact)} at ${start.label}`
                : start && snapshots.length > 1
                  ? `unchanged since ${start.label}`
                  : undefined,
            info: "One violation per rule, source module and target module, as the detector rule_violation counts them.",
          },
          checkedAtHead === 0
            ? { label: "Rules kept", value: notAvailable, hint: "not checked" }
            : { label: "Rules kept", value: `${formatInt(kept)} / ${formatInt(checkedAtHead)}`, hint: `at ${head?.label ?? "head"}` },
        ]
      : []),
    ...(off
      ? []
      : [
          {
            label: "Drafts to review",
            value: formatInt(drafts.length),
            hint: `${plural(onRecord, "decision", "decisions")} on record`,
            info: "A model writes a draft from the history: from pull requests that may hold an architecture decision, and from the steps where the module graph changed. A draft counts in rule checks only after a reviewer confirms it.",
          },
        ]),
  ];

  const coverageInfo = coverage
    ? `${formatInt(coverage.sorted)} of ${formatInt(coverage.changes)} changes${coverage.since ? ` since ${coverage.since}` : ""} were checked for architecture decisions${coverage.waiting > 0 ? `, ${formatInt(coverage.waiting)} still wait for the model` : ""}. ${formatInt(coverage.feature)} were feature or product decisions and get no draft.`
    : undefined;

  const againstColumns: Column<Against>[] = [
    {
      id: "item",
      header: "Drift item",
      cell: (row) => (
        <span className="flex min-w-56 flex-col items-start gap-0.5">
          <NoteLink repo={repo} id={row.item.note.id} className="text-sm leading-snug font-medium" title={row.item.note.summary}>
            {row.item.title}
          </NoteLink>
          <span className="font-mono text-xs text-faint">{row.pair.label}</span>
        </span>
      ),
    },
    { id: "direction", header: "Direction", nowrap: true, cell: (row) => <DirectionMark direction={row.item.direction} /> },
    { id: "verdict", header: "Verdict", cell: (row) => <VerdictCell repo={repo} verdict={row.verdict} notes={index} compact /> },
    {
      id: "decision",
      header: "Decision",
      cell: (row) =>
        row.decisions.length === 0 ? (
          <span className="text-faint">none cited</span>
        ) : (
          <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
            {row.decisions.map((note) => {
              const isDerived = note.kind === "adr" && str(note.payload.origin) === "derived";
              return (
                <li key={note.id} className="flex flex-col items-start gap-0.5">
                  <NoteRef repo={repo} note={note} id={note.id} label={`${str(note.payload.adr_id, str(note.payload.rule_id))}: ${str(note.payload.title, note.summary)}`} bare />
                  {isDerived ? (
                    <ModelTag note="draft, not confirmed" title="Checky wrote this draft with a model, from the history. No human has confirmed it" />
                  ) : (
                    <span className="text-xs text-muted-foreground">{note.kind === "rule" ? "rule" : str(note.payload.origin, "documented")}</span>
                  )}
                </li>
              );
            })}
          </ul>
        ),
    },
    {
      id: "reading",
      header: "Reading",
      cell: (row) =>
        row.verdict.againstDerivedAdr ? (
          <span className="block max-w-[26ch] text-muted-foreground">A signal. The decision is a draft, so this is not a violation.</span>
        ) : (
          <span className="block max-w-[26ch] text-muted-foreground">Runs against a stated goal.</span>
        ),
    },
    { id: "code", header: "Code", cell: (row) => <LocationList locations={row.item.locations} github={github} commit={row.pair.toCommit} max={1} /> },
  ];

  const decisionList = (
    // flex, because the sort order of the controls places the rows with the CSS order property
    <ul id="decision-list" className="m-0 flex list-none flex-col p-0">
      {decisions.map((decision) => (
        <DecisionRow key={decision.note.id} repo={repo} decision={decision} github={github} reviewer={reviewer} />
      ))}
    </ul>
  );

  return (
    <PageStack>
      <OpenOnHash prefix="adr-" />
      <PageHeader title="Decisions" description="The team's decisions, and whether the code keeps to them." />

      {waiting.pending > 0 ? (
        <Alert variant="warning" role="status" className="max-w-[96ch]" id="reviews-waiting">
          <AlertTitle>
            {waiting.pending === 1 ? "1 reviewed decision is" : `${formatInt(waiting.pending)} reviewed decisions are`} not applied to the rest of the analysis yet.
          </AlertTitle>
          <AlertDescription>
            <p className="m-0">
              The verdicts are recorded and the decisions below show them{waiting.since ? `, the oldest since ${formatDate(waiting.since)}` : ""}. Rule checks, drift
              verdicts, judgments and topics follow with the next run of the analysis
              {reviewer ? ", or when you start it here. That takes a few minutes and calls models." : "."}
            </p>
            {reviewer ? <ApplyReviews repo={repo} running={applyingReviews(repo)} /> : null}
          </AlertDescription>
        </Alert>
      ) : null}

      {/* Without the feature there are no decisions to count, and a zero would read as if the team had made none. */}
      {off ? (
        <FeatureEmpty manifest={manifest} feature="decisions">
          {null}
        </FeatureEmpty>
      ) : null}

      {off ? null : (
        <TeamAgenda
          since={sinceText}
          points={points}
          more={{ new: Math.max(0, fresh.length - AGENDA_NEW), against: Math.max(0, against.length - AGENDA_AGAINST) }}
          periods={(today?.comparisons ?? []).map((entry) => ({
            label: comparisonLabel(entry),
            href: `${withParams(`/${repo}/adrs`, { since: entry.compare === today?.byDefault ? undefined : entry.compare })}#agenda`,
            active: entry.compare === period?.compare,
            title: comparisonTitle(entry),
          }))}
          heading={`Agenda: decisions in ${name}${sinceText ? ` since ${sinceText}` : ""}`}
        />
      )}

      <Tiles items={tiles} data-checky-box="" data-checky-title="Decisions at a glance" />

      {off ? null : <DecisionFunnel coverage={coverage} decisions={every} />}

      {decisions.length > 0 || rejected.length > 0 ? (
        <Panel
          data-checky-target="timeline"
          title="History"
          description={drafts.length > 0 ? `Decisions by date · ${plural(drafts.length, "draft waits", "drafts wait")} for a reviewer` : "Decisions by date"}
          info={coverageInfo}
        >
          <HistoryChart
            decisions={decisions.map((decision) => ({ id: decision.note.id, title: decision.title, date: decision.date, draft: decision.origin === "derived" }))}
            snapshots={[snapshots[0], snapshots.at(-1)].flatMap((snapshot, index, ends) => (snapshot && (index === 0 || snapshot !== ends[0]) ? [{ label: snapshot.label, date: snapshot.date }] : []))}
            filters={decisions.length > MANY}
            data={historyData(decisions)}
          />
          {decisions.length > MANY ? (
            <DecisionListControls scope="decision-list" entries={decisions.map((decision) => decision.note.id).join(" ")} levels={confidenceLevels(drafts.map((decision) => decision.confidence))}>
              {decisionList}
            </DecisionListControls>
          ) : (
            decisionList
          )}
          {restated.length > 0 ? (
            <Fold tone="quiet" id="restated" className="border-t border-border pt-3 text-[13px]" contentClassName="mt-2" summary={`${plural(restated.length, "draft restates", "drafts restate")} a decision above`}>
              <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
                {restated.map((decision) => (
                  <li key={decision.note.id} id={`adr-${decision.note.id}`} className="scroll-mt-24">
                    <AppLink href={decisionHref(repo, decision.note.id)}>{decision.title}</AppLink>
                    <span className="text-muted-foreground"> restates </span>
                    <AppLink href={`#adr-${decision.restates}`}>{titles.get(decision.restates ?? "")?.title ?? "another decision"}</AppLink>
                  </li>
                ))}
              </ul>
            </Fold>
          ) : null}
          {rejected.length > 0 ? (
            <Fold tone="quiet" id="rejected" className="border-t border-border pt-3 text-[13px]" summary={plural(rejected.length, "rejected draft", "rejected drafts")}>
              <ul className="m-0 flex list-none flex-col gap-3.5 p-0">
                {rejected.map((entry) => (
                  <li key={entry.note.id} className="flex flex-col gap-1">
                    <div>
                      <b className="font-medium">{entry.title}</b> {entry.date ? <span className="text-muted-foreground">({entry.date})</span> : null}
                    </div>
                    <div className="text-muted-foreground">
                      Rejected{entry.review.ground === "not_architecture" ? " as no architecture topic" : ""} by <b className="font-medium">{entry.review.reviewer}</b> on {entry.review.at.slice(0, 10)}
                      {entry.review.comment ? `: ${entry.review.comment}` : "."}
                    </div>
                    {reviewer ? <ReviewForm repo={repo} adrId={entry.adrId} reviewed rejected stamp={`rejected:${entry.review.at}`} /> : null}
                  </li>
                ))}
              </ul>
            </Fold>
          ) : null}
        </Panel>
      ) : null}

      {rules.length > 0 ? (
        <Panel title="Rules" description="Violations per snapshot, oldest to newest" flush>
          <ul className="m-0 flex list-none flex-col p-0">
            {ruleRows.map((row) => {
              const now = nowOf(row);
              return (
                <li key={row.rule.note.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-border px-5 py-3.5 first:border-t-0">
                  <div className="flex min-w-0 flex-1 basis-64 flex-col gap-0.5">
                    <span className="flex items-center gap-1">
                      <NoteLink repo={repo} id={row.rule.note.id} className="text-sm leading-snug font-medium">
                        {row.rule.title}
                      </NoteLink>
                      {row.rule.description || row.rule.approximation ? (
                        <InfoTip label={`How ${row.rule.title} is checked`}>
                          {[row.rule.description, row.rule.approximation].filter(Boolean).join(" ")}
                        </InfoTip>
                      ) : null}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {row.rule.origin === "architecture_test" ? "architecture test" : "documented"}
                      {row.rule.sourcePath ? ` · ${row.rule.sourcePath.split("/").at(-1)}` : ""}
                    </span>
                  </div>
                  <RuleSpark row={row} />
                  <span className="w-28 text-right">
                    {!now?.totals ? (
                      <Chip>not checked</Chip>
                    ) : now.totals.pairs === 0 ? (
                      <Chip tone="success">holds</Chip>
                    ) : (
                      <AppLink href={findingsHref(repo, { snapshot: now.snapshot.label, detector: "rule_violation" })} className="no-underline" title={`Open the rule violations at ${now.snapshot.label}`}>
                        <Chip tone="danger">{plural(now.totals.pairs, "violation", "violations")}</Chip>
                      </AppLink>
                    )}
                  </span>
                </li>
              );
            })}
          </ul>
          {anyCapped ? (
            <p className="m-0 border-t border-border px-5 py-2.5 text-xs text-muted-foreground">
              The detector writes a limited number of findings per rule and snapshot, so a count marked &quot;at least&quot; is a lower bound.
            </p>
          ) : null}
        </Panel>
      ) : null}

      {against.length > 0 ? (
        <Panel
          title="Drift against decisions"
          description="Changes that run against a stated goal or a draft"
          info="Verdicts of the decision model on drift items. Against a draft it is a signal only, not a violation."
          flush
        >
          <DataTable className="min-w-[52rem]" columns={againstColumns} rows={against} rowKey={(row) => row.item.note.id} empty="No drift item runs against a decision." />
        </Panel>
      ) : null}
    </PageStack>
  );
}

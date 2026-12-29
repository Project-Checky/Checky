import { Square, SquareCheck } from "lucide-react";
import type { Metadata } from "next";
import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { EmptyState } from "@/components/EmptyState";
import { HashTabs, type HashTab } from "@/components/HashTabs";
import { InfoTip } from "@/components/InfoTip";
import { PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { SnapshotSwitch } from "@/components/views/SnapshotSwitch";
import { detectorCap, getManifest, getNoteIndex, getNotes, getRelations } from "@/lib/board";
import { categoryName, detectorName } from "@/lib/detectors";
import { compareFindings, findingsAnalysed, getFindingIndex, getFindings, type Finding } from "@/lib/findings";
import { findingsOverTime } from "@/lib/findingsOverTime";
import { findingHref, findingsHref } from "@/lib/links";
import { parsePersona, personaInfo, withPersona, type Persona } from "@/lib/persona";
import { SNAPSHOT_PARAM, firstParam } from "@/lib/snapshots";
import { getDismissals, getOpenIssues, triageKey } from "@/lib/triage";
import type { Snapshot } from "@/lib/types";
import { cn } from "@/lib/utils";

import { codeEvidence } from "./[id]/evidence";
import { BAND_PARAM, RANGE_PARAM, bandCounts, bandId, bandRangeLabel, distributionSentence, inRange, parseBand, parseRange, rangeLabel, rangeParam, reaches } from "./bands";
import { FilterRow, type ActiveFilter, type FilterGroup } from "./FilterRow";
import { FindingsOverTime } from "./FindingsOverTime";
import { GoneList, NotAnalysedList, UnrankedList } from "./OtherLists";
import { Paging } from "./Paging";
import { placesOf } from "./places";
import { ResultList, type FindingLabel, type Triage } from "./ResultList";
import { ScoreChart } from "./ScoreChart";

export const metadata: Metadata = { title: "Findings" };

/** Cards of one page. A large repo has several hundred findings, and a page sends only the cards it shows. */
const PAGE = 50;
/** The briefing view shows at most this many fix-first findings, so the label marks no more. */
const MAX_FIX_FIRST = 10;
/** The value of the param "new" that keeps only the findings new since the earlier snapshot. */
const NEW_ONLY = "1";

type FilterParam = "detector" | "category" | "module";
const VALUES: Record<FilterParam, (finding: Finding) => string[]> = {
  detector: (finding) => [finding.detector],
  category: (finding) => [finding.category],
  module: (finding) => finding.modules,
};

function countBy(findings: readonly Finding[], key: (finding: Finding) => string[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const finding of findings) {
    for (const value of key(finding)) {
      if (value) counts.set(value, (counts.get(value) ?? 0) + 1);
    }
  }
  return counts;
}

/**
 * The findings the briefing of this persona names first at this snapshot, read from the same note and field as
 * the briefing view. The briefing picks them in rank order (ADR 0138), so the label adds no order of its own.
 */
async function fixFirstLabel(repo: string, persona: Persona, snapshot: Snapshot | null): Promise<FindingLabel | undefined> {
  if (!snapshot) return undefined;
  const note = (await getNotes(repo, "briefing")).find(
    (entry) => entry.payload.persona === persona && entry.frame === snapshot.frame && entry.status !== "rejected" && entry.status !== "superseded",
  );
  const raw = Array.isArray(note?.payload.fix_first) ? note.payload.fix_first : [];
  const ids = new Set<string>();
  for (const entry of raw.slice(0, MAX_FIX_FIRST)) {
    if (typeof entry !== "object" || entry === null) continue;
    for (const field of ["ranked", "finding"] as const) {
      const id = (entry as Record<string, unknown>)[field];
      if (typeof id === "string" && id) ids.add(id);
    }
  }
  if (ids.size === 0) return undefined;
  const label = "Fix first";
  return {
    ids,
    label,
    tip: (
      <>
        The {personaInfo(persona).label} briefing for {snapshot.label} names this finding under &quot;{label}&quot;. It takes the findings in rank order and lists only a few of one
        detector, so it can skip a rank.
      </>
    ),
  };
}

export default async function FindingsPage(props: PageProps<"/[repo]/findings">) {
  const [{ repo }, search] = await Promise.all([props.params, props.searchParams]);
  const [manifest, all, compared] = await Promise.all([
    getManifest(repo),
    getFindings(repo, firstParam(search[SNAPSHOT_PARAM])),
    compareFindings(repo, firstParam(search[SNAPSHOT_PARAM])),
  ]);
  const issues = await getOpenIssues(manifest?.github);
  // Dismissed findings leave every list, every count and the chart unless the toggle brings them back. Everything
  // below reads the filtered snapshot, so no count can forget them.
  const showDismissed = firstParam(search.dismissed) === "1";
  const dismissals = getDismissals(repo);
  const isDismissed = (finding: Finding) => triageKey(finding) in dismissals;
  const keep = (finding: Finding) => showDismissed || !isDismissed(finding);
  const findings = { ...all, ranked: all.ranked.filter(keep), unranked: all.unranked.filter(keep), notAnalysed: all.notAnalysed.filter(keep) };
  const comparison = compared ? { ...compared, fresh: compared.fresh.filter(keep), gone: compared.gone.filter(keep) } : null;
  const allTotal = all.ranked.length + all.unranked.length + all.notAnalysed.length;
  const dismissedCount = (allTotal > 0 ? [...all.ranked, ...all.unranked, ...all.notAnalysed] : (compared?.gone ?? [])).filter(isDismissed).length;
  const triage: Triage = { dismissals, issues: issues.byKey };
  // The ranked findings of every key snapshot, with the same dismissals left out as the lists below.
  const overTime = findingsOverTime({
    snapshots: manifest?.all_snapshots ?? [],
    findings: (await getFindingIndex(repo)).all.filter((finding) => !finding.notAnalysed && finding.rank !== null && keep(finding)),
    capOf: (frame, detector) => detectorCap(manifest, frame, detector),
    canOpen: (snapshotLabel) => (manifest?.snapshots ?? []).some((entry) => entry.label === snapshotLabel),
    current: all.snapshot?.frame,
  });

  const snapshot = findings.snapshot;
  const persona = parsePersona(search.persona);
  const label = await fixFirstLabel(repo, persona, snapshot);
  const chosen: Record<FilterParam, string> = {
    detector: firstParam(search.detector) ?? "",
    category: firstParam(search.category) ?? "",
    module: firstParam(search.module) ?? "",
  };
  // The page opens on every band: the map, the briefing and the decisions page link here with a module or a
  // detector and expect all of its findings. A band is one click on the chart.
  // A free range from a drag on the chart wins over a band; old band links carry no range and keep working.
  const range = parseRange(firstParam(search[RANGE_PARAM]));
  const band = range ? null : parseBand(firstParam(search[BAND_PARAM]));
  // Without a comparison there is nothing to be new against, so the param is ignored rather than emptying the list.
  const onlyNew = comparison !== null && firstParam(search.new) === NEW_ONLY;
  const pageParam = Number(firstParam(search.page));

  const total = findings.ranked.length + findings.notAnalysed.length + findings.unranked.length;
  const frames = new Map((manifest?.snapshots ?? []).map((entry) => [entry.frame, entry.label]));
  const snapshotOf = (finding: Finding) => frames.get(finding.frame);

  const current = {
    snapshot: firstParam(search[SNAPSHOT_PARAM]) ? snapshot?.label : undefined,
    detector: chosen.detector || undefined,
    category: chosen.category || undefined,
    module: chosen.module || undefined,
    band: band ? bandId(band) : undefined,
    score: range ? rangeParam(range) : undefined,
    new: onlyNew ? NEW_ONLY : undefined,
    dismissed: showDismissed ? "1" : undefined,
  };
  /** The page with some params changed. Any change starts again at page 1. */
  const href = (change: Partial<typeof current> = {}) => findingsHref(repo, { ...current, ...change });
  const hrefFor = (snapshotLabel: string) => href({ snapshot: snapshotLabel });
  const clearHref = findingsHref(repo, { snapshot: current.snapshot, dismissed: current.dismissed });

  const matchesExcept = (finding: Finding, skip?: FilterParam) =>
    (Object.keys(VALUES) as FilterParam[]).every((param) => param === skip || chosen[param] === "" || VALUES[param](finding).includes(chosen[param]));
  const matches = (finding: Finding) => matchesExcept(finding);
  const inScores = (finding: Finding) => (range ? inRange(finding.score, range) : reaches(finding.score, band));
  const isNew = (finding: Finding) => comparison !== null && finding.newSince === comparison.earlier.label;
  // The band and "new" only apply to the ranked list: the other lists have no score of this snapshot and no mark.
  const rankedSlice = findings.ranked.filter((finding) => inScores(finding) && (!onlyNew || isNew(finding)));
  const ranked = rankedSlice.filter(matches);
  const unranked = findings.unranked.filter(matches);
  const notAnalysed = findings.notAnalysed.filter(matches);
  const gone = comparison ? comparison.gone.filter(matches) : [];
  const pages = Math.max(1, Math.ceil(ranked.length / PAGE));
  const page = Number.isInteger(pageParam) && pageParam >= 1 ? Math.min(pageParam, pages) : 1;
  const shown = ranked.slice((page - 1) * PAGE, page * PAGE);
  // Only the places of the findings on this page are read, for the code under each row.
  const [index, relations] = shown.length > 0 ? await Promise.all([getNoteIndex(repo), getRelations(repo)]) : [null, null];
  const places = new Map(index && relations ? shown.map((finding) => [finding.id, placesOf(finding, codeEvidence(finding, index, relations), manifest?.github, snapshot?.commit)]) : []);
  const filtered = chosen.detector !== "" || chosen.category !== "" || chosen.module !== "" || onlyNew;

  // Every list of the page is filtered, so the counts cover all of them. A snapshot without findings
  // still has the gone ones of the comparison to filter.
  const pool = total > 0 ? [...findings.ranked, ...findings.unranked, ...findings.notAnalysed] : (comparison?.gone ?? []);
  const listed = total > 0 ? [...rankedSlice, ...findings.unranked, ...findings.notAnalysed] : pool;

  const names = new Map(pool.map((finding) => [finding.detector, finding.names]));
  const nameOf = (detector: string) => detectorName(detector, names.get(detector));
  // An option lists its count among the findings that pass the other filters, so a number says what the
  // click will show. The options themselves come from the whole snapshot and do not jump around.
  const group = (param: FilterParam, name: string, tip: ReactNode, format: (value: string) => string): FilterGroup => {
    const everywhere = countBy(pool, VALUES[param]);
    const passing = listed.filter((finding) => matchesExcept(finding, param));
    const here = countBy(passing, VALUES[param]);
    const values = [...everywhere.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([value]) => value);
    return {
      param,
      label: name,
      tip,
      value: chosen[param],
      options: [
        { value: "", label: "All", count: passing.length, href: href({ [param]: undefined }) },
        ...values.map((value) => ({ value, label: format(value), count: here.get(value) ?? 0, href: href({ [param]: value }) })),
      ],
    };
  };
  const groups: FilterGroup[] =
    pool.length > 0
      ? [
          group("detector", "Detector", "The deterministic check that found it. No model takes part in finding or ordering.", nameOf),
          group("category", "Category", "The kind of risk the detector reports.", categoryName),
          group("module", "Module", "A finding counts for every module it names.", (value) => value),
        ]
      : [];
  if (comparison && total > 0) {
    const withoutNew = [...findings.ranked.filter(inScores), ...findings.unranked, ...findings.notAnalysed].filter(matches);
    groups.push({
      param: "new",
      label: `New since ${comparison.earlier.label}`,
      tip: `${comparison.fresh.length} new and ${comparison.gone.length} gone since ${comparison.earlier.label}. A finding counts as the same when its detector and its subjects are the same.`,
      value: onlyNew ? NEW_ONLY : "",
      options: [
        { value: "", label: "All", count: withoutNew.length, href: href({ new: undefined }) },
        { value: NEW_ONLY, label: `New since ${comparison.earlier.label}`, count: withoutNew.filter(isNew).length, href: href({ new: NEW_ONLY }) },
      ],
    });
  }

  const active: ActiveFilter[] = [
    ...(band ? [{ label: `Score: ${bandRangeLabel(band)}`, removeHref: href({ band: undefined }) }] : []),
    ...(range ? [{ label: `Score: ${rangeLabel(range)}`, removeHref: href({ score: undefined }) }] : []),
    ...(chosen.detector ? [{ label: `Detector: ${nameOf(chosen.detector)}`, removeHref: href({ detector: undefined }) }] : []),
    ...(chosen.category ? [{ label: `Category: ${categoryName(chosen.category)}`, removeHref: href({ category: undefined }) }] : []),
    ...(chosen.module ? [{ label: `Module: ${chosen.module}`, removeHref: href({ module: undefined }) }] : []),
    ...(onlyNew && comparison ? [{ label: `New since ${comparison.earlier.label}`, removeHref: href({ new: undefined }) }] : []),
  ];

  const dismissedToggle =
    dismissedCount > 0 || showDismissed ? (
      <Button asChild variant="secondary" size="sm">
        <AppLink href={href({ dismissed: showDismissed ? undefined : "1" })} scroll={false} role="checkbox" aria-checked={showDismissed}>
          {showDismissed ? <SquareCheck className="text-primary" aria-hidden="true" /> : <Square className="text-muted-foreground" aria-hidden="true" />}
          Show dismissed ({dismissedCount})
        </AppLink>
      </Button>
    ) : null;

  const sortNote = (
    <span className="inline-flex items-center gap-1 text-[13px] whitespace-nowrap text-muted-foreground">
      Sorted by score
      <InfoTip label="How the order is made">
        score = severity × reach × activity × confidence, each factor between 0 and 1, from config/ranking.yaml. Ties go to the higher severity. No model takes part in the
        order, and it cannot be changed here.
      </InfoTip>
    </span>
  );

  const rankedContent =
    ranked.length === 0 ? (
      <EmptyState
        title="No ranked finding matches these filters"
        mood="calm"
        action={
          <Button asChild variant="outline" size="sm">
            <AppLink href={clearHref} scroll={false}>
              Clear filters
            </AppLink>
          </Button>
        }
      >
        <p>{findings.ranked.length} ranked findings exist for this snapshot.</p>
      </EmptyState>
    ) : (
      <PageStack>
        <ResultList repo={repo} title="Ranked findings" findings={shown} persona={persona} snapshotOf={snapshotOf} label={label} triage={triage} places={places} markFirst={page === 1} />
        <Paging page={page} pages={pages} from={(page - 1) * PAGE + 1} to={(page - 1) * PAGE + shown.length} total={ranked.length} hrefFor={(number) => findingsHref(repo, { ...current, page: number > 1 ? String(number) : undefined })} />
      </PageStack>
    );

  const tabs: HashTab[] = [
    ...(allTotal > 0 ? [{ value: "ranked", label: "Ranked", count: ranked.length, content: rankedContent }] : []),
    ...(comparison && gone.length > 0
      ? [
          {
            value: "gone",
            label: "Gone",
            count: gone.length,
            content: <GoneList repo={repo} findings={gone} persona={persona} snapshotOf={snapshotOf} triage={triage} earlier={comparison.earlier.label} current={snapshot?.label ?? "this snapshot"} />,
          },
        ]
      : []),
    ...(unranked.length > 0 ? [{ value: "unranked", label: "Without rank", count: unranked.length, content: <UnrankedList repo={repo} findings={unranked} persona={persona} snapshotOf={snapshotOf} triage={triage} /> }] : []),
    ...(notAnalysed.length > 0
      ? [{ value: "not-analysed", label: "Not analysed", count: notAnalysed.length, content: <NotAnalysedList repo={repo} findings={notAnalysed} persona={persona} snapshotOf={snapshotOf} triage={triage} /> }]
      : []),
  ];

  const emptyState =
    allTotal === 0 ? (
      findingsAnalysed(manifest, snapshot) ? (
        <EmptyState title="No findings for this snapshot" mood="calm">
          <p>Completed detector runs reported no findings.</p>
        </EmptyState>
      ) : (
        <EmptyState title="Findings analysis unavailable" command="checky run">
          <p>The export has no completed detector run for this snapshot.</p>
        </EmptyState>
      )
    ) : null;

  const count = findings.ranked.length + findings.unranked.length;
  const title = total > 0 ? `${count} ${count === 1 ? "finding" : "findings"}` : "Findings";
  const description =
    findings.ranked.length > 0
      ? distributionSentence(bandCounts(findings.ranked.map((finding) => finding.score)))
      : total > 0
        ? findings.unranked.length > 0
          ? "None of them has a rank."
          : "Every entry was not analysed, so none of them is a finding about the code."
        : comparison && gone.length > 0
          ? `${gone.length} findings of ${comparison.earlier.label} are gone.`
          : null;

  return (
    <PageStack>
      <PageHeader title={title} description={description}>
        <SnapshotSwitch snapshots={manifest?.snapshots ?? []} current={snapshot?.label} hrefFor={hrefFor} />
      </PageHeader>

      {findings.ranked.length > 0 || groups.length > 0 || dismissedToggle ? (
        <div className="flex flex-col gap-4">
          {/* The two charts side by side, so the list starts on the first screen. */}
          <div className={cn("grid min-w-0 gap-4", findings.ranked.length > 0 && overTime && "xl:grid-cols-[minmax(0,1fr)_340px]")}>
          {findings.ranked.length > 0 ? (
            <ScoreChart
              findings={findings.ranked}
              band={band}
              range={range}
              listed={ranked.map((finding) => finding.id)}
              pageSize={PAGE}
              currentPage={page}
              filtered={filtered}
              inScores={inScores}
              hrefOf={(finding) => withPersona(findingHref(repo, finding.id), persona)}
              bandHref={(next) => href({ band: next ? bandId(next) : undefined, score: undefined })}
              categoryHref={(value) => href({ category: value === chosen.category ? undefined : value })}
              activeCategory={chosen.category}
              dismissalOf={(finding) => dismissals[triageKey(finding)]?.reason ?? (isDismissed(finding) ? "" : null)}
            />
          ) : null}
          {overTime ? <FindingsOverTime chart={overTime} hrefFor={hrefFor} /> : null}
          </div>
          {groups.length > 0 || dismissedToggle ? (
            <FilterRow
              active={active}
              groups={groups}
              clearHref={clearHref}
              end={
                <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                  {dismissedToggle}
                  {allTotal > 0 ? sortNote : null}
                </div>
              }
            />
          ) : null}
        </div>
      ) : null}

      {emptyState}
      {/* The other lists are secondary, so their switch only appears when one of them has entries. A single
          list still carries the id its tab would have, so a link to #ranked or #gone lands on it. */}
      {tabs.length > 1 ? (
        <HashTabs
          label="Finding lists"
          defaultValue={tabs[0]?.value}
          tabs={tabs}
          listClassName="[&>button]:h-8 [&>button]:px-3 [&>button]:text-[13px]"
        />
      ) : tabs[0] ? (
        <section id={tabs[0].value} aria-label={typeof tabs[0].label === "string" ? tabs[0].label : undefined} className="scroll-mt-24">
          {tabs[0].content}
        </section>
      ) : null}
    </PageStack>
  );
}

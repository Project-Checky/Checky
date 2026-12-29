import type { Metadata } from "next";
import { Suspense } from "react";

import { EmptyState } from "@/components/EmptyState";
import { FeatureEmpty } from "@/components/FeatureEmpty";
import { HashTabs, type HashTab } from "@/components/HashTabs";
import { OverTime } from "@/components/OverTime";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { Segmented } from "@/components/Segmented";
import { DiffGraph } from "@/components/views/DiffGraph";
import { apiTrend } from "@/lib/apiModules";
import { getManifest, getNoteIndex, getNotes } from "@/lib/board";
import { API_TYPES, changepoints, codeLines, driftVerdicts, listAllPairs, listPairs, repoTrend, shownCount, type PairInfo, type Verdict } from "@/lib/drift";
import { switchedOff } from "@/lib/features";
import { formatInt } from "@/lib/format";
import { str } from "@/lib/payload";
import { releasesOf } from "@/lib/releaseMarks";

import { changeGroups } from "./AllChanges";
import { ApiSurface } from "./ApiSurface";
import { ChangeGroups } from "./ChangeGroups";
import { Changepoints } from "./Changepoints";
import { DirectionList } from "./DirectionList";
import { FileMix } from "./FileMix";
import { FollowHash } from "./FollowHash";
import { loadCauses } from "./IntroducedBy";
import { OpenOnHash } from "./OpenOnHash";
import { Planned } from "./Planned";
import { resolvePeriod } from "./period";
import { Ribbon } from "./Ribbon";
import { Shifts } from "./Shifts";
import { counted, dayDate, linkSmall, type DriftState } from "./shared";

export const metadata: Metadata = { title: "Drift" };

const single = (value: string | string[] | undefined) => (Array.isArray(value) ? value[0] : value);

/** Rows of the biggest shifts. */
const LEAD = 6;
/** The metric of the ribbon, when the export has it at every snapshot. */
const RIBBON_METRIC = "repo.module_edges";

/** The period in plain words: since a date when it ends at the newest snapshot, else between two dates. */
function periodTitle(pair: PairInfo, newest: string | undefined): string {
  const from = dayDate(pair.from?.date);
  const to = dayDate(pair.to?.date);
  if (!from || !to) return `Changes from ${pair.fromLabel} to ${pair.toLabel}`;
  if (from === to) return `Changes on ${from}, from ${pair.fromLabel} to ${pair.toLabel}`;
  if (pair.toCommit === newest) return `Changes since ${from}`;
  return `Changes between ${from} and ${to}`;
}

export default async function DriftPage(props: PageProps<"/[repo]/drift">) {
  const [{ repo }, searchParams] = await Promise.all([props.params, props.searchParams]);
  const [manifest, keyPairs, allPairs] = await Promise.all([getManifest(repo), listPairs(repo), listAllPairs(repo)]);
  const period = await resolvePeriod(repo, manifest, keyPairs, allPairs, single(searchParams.pair));

  if (!period) {
    return (
      <PageStack>
        <PageHeader title="Drift" description="What differs between two snapshots of the code, and whether it was planned." />
        <EmptyState title="No pair of snapshots" command="checky run">
          <p>Drift compares two snapshots of the code. This export holds {manifest?.snapshots.length ?? 0} snapshots and no pair.</p>
        </EmptyState>
      </PageStack>
    );
  }

  // without this the page would count zero differences, as if nothing had changed
  if (switchedOff(manifest, "drift")) {
    return (
      <PageStack>
        <PageHeader title="Drift" description="What differs between two snapshots of the code, and whether it was planned." />
        <FeatureEmpty manifest={manifest} feature="drift">
          {null}
        </FeatureEmpty>
      </PageStack>
    );
  }

  const snapshots = manifest?.all_snapshots ?? [];
  const { pair, summed, items, unresolved, steps, stepNames } = period;
  const [verdicts, points, trend, index, surfaces, decisions] = await Promise.all([
    driftVerdicts(repo),
    changepoints(repo),
    repoTrend(repo),
    getNoteIndex(repo),
    getNotes(repo, "api.surface"),
    getNotes(repo, "adr"),
  ]);
  const github = manifest?.github;
  const releases = releasesOf(await getNotes(repo, "deploy.event"));
  const scopeParam = single(searchParams.graph);
  const state: DriftState = {
    repo,
    pair: pair.label,
    scope: scopeParam === "all" || scopeParam === "changes" ? scopeParam : undefined,
    show: single(searchParams.show) ?? "",
    api: single(searchParams.api) ?? "",
  };

  const { count, direction, exact, total } = period.counts;
  const worse = direction("worse");
  const better = direction("better");
  const reviewed = items.map((item) => verdicts.get(item.note.id)).filter((verdict): verdict is Verdict => verdict !== undefined);
  const lead = items.slice(0, LEAD);
  const causes = await loadCauses(repo, pair);
  const code = new Map(await Promise.all(lead.map(async (item) => [item.note.id, await codeLines(repo, item.note.id)] as const)));

  // A step is reached through its bar, so the row of links offers the other pairs and the key ones.
  const stepLabels = new Set(steps.flatMap((step) => (step.pair ? [step.pair.label] : [])));
  const keyLabels = new Set(keyPairs.map((entry) => entry.label));
  const named = allPairs.filter((entry) => keyLabels.has(entry.label) || !stepLabels.has(entry.label));
  // A lone period that is also the only bar would be a second control for the same thing.
  const periods = named.length === 1 && stepLabels.has(named[0]?.label ?? "") ? [] : named;
  const series = trend.find((entry) => entry.metric === RIBBON_METRIC) ?? trend[0] ?? null;
  const ribbon = (
    <Ribbon repo={repo} snapshots={snapshots} steps={steps} periods={periods} pair={pair} series={series} changepoints={points} everything={period.everything} isEverything={period.isEverything} releases={releases} />
  );
  const hasRibbon = snapshots.length >= 2;

  const groups = changeGroups({ state, pair, github, items, count, verdicts, notes: index, stepNames, causes });
  const apiItems = items.filter((item) => API_TYPES.includes(item.type));
  const apiTotal = count(...API_TYPES);
  const surfaceAt = (commit: string, frame: string | undefined) =>
    surfaces.find((note) => note.frame === frame) ?? surfaces.find((note) => str(note.payload.commit) === commit && commit !== "");
  const surfaceBefore = surfaceAt(pair.fromCommit, pair.from?.frame);
  const surfaceAfter = surfaceAt(pair.toCommit, pair.to?.frame);
  const endpointTrend = apiTrend(surfaces, snapshots);
  const hasApi = apiItems.length > 0 || apiTotal > 0 || Boolean(surfaceBefore || surfaceAfter || unresolved) || endpointTrend.points.length > 1;

  const differences = counted(total, exact ? "difference" : "exported difference", exact ? "differences" : "exported differences");
  const directions = `${formatInt(worse)} made things worse, ${formatInt(better)} made things better.`;
  const reading = summed ? (
    <>
      <span className="block">
        {`${differences} over ${counted(summed.steps, "step", "steps")} between ${pair.fromLabel} and ${pair.toLabel}, added up step by step. ${total > 0 ? directions : ""}`}
        {summed.missing > 0 ? ` The export has no comparison for ${counted(summed.missing, "step", "steps")} of them.` : ""}
      </span>
      <span className="block text-xs text-faint">The export holds no comparison of these two snapshots, so this is a sum of steps: a change that was later undone counts in both steps.</span>
    </>
  ) : total === 0 ? (
    "No measured differences between the two snapshots."
  ) : (
    `${differences}. ${directions}${items.length === 0 ? " The export holds the counts of this pair, not the single differences." : ""}`
  );

  const showShifts = lead.length > 0;
  const showPlanned = total > 0 || reviewed.length > 0;

  const tabs: HashTab[] = [
    {
      value: "graph",
      label: "Module graph",
      // The canvas lays itself out on mount and fits to its container, so it mounts only once its tab is shown
      lazy: true,
      content: summed ? (
        <p className="rounded-lg bg-muted px-4 py-3 text-[13px] text-muted-foreground">
          There is no single module graph for a range of {summed.steps} steps. Pick one step with its bar, or an exported period, to see the graph of that comparison.
        </p>
      ) : (
        <Suspense fallback={<p className="text-[13px] text-muted-foreground">Loading the graph</p>}>
          {/* DiffGraph is also drawn in answers, so the page names the box, not the graph. */}
          <div data-checky-box="" data-checky-title="Changed part of the module graph" className="min-w-0">
            <DiffGraph repo={repo} pair={pair.label} scope={state.scope} scopeParam="graph" withLight />
          </div>
        </Suspense>
      ),
    },
    ...(groups.length > 0
      ? [{ value: "all", label: "All changes", count: formatInt(total), content: <ChangeGroups groups={groups} defaultOpen={groups.some((group) => group.id === state.show) ? state.show : undefined} /> }]
      : []),
    ...(hasApi
      ? [
          {
            value: "api-surface",
            label: "API surface",
            count: apiTotal > 0 ? formatInt(apiTotal) : undefined,
            content: <ApiSurface state={state} pair={pair} github={github} items={apiItems} total={apiTotal} exact={exact} unresolved={unresolved} surfaceBefore={surfaceBefore} surfaceAfter={surfaceAfter} trend={endpointTrend} />,
          },
        ]
      : []),
    {
      value: "over-time",
      label: "Over time",
      count: points.length > 0 ? points.length : undefined,
      content: (
        <PageGrid>
          <Panel
            title="Repo metrics"
            description="At every snapshot, quarterly ones included"
            info="One small chart per metric on a shared time axis. Bands mark changepoints: steps in which the module graph changed more than in the other steps. Dashed lines mark the two snapshots of this pair."
            id="time"
          >
            <OverTime repo={repo} series={trend} changepoints={points} pair={pair} releases={releases} />
            <FileMix repo={repo} />
          </Panel>
          <Changepoints repo={repo} points={points} pair={pair} notes={index} decisions={decisions} />
        </PageGrid>
      ),
    },
  ];
  // The search params that expand something also pick the tab that holds it.
  const wanted = state.api || state.show === "api" ? "api-surface" : groups.some((group) => group.id === state.show) ? "all" : "graph";
  const defaultTab = tabs.some((tab) => tab.value === wanted) ? wanted : "graph";

  return (
    <PageStack>
      <PageHeader
        title={periodTitle(pair, snapshots.at(-1)?.commit)}
        description={reading}
        actions={
          !hasRibbon && periods.length > 1 ? (
            <Segmented label="Pair" options={periods.map((entry) => ({ label: entry.label, href: `/${repo}/drift?pair=${encodeURIComponent(entry.label)}`, active: entry.label === pair.label }))} />
          ) : null
        }
      />

      {ribbon}

      {showShifts || showPlanned ? (
        <PageGrid id="largest" className="scroll-mt-24 items-stretch">
          {showShifts ? (
            <Panel data-checky-target="shifts" title="The biggest shifts, before and after" description={shownCount(lead.length, total) || undefined} info="Ordered by the share of the later system each difference touches." span={showPlanned ? 7 : 12}>
              <Shifts repo={repo} items={lead} verdicts={verdicts} pair={pair} github={github} code={code} notes={index} stepNames={stepNames} causes={causes} />
              {groups.length > 0 && items.length > lead.length ? (
                <p className="border-t border-border pt-3">
                  <a href="#all" className={linkSmall}>
                    See all {formatInt(total)} under All changes
                  </a>
                </p>
              ) : null}
            </Panel>
          ) : null}
          {showPlanned ? (
            <Panel title={reviewed.length > 0 ? "Direction and intent" : "Better or worse"} span={showShifts ? 5 : 12}>
              <Planned repo={repo} total={total} worse={worse} better={better} exact={exact} verdicts={reviewed} decisions={decisions}>
                {total > 0 ? (
                  <div className="flex flex-col gap-2">
                    <DirectionList state={state} id="worse" items={items.filter((item) => item.direction === "worse")} measured={worse} verdicts={verdicts} notes={index} stepNames={stepNames} />
                    <DirectionList state={state} id="better" items={items.filter((item) => item.direction === "better")} measured={better} verdicts={verdicts} notes={index} stepNames={stepNames} />
                  </div>
                ) : null}
              </Planned>
            </Panel>
          ) : null}
        </PageGrid>
      ) : null}

      {/* The tab row scrolls without a scrollbar, so on a phone it wraps instead of hiding a tab. */}
      <HashTabs label="Drift in detail" defaultValue={defaultTab} tabs={tabs} wrap />
      <Suspense fallback={null}>
        <FollowHash />
      </Suspense>
      <OpenOnHash ids="largest worse better" />
    </PageStack>
  );
}

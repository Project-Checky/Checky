import type { Metadata } from "next";

import { ChangeTreemap, landedModules } from "@/components/briefing/ChangeTreemap";
import { FileScatter } from "@/components/briefing/FileScatter";
import { EmptyState } from "@/components/EmptyState";
import { FeatureEmpty } from "@/components/FeatureEmpty";
import { AreaOwners } from "@/components/insights/AreaOwners";
import { BugReports } from "@/components/insights/BugReports";
import { ModuleFilter, ModulePanel } from "@/components/insights/ModulePanel";
import { ModuleScatter } from "@/components/insights/ModuleScatter";
import { MoreMetrics } from "@/components/insights/MoreMetrics";
import { WidestMerges } from "@/components/insights/WidestMerges";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Segmented } from "@/components/Segmented";
import { getManifest } from "@/lib/board";
import { getInsights } from "@/lib/insights";
import { areaOf } from "@/lib/insightsFacts";
import { parsePersona } from "@/lib/persona";
import { firstParam, withParams } from "@/lib/snapshots";
import { comparisonLabel, comparisonPhrase, comparisonTitle, getToday } from "@/lib/today";

export const metadata: Metadata = { title: "Insights" };

/**
 * The analysis charts behind the briefing (docs/adr/0325): where the changes landed, which files to be careful
 * with, the merges that reach the most modules and who carries the busiest areas (docs/adr/0326). The briefing
 * names the topics; this page shows the whole picture, for both roles. What another tab already shows stays
 * there: the module map on Map, the structure over time on Drift, the team on Team.
 *
 * A tile of the map "Changes by module" filters the page to its module (search param "module",
 * docs/adr/0334): the map stands first, the panel of the module under it, and the charts below show the
 * module in their data.
 */
export default async function InsightsPage(props: PageProps<"/[repo]/insights">) {
  const [{ repo }, searchParams] = await Promise.all([props.params, props.searchParams]);
  const role = parsePersona(searchParams.persona);
  const today = await getToday(repo, role, firstParam(searchParams.since));
  if (!today) {
    return (
      <PageStack>
        <PageHeader title="Insights" description="The charts behind the briefing." />
        <FeatureEmpty manifest={await getManifest(repo)} feature="briefing">
          <EmptyState title="No charts yet">The export of this repository holds no facts of a comparison. They appear after the next run.</EmptyState>
        </FeatureEmpty>
        <MoreMetrics repo={repo} />
      </PageStack>
    );
  }
  const { facts, comparisons } = today;
  // The export of a run before the thinker insights.facts has no such note: its charts are then not drawn.
  const insights = await getInsights(repo, facts);
  // A module of the map of this comparison. Any other name in the address is no filter.
  const chosen = landedModules(facts).find((entry) => entry.module === firstParam(searchParams.module));
  const picked = chosen?.module ?? "";
  // The comparison shown by default stays out of the address.
  const since = facts.compare === today.byDefault ? undefined : facts.compare;
  const address = (params: { since?: string; module?: string }) => withParams(`/${repo}/insights`, { since, module: picked || undefined, ...params });

  return (
    <PageStack>
      <PageHeader
        title="Insights"
        description={`The charts behind the briefing, for ${comparisonPhrase(facts)}.`}
        meta={picked ? <ModuleFilter module={picked} clearHref={address({ module: undefined })} /> : undefined}
        actions={
          comparisons.length > 1 ? (
            <Segmented
              label="Compare with"
              showLabel={false}
              options={comparisons.map((entry) => ({
                label: comparisonLabel(entry),
                href: address({ since: entry.compare === today.byDefault ? undefined : entry.compare }),
                active: entry.compare === facts.compare,
                title: comparisonTitle(entry),
              }))}
            />
          ) : null
        }
      />
      <ChangeTreemap facts={facts} selected={picked} hrefFor={(name) => address({ module: name })} />
      {chosen ? <ModulePanel repo={repo} facts={facts} role={role} module={chosen} byModule={insights?.byModule ?? null} since={since} /> : null}
      <PageGrid>
        <FileScatter repo={repo} facts={facts} module={picked} />
        <ModuleScatter repo={repo} module={picked} />
      </PageGrid>
      {insights?.widest ? <WidestMerges facts={facts} widest={insights.widest} module={picked} /> : null}
      {insights?.areas ? <AreaOwners areas={insights.areas} module={picked} area={picked ? areaOf(picked, insights.groups) : ""} /> : null}
      <BugReports repo={repo} />
      <MoreMetrics repo={repo} />
    </PageStack>
  );
}

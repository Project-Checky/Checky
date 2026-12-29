import type { Metadata } from "next";

import { AppLink } from "@/components/AppLink";
import { EmptyState } from "@/components/EmptyState";
import { PageGrid } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getManifest, getNotes } from "@/lib/board";
import { detectorName } from "@/lib/detectors";
import { getFindings } from "@/lib/findings";
import { headSnapshot } from "@/lib/format";
import { findingHref } from "@/lib/links";
import { formatMetric, ownedBy, pluginMetrics, pluginsOf } from "@/lib/plugins";

export const metadata: Metadata = { title: "Plugins" };

/** Rows of a list before it refers to the page Findings, or is cut. */
const SHOWN = 20;

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** What the plugins of this installation found at the newest snapshot. It works for every plugin and knows none of them. */
export default async function PluginsPage(props: PageProps<"/[repo]/plugins">) {
  const { repo } = await props.params;
  const manifest = await getManifest(repo);
  const plugins = pluginsOf(manifest);
  const head = headSnapshot(manifest);
  // the newest snapshot, the repository as a whole, and the comparisons that end at that snapshot
  const frames = new Map([["repo", ""], ...(head ? [[head.frame, ""] as const] : []), ...(manifest?.pairs ?? []).filter((pair) => pair.to === head?.commit).map((pair) => [pair.frame, pair.label] as const)]);
  const [findings, metricNotes] = await Promise.all([getFindings(repo, head), getNotes(repo, "metric.value")]);

  return (
    <PageGrid>
      <PageHeader title="Plugins" description={`What the plugins found in ${manifest?.display_name ?? repo}.`} />
      {plugins.length === 0 ? (
        <EmptyState title="No plugin runs here">
          <p>
            Plugins add findings and metrics of your own. <code>docs/plugins.md</code> says how to write and install one.
          </p>
        </EmptyState>
      ) : null}
      {plugins.map((plugin) => {
        const found = findings.ranked.filter((finding) => ownedBy(plugin, finding.detector));
        const metrics = pluginMetrics(metricNotes, plugin, frames);
        return (
          <Panel key={plugin} id={plugin} title={plugin} description={`${count(found.length, "finding", "findings")}, ${count(metrics.length, "metric value", "metric values")}`}>
            {found.length > 0 ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-16 text-right">Rank</TableHead>
                    <TableHead>Finding</TableHead>
                    <TableHead>Type</TableHead>
                    <TableHead>Module</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {found.slice(0, SHOWN).map((finding) => (
                    <TableRow key={finding.id}>
                      <TableCell className="text-right tabular-nums">{finding.rank}</TableCell>
                      <TableCell className="[overflow-wrap:anywhere] whitespace-normal">
                        <AppLink href={findingHref(repo, finding.id)}>{finding.title}</AppLink>
                        {finding.files[0] ? <span className="ml-2 font-mono text-xs text-muted-foreground">{finding.files[0].split("/").at(-1)}</span> : null}
                      </TableCell>
                      <TableCell>{detectorName(finding.detector, finding.names)}</TableCell>
                      <TableCell>{finding.modules.join(", ")}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : null}
            {found.length > SHOWN ? (
              <p className="text-[13px] text-muted-foreground">
                The {SHOWN} highest ranked. <AppLink href={`/${repo}/findings`}>All findings</AppLink>
              </p>
            ) : null}
            {metrics.length > 0 ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Metric</TableHead>
                    <TableHead>Module</TableHead>
                    <TableHead className="text-right">Value</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {metrics.slice(0, SHOWN).map((metric) => (
                    <TableRow key={metric.id}>
                      <TableCell>
                        {metric.label}
                        {metric.pair ? <span className="ml-2 font-mono text-xs text-muted-foreground">{metric.pair}</span> : null}
                      </TableCell>
                      <TableCell>{metric.module || <span className="text-muted-foreground">whole repository</span>}</TableCell>
                      <TableCell className="text-right tabular-nums">
                        {formatMetric(metric.value)} {metric.unit}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : null}
            {metrics.length > SHOWN ? <p className="text-[13px] text-muted-foreground">The first {SHOWN} of {metrics.length} values.</p> : null}
            {found.length === 0 && metrics.length === 0 ? <p className="text-sm text-muted-foreground">It reported nothing for the newest snapshot.</p> : null}
          </Panel>
        );
      })}
    </PageGrid>
  );
}

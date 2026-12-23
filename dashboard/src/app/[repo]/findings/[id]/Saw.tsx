import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Fold } from "@/components/Fold";
import { statValue } from "@/components/Tiles";
import { formatMeasure, isStructured, measureLabel, measureRows } from "@/components/views/Measures";
import { MiniGraph } from "@/components/views/MiniGraph";
import { capitalize } from "@/lib/detectors";
import { formatPercent } from "@/lib/format";
import type { Finding } from "@/lib/findings";
import { edgeKey, type ModuleGraph } from "@/lib/graph";
import { mapHref } from "@/lib/links";

import type { GraphParts } from "./graphParts";
import { HotspotChart, type HotspotPoint } from "./HotspotChart";
import { plural, text } from "./words";

type Format = "count" | "percent" | "text";

interface KeyMeasure {
  key: string;
  label: string;
  format?: Format;
}

// The values of each detector a reader needs first. Every other measure shows quieter below.
// A detector not listed here gets its first numbers under their raw names.
const KEY_MEASURES: Record<string, KeyMeasure[]> = {
  // A hotspot shows what a developer can check in the file. "complexity" counts functions plus decision
  // points and follows the lines of the file, so it stands in the quiet list under that name (docs/adr/0322).
  hotspot: [
    { key: "commits_12m", label: "commits in twelve months" },
    { key: "non_blank_lines", label: "non-blank lines" },
    { key: "functions", label: "functions" },
    { key: "highest_complexity", label: "complexity of the most complex function" },
  ],
  untested_hotspot: [
    { key: "churn_12m", label: "commits in twelve months" },
    { key: "non_blank_lines", label: "non-blank lines" },
    { key: "functions", label: "functions" },
    { key: "highest_complexity", label: "complexity of the most complex function" },
    { key: "referenced_by_name", label: "named by a test", format: "text" },
  ],
  knowledge_island: [
    { key: "top_share", label: "of the commits by one author", format: "percent" },
    { key: "authors", label: "authors" },
    { key: "commits", label: "commits" },
  ],
  hidden_coupling: [
    { key: "shared_commits", label: "commits changed both files" },
    { key: "share", label: "of the commits of the less often changed file", format: "percent" },
  ],
  "cycle.file": [
    { key: "files", label: "files in the cycle" },
    { key: "file_edges", label: "references between them" },
  ],
  "cycle.module": [
    { key: "modules", label: "modules in the cycle" },
    { key: "edges", label: "dependencies between them" },
    { key: "references", label: "references" },
  ],
  hub: [
    { key: "fan_in", label: "files depend on it" },
    { key: "fan_out", label: "files it depends on" },
  ],
  duplicates: [
    { key: "lines", label: "duplicated lines" },
    { key: "runs", label: "duplicated blocks" },
  ],
  oversized_component: [
    { key: "loc", label: "lines of code" },
    { key: "ratio", label: "times the median module" },
    { key: "share_of_repo", label: "of the repository", format: "percent" },
  ],
  unstable_dependency: [
    { key: "instability", label: "instability of the module" },
    { key: "worst_instability", label: "instability of the least stable dependency" },
    { key: "less_stable", label: "dependencies less stable than the module" },
  ],
  scanner: [
    { key: "severity", label: "severity", format: "text" },
    { key: "occurrences", label: "occurrences" },
  ],
  thin_review: [
    { key: "thin_lines", label: "lines from thinly reviewed pull requests" },
    { key: "thin_pull_requests", label: "thinly reviewed pull requests" },
    { key: "thin_share", label: "of the lines added with a review record", format: "percent" },
  ],
  disabled_tests: [
    { key: "tests", label: "tests switched off" },
    { key: "test_files", label: "test files with a marker" },
    { key: "without_text", label: "tests without a text next to the marker" },
  ],
  rule_violation: [
    { key: "edges", label: "dependencies break the rule" },
    { key: "files", label: "files with such a dependency" },
  ],
};

function keyMeasures(finding: Finding): KeyMeasure[] {
  const listed = (KEY_MEASURES[finding.detector] ?? []).filter((entry) => entry.key in finding.measures && !isStructured(finding.measures[entry.key]));
  if (listed.length > 0) return listed;
  return Object.entries(finding.measures)
    .filter(([, value]) => typeof value === "number")
    .slice(0, 3)
    .map(([key]) => ({ key, label: measureLabel(key) }));
}

/**
 * The measures in three groups: the key figures, the quiet list under them, and the rest for the
 * technical fold. The fold gets zeros that are no key figure (no heuristic edges, a heuristic share of 0)
 * and variants of a key figure that carry the same value ("file_edges" next to "edges"), which would only
 * say the key figure again.
 */
export function splitMeasures(finding: Finding): { keys: KeyMeasure[]; quiet: [string, unknown][]; technical: [string, unknown][] } {
  const keys = keyMeasures(finding);
  const keyNames = new Set(keys.map((entry) => entry.key));
  const quiet: [string, unknown][] = [];
  const technical: [string, unknown][] = [];
  for (const [key, value] of Object.entries(finding.measures)) {
    if (keyNames.has(key) || isStructured(value)) continue;
    const variant = keys.some((entry) => key.endsWith(`_${entry.key}`) && finding.measures[entry.key] === value);
    (value === 0 || value === false || variant ? technical : quiet).push([key, value]);
  }
  return { keys, quiet, technical };
}

function Figure({ value, label, format }: { value: unknown; label: string; format?: Format }) {
  const share = format === "percent" && typeof value === "number" ? value : null;
  const shown = share !== null ? formatPercent(share) : typeof value === "string" ? capitalize(value) : formatMeasure(value);
  return (
    // The label comes first for screen readers (dt before dd); the figure is drawn above it.
    <div className="flex min-w-0 flex-col gap-1.5">
      <dt className="order-2 max-w-[26ch] text-[13px] leading-snug text-muted-foreground">{label}</dt>
      <dd className="order-1 m-0 flex flex-col gap-2">
        <span className={statValue}>{shown}</span>
        {share !== null ? (
          <span aria-hidden="true" className="flex h-1 w-full max-w-40 overflow-hidden rounded-full bg-muted">
            <i className="block h-full rounded-full bg-chart-1" style={{ width: `${Math.round(Math.max(0, Math.min(1, share)) * 100)}%` }} />
          </span>
        ) : null}
      </dd>
    </div>
  );
}

interface SawProps {
  repo: string;
  finding: Finding;
  statement: string;
  graph: ModuleGraph | null;
  parts: GraphParts;
  snapshotLabel?: string;
  /** Every hotspot of the snapshot, for the hotspot picture. */
  hotspots: readonly HotspotPoint[];
  /** Hotspots of the snapshot, with or without values in the export. */
  hotspotTotal: number;
  /** Quiet lines at the end, for anchors whose part has nothing to show. */
  children?: ReactNode;
}

/** Part 1: the measured facts, with a picture when the export has the data for one. */
export function Saw({ repo, finding, statement, graph, parts, snapshotLabel, hotspots, hotspotTotal, children }: SawProps) {
  const { keys, quiet: rest } = splitMeasures(finding);
  const drawGraph = graph !== null && parts.edges.length > 0;
  const highlight = parts.edges.map((edge) => edge.selector);

  return (
    <>
      {drawGraph ? (
        <div id="graph" className="flex scroll-mt-24 flex-col gap-3">
          <MiniGraph repo={repo} graph={graph} modules={parts.involved} highlight={highlight} snapshot={snapshotLabel} />
          <div className="flex flex-wrap items-baseline gap-x-6 gap-y-2">
            <AppLink href={mapHref(repo, { snapshot: snapshotLabel, highlight: parts.involved })} className="text-[13px]">
              Show in the map
            </AppLink>
            <Fold summary="Dependencies named by the finding" count={parts.edges.length} className="basis-full">
              <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(min(100%,280px),1fr))] gap-x-8 p-0">
                {parts.edges.map((edge) => {
                  const weight = graph.edgeByKey.get(edgeKey(edge.src, edge.dst))?.weight;
                  return (
                    <li key={edge.selector} className="flex flex-wrap items-baseline justify-between gap-x-3 py-1">
                      <AppLink
                        href={mapHref(repo, { snapshot: snapshotLabel, highlight: parts.involved.slice(0, 40), edge: edge.selector })}
                        className="font-mono text-[13px] link-line"
                      >
                        {edge.src} → {edge.dst}
                      </AppLink>
                      <span className="text-xs text-muted-foreground tabular-nums">
                        {weight === undefined ? "not an edge of this graph" : plural(weight, "reference", "references")}
                      </span>
                    </li>
                  );
                })}
              </ul>
            </Fold>
          </div>
        </div>
      ) : finding.detector === "hotspot" ? (
        <HotspotChart points={hotspots} ownId={finding.id} total={hotspotTotal} />
      ) : null}

      {keys.length > 0 ? (
        <dl className="m-0 flex flex-wrap gap-x-12 gap-y-6">
          {keys.map((entry) => (
            <Figure key={entry.key} value={finding.measures[entry.key]} label={entry.label} format={entry.format} />
          ))}
        </dl>
      ) : null}

      {statement ? <p className="max-w-[72ch] text-sm leading-relaxed text-foreground [overflow-wrap:anywhere]">{statement}</p> : null}

      {rest.length > 0 ? (
        <dl className="m-0 grid max-w-xl grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-6 gap-y-1 text-[13px]">
          {measureRows(Object.fromEntries(rest), finding.detector).map((row) => (
            <div key={row.key} className="col-span-full grid grid-cols-subgrid items-baseline">
              <dt className="text-muted-foreground">{row.label}</dt>
              <dd className="m-0 min-w-0 text-foreground tabular-nums [overflow-wrap:anywhere]">{row.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}

      {children}
    </>
  );
}

/**
 * The detector's statement, or nothing when it opens with the title: most detectors write the title
 * and then the figures the page already draws, so the sentence would say everything a second time.
 */
export function statementOf(finding: Finding): string {
  const note = finding.candidate ?? finding.detailOmitted ?? finding.ranked;
  const summary = text(note?.summary).trim();
  const title = finding.title.replace(/[.\s]+$/, "");
  return title && summary.startsWith(title) ? "" : summary;
}

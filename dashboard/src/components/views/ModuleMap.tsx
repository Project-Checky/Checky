import { Suspense } from "react";

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { DataTable, type Column } from "@/components/DataTable";
import { NoteLink } from "@/components/NoteLink";
import { surfaceInset } from "@/components/surface";
import { getManifest } from "@/lib/board";
import { counted, joinClauses, topList } from "@/lib/chartSummary";
import { formatInt } from "@/lib/format";
import { getModuleGraph } from "@/lib/graph";
import { findingsHref, moduleHref } from "@/lib/links";
import { cn } from "@/lib/utils";

import { MapLoosePairs } from "./MapLoosePairs";
import { ModuleMapCanvas } from "./ModuleMapCanvas";
import { getMapOverlay } from "./mapOverlay";
import { ToneBadge } from "./ToneBadge";
import { moduleFindings, toMapData } from "./mapData";
import type { MapInitial, MapNode } from "./mapTypes";

interface ModuleMapProps {
  repo: string;
  /** Label of the snapshot. Default: the newest. */
  snapshot?: string;
  /** Frame named by a saved answer. */
  frame?: string;
  /** Names of modules to mark. */
  highlight?: string[];
  /** State of the controls, from the search params of a page. */
  initial?: MapInitial;
  /** Keeps the state of the controls in the address. Only for a page that shows one map. */
  syncUrl?: boolean;
  /** Leaves out the table of modules, when the map is one part of a longer page. */
  hideTable?: boolean;
}

const MISSING = cn(surfaceInset, "text-[13px] text-muted-foreground");

const TONE_TITLE = {
  red: "At least one finding of this module is among the first ten",
  warn: "Findings of lower rank",
  muted: "Only findings that were not analysed",
} as const;

/**
 * The module graph of one snapshot: modules as nodes, references between modules as weighted edges.
 * The table below the canvas lists the same modules, so the view also works without the canvas.
 */
export async function ModuleMap({ repo, snapshot, frame, highlight = [], initial, syncUrl = false, hideTable = false }: ModuleMapProps) {
  const [manifest, graph] = await Promise.all([getManifest(repo), getModuleGraph(repo, snapshot, frame)]);
  if (!graph) {
    return (
      <p className={MISSING}>
        {frame ? "The graph of the recorded snapshot is no longer in the export." : (
          <>The export holds no dependency graph{snapshot ? ` for the snapshot ${snapshot}` : ""}. The map needs a note of the kind <code>code.dependency_graph</code>.</>
        )}
      </p>
    );
  }
  if (graph.modules.length === 0) {
    return (
      <p className={MISSING}>
        The dependency graph <NoteLink repo={repo} id={graph.note.id} /> names no module.
      </p>
    );
  }

  const label = graph.snapshot?.label;
  const data = toMapData(repo, graph, await moduleFindings(repo, graph.snapshot));
  // The switches live in the address, so only the page of one map gets them.
  const overlay = syncUrl ? await getMapOverlay(repo, graph, initial?.colour, initial?.chords) : null;
  const measure = overlay?.measure ?? null;
  const resolution = graph.note.payload.resolution;
  const rate = typeof resolution === "object" && resolution !== null ? (resolution as Record<string, unknown>).rate : undefined;

  // Modules in a cycle, then modules with findings, are what a reader looks for, so they lead. The sort is
  // stable, so inside each tier the group-and-name order of the graph stays. The canvas keeps data.nodes as is.
  const tier = (row: MapNode) => (row.cycle !== -1 ? 0 : row.findings > 0 ? 1 : 2);
  const tableRows = [...data.nodes].sort((a, b) => tier(a) - tier(b));
  // With a measure chosen, the table follows it: highest first, modules without a value last.
  const cellOf = new Map(measure ? data.nodes.map((node, index) => [node.id, measure.cells[index]!]) : []);
  if (measure) tableRows.sort((a, b) => (cellOf.get(b.id)?.value ?? -1) - (cellOf.get(a.id)?.value ?? -1));

  const columns: Column<MapNode>[] = [
    {
      id: "module",
      header: "Module",
      cell: (row) => (
        <AppLink href={moduleHref(repo, row.id, label)} className="font-mono text-[13px] link-line">
          {row.id}
        </AppLink>
      ),
    },
    { id: "group", header: "Group", cell: (row) => (row.group ? row.group : <span className="text-faint">none</span>) },
    { id: "files", header: "Files", numeric: true, cell: (row) => formatInt(row.files) },
    { id: "loc", header: "Lines", numeric: true, cell: (row) => formatInt(row.loc) },
    { id: "fanIn", header: "Used by", numeric: true, cell: (row) => row.fanIn },
    { id: "fanOut", header: "Uses", numeric: true, cell: (row) => row.fanOut },
    { id: "cycle", header: "Cycle", nowrap: true, cell: (row) => (row.cycle === -1 ? <span className="text-faint">no</span> : <Chip tone="danger">cycle {row.cycle + 1}</Chip>) },
    {
      id: "findings",
      header: "Findings",
      numeric: true,
      cell: (row) =>
        row.findings === 0 ? (
          <span className="text-faint">0</span>
        ) : (
          <AppLink href={findingsHref(repo, { snapshot: label, module: row.id })} className="no-underline" title={TONE_TITLE[row.tone ?? "muted"]}>
            <ToneBadge tone={row.tone ?? "muted"}>{row.findings}</ToneBadge>
          </AppLink>
        ),
    },
    ...(measure
      ? [
          {
            id: "measure",
            header: measure.label,
            numeric: true,
            cell: (row: MapNode) => {
              const cell = cellOf.get(row.id);
              return cell && cell.value !== null ? <span title={cell.counts}>{cell.shown}</span> : <span className="text-faint" title="not measured">none</span>;
            },
          },
        ]
      : []),
  ];

  // What Checky reads of the map: its cycles, its heaviest dependency, the most used modules and the ones with most findings.
  const cycles = graph.cycles;
  const heaviest = [...graph.edges].sort((a, b) => b.weight - a.weight || a.src.localeCompare(b.src))[0];
  const withFindings = data.nodes.filter((node) => node.findings > 0);
  const summary = joinClauses([
    cycles.length === 0
      ? `${counted(graph.modules.length, "module")}, no cycle`
      : cycles.length === 1
        ? `${cycles[0]!.length} of ${counted(graph.modules.length, "module")} in one cycle`
        : `${cycles.length} cycles among ${counted(graph.modules.length, "module")}, the largest with ${cycles[0]!.length}`,
    heaviest ? `heaviest use: ${heaviest.src} uses ${heaviest.dst}, ${counted(heaviest.weight, "reference")}` : "no dependency",
    `${counted(graph.edges.length, "dependency", "dependencies")}`,
    `used by most modules: ${topList(data.nodes.map((node) => ({ name: node.id, value: node.fanIn })), 3)}`,
    withFindings.length > 0 ? `most findings: ${topList(withFindings.map((node) => ({ name: node.id, value: node.findings })), 3)}` : "no finding",
  ]);

  return (
    <div className="flex min-w-0 flex-col gap-3" data-checky-data={summary}>
      <Suspense fallback={<p className={MISSING}>Loading the map</p>}>
        <ModuleMapCanvas key={`${data.graphNote}:${overlay?.chords ?? "uses"}`} data={data} highlight={highlight} initial={initial} syncUrl={syncUrl} overlay={overlay} />
      </Suspense>

      {overlay ? <MapLoosePairs repo={repo} snapshot={label} overlay={overlay} /> : null}

      <p className="flex flex-wrap gap-x-4 gap-y-0.5 text-xs text-muted-foreground">
        <span>
          Source: <NoteLink repo={repo} id={graph.note.id}>{graph.note.summary || graph.note.id}</NoteLink>
        </span>
        {overlay && (overlay.measure || overlay.chords === "cochange") ? (
          <span>
            Colours and lines: <NoteLink repo={repo} id={overlay.note} />
          </span>
        ) : null}
        {typeof rate === "number" ? <span>{(rate * 100).toFixed(1)}% of the references inside the repository were resolved</span> : null}
        {manifest?.github && graph.commit ? (
          <a href={`https://github.com/${manifest.github}/tree/${graph.commit}`} target="_blank" rel="noreferrer" className="font-mono link-line">
            commit {graph.commit.slice(0, 8)}
          </a>
        ) : null}
      </p>

      {hideTable ? null : (
        <div className="overflow-hidden rounded-lg bg-card shadow-card">
          <DataTable
            columns={columns}
            rows={tableRows}
            rowKey={(row) => row.id}
            caption={
              measure
                ? `Modules of ${label ?? "this snapshot"} by ${measure.label.toLowerCase()}, highest first`
                : `Modules of ${label ?? "this snapshot"}: in a cycle first, then with findings, then by group and name`
            }
          />
        </div>
      )}
    </div>
  );
}

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { DataTable, type Column } from "@/components/DataTable";
import { NoteLink } from "@/components/NoteLink";
import { HashTabs } from "@/components/HashTabs";
import { PageGrid } from "@/components/PageGrid";
import { Panel } from "@/components/Panel";
import { Tiles } from "@/components/Tiles";
import { surfaceInset } from "@/components/surface";
import { subTitle } from "@/components/type";
import { getManifest, query } from "@/lib/board";
import { getFindings } from "@/lib/findings";
import { formatInt } from "@/lib/format";
import { fileUrl, getModuleFileEdges, getModuleGraph, type FileEdge, type GraphEdge } from "@/lib/graph";
import { mapHref, moduleHref } from "@/lib/links";
import { DECLARED_DETAILS, metricLabel } from "@/lib/plugins";
import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

import { FindingList } from "./FindingList";
import { formatMeasure } from "./Measures";
import { ModuleEndpoints } from "./ModuleEndpoints";
import { ModuleOverTime } from "./ModuleOverTime";

interface GraphFocusProps {
  repo: string;
  /** Name of the module. */
  module: string;
  /** Label of the snapshot. Default: the newest. */
  snapshot?: string;
  /** Frame named by a saved answer. */
  frame?: string;
}

const FILE_EDGES = 30;

const MISSING = cn(surfaceInset, "text-[13px] text-muted-foreground");
const PADDED = "px-5 pb-5 text-[13px] text-muted-foreground";
const MONO_LINK = "font-mono text-xs [overflow-wrap:anywhere] link-line";

const baseName = (path: string): string => path.split("/").at(-1) ?? path;

function Neighbours({
  repo,
  title,
  edges,
  side,
  snapshot,
}: {
  repo: string;
  title: string;
  edges: GraphEdge[];
  side: "src" | "dst";
  snapshot?: string;
}) {
  const max = Math.max(1, ...edges.map((edge) => edge.weight));
  return (
    <div className="flex min-w-0 flex-col gap-1.5 self-start">
      <h3 className={subTitle}>
        {title} <span className="ml-1 font-mono font-normal text-muted-foreground tabular-nums">{edges.length}</span>
      </h3>
      {edges.length === 0 ? (
        <p className="text-[13px] text-faint">none</p>
      ) : (
        <ul className="m-0 grid list-none grid-cols-[minmax(0,max-content)_minmax(40px,1fr)_max-content] gap-x-2.5 p-0">
          {edges.map((edge) => {
            const other = edge[side];
            return (
              <li key={other} className="col-span-full grid grid-cols-subgrid items-center border-b border-border py-1.5 last:border-b-0">
                <AppLink
                  href={moduleHref(repo, other, snapshot)}
                  className={cn("font-mono text-[13px] text-foreground hover:text-primary hover:underline [overflow-wrap:anywhere]", edge.inCycle && "text-destructive")}
                >
                  {other}
                </AppLink>
                <span className="h-1.5 overflow-hidden rounded-full bg-border">
                  <i
                    className={cn("block h-full rounded-full bg-chart-1", edge.inCycle && "bg-destructive")}
                    style={{ width: `${Math.max(2, Math.round((edge.weight / max) * 100))}%` }}
                  />
                </span>
                <AppLink
                  href={mapHref(repo, { snapshot, edge: `${edge.src}->${edge.dst}` })}
                  className="min-w-[4ch] text-right font-mono text-xs text-muted-foreground tabular-nums no-underline hover:text-primary hover:underline"
                  title={`${edge.weight} references from ${edge.src} to ${edge.dst}. Show the edge in the map.`}
                >
                  {formatInt(edge.weight)}
                </AppLink>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

/**
 * One module with its direct neighbours, its file dependencies in and out,
 * its metrics and its findings.
 */
export async function GraphFocus({ repo, module, snapshot, frame }: GraphFocusProps) {
  const [manifest, graph] = await Promise.all([getManifest(repo), getModuleGraph(repo, snapshot, frame)]);
  const info = graph?.byName.get(module);
  if (!graph || !info) {
    return (
      <p className={MISSING}>
        {graph ? (
          <>
            The dependency graph of {graph.snapshot?.label ?? "this snapshot"} has no module named <code>{module}</code>.{" "}
            <AppLink href={mapHref(repo, { snapshot: graph.snapshot?.label })} className="link-line">
              Open the map
            </AppLink>
          </>
        ) : frame ? "The graph of the recorded snapshot is no longer in the export." : (
          <>The export holds no dependency graph{snapshot ? ` for the snapshot ${snapshot}` : ""}.</>
        )}
      </p>
    );
  }

  const label = graph.snapshot?.label;
  const github = manifest?.github;
  const incoming = graph.edges.filter((edge) => edge.dst === module).sort((a, b) => b.weight - a.weight || a.src.localeCompare(b.src));
  const outgoing = graph.edges.filter((edge) => edge.src === module).sort((a, b) => b.weight - a.weight || a.dst.localeCompare(b.dst));
  const cycleMembers = info.cycle === -1 ? [] : (graph.cycles[info.cycle] ?? []);

  const [fileEdges, findings, metricNotes] = await Promise.all([
    getModuleFileEdges(repo, graph, module, FILE_EDGES),
    getFindings(repo, graph.snapshot),
    query(repo, { kind: "metric.value", where: { subject: `module:${module}` }, frame: graph.note.frame }),
  ]);
  const own = [...findings.ranked, ...findings.unranked, ...findings.notAnalysed].filter((finding) => finding.modules.includes(module));
  const nameOf = (note: Note) => metricLabel(note) ?? String(note.payload.metric ?? note.id);
  const metrics = metricNotes
    .filter((note) => note.status !== "rejected" && note.status !== "superseded")
    .sort((a, b) => nameOf(a).localeCompare(nameOf(b)));

  const fileColumns = (direction: "in" | "out"): Column<FileEdge>[] => [
    {
      id: "from",
      header: direction === "in" ? "File that uses the module" : "File of the module",
      cell: (row) => {
        const url = fileUrl(github, graph.commit, row.srcFile, row.line);
        const text = `${baseName(row.srcFile)}${row.line > 0 ? `:${row.line}` : ""}`;
        return (
          <span className="flex min-w-0 flex-col" title={row.srcFile}>
            {url ? (
              <a href={url} target="_blank" rel="noreferrer" className={MONO_LINK}>
                {text}
              </a>
            ) : (
              <span className="font-mono text-xs [overflow-wrap:anywhere]">{text}</span>
            )}
            {direction === "in" ? <span className="text-[11px] text-faint">{row.srcModule}</span> : null}
          </span>
        );
      },
    },
    {
      id: "to",
      header: direction === "in" ? "File of the module" : "File it uses",
      cell: (row) => {
        const url = fileUrl(github, graph.commit, row.dstFile);
        return (
          <span className="flex min-w-0 flex-col" title={row.dstFile}>
            {url ? (
              <a href={url} target="_blank" rel="noreferrer" className={MONO_LINK}>
                {baseName(row.dstFile)}
              </a>
            ) : (
              <span className="font-mono text-xs [overflow-wrap:anywhere]">{baseName(row.dstFile)}</span>
            )}
            {direction === "out" ? <span className="text-[11px] text-faint">{row.dstModule}</span> : null}
          </span>
        );
      },
    },
    {
      id: "how",
      header: "Found by",
      nowrap: true,
      cell: (row) =>
        row.heuristic ? (
          <Chip tone="dm" mono title="Found by a heuristic: same package, wildcard import or index file">
            heuristic
          </Chip>
        ) : (
          <span className="font-mono text-[11px] whitespace-nowrap text-faint" title="Resolved through an import">
            import
          </span>
        ),
    },
  ];
  const metricColumns: Column<Note>[] = [
    {
      id: "metric",
      header: "Metric",
      nowrap: true,
      // The name opens the note. A column with the note id did not fit next to the findings.
      cell: (row) => (
        <NoteLink repo={repo} id={row.id} title="Open the metric note with its trace">
          {nameOf(row)}
        </NoteLink>
      ),
    },
    {
      id: "value",
      header: "Value",
      numeric: true,
      cell: (row) => (
        <>
          {formatMeasure(row.payload.value)}
          {typeof row.payload.unit === "string" && row.payload.unit ? <span className="font-sans text-xs text-faint"> {row.payload.unit}</span> : null}
        </>
      ),
    },
    {
      id: "details",
      header: "Details",
      cell: (row) => {
        const details = row.payload.details;
        const entries = typeof details === "object" && details !== null ? Object.entries(details as Record<string, unknown>).filter(([key]) => !DECLARED_DETAILS.has(key)) : [];
        return entries.length === 0 ? (
          <span className="text-faint">none</span>
        ) : (
          <span className="font-mono text-xs">{entries.map(([key, value]) => `${key} ${formatMeasure(value)}`).join(", ")}</span>
        );
      },
    },
  ];

  const fileTable = (direction: "in" | "out") =>
    fileEdges.available ? (
      <DataTable
        columns={fileColumns(direction)}
        rows={direction === "in" ? fileEdges.incoming : fileEdges.outgoing}
        rowKey={(row) => `${row.srcFile}|${row.dstFile}`}
        empty={direction === "in" ? "No file of another module refers to this module." : "This module refers to no file of another module."}
      />
    ) : (
      <p className={PADDED}>The export holds no attachment for the dependency graph, so file-level edges cannot be listed.</p>
    );

  return (
    <div className="flex flex-col gap-4">
      <Tiles
        data-checky-box=""
        data-checky-title={`Size of ${module}`}
        data-checky-sources={graph.note.id}
        items={[
          { label: "Files", value: formatInt(info.files) },
          { label: "Lines of code", value: formatInt(info.loc) },
          { label: "References in", value: formatInt(info.weightIn), hint: `from ${incoming.length} ${incoming.length === 1 ? "module" : "modules"}` },
          { label: "References out", value: formatInt(info.weightOut), hint: `to ${outgoing.length} ${outgoing.length === 1 ? "module" : "modules"}` },
          ...(fileEdges.available ? [{ label: "Inside the module", value: formatInt(fileEdges.internal), hint: "references" }] : []),
        ]}
      />
      <PageGrid>
        <Panel
          data-checky-title={`Neighbours of ${module}`}
          title="Neighbours"
          description={`direct dependencies at ${label ?? "this snapshot"}`}
          info="The number on the right of a neighbour is the count of references; it opens the edge in the map."
          actions={
            <AppLink href={mapHref(repo, { snapshot: label, select: module })} className="text-[13px] link-line">
              Show in the map
            </AppLink>
          }
        >
          {/* Kept in the page itself, not in the tooltip: an answer has to show which graph note it was drawn from. */}
          <p className="order-last text-xs text-faint">
            Source:{" "}
            <NoteLink repo={repo} id={graph.note.id}>
              {graph.note.summary || graph.note.id}
            </NoteLink>
          </p>
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(220px,max-content)_minmax(0,1fr)] items-center gap-4 max-lg:grid-cols-1">
            <Neighbours repo={repo} title="Used by" edges={incoming} side="src" snapshot={label} />
            <div className="flex items-center justify-center gap-2.5">
              <span className="text-lg text-faint" aria-hidden="true">
                →
              </span>
              <div className={cn(surfaceInset, "flex flex-col gap-0.5", info.cycle !== -1 && "bg-danger-bg")}>
                <span className="font-mono text-base font-semibold">{info.name}</span>
                {info.group ? <span className="text-xs text-muted-foreground">{info.group}</span> : null}
              </div>
              <span className="text-lg text-faint" aria-hidden="true">
                →
              </span>
            </div>
            <Neighbours repo={repo} title="Uses" edges={outgoing} side="dst" snapshot={label} />
          </div>
          {cycleMembers.length > 0 ? (
            <p className="flex items-baseline gap-2 text-[13px]">
              <Chip tone="danger" className="shrink-0">
                cycle
              </Chip>
              <span>
                This module is part of a cycle of {cycleMembers.length} modules:{" "}
                {cycleMembers.map((name, index) => (
                  <span key={name}>
                    {index > 0 ? ", " : ""}
                    {name === module ? (
                      <b className="font-semibold">{name}</b>
                    ) : (
                      <AppLink href={moduleHref(repo, name, label)} className="link-line">
                        {name}
                      </AppLink>
                    )}
                  </span>
                ))}
                . Edges inside the cycle are red.
              </span>
            </p>
          ) : null}
        </Panel>

        <ModuleOverTime repo={repo} module={module} />

        <Panel data-checky-title={`Findings in ${module}`} title="Findings" description={`${own.length} at ${label ?? "this snapshot"}`} span={7} flush>
          {own.length === 0 ? (
            <p className={PADDED}>No finding names this module. That is a statement about the detectors that ran, not a proof that nothing is wrong.</p>
          ) : (
            <FindingList repo={repo} notes={own.map((finding) => finding.id)} />
          )}
        </Panel>

        <Panel data-checky-title={`Metrics of ${module}`} title="Metrics" description="values recorded for this module" span={5} flush>
          <DataTable columns={metricColumns} rows={metrics} rowKey={(row) => row.id} empty="The export holds no metric for this module at this snapshot." />
        </Panel>

        <ModuleEndpoints repo={repo} module={module} frame={graph.snapshot?.frame ?? graph.note.frame} commit={graph.commit} label={label} github={github} />

        <Panel
          data-checky-title={`File dependencies of ${module}`}
          data-checky-sources={graph.note.id}
          title="File dependencies"
          description={fileEdges.available ? "one row per file pair, in path order" : undefined}
          info={fileEdges.available ? `Showing at most ${FILE_EDGES} rows per direction. The export holds one row per file pair, so there is no weight to sort by.` : undefined}
          flush
        >
          <HashTabs
            label="File dependencies"
            defaultValue={fileEdges.available && fileEdges.incomingTotal === 0 && fileEdges.outgoingTotal > 0 ? "files-out" : "files-in"}
            listClassName="mx-5"
            tabs={[
              { value: "files-in", label: "Used by", count: fileEdges.available ? formatInt(fileEdges.incomingTotal) : undefined, content: fileTable("in") },
              { value: "files-out", label: "Uses", count: fileEdges.available ? formatInt(fileEdges.outgoingTotal) : undefined, content: fileTable("out") },
            ]}
          />
        </Panel>
      </PageGrid>
    </div>
  );
}

import type { ReactNode } from "react";

import { getLevelCounts, getManifest, getNotes, listRepos } from "@/lib/board";
import { formatCost, formatDate, formatDateTime, formatInt, headSnapshot, shortCommit, thinkerTypes, totalNotes } from "@/lib/format";
import type { LevelCount, Note, Pair, Snapshot } from "@/lib/types";

import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from "@/components/ui/accordion";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

import { DataTable, type Column } from "./DataTable";
import { EmptyState } from "./EmptyState";
import { KindChip } from "./KindChip";
import { LevelChip } from "./LevelChip";
import { MascotCallout } from "./MascotCallout";
import { NoteCard } from "./NoteCard";
import { PageStack } from "./PageGrid";
import { PageHeader } from "./PageHeader";
import { surface } from "./surface";
import { NoteLink } from "./NoteLink";
import { Tiles } from "./Tiles";
import { cardTitle, sectionTitle } from "./type";

const TOP_NOTES = 6;

interface ResolutionRow {
  snapshot: Snapshot;
  resolved: number | null;
  heuristic: number | null;
  external: number | null;
  unresolved: number | null;
  rate: number | null;
  note: string | null;
}

function rankOf(note: Note): number {
  const rank = note.payload.rank;
  return typeof rank === "number" ? rank : Number.POSITIVE_INFINITY;
}

/**
 * Start page of a repo until the briefing exists: the facts of the manifest
 * and the highest notes on the board as entry points into the trace.
 * With "embedded" it is a section below the briefing, without its own title, question and top notes.
 */
export async function RepoOverview({ repo, embedded = false }: { repo: string; embedded?: boolean }) {
  const manifest = await getManifest(repo);
  if (!manifest) {
    const known = (await listRepos()).find((entry) => entry.name === repo);
    return (
      <PageStack>
        <PageHeader title={known?.display_name ?? repo} meta={known?.github} />
        <EmptyState title="No data for this repository yet" command="checky run">
          <p>
            The export holds no manifest for <code>{repo}</code>. Run the analysis, then reload this page.
          </p>
        </EmptyState>
      </PageStack>
    );
  }

  const rows = await getLevelCounts(repo);
  const kindCount = Object.values(manifest.kinds).filter((count) => count > 0).length;
  const boardTotal = Object.values(manifest.board_kinds).reduce((sum, count) => sum + count, 0);

  // Entry points: the notes of the highest levels. Files of E0 and E1 are not read here.
  const top: Note[] = [];
  for (const row of rows) {
    if (row.level < 2 || top.length >= TOP_NOTES) continue;
    for (const { kind } of row.kinds) {
      if (top.length >= TOP_NOTES) break;
      const notes = (await getNotes(repo, kind)).filter((note) => note.level === row.level && note.status === "active");
      top.push(...notes.slice(0, TOP_NOTES - top.length));
    }
  }

  // Findings are ranked per snapshot. Checky points at the first finding of the newest one.
  const active = (await getNotes(repo, "finding.ranked")).filter((note) => note.status === "active");
  const headFrame = headSnapshot(manifest)?.frame;
  const atHead = active.filter((note) => note.frame === headFrame);
  const firstFinding = [...(atHead.length > 0 ? atHead : active)].sort((a, b) => rankOf(a) - rankOf(b))[0];
  const pointed = firstFinding ?? top[0] ?? null;

  const types = thinkerTypes(manifest);
  const total = totalNotes(manifest);
  const commitUrl = (commit: string) => (manifest.github ? `https://github.com/${manifest.github}/commit/${commit}` : null);

  const levelColumns: Column<LevelCount>[] = [
    { id: "level", header: "Level", nowrap: true, cell: (row) => <LevelChip level={row.level} withName /> },
    {
      id: "notes",
      header: "Notes",
      numeric: true,
      cell: (row) => formatInt(row.total),
      footer: formatInt(rows.reduce((sum, row) => sum + row.total, 0)),
    },
    {
      id: "kinds",
      header: "Kinds",
      cell: (row) =>
        row.kinds.length === 0 ? (
          <span className="text-faint">none</span>
        ) : (
          <span className="flex flex-wrap gap-x-3.5 gap-y-1">
            {row.kinds.map(({ kind, count }) => (
              <span key={kind} className="inline-flex items-center gap-1.5 text-xs">
                <KindChip kind={kind} />
                <span className="font-mono text-faint tabular-nums">{formatInt(count)}</span>
              </span>
            ))}
          </span>
        ),
      footer: `${kindCount} kinds`,
    },
  ];

  const snapshotColumns: Column<Snapshot>[] = [
    { id: "label", header: "Label", nowrap: true, cell: (row) => <span className="font-semibold">{row.label}</span> },
    {
      id: "commit",
      header: "Commit",
      nowrap: true,
      cell: (row) => {
        const url = commitUrl(row.commit);
        return url ? (
          <a href={url} target="_blank" rel="noreferrer" className="font-mono link-line">
            {shortCommit(row.commit)}
          </a>
        ) : (
          <span className="font-mono">{shortCommit(row.commit)}</span>
        );
      },
    },
    { id: "date", header: "Date", nowrap: true, cell: (row) => <span className="font-mono">{formatDate(row.date)}</span> },
    { id: "frame", header: "Frame", cell: (row) => <span className="font-mono text-muted-foreground">{row.frame}</span> },
  ];

  // How well the references between files were resolved, one row per key snapshot. The examples of
  // unresolved references stay in the payload of the graph note, which the row links to.
  const graphNotes = new Map((await getNotes(repo, "code.dependency_graph")).map((note) => [note.frame, note.id]));
  const resolutionRows: ResolutionRow[] = manifest.snapshots.flatMap((snapshot) => {
    const raw = manifest.resolution[snapshot.frame];
    if (typeof raw !== "object" || raw === null) return [];
    const value = raw as Record<string, unknown>;
    const count = (key: string): number | null => (typeof value[key] === "number" ? (value[key] as number) : null);
    return [
      {
        snapshot,
        resolved: count("resolved"),
        heuristic: count("heuristic"),
        external: count("external"),
        unresolved: count("unresolved"),
        rate: count("rate"),
        note: graphNotes.get(snapshot.frame) ?? null,
      },
    ];
  });
  const amount = (value: number | null) => (value === null ? <span className="text-faint">not set</span> : formatInt(value));
  const resolutionColumns: Column<ResolutionRow>[] = [
    { id: "label", header: "Snapshot", nowrap: true, cell: (row) => <span className="font-semibold">{row.snapshot.label}</span> },
    { id: "resolved", header: "Through an import", numeric: true, cell: (row) => amount(row.resolved) },
    { id: "heuristic", header: "By heuristic", numeric: true, cell: (row) => amount(row.heuristic) },
    { id: "unresolved", header: "Unresolved", numeric: true, cell: (row) => amount(row.unresolved) },
    { id: "external", header: "To libraries", numeric: true, cell: (row) => amount(row.external) },
    { id: "rate", header: "Rate", numeric: true, cell: (row) => (row.rate === null ? <span className="text-faint">not set</span> : `${(row.rate * 100).toFixed(1)}%`) },
    { id: "note", header: "Graph note", cell: (row) => (row.note ? <NoteLink repo={repo} id={row.note} /> : <span className="text-faint">none</span>) },
  ];

  const pairColumns: Column<Pair>[] = [
    { id: "label", header: "Pair", nowrap: true, cell: (row) => <span className="font-semibold">{row.label}</span> },
    {
      id: "range",
      header: "From, to",
      nowrap: true,
      cell: (row) => (
        <span className="font-mono">
          {shortCommit(row.from)} to {shortCommit(row.to)}
        </span>
      ),
    },
  ];

  const tiles = (
    <Tiles
      items={[
        {
          label: "Notes",
          value: formatInt(total),
          hint: boardTotal > total ? `${formatInt(boardTotal)} on the board` : `${kindCount} kinds`,
          info: boardTotal > total ? "The export holds a part of the notes on the board; the rest stay in the database." : undefined,
        },
        { label: "Findings", value: formatInt(manifest.kinds["finding.ranked"] ?? 0), hint: "ranked" },
        {
          label: "Snapshots",
          value: formatInt(manifest.snapshots.length),
          hint:
            // "prev" and "d30" are relative and analysed in full: only light snapshots hold metrics only
            manifest.all_snapshots.some((snapshot) => snapshot.key === false)
              ? `${manifest.all_snapshots.filter((snapshot) => snapshot.key === false).length} more with metrics only`
              : `${manifest.pairs.length} ${manifest.pairs.length === 1 ? "pair" : "pairs"}`,
        },
        { label: "Runs", value: formatInt(manifest.runs.length), hint: `${Object.keys(types).length} thinkers` },
        {
          label: "Model cost",
          value: formatCost(manifest.usage.cost_usd),
          hint: `${formatInt(manifest.usage.input_tokens + manifest.usage.output_tokens)} tokens`,
        },
      ]}
    />
  );

  const sections: { value: string; label: string; content: ReactNode }[] = [
    ...(embedded ? [{ value: "summary", label: "Summary", content: <div className="px-5 pb-5">{tiles}</div> }] : []),
    {
      value: "levels",
      label: "Notes by level",
      content: <DataTable columns={levelColumns} rows={rows} rowKey={(row) => `E${row.level}`} />,
    },
    {
      value: "snapshots",
      label: "Snapshots",
      content: (
        <div className="flex flex-col gap-4">
          <DataTable columns={snapshotColumns} rows={manifest.snapshots} rowKey={(row) => row.frame || row.label} empty="No snapshot in the manifest." />
          {manifest.pairs.length > 0 ? <DataTable columns={pairColumns} rows={manifest.pairs} rowKey={(row) => row.frame || row.label} /> : null}
        </div>
      ),
    },
    ...(resolutionRows.length > 0
      ? [
          {
            value: "resolution",
            label: "Resolution",
            content: (
              <div className="flex flex-col gap-2">
                <p className="px-5 text-[13px] text-muted-foreground">
                  References between files. Rate = (import + heuristic) / (import + heuristic + unresolved).
                </p>
                <DataTable columns={resolutionColumns} rows={resolutionRows} rowKey={(row) => row.snapshot.frame} />
              </div>
            ),
          },
        ]
      : []),
  ];

  const details = (
    <Accordion type="single" collapsible className={surface}>
      <AccordionItem value="export">
        <AccordionTrigger className="items-center px-5 py-4 hover:no-underline **:data-[slot=accordion-trigger-icon]:ml-3">
          <span className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
            <span className={cardTitle}>About this export</span>
            <span className="text-[13px] font-normal text-muted-foreground">
              {formatInt(total)} notes · {manifest.snapshots.length} snapshots · {manifest.runs.length} runs
            </span>
          </span>
        </AccordionTrigger>
        {/* forceMount keeps the tables in the server HTML. Radix then never hides the content itself, and the
            className lands on the inner wrapper, so the wrapper hides itself while the item is closed. */}
        <AccordionContent forceMount className="h-auto pb-2 in-data-[state=closed]:hidden">
          <Tabs defaultValue={sections[0]?.value} className="gap-3">
            <TabsList className="px-5">
              {sections.map((section) => (
                <TabsTrigger key={section.value} value={section.value}>
                  {section.label}
                </TabsTrigger>
              ))}
            </TabsList>
            {sections.map((section) => (
              <TabsContent key={section.value} value={section.value} forceMount className="min-w-0 data-[state=inactive]:hidden">
                {section.content}
              </TabsContent>
            ))}
          </Tabs>
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  );

  if (embedded) return details;

  return (
    <PageStack>
      {/* Same header as the briefing: Checky's bubble in the title row instead of a card of its own. */}
      <PageHeader
        title={manifest.display_name}
        meta={
          <>
            {manifest.github ? (
              <a href={`https://github.com/${manifest.github}`} target="_blank" rel="noreferrer" className="link-line">
                {manifest.github}
              </a>
            ) : null}
            {manifest.default_ref ? <span>ref {manifest.default_ref}</span> : null}
            {manifest.generated_at ? <span>exported {formatDateTime(manifest.generated_at)}</span> : null}
          </>
        }
        actions={
          pointed ? (
            <MascotCallout
              repo={repo}
              note={pointed}
              mood={firstFinding ? "attentive" : "calm"}
              size={52}
              framed={false}
              bubbleClassName="bg-card shadow-card before:bg-card"
            />
          ) : (
            <MascotCallout
              mood="calm"
              size={52}
              framed={false}
              bubbleClassName="bg-card shadow-card before:bg-card"
              text="The board holds no finding or insight yet."
            />
          )
        }
      />

      {tiles}

      <section data-checky-target="top" className="flex min-w-0 flex-col gap-3" aria-label="Top of the board">
        <h2 className={sectionTitle}>Top of the board</h2>
        {top.length === 0 ? (
          <EmptyState title="No note on E2 or above yet" mood="calm" />
        ) : (
          <div className="grid items-start gap-3 md:grid-cols-2">
            {top.map((note) => (
              <NoteCard key={note.id} repo={repo} note={note} thinkerType={types[note.thinker]} meta="brief" />
            ))}
          </div>
        )}
      </section>

      {details}
    </PageStack>
  );
}

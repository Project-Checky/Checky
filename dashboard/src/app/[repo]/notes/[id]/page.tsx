import type { Metadata } from "next";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { CodeExcerpt } from "@/components/CodeExcerpt";
import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { HashTabs, type HashTab } from "@/components/HashTabs";
import { JsonView } from "@/components/JsonView";
import { KindChip } from "@/components/KindChip";
import { LevelChip } from "@/components/LevelChip";
import { NoteLink } from "@/components/NoteLink";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { PayloadView } from "@/components/PayloadView";
import { ThinkerChip } from "@/components/ThinkerChip";
import { TraceChain } from "@/components/TraceChain";
import { subTitle } from "@/components/type";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { getAttachment, getManifest, getNote, getNoteIndex, getRelations, traceChain, traceDependents } from "@/lib/board";
import { pullRequestUrl } from "@/lib/drift";
import { formatConfidence, formatDateTime, formatInt, githubUrl, lineRange, shortCommit, thinkerTypes } from "@/lib/format";
import { RELATION_LABEL } from "@/lib/levels";
import { mapHref, moduleHref } from "@/lib/links";
import type { Note, Relation } from "@/lib/types";


type Props = PageProps<"/[repo]/notes/[id]">;

export async function generateMetadata(props: Props): Promise<Metadata> {
  const { repo, id } = await props.params;
  const note = await getNote(repo, id);
  return { title: note ? `${note.kind} ${note.id}` : "Note" };
}

interface OtherRelation {
  relation: Relation;
  direction: "out" | "in";
  otherId: string;
  other: Note | null;
}

/** Rows of a module graph shown on the page of its note. The map shows all of them. */
const GRAPH_ROWS = 15;

interface EdgeRow {
  src: string;
  dst: string;
  weight: number;
}

interface ModuleRow {
  name: string;
  group: string;
  files: number;
  loc: number;
}

const STATUS_TONE = { proposed: "neutral", active: "neutral", stale: "neutral", superseded: "neutral", rejected: "out" } as const;

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="col-span-full grid grid-cols-subgrid items-baseline border-b py-2 last:border-0">
      <dt className="text-[13px] text-muted-foreground">{label}</dt>
      <dd className="m-0 min-w-0 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

/** What is inside an attachment, without drawing all of it. */
function describe(value: unknown): string {
  if (Array.isArray(value)) return `list of ${value.length.toLocaleString("en-US")}`;
  if (value === null) return "null";
  if (typeof value === "object") return `object with ${Object.keys(value).length.toLocaleString("en-US")} fields`;
  return typeof value;
}

export default async function NotePage(props: Props) {
  const { repo, id } = await props.params;
  const [manifest, note] = await Promise.all([getManifest(repo), getNote(repo, id)]);
  if (!note) notFound();

  const [sources, dependents, relations, index, attachment] = await Promise.all([
    traceChain(repo, id),
    traceDependents(repo, id),
    getRelations(repo),
    getNoteIndex(repo),
    note.has_attachment ? getAttachment(repo, id) : Promise.resolve(null),
  ]);

  const types = thinkerTypes(manifest);
  const github = manifest?.github;
  const sourceUrl = githubUrl(github, note.locator);
  // A change and its review name the pull request by number only; the link is built as on the drift page.
  const pullUrl = note.kind === "change" || note.kind === "change.review" ? pullRequestUrl(github, note) : null;
  const payload = note.payload;

  const others: OtherRelation[] = [
    ...relations
      .outgoing(id)
      .filter((relation) => relation.type !== "derived_from" && relation.type !== "evidence")
      .map((relation) => ({ relation, direction: "out" as const, otherId: relation.to, other: index.get(relation.to) ?? null })),
    ...relations
      .incoming(id)
      .filter((relation) => relation.type !== "derived_from" && relation.type !== "evidence")
      .map((relation) => ({ relation, direction: "in" as const, otherId: relation.from, other: index.get(relation.from) ?? null })),
  ];

  const otherColumns: Column<OtherRelation>[] = [
    {
      id: "type",
      header: "This note",
      nowrap: true,
      cell: (row) => <span className="font-medium">{RELATION_LABEL[row.relation.type]?.[row.direction] ?? row.relation.type}</span>,
    },
    {
      id: "note",
      header: "Note",
      cell: (row) =>
        row.other ? (
          <span className="flex flex-col gap-0.5">
            <NoteLink repo={repo} id={row.otherId}>
              {row.other.summary || row.otherId}
            </NoteLink>
            <span className="text-xs text-faint">
              E{row.other.level} · <span className="font-mono">{row.other.kind}</span>
            </span>
          </span>
        ) : (
          <span className="text-muted-foreground">
            <code>{row.otherId}</code> is not in the export
          </span>
        ),
    },
    {
      id: "selector",
      header: "Selector",
      cell: (row) => (row.relation.selector ? <code className="text-xs">{row.relation.selector}</code> : <span className="text-faint">none</span>),
    },
    {
      id: "confidence",
      header: "Confidence",
      numeric: true,
      cell: (row) => (row.relation.confidence === null ? <span className="text-faint">not set</span> : row.relation.confidence.toFixed(2)),
    },
  ];

  // The frame of the note in words: the label of its snapshot or pair, and whether that frame is exported in full.
  const frame = [...(manifest?.all_snapshots ?? []), ...(manifest?.all_pairs ?? [])].find((entry) => entry.frame === note.frame);
  const frameIsSnapshot = manifest?.snapshots.some((entry) => entry.frame === note.frame) ?? false;

  // A module graph is drawn by the map. Here its two long lists are shown as short tables, largest first.
  const isGraph = note.kind === "code.dependency_graph" && !note.payload_omitted;
  const record = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
  const graphModules: ModuleRow[] = isGraph
    ? (Array.isArray(payload.modules) ? payload.modules : [])
        .filter(record)
        .map((raw) => ({
          name: typeof raw.name === "string" ? raw.name : "",
          group: typeof raw.group === "string" ? raw.group : "",
          files: typeof raw.files === "number" ? raw.files : 0,
          loc: typeof raw.loc === "number" ? raw.loc : 0,
        }))
        .sort((a, b) => b.loc - a.loc || a.name.localeCompare(b.name))
    : [];
  const graphEdges: EdgeRow[] = isGraph
    ? (Array.isArray(payload.module_edges) ? payload.module_edges : [])
        .filter(record)
        .map((raw) => ({
          src: typeof raw.src === "string" ? raw.src : "",
          dst: typeof raw.dst === "string" ? raw.dst : "",
          weight: typeof raw.weight === "number" ? raw.weight : 0,
        }))
        .sort((a, b) => b.weight - a.weight || a.src.localeCompare(b.src) || a.dst.localeCompare(b.dst))
    : [];
  // A replaced graph has no map: the map of its snapshot draws the current graph, with other files behind an edge.
  const mapSnapshot = frameIsSnapshot && note.current ? frame?.label : undefined;
  const moduleColumns: Column<ModuleRow>[] = [
    {
      id: "name",
      header: "Module",
      cell: (row) =>
        mapSnapshot ? (
          <AppLink href={moduleHref(repo, row.name, mapSnapshot)} className="font-mono text-[13px] link-line">
            {row.name}
          </AppLink>
        ) : (
          <span className="font-mono text-[13px]">{row.name}</span>
        ),
    },
    { id: "group", header: "Group", cell: (row) => row.group || <span className="text-faint">none</span> },
    { id: "files", header: "Files", numeric: true, cell: (row) => formatInt(row.files) },
    { id: "loc", header: "Lines", numeric: true, cell: (row) => formatInt(row.loc) },
  ];
  const edgeColumns: Column<EdgeRow>[] = [
    {
      id: "edge",
      header: "Edge",
      cell: (row) =>
        mapSnapshot ? (
          <AppLink href={mapHref(repo, { snapshot: mapSnapshot, edge: `${row.src}->${row.dst}`, highlight: [row.src, row.dst] })} className="font-mono text-[13px] link-line">
            {row.src} → {row.dst}
          </AppLink>
        ) : (
          <span className="font-mono text-[13px]">
            {row.src} → {row.dst}
          </span>
        ),
    },
    { id: "weight", header: "References", numeric: true, cell: (row) => formatInt(row.weight) },
  ];

  const isCode = note.kind === "code.span" && typeof payload.text === "string";
  const codePath = typeof payload.path === "string" ? payload.path : (note.locator?.path ?? "");
  const codeStart = typeof payload.start === "number" ? payload.start : (note.locator?.start ?? 1);

  const payloadPanel = (
    <Panel title="Payload" description={note.payload_omitted ? "Not in the export" : undefined}>
      {isGraph ? (
        <div className="flex flex-col gap-3 border-b pb-4">
          <p className="text-[13px] text-muted-foreground">
            {formatInt(graphModules.length)} modules and {formatInt(graphEdges.length)} edges between them.{" "}
            {mapSnapshot ? <AppLink href={mapHref(repo, { snapshot: mapSnapshot })}>Open the map of {mapSnapshot}</AppLink> : null}
          </p>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,300px),1fr))] gap-x-7 gap-y-4">
            <div className="flex min-w-0 flex-col gap-1">
              <h3 className={subTitle}>
                Largest modules <span className="font-normal text-faint tabular-nums">{Math.min(GRAPH_ROWS, graphModules.length)} of {formatInt(graphModules.length)}</span>
              </h3>
              <DataTable columns={moduleColumns} rows={graphModules.slice(0, GRAPH_ROWS)} rowKey={(row) => row.name} empty="The graph names no module." />
            </div>
            <div className="flex min-w-0 flex-col gap-1">
              <h3 className={subTitle}>
                Heaviest edges <span className="font-normal text-faint tabular-nums">{Math.min(GRAPH_ROWS, graphEdges.length)} of {formatInt(graphEdges.length)}</span>
              </h3>
              <DataTable columns={edgeColumns} rows={graphEdges.slice(0, GRAPH_ROWS)} rowKey={(row) => `${row.src}->${row.dst}`} empty="The graph has no edge between modules." />
            </div>
          </div>
        </div>
      ) : null}
      {note.payload_omitted ? (
        <p className="text-muted-foreground">The export holds no payload for this note.</p>
      ) : (
        <PayloadView repo={repo} value={payload} skip={isCode ? ["text"] : isGraph ? ["modules", "module_edges"] : undefined} notes={index} />
      )}
      <Fold summary="Raw JSON of the note" className="border-t pt-3">
        <JsonView value={note} />
      </Fold>
    </Panel>
  );

  const attachmentPanel = note.has_attachment ? (
    <Panel title="Attachment" description="Large structure stored next to the note">
      {attachment === null ? (
        <p className="text-muted-foreground">
          This note has an attachment on the board. The export does not include it: there is no file <code>attachments/{note.id}.json</code>.
        </p>
      ) : (
        <>
          {typeof attachment === "object" && !Array.isArray(attachment) ? (
            <dl className="m-0 grid grid-cols-[minmax(96px,max-content)_minmax(0,1fr)] gap-x-4">
              {Object.entries(attachment as Record<string, unknown>).map(([key, value]) => (
                <Fact key={key} label={key}>
                  {typeof value === "object" && value !== null ? describe(value) : <span className="font-mono text-[13px]">{String(value)}</span>}
                </Fact>
              ))}
            </dl>
          ) : (
            <p className="text-muted-foreground">The attachment is a {describe(attachment)}.</p>
          )}
          <Fold summary="Raw JSON of the attachment, first lines" className="border-t pt-3">
            <JsonView value={attachment} maxLines={120} />
          </Fold>
        </>
      )}
    </Panel>
  ) : null;

  const tabs: HashTab[] = [
    { value: "payload", label: "Payload", content: payloadPanel },
    {
      value: "trace",
      label: "Trace",
      count: sources.size + dependents.size,
      content: (
        <Panel title="Trace" info="How this note was built: derived_from and evidence relations, level by level down to the observations on E0, and what was built on it.">
          <TraceChain repo={repo} note={note} sources={sources} dependents={dependents} thinkerTypes={types} github={github} hideRootCode={isCode} />
        </Panel>
      ),
    },
  ];
  if (others.length > 0) {
    tabs.push({
      value: "relations",
      label: "Other relations",
      count: others.length,
      content: (
        <Panel title="Other relations" description="Not part of the trace" flush>
          <DataTable columns={otherColumns} rows={others} rowKey={(row, i) => `${row.direction}:${row.relation.type}:${row.otherId}:${i}`} />
        </Panel>
      ),
    });
  }
  if (attachmentPanel) tabs.push({ value: "attachment", label: "Attachment", content: attachmentPanel });

  return (
    <PageStack>
      <PageHeader
        eyebrow={
          <>
            <LevelChip level={note.level} withName />
            <KindChip kind={note.kind} />
            {note.status !== "active" ? <Chip tone={STATUS_TONE[note.status] ?? "neutral"}>{note.status}</Chip> : null}
            {note.current ? null : <Chip tone="out">replaced</Chip>}
            {note.payload_omitted ? <Chip>envelope only</Chip> : null}
          </>
        }
        title={note.summary || "(no summary)"}
        meta={
          <span className="flex min-w-0 max-w-full flex-wrap items-center gap-x-1.5 gap-y-1 font-mono text-faint">
            <span>{note.id}</span>
            {note.subject.map((subject) => (
              <span key={`${subject.type}:${subject.ref}`} className="min-w-0 [overflow-wrap:anywhere]">
                · {subject.type}: {subject.ref}
              </span>
            ))}
          </span>
        }
      />

      {note.current ? null : (
        <Alert variant="info">
          <AlertDescription>
            A later run of {note.thinker || "its thinker"} replaced this note. No view lists it any more. The export keeps it because a note that is shown still points to it, so its trace can be followed.
          </AlertDescription>
        </Alert>
      )}
      {note.payload_omitted ? (
        <Alert variant="info">
          <AlertDescription>
            This note belongs to {frame ? `the snapshot ${frame.label}` : "a snapshot"} that is exported with its metrics only. The export holds its summary, its subject and its relations, so a trace can pass through it. Its payload and its attachment are on the board, not in the export.
          </AlertDescription>
        </Alert>
      ) : null}

      {isCode ? (
        <CodeExcerpt
          path={codePath}
          start={codeStart}
          end={typeof payload.end === "number" ? payload.end : note.locator?.end}
          text={payload.text as string}
          language={typeof payload.language === "string" ? payload.language : null}
          commit={typeof payload.commit === "string" ? payload.commit : note.locator?.commit}
          url={(typeof payload.url === "string" && payload.url) || sourceUrl}
        />
      ) : null}

      <PageGrid>
        <div className="lg:col-span-8">
          <HashTabs label="Sections of this note" defaultValue={note.payload_omitted ? "trace" : "payload"} tabs={tabs} />
        </div>

        <Panel title="Facts" span={4} className="lg:mt-[68px]">
          <dl className="m-0 grid grid-cols-[minmax(96px,max-content)_minmax(0,1fr)] gap-x-4">
            <Fact label="Written by">
              {note.thinker ? <ThinkerChip thinker={note.thinker} type={types[note.thinker]} /> : <span className="text-faint">unknown</span>}
            </Fact>
            <Fact label="Status">{note.status}</Fact>
            <Fact label="Confidence">
              <span className="font-mono tabular-nums">{formatConfidence(note.confidence)}</span>
            </Fact>
            <Fact label="Time model">{note.time_model}</Fact>
            <Fact label="Valid from">
              <span className="tabular-nums">{formatDateTime(note.valid_from) || "not set"}</span>
            </Fact>
            <Fact label="Valid to">
              <span className="tabular-nums">{note.valid_to ? formatDateTime(note.valid_to) : "open"}</span>
            </Fact>
            <Fact label="Recorded">
              <span className="tabular-nums">{formatDateTime(note.recorded_at) || "not set"}</span>
            </Fact>
            <Fact label="Frame">
              <span className="flex flex-col items-start gap-0.5">
                <span>
                  {frame ? <span className="font-medium">{frame.label} </span> : null}
                  <span className="font-mono text-xs text-muted-foreground">{note.frame || "not set"}</span>
                </span>
                {frame && frame.key === false ? <span className="text-xs text-muted-foreground">exported with metrics only</span> : null}
              </span>
            </Fact>
            {note.finding_key ? (
              <Fact label="Finding key">
                <span className="font-mono text-xs">{note.finding_key}</span>
              </Fact>
            ) : null}
            {note.omitted_sources ? (
              <Fact label="Not exported">
                {Object.entries(note.omitted_sources).map(([kind, count]) => (
                  <span key={kind} className="block">
                    <span className="font-mono tabular-nums">{count.toLocaleString("en-US")}</span> sources of kind <code className="text-xs">{kind}</code>
                  </span>
                ))}
              </Fact>
            ) : null}
            <Fact label="Schema">
              <span className="font-mono text-xs">
                {note.kind} v{note.schema_version}
              </span>
            </Fact>
            {pullUrl ? (
              <Fact label="Pull request">
                <span className="flex flex-col items-start gap-0.5">
                  <span className="font-mono text-xs">#{String(payload.pr_number)}</span>
                  {typeof payload.title === "string" && payload.title ? <span className="text-[13px] [overflow-wrap:anywhere]">{payload.title}</span> : null}
                  <a href={pullUrl} target="_blank" rel="noreferrer" className="text-[13px] link-line">
                    Open on GitHub
                  </a>
                </span>
              </Fact>
            ) : null}
            {note.locator ? (
              <Fact label="Source">
                <span className="flex flex-col items-start gap-0.5">
                  {note.locator.path ? (
                    <span className="font-mono text-xs">
                      {note.locator.path}
                      {note.locator.start != null ? ` ${lineRange(note.locator.start, note.locator.end)}` : ""}
                    </span>
                  ) : null}
                  {note.locator.commit ? <span className="font-mono text-xs text-muted-foreground">commit {shortCommit(note.locator.commit)}</span> : null}
                  {sourceUrl ? (
                    <a href={sourceUrl} target="_blank" rel="noreferrer" className="text-[13px] link-line">
                      Open on GitHub
                    </a>
                  ) : null}
                </span>
              </Fact>
            ) : null}
          </dl>
        </Panel>
      </PageGrid>
    </PageStack>
  );
}

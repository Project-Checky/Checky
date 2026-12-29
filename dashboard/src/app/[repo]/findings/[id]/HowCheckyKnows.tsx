import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { MODEL_FRAME, ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { PayloadView } from "@/components/PayloadView";
import { TraceChain } from "@/components/TraceChain";
import { subTitle } from "@/components/type";
import { formatMeasure, isStructured } from "@/components/views/Measures";
import type { RelationIndex } from "@/lib/board";
import { capitalize, detectorNoun } from "@/lib/detectors";
import type { Finding } from "@/lib/findings";
import { shortCommit } from "@/lib/format";
import type { ModuleGraph } from "@/lib/graph";
import { moduleHref } from "@/lib/links";
import type { Note, Snapshot, ThinkerType, TraceChain as Chain } from "@/lib/types";
import { cn } from "@/lib/utils";

import { verdictLabel } from "./ModelSays";
import { joinWords, kindName, plural, text } from "./words";

interface Rung {
  key: string;
  title: string;
  line: ReactNode;
  /** Who wrote the notes of this rung, so model text keeps its colour on the ladder. */
  author?: ThinkerType;
  /** The rung of the finding itself. */
  here?: boolean;
}

/** Notes of a chain, grouped by kind in the order the chain lists them (highest level first). */
function byKind(chain: Chain): { kind: string; level: number; notes: Note[] }[] {
  const groups: { kind: string; level: number; notes: Note[] }[] = [];
  for (const layer of chain.layers) {
    for (const step of layer.steps) {
      if (!step.note) continue;
      const group = groups.find((entry) => entry.kind === step.note!.kind);
      if (group) group.notes.push(step.note);
      else groups.push({ kind: step.note.kind, level: step.note.level, notes: [step.note] });
    }
  }
  return groups;
}

/** The topics this finding belongs to: the topic notes built on it or on its review. */
export function topicsOf(dependents: Chain): Note[] {
  return byKind(dependents).find((group) => group.kind === "topic")?.notes ?? [];
}

function counted(groups: { kind: string; notes: Note[] }[]): string {
  return joinWords(groups.map((group) => plural(group.notes.length, kindName(group.kind, 1), kindName(group.kind, 2))));
}

/** The trace in plain words: from what was built on the finding, through the finding, down to the sources. */
function ladder(repo: string, finding: Finding, anchor: Note, sources: Chain, dependents: Chain, types: Record<string, ThinkerType>): Rung[] {
  const rungs: Rung[] = [];
  const named = (notes: Note[]) => {
    const first = notes[0]!;
    return (
      <>
        <NoteLink repo={repo} id={first.id} className="[overflow-wrap:anywhere]">
          {first.summary || capitalize(kindName(first.kind))}
        </NoteLink>
        {notes.length > 1 ? <span className="text-muted-foreground">, and {plural(notes.length - 1, "more", "more")}</span> : null}
      </>
    );
  };

  // Only what explains the finding goes on the ladder. Answers, briefings and other notes that merely cite it
  // stay in the full trace inside the fold.
  const topics = topicsOf(dependents);
  if (topics.length > 0) {
    rungs.push({ key: "topic", title: topics.length === 1 ? "Topic" : "Topics", line: named(topics), author: types[topics[0]!.thinker] });
  }
  const review = finding.judgment ?? finding.rejectedJudgment;
  if (review) {
    const verdict = finding.judgment ? verdictLabel(text(finding.judgment.payload.verdict)) : "";
    rungs.push({
      key: "review",
      title: finding.judgment ? `Review${verdict ? `: ${verdict.toLowerCase()}` : ""}` : "Review, refused",
      line: (
        <a href="#interpretation" className="link-line">
          {finding.judgment ? "Checky's review" : "No review"}
        </a>
      ),
      author: "llm",
    });
  }

  rungs.push({
    key: "here",
    title: anchor.kind === "finding.ranked" ? "Ranked finding" : "Finding",
    here: true,
    line: anchor.kind === "finding.ranked" ? "This finding, placed in the order by its computed score." : "This finding, as the detector recorded it.",
  });

  const below = byKind(sources);
  const at = (level: number) => below.filter((group) => group.level === level);
  const measured = at(2);
  if (measured.length > 0) {
    const candidate = measured.find((group) => group.kind === "finding.candidate");
    const values = measured.find((group) => group.kind === "metric.value");
    const parts = [
      candidate ? `The ${detectorNoun(finding.detector, 1, finding.names)} check result` : null,
      values ? `${plural(values.notes.length, "measured value", "measured values")} it rests on` : null,
      ...measured.filter((group) => group !== candidate && group !== values).map((group) => plural(group.notes.length, kindName(group.kind, 1), kindName(group.kind, 2))),
    ].filter((part): part is string => part !== null);
    rungs.push({ key: "measured", title: "Measurement", line: `${joinWords(parts)}.` });
  }
  const computed = at(1);
  if (computed.length > 0) {
    rungs.push({ key: "computed", title: "Computed from", line: `The ${joinWords(computed.map((group) => kindName(group.kind, group.notes.length)))} of the snapshot.` });
  }
  const observed = at(0);
  if (observed.length > 0) rungs.push({ key: "observed", title: "Sources", line: `${capitalize(counted(observed))}.` });
  const missing = sources.layers.find((layer) => layer.level === null)?.steps.length ?? 0;
  if (missing > 0) rungs.push({ key: "missing", title: "Not in the export", line: `${plural(missing, "source is", "sources are")} named but not exported.` });
  if (sources.size === 0) {
    rungs.push({ key: "none", title: "Sources", line: "The export holds no record of what this finding was built from." });
  }
  return rungs;
}

function Ladder({ rungs }: { rungs: Rung[] }) {
  return (
    // The rail runs behind the dots. The last dot is filled, where the trace reaches the source.
    <ol className="relative m-0 flex list-none flex-col gap-1 p-0 before:absolute before:top-4 before:bottom-4 before:left-[11px] before:w-0.5 before:bg-border">
      {rungs.map((rung, index) => {
        const model = rung.author === "llm" || rung.author === "decision_model" ? rung.author : null;
        return (
          <li key={rung.key} className="relative grid grid-cols-[24px_minmax(0,1fr)] gap-3.5">
            <span
              aria-hidden="true"
              className={cn(
                "mt-[7px] ml-[5px] size-3 rounded-full border-2 border-chart-1",
                index === rungs.length - 1 ? "bg-chart-1" : "bg-background",
                model && "mt-[15px]",
              )}
            />
            <div
              className={cn(
                "flex min-w-0 flex-col gap-0.5 py-1.5",
                model && cn(MODEL_FRAME[model], "rounded-r-lg px-3.5 py-2"),
              )}
            >
              <span className="flex flex-wrap items-center gap-2 font-semibold text-foreground">
                {rung.title}
                {rung.here ? <span className="text-xs font-normal text-muted-foreground">this page</span> : null}
                {model ? <ModelTag type={model} /> : null}
              </span>
              <span className="text-[13px] leading-snug text-muted-foreground">{rung.line}</span>
            </div>
          </li>
        );
      })}
    </ol>
  );
}

function Id({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="col-span-full grid grid-cols-subgrid items-baseline">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="m-0 flex min-w-0 flex-wrap items-baseline gap-x-2 font-mono text-xs [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

/** The metric notes the candidate or the ranking was computed from. */
function metricNotes(finding: Finding, index: ReadonlyMap<string, Note>, relations: RelationIndex): Note[] {
  const found = new Map<string, Note>();
  for (const note of [finding.candidate, finding.ranked]) {
    if (!note) continue;
    for (const relation of relations.outgoing(note.id)) {
      const target = index.get(relation.to);
      if (target?.kind === "metric.value") found.set(target.id, target);
    }
  }
  return [...found.values()].sort(
    (a, b) => text(a.payload.metric).localeCompare(text(b.payload.metric)) || (a.subject[0]?.ref ?? "").localeCompare(b.subject[0]?.ref ?? ""),
  );
}

interface HowProps {
  repo: string;
  finding: Finding;
  anchor: Note;
  sources: Chain;
  dependents: Chain;
  types: Record<string, ThinkerType>;
  github?: string;
  snapshot: Snapshot | null;
  graph: ModuleGraph | null;
  /** Selectors of the finding that are no module edge of the graph. */
  otherSelectors: readonly string[];
  /** Measured values that say nothing in the default view: zeros and repeats of a key figure. */
  quietMeasures: readonly [string, unknown][];
  index: ReadonlyMap<string, Note>;
  relations: RelationIndex;
  children?: ReactNode;
}

/** Part 4: the trace as a short ladder in words, and every id, kind and raw value behind one closed fold. */
export function HowCheckyKnows({ repo, finding, anchor, sources, dependents, types, github, snapshot, graph, otherSelectors, quietMeasures, index, relations, children }: HowProps) {
  const metrics = metricNotes(finding, index, relations);
  const rawDetails = finding.candidate?.payload.details;
  // Measured values that are a table of their own (the thinnest links of a file cycle) are shown with the details.
  const details: Record<string, unknown> = {
    ...Object.fromEntries(Object.entries(finding.measures).filter(([, value]) => isStructured(value))),
    ...(typeof rawDetails === "object" && rawDetails !== null && !Array.isArray(rawDetails) ? (rawDetails as Record<string, unknown>) : {}),
  };
  const metricColumns: Column<Note>[] = [
    { id: "metric", header: "Metric", nowrap: true, cell: (row) => <span className="font-mono text-[13px]">{text(row.payload.metric)}</span> },
    {
      id: "subject",
      header: "Of",
      cell: (row) => {
        const subject = row.subject[0];
        if (row.payload.scope === "file_table") return <span className="text-muted-foreground">all files</span>;
        return subject?.type === "module" ? (
          <AppLink href={moduleHref(repo, subject.ref, snapshot?.label)} className="font-mono text-[13px] link-line">
            {subject.ref}
          </AppLink>
        ) : (
          <span className="font-mono text-[13px]">{subject?.ref ?? ""}</span>
        );
      },
    },
    {
      id: "value",
      header: "Value",
      numeric: true,
      cell: (row) =>
        row.payload.scope === "file_table" ? (
          <span title="Number of rows in the table">{formatMeasure(row.payload.value)} rows</span>
        ) : (
          <>
            {formatMeasure(row.payload.value)}
            {text(row.payload.unit) ? <span className="font-sans text-xs text-faint"> {text(row.payload.unit)}</span> : null}
          </>
        ),
    },
    {
      id: "note",
      header: "Note",
      cell: (row) => (
        <NoteLink repo={repo} id={row.id}>
          {row.summary || row.id}
        </NoteLink>
      ),
    },
  ];

  const ids: { label: string; note: Note; extra?: string }[] = [
    finding.ranked ? { label: "Ranked finding", note: finding.ranked } : null,
    finding.candidate
      ? { label: "Candidate", note: finding.candidate }
      : finding.detailOmitted
        ? { label: "Candidate", note: finding.detailOmitted, extra: "without detail in the export" }
        : null,
    finding.judgment ? { label: "Judgment", note: finding.judgment } : null,
    finding.rejectedJudgment ? { label: "Refused judgment", note: finding.rejectedJudgment } : null,
    finding.triage ? { label: "Triage", note: finding.triage } : null,
  ].filter((entry) => entry !== null);

  return (
    <>
      <Ladder rungs={ladder(repo, finding, anchor, sources, dependents, types)} />
      {children}
      <Fold summary="Show technical ids" contentClassName="gap-6">
        <dl className="m-0 grid grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-5 gap-y-1.5 text-[13px]">
          {ids.map((entry) => (
            <Id key={entry.label} label={entry.label}>
              <NoteLink repo={repo} id={entry.note.id} />
              <span className="text-faint">
                {entry.note.kind}, level E{entry.note.level}
                {entry.note.thinker ? `, ${entry.note.thinker}` : ""}
                {text(entry.note.payload.model) ? `, model ${text(entry.note.payload.model)}` : ""}
                {entry.extra ? `, ${entry.extra}` : ""}
              </span>
            </Id>
          ))}
          {finding.detector ? <Id label="Detector">{finding.detector}</Id> : null}
          {finding.category ? <Id label="Category">{finding.category}</Id> : null}
          {finding.key ? <Id label="Finding key">{finding.key}</Id> : null}
          {snapshot ? (
            <Id label="Snapshot">
              {snapshot.label}
              <span className="text-faint">
                {snapshot.frame}, commit {shortCommit(snapshot.commit)}
              </span>
            </Id>
          ) : null}
          {graph ? (
            <Id label="Graph">
              <NoteLink repo={repo} id={graph.note.id} />
              <span className="font-sans text-faint">{graph.note.summary}</span>
            </Id>
          ) : null}
          {otherSelectors.length > 0 ? <Id label="Selectors that are no module edge">{otherSelectors.join("  ")}</Id> : null}
        </dl>

        {quietMeasures.length > 0 ? (
          <div className="flex flex-col gap-2">
            <h3 className={subTitle}>More measured values</h3>
            <dl className="m-0 grid grid-cols-[minmax(0,max-content)_minmax(0,1fr)] gap-x-5 gap-y-1 text-[13px]">
              {quietMeasures.map(([key, value]) => (
                <Id key={key} label={key}>
                  {formatMeasure(value)}
                </Id>
              ))}
            </dl>
          </div>
        ) : null}

        {Object.keys(details).length > 0 ? (
          <div className="flex flex-col gap-2">
            <h3 className={subTitle}>Other detector values</h3>
            <PayloadView repo={repo} value={details} notes={index} />
          </div>
        ) : null}

        <div className="flex flex-col gap-2">
          <h3 className={subTitle}>Metric notes behind it</h3>
          {metrics.length > 0 ? (
            <DataTable columns={metricColumns} rows={metrics} rowKey={(row) => row.id} />
          ) : (
            <p className="text-xs text-muted-foreground">
              {finding.detailOmitted ? "The links of this finding to its metric notes are not in the export." : "No metric note is linked to this finding."}
            </p>
          )}
        </div>

        <div className="flex flex-col gap-2">
          <h3 className={subTitle}>Full trace</h3>
          <p className="text-xs text-muted-foreground">
            How the finding was built: derived_from and evidence relations, level by level down to the observations on E0, and what was built on it.
          </p>
          <TraceChain repo={repo} note={anchor} sources={sources} dependents={dependents} thinkerTypes={types} github={github} />
        </div>
      </Fold>
    </>
  );
}

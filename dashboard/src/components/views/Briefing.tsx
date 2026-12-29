import { ChevronDownIcon, ChevronRightIcon } from "lucide-react";
import { Fragment } from "react";

import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { InfoTip } from "@/components/InfoTip";
import { MascotCallout } from "@/components/MascotCallout";
import { ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { PayloadView } from "@/components/PayloadView";
import { ResultAction } from "@/components/ResultCard";
import { RankNumeral, ScoreBadge } from "@/components/ScoreBadge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { surface, surfacePad } from "@/components/surface";
import { cardTitle, sectionTitle, subTitle } from "@/components/type";
import { getManifest, getNoteIndex, getNotes } from "@/lib/board";
import { seriesSummary } from "@/lib/chartSummary";
import { detectorName, detectorNoun } from "@/lib/detectors";
import { getFindingIndex, getFindings, type Finding } from "@/lib/findings";
import { formatDate, thinkerTypes } from "@/lib/format";
import { getModuleGraph } from "@/lib/graph";
import { findingHref, findingsHref, mapHref, moduleHref } from "@/lib/links";
import { MASCOT_MOODS, type MascotMood } from "@/lib/mascot";
import type { Persona } from "@/lib/persona";
import { pickSnapshot, previousSnapshot } from "@/lib/snapshots";
import type { Manifest, Note, Snapshot } from "@/lib/types";
import { cn } from "@/lib/utils";

import { FindingList } from "./FindingList";
import { JudgmentView } from "./JudgmentView";
import { formatMeasure, Measures } from "./Measures";
import { ModuleMap } from "./ModuleMap";
import { ParamSelect } from "./ParamSelect";
import { ScoreFactors } from "./ScoreFactors";
import { ToneBadge, type BadgeTone } from "./ToneBadge";

const MAX_FIX_FIRST = 10;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const text = (value: unknown): string => (typeof value === "string" ? value : "");

/** The briefing note of a persona for the newest snapshot, or null. */
export async function getBriefing(repo: string, persona: Persona): Promise<{ note: Note; snapshot: Snapshot | null; manifest: Manifest | null } | null> {
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "briefing")]);
  const snapshot = pickSnapshot(manifest);
  const mine = notes.filter((note) => note.payload.persona === persona && note.status !== "rejected" && note.status !== "superseded");
  const note = snapshot
    ? (mine.find((entry) => entry.frame === snapshot.frame) ?? mine.find((entry) => entry.payload.snapshot === snapshot.label))
    : mine.at(-1);
  return note ? { note, snapshot, manifest } : null;
}

// ---------------------------------------------------------------------------
// Fix first
// ---------------------------------------------------------------------------

interface Entry {
  /** Place in this list, 1 first. */
  position: number;
  finding: Finding;
}

function FixFirstCard({
  repo,
  entry,
  snapshot,
  notes,
  open = false,
}: {
  repo: string;
  entry: Entry;
  snapshot?: string;
  notes: ReadonlyMap<string, Note>;
  /** Shows the details without a click. Only the first card does, so the list stays scannable. */
  open?: boolean;
}) {
  const { finding, position } = entry;
  const meta = [finding.detector ? detectorName(finding.detector, finding.names) : "", finding.category ? finding.category.replace(/_/g, " ") : ""].filter(Boolean);
  return (
    <Card className="gap-0 py-0">
      <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-4 gap-y-3 px-5 pt-4 pb-3 md:grid-cols-[auto_minmax(0,1fr)_auto]">
        <RankNumeral rank={position} className="pt-0.5" />
        <div className="flex min-w-0 flex-col gap-1">
          <h3 className={cn(cardTitle, "[overflow-wrap:anywhere]")}>
            <AppLink href={findingHref(repo, finding.id)} className="text-foreground no-underline hover:text-primary hover:underline">
              {finding.title}
            </AppLink>
          </h3>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
            {meta.length > 0 ? <span>{meta.join(" · ")}</span> : null}
            {finding.modules.length > 0 ? (
              <span className="flex flex-wrap items-center gap-x-2 font-mono">
                <span aria-hidden="true" className="font-sans">
                  ·
                </span>
                {finding.modules.slice(0, 5).map((name) => (
                  <AppLink key={name} href={moduleHref(repo, name, snapshot)} className="text-muted-foreground no-underline hover:text-primary hover:underline">
                    {name}
                  </AppLink>
                ))}
                {finding.modules.length > 5 ? <span className="text-faint">+{finding.modules.length - 5}</span> : null}
              </span>
            ) : null}
            {finding.rank !== null && finding.rank !== position ? <span className="text-faint">· rank {finding.rank} overall</span> : null}
          </div>
        </div>
        <div className="col-start-2 flex items-center justify-end gap-3 md:col-start-3">
          <ScoreFactors factors={finding.factors} missing={finding.missing} score={finding.score} />
          {finding.score !== null ? <ScoreBadge score={finding.score} /> : null}
        </div>
      </div>

      <Collapsible defaultOpen={open}>
        {/* One action button per card, everything else is a plain text link. */}
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3 px-5 pb-4 pl-[4.5rem] max-md:pl-5">
          {finding.modules.length > 0 ? (
            <Button asChild variant="link" size="sm" className="font-normal">
              <AppLink href={mapHref(repo, { snapshot, highlight: finding.modules })}>Show in graph</AppLink>
            </Button>
          ) : null}
          <CollapsibleTrigger asChild>
            <Button type="button" variant="link" size="sm" className="group font-normal">
              Details
              <ChevronDownIcon className="size-4 transition-transform group-data-[state=open]:rotate-180" aria-hidden="true" />
            </Button>
          </CollapsibleTrigger>
          {/* Filled on the first card only: one primary action per page. */}
          <ResultAction href={findingHref(repo, finding.id, "code")} variant={open ? "default" : "outline"} className="md:ml-auto">
            Show code
          </ResultAction>
        </div>
        {/* forceMount keeps the details in the server HTML. Radix then never hides the content itself, so the class does. */}
        <CollapsibleContent forceMount className="data-[state=closed]:hidden">
          {/* The two short sections share the narrow column, so the long model text does not leave a gap under them. */}
          <div className="grid gap-6 border-t border-border px-5 py-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
            <div className="flex min-w-0 flex-col gap-6">
              <section className="flex min-w-0 flex-col gap-2">
                <h4 className={subTitle}>Rank factors</h4>
                <ScoreFactors factors={finding.factors} missing={finding.missing} score={finding.score} layout="rows" />
              </section>
              <section className="flex min-w-0 flex-col gap-2">
                <h4 className={subTitle}>Measured</h4>
                <Measures measures={finding.measures} detector={finding.detector} limit={6} />
                {finding.candidate ? (
                  <NoteLink repo={repo} id={finding.candidate.id} className="w-fit text-xs link-line">
                    Measurement note
                  </NoteLink>
                ) : null}
              </section>
            </div>
            <section className="flex min-w-0 flex-col gap-2">
              <h4 className={subTitle}>Checky&apos;s review</h4>
              <JudgmentView repo={repo} finding={finding} notes={notes} />
            </section>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// CTO: trend and module lights
// ---------------------------------------------------------------------------

interface TrendPoint {
  label: string;
  date: string;
  value: number;
  /** True for a key snapshot, false for a quarter start that carries metrics only. */
  key: boolean;
}

interface TrendRow {
  key: string;
  label: string;
  /** The metric name, the hover text of the label when the label is a readable name. */
  metric: string;
  before: unknown;
  after: unknown;
  delta: number | null;
  /** Relative change after dividing by the size of the repo, for example 0.051. null: the briefing gives none. */
  change: number | null;
  /** The size metric both values were divided by before they were compared, for example "repo.files". */
  relativeTo: string;
  direction: string;
  /** The value at every snapshot up to this one, oldest first. */
  series: TrendPoint[];
  notes: string[];
}

/** Readable names of the repo metrics the briefing follows. */
const METRIC_LABEL: Record<string, string> = {
  "repo.cross_module_refs": "References between modules",
  "repo.cycle_count": "Module cycles",
  "repo.module_edges": "Dependencies between modules",
};

/** What a size metric counts, for "per file". */
const SIZE_UNIT: Record<string, string> = { "repo.files": "file", "repo.modules": "module", "repo.loc": "line" };

function trendRow(raw: Record<string, unknown>, key: string): TrendRow {
  const before = raw.before ?? raw.from ?? raw.t0;
  const after = raw.after ?? raw.to ?? raw.head ?? raw.value;
  const delta = typeof raw.delta === "number" ? raw.delta : typeof before === "number" && typeof after === "number" ? Number((after - before).toFixed(4)) : null;
  const metric = text(raw.metric) || (key.includes(".") ? key : "");
  const named = text(raw.label) || text(raw.title) || METRIC_LABEL[metric] || "";
  return {
    key,
    label: named || metric || text(raw.name) || text(raw.dimension) || key,
    metric: named ? metric : "",
    before,
    after,
    delta,
    change: typeof raw.change === "number" ? raw.change : null,
    relativeTo: text(raw.relative_to),
    // briefing.persona writes "verdict": better | worse | steady
    direction: text(raw.verdict) || text(raw.direction),
    series: (Array.isArray(raw.series) ? raw.series : [])
      .filter(isRecord)
      .filter((point): point is Record<string, unknown> & { value: number } => typeof point.value === "number")
      .map((point) => ({ label: text(point.label), date: text(point.date), value: point.value, key: point.key !== false })),
    notes: Array.isArray(raw.notes) ? raw.notes.filter((item): item is string => typeof item === "string") : [],
  };
}

/**
 * Rows of payload.trend. briefing.persona writes one object per metric: {series, against, before, after,
 * relative_to, change, verdict}, and only "series" at the first key snapshot. A list under "metrics" is read too.
 */
function trendRows(trend: Record<string, unknown>): TrendRow[] {
  for (const field of ["metrics", "items", "dimensions", "rows"]) {
    const list = trend[field];
    if (Array.isArray(list)) return list.filter(isRecord).map((raw, index) => trendRow(raw, String(index)));
  }
  return Object.entries(trend)
    .filter((entry): entry is [string, Record<string, unknown>] => isRecord(entry[1]) && ("series" in entry[1] || "before" in entry[1] || "after" in entry[1]))
    .map(([key, raw]) => trendRow(raw, key));
}

const SPARK_WIDTH = 240;
const SPARK_HEIGHT = 30;

/** The value of one metric at every snapshot, as a small line. Key snapshots get a dot, the last one a filled dot. */
function Sparkline({ points }: { points: TrendPoint[] }) {
  if (points.length < 2) return <span className="text-faint">one snapshot</span>;
  const values = points.map((point) => point.value);
  const low = Math.min(...values);
  const high = Math.max(...values);
  const pad = 4;
  const x = (index: number) => pad + (index * (SPARK_WIDTH - 2 * pad)) / (points.length - 1);
  // A flat series is drawn as a line through the middle.
  const y = (value: number) => (high === low ? SPARK_HEIGHT / 2 : SPARK_HEIGHT - pad - ((value - low) * (SPARK_HEIGHT - 2 * pad)) / (high - low));
  const first = points[0]!;
  const last = points.at(-1)!;
  const title = `${formatMeasure(first.value)} at ${first.label} (${formatDate(first.date)}) to ${formatMeasure(last.value)} at ${last.label} (${formatDate(last.date)}), ${points.length} snapshots, lowest ${formatMeasure(low)}, highest ${formatMeasure(high)}`;
  return (
    <svg
      className="block overflow-visible"
      width={SPARK_WIDTH}
      height={SPARK_HEIGHT}
      viewBox={`0 0 ${SPARK_WIDTH} ${SPARK_HEIGHT}`}
      role="img"
      aria-label={title}
      data-checky-data={seriesSummary("", points.map((point) => ({ at: `${point.label} (${formatDate(point.date)})`, value: point.value })), formatMeasure, "at")}
    >
      <title>{title}</title>
      <polyline className="fill-none stroke-chart-1 [stroke-linecap:round] [stroke-linejoin:round] [stroke-width:1.5]" points={points.map((point, index) => `${x(index).toFixed(1)},${y(point.value).toFixed(1)}`).join(" ")} />
      {points.map((point, index) =>
        point.key || index === points.length - 1 ? (
          <circle key={`${point.label}:${index}`} cx={x(index).toFixed(1)} cy={y(point.value).toFixed(1)} r={index === points.length - 1 ? 3 : 2.2} className={cn("stroke-chart-1 [stroke-width:1.5]", index === points.length - 1 ? "fill-chart-1" : "fill-card")} />
        ) : null,
      )}
    </svg>
  );
}

/** "+5.1%" for 0.051. A change that rounds to zero shows as "0%". */
function formatChange(change: number): string {
  const percent = Number((change * 100).toFixed(1));
  return `${percent > 0 ? "+" : ""}${percent}%`;
}

/** Metrics where a higher value is worse or better. Every other metric has no direction. */
const HIGHER_IS: Record<string, "worse" | "better"> = {
  "repo.cycle_count": "worse",
  "repo.file_cycle_count": "worse",
  "repo.resolution_rate": "better",
};

/** The same rows from the metric.value notes of two snapshots, when the briefing carries no trend. */
async function trendFromMetrics(repo: string, manifest: Manifest | null, snapshot: Snapshot | null): Promise<{ rows: TrendRow[]; from: string } | null> {
  const before = previousSnapshot(manifest, snapshot);
  if (!snapshot || !before) return null;
  const metrics = (await getNotes(repo, "metric.value")).filter((note) => note.payload.scope === "repo");
  const pick = (frame: string) => new Map(metrics.filter((note) => note.frame === frame).map((note) => [text(note.payload.metric), note]));
  const old = pick(before.frame);
  const now = pick(snapshot.frame);
  const rows: TrendRow[] = [];
  for (const [name, note] of [...now.entries()].sort(([a], [b]) => a.localeCompare(b))) {
    const earlier = old.get(name);
    const a = earlier?.payload.value;
    const b = note.payload.value;
    if (!earlier || typeof a !== "number" || typeof b !== "number") continue;
    const delta = Number((b - a).toFixed(4));
    const higher = HIGHER_IS[name];
    const direction = delta === 0 || !higher ? "neutral" : delta > 0 === (higher === "worse") ? "worse" : "better";
    rows.push({ key: name, label: METRIC_LABEL[name] ?? name, metric: METRIC_LABEL[name] ? name : "", before: a, after: b, delta, change: null, relativeTo: "", direction, series: [], notes: [earlier.id, note.id] });
  }
  return rows.length > 0 ? { rows, from: before.label } : null;
}

const DIRECTION_TONE: Record<string, BadgeTone> = { worse: "red", better: "green", steady: "muted", neutral: "muted" };
const LIGHT_ORDER: Record<string, number> = { red: 0, amber: 1, green: 2 };
const LAMP: Record<string, string> = { red: "bg-destructive", amber: "bg-warning-strong", green: "bg-success" };

async function Trend({ repo, note, manifest, snapshot }: { repo: string; note: Note; manifest: Manifest | null; snapshot: Snapshot | null }) {
  const trend = isRecord(note.payload.trend) ? note.payload.trend : {};
  let rows = trendRows(trend);
  // The snapshot the values are compared with: "against" of a metric, the label of the previous key snapshot.
  let from = text(trend.from) || text(Object.values(trend).filter(isRecord).find((entry) => text(entry.against))?.against);
  let to = text(trend.to) || (snapshot?.label ?? "");
  if (manifest && snapshot) {
    const index = manifest.all_snapshots.findIndex((entry) => entry.frame === snapshot.frame);
    if (index >= 0) {
      const later = new Set(manifest.all_snapshots.slice(index + 1).map((entry) => entry.label));
      rows = rows.map((row) => ({ ...row, series: row.series.filter((point) => !later.has(point.label)) }));
    }
  }
  // briefing.persona follows three metrics that count couplings and cycles: for each of them lower is better.
  // It writes them with a series. Rows in another form make no such promise.
  let source = rows.some((row) => row.series.length > 0) ? "lower is better, from the briefing note" : "from the briefing note";
  if (rows.length === 0) {
    const computed = await trendFromMetrics(repo, manifest, snapshot);
    if (computed) {
      rows = computed.rows;
      from = computed.from;
      to = snapshot?.label ?? "";
      source = "computed from the metric notes of both snapshots";
    }
  }
  const overall = text(trend.direction);
  const hasSeries = rows.some((row) => row.series.length > 1);
  const compared = rows.some((row) => row.before !== undefined && row.before !== null);
  const span = hasSeries ? `${rows.reduce((most, row) => Math.max(most, row.series.length), 0)} snapshots since ${formatDate(rows.find((row) => row.series.length > 0)?.series[0]?.date)}` : "";

  const columns: Column<TrendRow>[] = [
    {
      id: "label",
      header: "Measure",
      cell: (row) => (
        <span title={row.metric || undefined}>{row.label}</span>
      ),
    },
    ...(hasSeries ? [{ id: "series", header: "Over time", nowrap: true, cell: (row: TrendRow) => <Sparkline points={row.series} /> }] : []),
    ...(compared
      ? [
          {
            id: "before",
            header: from || "Before",
            numeric: true,
            cell: (row: TrendRow) => (row.notes[0] ? <NoteLink repo={repo} id={row.notes[0]}>{formatMeasure(row.before)}</NoteLink> : formatMeasure(row.before)),
          },
        ]
      : []),
    {
      id: "after",
      header: to || "After",
      numeric: true,
      cell: (row) => {
        const value = row.after ?? row.series.find((point) => point.label === to)?.value;
        return row.notes[1] ? <NoteLink repo={repo} id={row.notes[1]}>{formatMeasure(value)}</NoteLink> : formatMeasure(value);
      },
    },
    ...(compared
      ? [
          {
            id: "delta",
            header: "Change",
            numeric: true,
            cell: (row: TrendRow) =>
              row.change !== null ? (
                <span className="inline-flex flex-col items-end" title={row.relativeTo ? `Both values were divided by ${row.relativeTo} first, so plain growth of the repository is not read as decline.` : undefined}>
                  {formatChange(row.change)}
                  {row.relativeTo ? <span className="font-mono text-[11px] text-faint">per {SIZE_UNIT[row.relativeTo] ?? row.relativeTo}</span> : null}
                </span>
              ) : row.delta === null ? (
                <span className="text-faint">none</span>
              ) : (
                `${row.delta > 0 ? "+" : ""}${formatMeasure(row.delta)}`
              ),
          },
          {
            id: "direction",
            header: "Reading",
            nowrap: true,
            cell: (row: TrendRow) => (row.direction ? <ToneBadge tone={DIRECTION_TONE[row.direction] ?? "muted"}>{row.direction}</ToneBadge> : <span className="text-faint">not set</span>),
          },
        ]
      : []),
  ];

  return (
    <Panel
      title="Trend"
      span={7}
      description={rows.length > 0 ? (compared && from && to ? `${from} to ${to}` : compared ? undefined : "No earlier key snapshot") : undefined}
      info={rows.length > 0 ? [span, source].filter(Boolean).join(", ") : undefined}
      actions={overall ? <ToneBadge tone={DIRECTION_TONE[overall] ?? "muted"}>overall {overall}</ToneBadge> : undefined}
      flush
    >
      {rows.length > 0 ? (
        <DataTable columns={columns} rows={rows} rowKey={(row) => row.key} />
      ) : Object.keys(trend).length > 0 ? (
        <div className="px-5 pb-5">
          <PayloadView repo={repo} value={trend} />
        </div>
      ) : (
        <p className="px-5 pb-5 text-muted-foreground">No trend: the export holds one snapshot only, or no metric that exists in both.</p>
      )}
    </Panel>
  );
}

function Lights({ repo, note, snapshot }: { repo: string; note: Note; snapshot?: string }) {
  const lights = (Array.isArray(note.payload.module_lights) ? note.payload.module_lights : [])
    .filter(isRecord)
    .map((raw) => ({
      module: text(raw.module),
      light: text(raw.light),
      findings: typeof raw.findings === "number" ? raw.findings : 0,
      inTop: typeof raw.in_top === "number" ? raw.in_top : 0,
      alarms: typeof raw.alarm_findings === "number" ? raw.alarm_findings : 0,
    }))
    .filter((entry) => entry.module.length > 0)
    .sort((a, b) => (LIGHT_ORDER[a.light] ?? 3) - (LIGHT_ORDER[b.light] ?? 3) || b.findings - a.findings || a.module.localeCompare(b.module));
  const count = (light: string) => lights.filter((entry) => entry.light === light).length;

  return (
    <Panel
      title="Modules"
      span={5}
      description={lights.length > 0 ? `${count("red")} red · ${count("amber")} amber · ${count("green")} green` : undefined}
      info="The light per module comes from the briefing note. The number counts the ranked findings that name the module. Hover a module for details."
      actions={
        <AppLink href={mapHref(repo, { snapshot })} className="text-[13px] link-line">
          Open the map
        </AppLink>
      }
    >
      {lights.length === 0 ? (
        <p className="text-muted-foreground">The briefing carries no light per module.</p>
      ) : (
        <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-1.5 p-0">
          {lights.map((entry) => (
            <li key={entry.module}>
              <AppLink
                href={moduleHref(repo, entry.module, snapshot)}
                className="grid grid-cols-[10px_minmax(0,1fr)_max-content] items-center gap-2 rounded-md bg-muted px-2.5 py-1.5 text-foreground no-underline transition-colors hover:bg-accent"
                title={`${entry.module}: ${entry.light || "no light"}, ${entry.findings} ${entry.findings === 1 ? "finding" : "findings"}${
                  entry.inTop > 0 ? `, ${entry.inTop} in the top of the ranking` : ""
                }${entry.alarms > 0 ? `, ${entry.alarms} about rules or module cycles` : ""}`}
              >
                <i className={cn("size-2.5 rounded-full", LAMP[entry.light] ?? "bg-border-strong")} aria-hidden="true" />
                <span className="truncate font-mono text-xs">{entry.module}</span>
                <span className="font-mono text-xs text-muted-foreground tabular-nums">{entry.findings}</span>
                <span className="sr-only">
                  {entry.light}, {entry.findings} findings
                </span>
              </AppLink>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

// ---------------------------------------------------------------------------
// Engineer: one module
// ---------------------------------------------------------------------------

async function NewUsages({ repo, module, snapshot }: { repo: string; module: string; snapshot: Snapshot | null }) {
  const items = (await getNotes(repo, "drift.item")).filter(
    (note) => note.payload.type === "new_usage" && note.status !== "rejected" && note.status !== "superseded" && (!snapshot || !note.payload.to_commit || note.payload.to_commit === snapshot.commit),
  );
  if (items.length === 0) return null;
  const measure = (note: Note, key: string): unknown => (isRecord(note.payload.measures) ? note.payload.measures[key] : undefined);
  const incoming = items.filter((note) => measure(note, "dst") === module);
  const outgoing = items.filter((note) => measure(note, "src") === module);

  const list = (rows: Note[], other: "src" | "dst", empty: string) =>
    rows.length === 0 ? (
      <p className="text-muted-foreground">{empty}</p>
    ) : (
      <ul className="m-0 flex list-none flex-col divide-y divide-border p-0 text-[13px]">
        {rows.map((note) => {
          const name = text(measure(note, other));
          const src = text(measure(note, "src"));
          const dst = text(measure(note, "dst"));
          return (
            <li key={note.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 py-2 first:pt-0">
              <AppLink href={moduleHref(repo, name, snapshot?.label)} className="font-mono font-semibold text-foreground no-underline hover:text-primary hover:underline">
                {name}
              </AppLink>
              <span className="font-mono tabular-nums whitespace-nowrap text-muted-foreground">{formatMeasure(measure(note, "weight_after"))} references</span>
              <NoteLink repo={repo} id={note.id}>
                {text(note.payload.title) || note.summary}
              </NoteLink>
              <AppLink href={mapHref(repo, { snapshot: snapshot?.label, edge: `${src}->${dst}`, highlight: [src, dst] })} className="ml-auto link-line">
                Show the edge
              </AppLink>
            </li>
          );
        })}
      </ul>
    );

  return (
    <Panel title="New usages" description={`Of ${module}, since the snapshot before`}>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,380px),1fr))] gap-x-8 gap-y-4">
        <div className="flex min-w-0 flex-col gap-2">
          <h3 className={subTitle}>Modules that started to use {module}</h3>
          {list(incoming, "src", `No module started to use ${module}.`)}
        </div>
        <div className="flex min-w-0 flex-col gap-2">
          <h3 className={subTitle}>Modules {module} started to use</h3>
          {list(outgoing, "dst", `${module} started to use no new module.`)}
        </div>
      </div>
    </Panel>
  );
}

// ---------------------------------------------------------------------------
// The page
// ---------------------------------------------------------------------------

interface BriefingProps {
  repo: string;
  persona: Persona;
  /** The briefing note, from getBriefing. */
  note: Note;
  /** Module chosen by the engineer, from the search param "module". */
  module?: string;
}

/**
 * The start page of a repo when no briefing of the day exists: the precomputed answer to the questions of one role.
 * The CTO sees what to fix first, the trend and the modules. The engineer sees the module picker, the module map,
 * what to fix first, the new usages of the chosen module, and the rules and decisions. Of payload.view only the
 * modules the map marks are read.
 */
export async function Briefing({ repo, persona, note, module }: BriefingProps) {
  const [manifest, index, notes] = await Promise.all([getManifest(repo), getFindingIndex(repo), getNoteIndex(repo)]);
  const snapshot = manifest?.snapshots.find((entry) => entry.frame === note.frame) ?? pickSnapshot(manifest, text(note.payload.snapshot) || undefined);
  const label = snapshot?.label;
  const types = thinkerTypes(manifest);
  const payload = note.payload;
  const mood: MascotMood = (MASCOT_MOODS as readonly string[]).includes(text(payload.mood)) ? (payload.mood as MascotMood) : "attentive";

  // payload.fix_first, at most ten. An entry names the ranked note and the candidate.
  const fromBriefing: Entry[] = [];
  for (const raw of (Array.isArray(payload.fix_first) ? payload.fix_first : []).filter(isRecord)) {
    const finding = index.byId.get(text(raw.ranked)) ?? index.byId.get(text(raw.finding));
    if (!finding || fromBriefing.some((entry) => entry.finding === finding)) continue;
    fromBriefing.push({ position: typeof raw.rank === "number" ? raw.rank : fromBriefing.length + 1, finding });
    if (fromBriefing.length >= MAX_FIX_FIRST) break;
  }

  const all = await getFindings(repo, label);
  const graph = persona === "engineer" ? await getModuleGraph(repo, label) : null;
  const moduleNames = graph ? graph.modules.map((entry) => entry.name).sort((a, b) => a.localeCompare(b)) : [...new Set(all.ranked.flatMap((finding) => finding.modules))].sort((a, b) => a.localeCompare(b));
  const chosen = persona === "engineer" && module && (moduleNames.includes(module) || all.ranked.some((finding) => finding.modules.includes(module))) ? module : "";
  const inModule = chosen ? all.ranked.filter((finding) => finding.modules.includes(chosen)) : [];
  const entries: Entry[] = chosen ? inModule.slice(0, MAX_FIX_FIRST).map((finding, position) => ({ position: position + 1, finding })) : fromBriefing;

  // payload.passed_over: findings per detector that the briefing left out so one detector does not fill the list.
  // Assumed shape: {detector: count}. A briefing without the field shows no such line.
  const passedOver = chosen
    ? []
    : Object.entries(isRecord(payload.passed_over) ? payload.passed_over : {})
        .filter((entry): entry is [string, number] => typeof entry[1] === "number" && entry[1] > 0)
        .sort(([a, x], [b, y]) => y - x || a.localeCompare(b));
  // The modules the briefing marks in the map of the engineer, from the ModuleMap block of its view spec.
  const viewBlocks = isRecord(payload.view) && Array.isArray(payload.view.blocks) ? payload.view.blocks.filter(isRecord) : [];
  const marked = viewBlocks.find((block) => block.component === "ModuleMap")?.highlight;
  const highlight = Array.isArray(marked) ? marked.filter((name): name is string => typeof name === "string") : [];

  const first = fromBriefing[0]?.finding;
  const pointed = first ? (first.ranked ?? first.candidate) : null;
  const violations = persona === "engineer" ? (chosen ? inModule : all.ranked).filter((finding) => finding.detector === "rule_violation") : [];
  const kinds = manifest?.kinds ?? {};

  const fixFirst = (title: string, tag: string | undefined) => (
    <section className="flex min-w-0 flex-col gap-3" aria-label={title}>
      <header className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 className={sectionTitle}>{title}</h2>
        {tag ? <span className="text-[13px] text-muted-foreground">{tag}</span> : null}
        <AppLink href={findingsHref(repo, { module: chosen || undefined })} className="ml-auto text-sm font-medium link-line">
          All {chosen ? inModule.length : all.ranked.length} findings
        </AppLink>
      </header>
      {entries.length === 0 ? (
        <EmptyState title={chosen ? `No ranked finding names ${chosen}` : "Nothing to fix first"} mood="calm">
          That is a statement about the detectors that ran, not a proof that nothing is wrong.
        </EmptyState>
      ) : (
        <div className="flex flex-col gap-3">
          {entries.map((entry, position) => (
            <FixFirstCard key={entry.finding.id} repo={repo} entry={entry} snapshot={label} notes={notes} open={position === 0} />
          ))}
        </div>
      )}
      {entries.length > 0 && passedOver.length > 0 ? (
        <p className="flex flex-wrap items-center gap-1 text-[13px] text-muted-foreground">
          <span>
            and{" "}
            {passedOver.map(([detector, count], position) => (
              <Fragment key={detector}>
                {position > 0 ? ", " : null}
                <AppLink href={findingsHref(repo, { snapshot: label === pickSnapshot(manifest)?.label ? undefined : label, detector })}>
                  {count} more {detectorNoun(detector, count, all.ranked.find((finding) => finding.detector === detector)?.names)}
                </AppLink>
              </Fragment>
            ))}
          </span>
          <InfoTip label="Why are these left out?">The briefing limits how many findings of one detector it lists, so one detector does not fill the list.</InfoTip>
        </p>
      ) : null}
    </section>
  );

  const reason = text(payload.mood_reason);
  const isLlm = types[note.thinker] === "llm";

  return (
    <PageStack>
      {/* Checky sits in the header row instead of its own card, so the first finding starts higher up. */}
      <PageHeader
        title={text(payload.headline) || note.summary}
        meta={
          isLlm ? <ModelTag model={text(payload.model) || undefined} title="Checky wrote this headline with a model, from measured facts" /> : undefined
        }
        actions={
          pointed && first ? (
            <MascotCallout
              repo={repo}
              note={pointed}
              href={findingHref(repo, first.id)}
              mood={mood}
              size={52}
              framed={false}
              bubbleClassName="bg-card shadow-card before:bg-card"
              text={`Fix first: ${first.title}`}
              detail={reason || undefined}
            />
          ) : (
            <MascotCallout
              mood={mood === "alarmed" ? "attentive" : mood}
              size={52}
              framed={false}
              bubbleClassName="bg-card shadow-card before:bg-card"
              text="This briefing names no finding to fix first."
              detail={reason || undefined}
            />
          )
        }
      />

      {persona === "engineer" ? (
        <section aria-label="Module" className={cn(surface, surfacePad, "flex flex-wrap items-center gap-x-4 gap-y-2 text-[13px]")}>
          <ParamSelect
            param="module"
            label="My module"
            value={chosen}
            allLabel="whole repository"
            options={moduleNames.map((name) => ({ value: name, label: name }))}
          />
          {chosen ? (
            <>
              <span className="text-muted-foreground">
                {inModule.length} ranked {inModule.length === 1 ? "finding" : "findings"} in <span className="font-mono text-foreground">{chosen}</span>
              </span>
              <span className="ml-auto flex flex-wrap gap-2">
                <Button asChild size="sm" variant="outline">
                  <AppLink href={moduleHref(repo, chosen, label)}>Open the module</AppLink>
                </Button>
                <Button asChild size="sm" variant="outline">
                  <AppLink href={mapHref(repo, { snapshot: label, select: chosen })}>Show in the map</AppLink>
                </Button>
              </span>
            </>
          ) : (
            <span className="text-muted-foreground">Choose a module to see its findings and who started to use it.</span>
          )}
        </section>
      ) : null}

      {persona === "engineer" ? (
        <PageGrid>
          <Panel
            title="Module map"
            description={
              chosen ? `Module dependencies, ${chosen} marked` : highlight.length > 0 ? "Module dependencies, the modules of the first findings marked" : "Module dependencies"
            }
          >
            <ModuleMap repo={repo} snapshot={label} highlight={chosen ? [chosen] : highlight} hideTable />
          </Panel>
        </PageGrid>
      ) : null}

      {fixFirst(chosen ? `Fix first in ${chosen}` : "Fix first", chosen ? "In rank order" : `${entries.length} in the order of the briefing`)}

      {persona === "engineer" && chosen ? <NewUsages repo={repo} module={chosen} snapshot={snapshot ?? null} /> : null}

      {persona === "engineer" ? (
        <PageGrid>
          <Panel title="Rule violations" description={`${violations.length} at ${label ?? "this snapshot"}${chosen ? ` in ${chosen}` : ""}`} span={8} flush>
            {violations.length === 0 ? (
              <p className="px-5 pb-5 text-muted-foreground">
                No rule violation was found{chosen ? ` in ${chosen}` : ""}. Only rules that the repository states itself are checked.
              </p>
            ) : (
              <FindingList repo={repo} notes={violations.map((finding) => finding.id)} persona={persona} />
            )}
          </Panel>
          <Panel title="Decisions and drift" span={4}>
            <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
              {[
                { href: `/${repo}/adrs`, label: "Decisions", hint: `${(kinds.adr ?? 0) + (kinds.rule ?? 0)} decisions and rules` },
                { href: `/${repo}/drift`, label: "Drift", hint: `${kinds["drift.item"] ?? 0} differences between snapshots` },
                { href: mapHref(repo, { snapshot: label }), label: "Map", hint: `${kinds["code.dependency_graph"] ?? 0} dependency graphs` },
              ].map((link) => (
                <li key={link.label} className="py-2.5 first:pt-0 last:pb-0">
                  <AppLink href={link.href} className="group flex items-center justify-between gap-3 no-underline">
                    <span className="flex flex-col">
                      <span className="font-semibold group-hover:underline">{link.label}</span>
                      <span className="text-[13px] text-muted-foreground">{link.hint}</span>
                    </span>
                    <ChevronRightIcon className="size-4 shrink-0" aria-hidden="true" />
                  </AppLink>
                </li>
              ))}
            </ul>
          </Panel>
        </PageGrid>
      ) : null}

      {persona === "cto" ? (
        <PageGrid>
          <Trend repo={repo} note={note} manifest={manifest} snapshot={snapshot ?? null} />
          <Lights repo={repo} note={note} snapshot={label} />
        </PageGrid>
      ) : null}
    </PageStack>
  );
}

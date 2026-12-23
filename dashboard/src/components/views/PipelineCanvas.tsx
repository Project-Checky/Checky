"use client";

import { Handle, Position, ReactFlowProvider, type Edge, type EdgeProps, type EdgeTypes, type Node, type NodeProps, type NodeTypes } from "@xyflow/react";
import { AlertTriangle, Bot, CircleX, Cog, Download, Loader2, Scale, type LucideIcon } from "lucide-react";
import { useContext, useMemo, useState, type ReactNode } from "react";

import { MarkerPrefix, markerId } from "@/components/flow/FlowEdge";
import { FlowFrame } from "@/components/flow/FlowFrame";
import { EdgeSwatch, LegendItem, LegendRow } from "@/components/flow/Legend";
import { EDGE_STROKE, FADED, NODE_BASE, NODE_SELECTED, type EdgeTone } from "@/components/flow/marks";
import { ThinkerChip } from "@/components/ThinkerChip";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { formatInt } from "@/lib/format";
import { SOURCE_WIDTH, dotKey, stopReason, type StopReason, layoutPipeline, pipelineEdges, sourceId, type DotStatus, type Placed, type ThinkerState } from "@/lib/pipeline";
import type { LiveCall } from "@/lib/liveStatus";
import type { PipelineSource, ThinkerType } from "@/lib/types";
import { cn } from "@/lib/utils";

/** How a dot is drawn. A status that is not listed is drawn grey, with its name as the tooltip. */
const DOT: Record<string, string> = {
  done: "bg-success",
  partial: "bg-warning-strong",
  failed: "bg-destructive",
  waits: "border border-warning-strong bg-transparent",
  never: "bg-border-strong",
  running: "bg-chart-1 ring-2 ring-chart-1/30",
  pending: "border border-dashed border-muted-foreground bg-transparent",
};
const DOT_TEXT: Record<string, string> = {
  done: "done",
  partial: "partial: something is still missing",
  failed: "failed",
  waits: "waits: the last attempt was stopped, or an input is gone",
  never: "never ran",
  running: "running now",
  pending: "not yet in this round",
};

export function StatusDot({ status, title, className }: { status: DotStatus; title?: string; className?: string }) {
  // an empty title: a tooltip around the dot says more
  return <i className={cn("inline-block size-2.5 shrink-0 rounded-sm", DOT[status] ?? "bg-faint", className)} title={title === "" ? undefined : (title ?? DOT_TEXT[status] ?? status)} />;
}

export const STATUS_LEGEND: readonly DotStatus[] = ["done", "running", "partial", "failed", "waits", "never"];
export const statusText = (status: DotStatus): string => DOT_TEXT[status] ?? status;

/** Why a thinker did not get through on a frame: what the card writes on itself, not only in a tooltip. */
export interface Problem {
  status: DotStatus;
  frame: string;
  /** The first line of the error, or what the gate refused. */
  reason: string;
  /** The limit that stopped it, when a limit did. */
  stop: StopReason | null;
  /** More frames with a problem than this one. */
  more: number;
}

/** A thinker whose last attempt failed, stopped or wrote only a part, on the worst of its frames. */
export function problemOf(state: ThinkerState, overlay: ReadonlyMap<string, DotStatus>, errors: ReadonlyMap<string, string>): Problem | null {
  const found = state.dots
    .map((dot) => {
      const key = dotKey(state.thinker.id, dot.frame);
      const status = overlay.get(key) ?? dot.status;
      if (!PROBLEM.includes(status)) return null;
      // a status from the round under way has its error from the events, one from the export from the run
      const fromRound = overlay.has(key);
      const error = fromRound ? errors.get(key) : dot.run?.error;
      const refused = !fromRound && dot.run && dot.run.rejected > 0 ? `the write gate refused ${dot.run.rejected} of its notes, the next run asks again` : null;
      return { status, frame: dot.label, reason: error ?? refused ?? statusText(status), stop: stopReason(error) };
    })
    .filter((item) => item !== null)
    .sort((a, b) => PROBLEM.indexOf(a.status) - PROBLEM.indexOf(b.status));
  const [worst] = found;
  return worst ? { ...worst, more: found.length - 1 } : null;
}

const PROBLEM: readonly DotStatus[] = ["failed", "partial", "waits"];

type ThinkerNodeData = {
  state: ThinkerState;
  /** Why it did not get through, written on the card. */
  problem: Problem | null;
  /** Status per frame key from a round under way or a replay. It wins over the status of the export. */
  overlay: ReadonlyMap<string, DotStatus>;
  /** Share of the running thinker's own work that is done, 0 to 1. null: not running, or it does not say. */
  progress: number | null;
  /** The last model answer of the run under way, with the number of answers so far. */
  call: (LiveCall & { count: number }) | null;
  running: boolean;
  selected: boolean;
  faded: boolean;
  /** The kinds of this thinker that the thinker in focus reads. */
  marked: ReadonlySet<string>;
  /** Name of the level of the thinker, for the tooltip. */
  levelName: string;
};
type ThinkerNode = Node<ThinkerNodeData, "thinker">;
type SourceNode = Node<{ name: string; faded: boolean }, "source">;
type LevelNode = Node<{ level: number; name: string }, "level">;
type PipeNode = ThinkerNode | SourceNode | LevelNode;
type PipeEdge = Edge<
  {
    path: string;
    tone: EdgeTone;
    optional: boolean;
    faded: boolean;
    title: string;
  },
  "pipe"
>;

const HANDLE = "pointer-events-none size-px min-h-0 min-w-0 border-0 opacity-0";
const FRAME_TEXT: Record<string, string> = {
  repo: "repository",
  snapshot: "snapshot",
  pair: "step between two snapshots",
};
const MAX_KINDS = 3;

/** A tooltip on a part of a card. It opens at once, so a reader who points at things learns what they are. */
function Tip({ text, children }: { text: ReactNode; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="top" className="max-w-72 flex-col items-start gap-1 text-left leading-snug">
        {text}
      </TooltipContent>
    </Tooltip>
  );
}

/** Who writes the notes of a thinker, as an icon, a word and a stripe at the left edge of its card. */
export const TYPE_MARK: Record<ThinkerType, { icon: LucideIcon; label: string; stripe: string; text: string; tip: string }> = {
  deterministic: {
    icon: Cog,
    label: "deterministic",
    stripe: "bg-det-border",
    text: "text-det",
    tip: "Deterministic: code computes the notes. The same input gives the same notes, and it costs nothing.",
  },
  decision_model: {
    icon: Scale,
    label: "decision model",
    stripe: "bg-dm-border",
    text: "text-dm",
    tip: "Decision model: a trained model picks one of fixed answers, for example whether a change is architecture. Cheap, and it writes no free text.",
  },
  llm: {
    icon: Bot,
    label: "model",
    stripe: "bg-llm-strong",
    text: "text-llm",
    tip: "Model: a model writes text, and Checky says it. The write gate checks every claim against its evidence before a note is kept. This costs money.",
  },
  feeder: {
    icon: Download,
    label: "feeder",
    stripe: "bg-border-strong",
    text: "text-muted-foreground",
    tip: "Feeder: reads a first input, such as the git clone or the GitHub cache, and writes the first notes. No model.",
  },
};

const when = (iso: string | undefined) => (iso ? `${iso.slice(0, 10)} ${iso.slice(11, 16)} UTC` : "");

function ThinkerCard({ data }: NodeProps<ThinkerNode>) {
  const { state, overlay } = data;
  const { thinker } = state;
  const mark = TYPE_MARK[thinker.type] ?? TYPE_MARK.deterministic;
  const kinds = state.produces.length > MAX_KINDS + 1 ? state.produces.slice(0, MAX_KINDS) : state.produces;
  const shown = state.dots.map((dot) => ({
    dot,
    status: overlay.get(dotKey(thinker.id, dot.frame)) ?? dot.status,
  }));
  // a rebuild: none of its frames ran in this round yet
  const waiting = shown.length > 0 && shown.every((item) => item.status === "pending");
  const { problem } = data;
  const failedHere = problem?.status === "failed";
  const frameText = FRAME_TEXT[thinker.frame] ?? thinker.frame;
  return (
    <div
      className={cn(
        NODE_BASE,
        "relative flex size-full min-w-0 flex-col gap-1.5 overflow-hidden py-2 pr-2.5 pl-3.5",
        "group-hover/node:border-primary group-focus-visible/node:border-primary group-focus-visible/node:ring-2 group-focus-visible/node:ring-ring/50",
        data.selected && NODE_SELECTED,
        waiting && "border-dashed opacity-60",
        problem && (failedHere ? "border-2 border-destructive" : "border-2 border-warning-strong"),
        data.running && "node-working border-chart-1 opacity-100",
        data.faded && FADED,
      )}
    >
      <Tip text={mark.tip}>
        <span
          className={cn("absolute inset-y-0 left-0 w-1.5", mark.stripe, thinker.type === "decision_model" && "bg-[repeating-linear-gradient(180deg,var(--dm-border)_0_5px,transparent_5px_8px)]")}
        />
      </Tip>
      <Handle type="target" position={Position.Left} isConnectable={false} className={HANDLE} />
      <Tip
        text={
          <>
            <span className="font-mono font-semibold">{thinker.id}</span>
            <span>
              Level E{thinker.level}
              {data.levelName ? ` (${data.levelName})` : ""}, runs once per {frameText}, version {thinker.version}.
            </span>
            <span>Reads: {thinker.consumes.length > 0 ? thinker.consumes.map((need) => `${need.kind}${need.optional ? " (optional)" : ""}`).join(", ") : "a first input"}.</span>
            <span>Click the card to see its runs.</span>
          </>
        }
      >
        <span className="min-w-0 self-start">
          <ThinkerChip thinker={thinker.id} type={thinker.type} className="max-w-full truncate" title="" />
        </span>
      </Tip>
      <div className="flex min-w-0 items-center justify-between gap-2">
        <span className="flex min-w-0 flex-wrap items-center gap-[3px]">
          {shown.map(({ dot, status }) => (
            <Tip
              key={dot.frame}
              text={
                <>
                  <span className="font-semibold">{dot.frame === "repo" ? "The whole repository" : `${thinker.frame === "pair" ? "Step" : "Snapshot"} ${dot.label}`}</span>
                  <span>{statusText(status)}</span>
                  {dot.run && status === dot.status ? (
                    <span>
                      Last attempt {when(dot.run.started_at)}, {dot.run.notes} notes
                      {dot.run.cost_usd > 0 ? `, $${dot.run.cost_usd.toFixed(4)}` : ""}.
                    </span>
                  ) : null}
                  {dot.run?.error && status === dot.status ? <span className="text-destructive-foreground">{dot.run.error}</span> : null}
                </>
              }
            >
              <span className="inline-flex p-px">
                <StatusDot status={status} title="" />
              </span>
            </Tip>
          ))}
          {state.light ? (
            <Tip text={`${state.light.frames} more snapshots or steps in between, analysed for metrics and drift only. The worst state among them: ${statusText(state.light.status)}.`}>
              <span className="ml-0.5 flex items-center gap-[3px] text-[11px] text-muted-foreground tabular-nums">
                <StatusDot status={state.light.status} className="size-1.5 rounded-full" title="" />+{state.light.frames}
              </span>
            </Tip>
          ) : null}
          {shown.length === 0 ? <span className="text-[11px] text-faint">no snapshot yet</span> : null}
        </span>
        <Tip text={mark.tip}>
          <span className={cn("inline-flex shrink-0 items-center gap-1 text-[11px] font-medium", mark.text)}>
            {data.running ? <Loader2 className="size-3.5 animate-spin text-chart-1" aria-label="running" /> : <mark.icon className="size-3.5" aria-hidden="true" />}
            {mark.label}
          </span>
        </Tip>
      </div>
      <ul className="m-0 flex list-none flex-col p-0 text-[11px] leading-[16px]">
        {kinds.map((item) => (
          <Tip
            key={item.kind}
            text={`It writes notes of the kind ${item.kind}. ${formatInt(item.notes)} of them are on the board now${data.marked.has(item.kind) ? ", and the thinker in focus reads them" : ""}.`}
          >
            <li className={cn("flex min-w-0 items-baseline justify-between gap-2 text-muted-foreground", data.marked.has(item.kind) && "font-semibold text-chart-1")}>
              <span className="truncate font-mono">{item.kind}</span>
              <span className="shrink-0 tabular-nums">{formatInt(item.notes)}</span>
            </li>
          </Tip>
        ))}
        {kinds.length < state.produces.length ? <li className="text-faint">+{state.produces.length - kinds.length} more kinds</li> : null}
        {state.produces.length === 0 ? (
          <Tip text="This thinker writes no notes of its own. It links notes that exist.">
            <li className="text-faint">writes relations only</li>
          </Tip>
        ) : null}
      </ul>
      {problem ? (
        <Tip
          text={
            <>
              <span className="font-semibold">
                {failedHere ? "Failed" : problem.status === "partial" ? "Stopped before it was done" : "Did not get through"} on {problem.frame}
                {problem.more > 0 ? `, and on ${problem.more} more` : ""}
              </span>
              <span className="[overflow-wrap:anywhere]">{problem.reason}</span>
              {problem.stop?.setting ? <span>The limit is set with {problem.stop.setting}.</span> : null}
              <span>Click the card to see its runs.</span>
            </>
          }
        >
          <div
            className={cn(
              "mt-auto flex min-w-0 items-start gap-1.5 rounded-md px-1.5 py-1 text-[11px] leading-[14px] font-medium",
              failedHere ? "bg-danger-bg text-destructive" : "bg-warning-bg text-warning",
            )}
            role="alert"
          >
            {failedHere ? <CircleX className="mt-px size-3.5 shrink-0" aria-hidden="true" /> : <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden="true" />}
            <span className="line-clamp-2 [overflow-wrap:anywhere]">
              {problem.frame}: {problem.stop ? `stopped by the ${problem.stop.limit}` : problem.reason}
            </span>
          </div>
        </Tip>
      ) : null}
      {data.running && data.call ? (
        <Tip text={`${formatInt(data.call.count)} answers from ${data.call.model} in this run so far. The last took ${data.call.seconds} s${data.call.answer ? `: ${data.call.answer}` : ""}.`}>
          <span
            key={data.call.count}
            className={cn(
              "answer-in absolute inset-x-1.5 bottom-2.5 flex min-w-0 items-center gap-1.5 rounded-md px-1.5 py-0.5 font-mono text-[11px] leading-[14px]",
              data.call.kind === "decision_model" ? "bg-dm-bg text-dm" : "bg-llm-bg text-llm",
            )}
          >
            <span className="shrink-0 tabular-nums">#{formatInt(data.call.count)}</span>
            <span className="truncate">{data.call.answer ?? `${formatInt(data.call.tokens)} tokens in ${data.call.seconds} s`}</span>
          </span>
        </Tip>
      ) : null}
      {data.running ? (
        <Tip text={data.progress === null ? "Running now. This thinker does not say how far it is." : `Running now: ${Math.round(data.progress * 100)}% of its own work is done.`}>
          <span className="absolute inset-x-0 bottom-0 h-1.5 overflow-hidden bg-chart-1/15">
            {data.progress === null ? (
              <i className="bar-indeterminate absolute inset-y-0 w-1/3 bg-chart-1" />
            ) : (
              <i
                className="bar-active block h-full bg-chart-1 transition-[width] duration-300"
                style={{
                  width: `${Math.max(3, Math.round(data.progress * 100))}%`,
                }}
              />
            )}
          </span>
        </Tip>
      ) : null}
      <Handle type="source" position={Position.Right} isConnectable={false} className={HANDLE} />
    </div>
  );
}

/** A first input: something outside the board that a thinker reads. Drawn dashed, it is no thinker. */
function SourceCard({ data }: NodeProps<SourceNode>) {
  return (
    <div
      className={cn(
        "flex size-full items-center rounded-md border border-dashed border-border-strong bg-muted px-3.5 text-xs font-medium text-foreground transition-opacity",
        data.faded && FADED,
      )}
      title={`${data.name}: a first input. It lies outside the board, and the thinkers it points at read it and write the first notes from it.`}
    >
      <span className="truncate">{data.name}</span>
      <Handle type="source" position={Position.Right} isConnectable={false} className={HANDLE} />
    </div>
  );
}

function LevelLabel({ data }: NodeProps<LevelNode>) {
  return (
    <div className="flex size-full items-end pb-2 text-xs font-semibold whitespace-nowrap text-muted-foreground">
      {data.level < 0 ? data.name : `E${data.level}${data.name ? ` ${data.name}` : ""}`}
    </div>
  );
}

function PipeEdgePath({ data }: EdgeProps<PipeEdge>) {
  const prefix = useContext(MarkerPrefix);
  if (!data) return null;
  return (
    <g className={cn("transition-opacity duration-150", data.faded && "opacity-10")}>
      <path
        d={data.path}
        className={cn("fill-none [stroke-linecap:round]", EDGE_STROKE[data.tone], data.optional && "[stroke-dasharray:4_4]")}
        style={{ strokeWidth: data.tone === "same" ? 1 : 1.75 }}
        markerEnd={`url(#${markerId(prefix, data.tone)})`}
      >
        <title>{data.title}</title>
      </path>
      {/* an edge of the thinker in focus is live: light dashes travel along it, from the writer to the reader */}
      {data.tone === "same" ? null : <path d={data.path} className="pipe-flow fill-none stroke-card [stroke-linecap:round]" style={{ strokeWidth: 1.75 }} aria-hidden="true" />}
    </g>
  );
}

const NODE_TYPES: NodeTypes = {
  thinker: ThinkerCard,
  source: SourceCard,
  level: LevelLabel,
};
const EDGE_TYPES: EdgeTypes = { pipe: PipeEdgePath };
const FIT = { padding: 0.04, maxZoom: 1.1 };
const NO_KINDS: ReadonlySet<string> = new Set();

/**
 * The line of an edge between two placed cards. Forward: from the right side to the left side of the next
 * column. Inside one column: out of the right side and back in on the right side, through the gutter.
 * Backward: from the left side to the right side of an earlier column.
 */
function edgePath(from: Placed, to: Placed): string {
  const fromY = from.y + from.height / 2;
  const toY = to.y + to.height / 2;
  if (Math.abs(from.x - to.x) < 1) {
    const x = from.x + from.width;
    const bulge = 26 + Math.min(22, Math.abs(toY - fromY) / 14);
    return `M${x},${fromY} C${x + bulge},${fromY} ${x + bulge},${toY} ${x + 3},${toY}`;
  }
  const forward = to.x > from.x;
  const startX = forward ? from.x + from.width : from.x;
  const endX = forward ? to.x - 3 : to.x + to.width + 3;
  const reach = Math.max(28, Math.abs(endX - startX) / 2) * (forward ? 1 : -1);
  return `M${startX},${fromY} C${startX + reach},${fromY} ${endX - reach},${toY} ${endX},${toY}`;
}

interface PipelineCanvasProps {
  states: readonly ThinkerState[];
  sources: readonly PipelineSource[];
  levels: readonly { level: number; name: string }[];
  overlay: ReadonlyMap<string, DotStatus>;
  /** The first line of the error of each run of the round under way, by thinker and frame. */
  errors: ReadonlyMap<string, string>;
  /** The thinker that runs now, live or in a replay. It is in focus while nothing else is. */
  running: { thinker: string; progress: number | null; call?: (LiveCall & { count: number }) | null } | null;
  selected: string | null;
  onSelect: (thinker: string | null) => void;
}

function Canvas({ states, sources, levels, overlay, errors, running, selected, onSelect }: PipelineCanvasProps) {
  const [hovered, setHovered] = useState<string | null>(null);
  const thinkers = useMemo(() => states.map((state) => state.thinker), [states]);
  const problems = useMemo(() => new Map(states.map((state) => [state.thinker.id, problemOf(state, overlay, errors)])), [states, overlay, errors]);
  const troubledKey = [...problems]
    .filter(([, problem]) => problem !== null)
    .map(([id]) => id)
    .join(",");
  // the layout changes only when another set of cards has a problem, not with every event of a round
  const layout = useMemo(() => layoutPipeline(thinkers, sources, new Set(troubledKey ? troubledKey.split(",") : [])), [thinkers, sources, troubledKey]);
  const edgeList = useMemo(() => pipelineEdges(thinkers, sources), [thinkers, sources]);

  const focus = hovered ?? selected ?? running?.thinker ?? null;
  // The thinker that runs gets live edges, but the rest stays readable: in a round the state of every card
  // matters. Only a thinker the reader points at or picks fades the others.
  const picked = hovered ?? selected ?? null;
  const near = useMemo(() => {
    if (!picked) return null;
    const ids = new Set([picked]);
    for (const edge of edgeList) {
      if (edge.from === picked) ids.add(edge.to);
      if (edge.to === picked) ids.add(edge.from);
    }
    return ids;
  }, [picked, edgeList]);
  // per writer: the kinds the thinker in focus reads from it
  const marked = useMemo(() => {
    const kinds = new Map<string, Set<string>>();
    for (const edge of edgeList) if (edge.to === focus) kinds.set(edge.from, new Set(edge.kinds));
    return kinds;
  }, [focus, edgeList]);

  const nodes = useMemo<PipeNode[]>(() => {
    const out: PipeNode[] = [];
    const place = (id: string) => layout.nodes.get(id);
    const names = new Map(levels.map((level) => [level.level, level.name]));
    if (sources.length > 0)
      out.push({
        id: "level:inputs",
        type: "level",
        position: { x: 0, y: 0 },
        width: SOURCE_WIDTH,
        height: 36,
        data: { level: -1, name: "First inputs" },
        focusable: false,
        selectable: false,
        zIndex: 10,
      });
    for (const label of layout.labels) {
      out.push({
        id: `level:${label.level}`,
        type: "level",
        position: { x: label.x, y: 0 },
        width: label.width,
        height: 36,
        data: { level: label.level, name: names.get(label.level) ?? "" },
        focusable: false,
        selectable: false,
        zIndex: 10,
      });
    }
    for (const source of sources) {
      const at = place(sourceId(source.name));
      if (at)
        out.push({
          id: at.id,
          type: "source",
          position: { x: at.x, y: at.y },
          width: at.width,
          height: at.height,
          data: { name: source.name, faded: near !== null && !near.has(at.id) },
          focusable: false,
          zIndex: 10,
        });
    }
    for (const state of states) {
      const at = place(state.thinker.id);
      if (!at) continue;
      const isRunning = running?.thinker === state.thinker.id;
      out.push({
        id: at.id,
        type: "thinker",
        position: { x: at.x, y: at.y },
        width: at.width,
        height: at.height,
        className: "group/node cursor-pointer rounded-lg outline-none",
        ariaLabel: `${state.thinker.id}, ${state.thinker.type} thinker of level ${state.thinker.level}`,
        zIndex: 10,
        data: {
          state,
          overlay,
          progress: isRunning ? running.progress : null,
          call: isRunning ? (running.call ?? null) : null,
          running: isRunning,
          selected: selected === at.id,
          faded: near !== null && !near.has(at.id),
          marked: marked.get(at.id) ?? NO_KINDS,
          levelName: names.get(state.thinker.level) ?? "",
          problem: problems.get(state.thinker.id) ?? null,
        },
      });
    }
    return out;
  }, [layout, states, sources, levels, overlay, running, selected, near, marked, problems]);

  const edges = useMemo<PipeEdge[]>(() => {
    const out: PipeEdge[] = [];
    for (const edge of edgeList) {
      const from = layout.nodes.get(edge.from);
      const to = layout.nodes.get(edge.to);
      if (!from || !to) continue;
      const touches = focus !== null && (edge.from === focus || edge.to === focus);
      out.push({
        id: edge.id,
        type: "pipe",
        source: edge.from,
        target: edge.to,
        focusable: false,
        zIndex: touches ? 3 : 1,
        data: {
          path: edgePath(from, to),
          tone: touches ? "selected" : "same",
          optional: edge.optional,
          faded: picked !== null && !touches,
          title: edge.kinds.length > 0 ? `${edge.to} reads ${edge.kinds.join(", ")} from ${edge.from}${edge.optional ? " (optional)" : ""}` : `${edge.to} reads ${edge.from.replace("source:", "")}`,
        },
      });
    }
    return out;
  }, [edgeList, layout, focus, picked]);

  const thinkerId = (node: PipeNode): string | null => (node.type === "thinker" ? node.id : null);
  return (
    <div className="flex flex-col gap-3">
      <div
        className="relative max-h-[82vh] min-h-[420px] w-full"
        style={{
          aspectRatio: `${Math.round(layout.width + 60)} / ${Math.round(layout.height + 60)}`,
        }}
      >
        <FlowFrame<PipeNode, PipeEdge>
          nodes={nodes}
          edges={edges}
          nodeTypes={NODE_TYPES}
          edgeTypes={EDGE_TYPES}
          label="Pipeline of the thinkers, from the first inputs on the left to the briefings on the right"
          nodeHint="Press Enter to see the runs of this thinker."
          edgeHint="An edge leads from the thinker that writes a kind to a thinker that reads it."
          fit={FIT}
          onNodeClick={(_event, node) => {
            const id = thinkerId(node);
            if (id) onSelect(selected === id ? null : id);
          }}
          onNodeMouseEnter={(_event, node) => setHovered(thinkerId(node))}
          onNodeMouseLeave={() => setHovered(null)}
          onNodeFocus={(id) => setHovered(id && layout.nodes.has(id) && !id.startsWith("source:") ? id : null)}
          onActivate={(kind, id) => {
            if (kind === "node" && !id.startsWith("source:") && !id.startsWith("level:")) onSelect(selected === id ? null : id);
          }}
          onPaneClick={() => onSelect(null)}
          onEscape={() => onSelect(null)}
        />
      </div>
      <LegendRow label="Legend of the pipeline">
        {STATUS_LEGEND.map((status) => (
          <LegendItem key={status} mark={<StatusDot status={status} />}>
            {status === "waits" ? "waits" : status === "never" ? "never ran" : status}
          </LegendItem>
        ))}
        {(Object.keys(TYPE_MARK) as ThinkerType[]).map((type) => {
          const mark = TYPE_MARK[type];
          return (
            <LegendItem key={type} mark={<mark.icon className={cn("size-3.5", mark.text)} aria-hidden="true" />}>
              {mark.label}
            </LegendItem>
          );
        })}
        <LegendItem mark={<EdgeSwatch tone="same" width={1} />}>writes for</LegendItem>
        <LegendItem mark={<EdgeSwatch tone="selected" />}>of the thinker under the pointer, selected or running</LegendItem>
        <li className="text-faint">One dot per snapshot or step. A dashed edge is an optional input.</li>
      </LegendRow>
    </div>
  );
}

/** The thinkers by level with the first inputs on the left, drawn from the catalogue of the export. */
export function PipelineCanvas(props: PipelineCanvasProps) {
  return (
    <ReactFlowProvider>
      <Canvas {...props} />
    </ReactFlowProvider>
  );
}

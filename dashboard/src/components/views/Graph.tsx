import { KindChip } from "@/components/KindChip";
import { LevelChip } from "@/components/LevelChip";
import { ARROW_FILL, DOT_SURFACE, EDGE_STROKE, NODE_BASE } from "@/components/flow/marks";
import { NoteLink } from "@/components/NoteLink";
import { getRelations } from "@/lib/board";
import { LEVELS, RELATION_LABEL } from "@/lib/levels";
import type { Note, Relation, ThinkerType } from "@/lib/types";
import { cn } from "@/lib/utils";
import { runQuery, type ViewQuery } from "@/lib/viewQuery";

import { BlockCaption } from "./BlockCaption";
import { BlockEmpty, blockFrame } from "./blocks";

interface GraphProps {
  repo: string;
  query: ViewQuery;
  thinkerTypes?: Record<string, ThinkerType>;
}

const MAX_NODES = 48;

/**
 * Line style by relation type: the shape carries the meaning, colour only for a violation.
 * Colours and arrowheads are the ones of the canvases (flow/marks.ts), so every diagram reads alike.
 */
const EDGE: Partial<Record<string, string>> = {
  supersedes: "stroke-[2.25]",
  patches: "stroke-[1.75] [stroke-dasharray:6_4]",
  relates_to: "[stroke-dasharray:1.5_4] [stroke-linecap:round]",
  violates: cn(EDGE_STROKE.cycle, "stroke-2"),
};

/** The left edge of a node says who wrote the note, like the mark in a table row. */
const AUTHOR: Record<ThinkerType, string> = {
  deterministic: "border-l-det",
  llm: "border-l-llm-strong",
  decision_model: "border-dashed border-l-dm-border",
  feeder: "",
};
const COLUMNS = 4;
const NODE = { width: 204, height: 62 };
const GAP = { x: 26, y: 70 };
const PAD = { x: 8, y: 34 };

interface Placed {
  note: Note;
  row: number;
  column: number;
  x: number;
  y: number;
}

/**
 * Notes as nodes, the relations between them as edges. The layout is fixed: one band per level,
 * E4 on top, and the notes of a level in the order of the query.
 */
export async function Graph({ repo, query, thinkerTypes = {} }: GraphProps) {
  const [result, relations] = await Promise.all([runQuery(repo, query), getRelations(repo)]);
  const notes = result.notes.slice(0, MAX_NODES);
  const caption = <BlockCaption name="Graph" query={query} result={result} detail="notes and the relations between them" shown={notes.length} />;
  if (notes.length === 0) {
    return (
      <figure className={blockFrame}>
        {caption}
        <BlockEmpty>No note matches this query.</BlockEmpty>
      </figure>
    );
  }

  const placed = new Map<string, Placed>();
  let row = 0;
  for (const level of LEVELS) {
    const band = notes.filter((note) => note.level === level);
    band.forEach((note, index) => {
      const column = index % COLUMNS;
      const line = row + Math.floor(index / COLUMNS);
      placed.set(note.id, { note, row: line, column, x: PAD.x + column * (NODE.width + GAP.x), y: PAD.y + line * (NODE.height + GAP.y) });
    });
    row += Math.ceil(band.length / COLUMNS);
  }
  const width = PAD.x * 2 + COLUMNS * NODE.width + (COLUMNS - 1) * GAP.x;
  const height = PAD.y + row * NODE.height + (row - 1) * GAP.y + (row > 1 ? 44 : 16);

  const edges: Relation[] = [];
  const seen = new Set<string>();
  for (const note of notes) {
    for (const relation of relations.outgoing(note.id)) {
      if (!placed.has(relation.to) || relation.to === relation.from) continue;
      const key = `${relation.from}|${relation.to}|${relation.type}`;
      if (seen.has(key)) continue;
      seen.add(key);
      edges.push(relation);
    }
  }
  edges.sort((a, b) => a.from.localeCompare(b.from) || a.to.localeCompare(b.to) || a.type.localeCompare(b.type));

  // Several edges at the same side of a node are spread, so they do not hide each other.
  const slots = new Map<string, number>();
  const anchor = (node: Placed, side: "top" | "bottom") => {
    const key = `${node.note.id}:${side}`;
    const used = slots.get(key) ?? 0;
    slots.set(key, used + 1);
    const offset = (used % 2 === 0 ? 1 : -1) * Math.ceil(used / 2) * 16;
    return { x: node.x + NODE.width / 2 + offset, y: side === "top" ? node.y : node.y + NODE.height };
  };

  const lastRow = Math.max(0, row - 1);
  const drawn = edges.map((relation, position) => {
    const from = placed.get(relation.from) as Placed;
    const to = placed.get(relation.to) as Placed;
    let a;
    let b;
    let c1;
    let c2;
    let at = 0.5;
    if (from.row === to.row) {
      // An arc in the last row bends below it, away from the edges that come down from the rows above.
      const below = from.row === lastRow && lastRow > 0;
      a = anchor(from, below ? "bottom" : "top");
      b = anchor(to, below ? "bottom" : "top");
      const lift = (below ? -1 : 1) * Math.min(GAP.y - 22, 20 + Math.abs(from.column - to.column) * 9);
      c1 = { x: a.x, y: a.y - lift };
      c2 = { x: b.x, y: b.y - lift };
    } else {
      // Labels of neighbouring edges sit at different heights, so they do not cover each other.
      at = position % 2 === 0 ? 0.36 : 0.64;
      const down = from.row < to.row;
      a = anchor(from, down ? "bottom" : "top");
      b = anchor(to, down ? "top" : "bottom");
      const middle = (a.y + b.y) / 2;
      c1 = { x: a.x, y: middle };
      c2 = { x: b.x, y: middle };
    }
    const bezier = (p0: number, p1: number, p2: number, p3: number) =>
      (1 - at) ** 3 * p0 + 3 * (1 - at) ** 2 * at * p1 + 3 * (1 - at) * at ** 2 * p2 + at ** 3 * p3;
    const mid = { x: bezier(a.x, c1.x, c2.x, b.x), y: bezier(a.y, c1.y, c2.y, b.y) };
    const label = RELATION_LABEL[relation.type]?.out ?? relation.type;
    return {
      key: `${relation.from}|${relation.to}|${relation.type}`,
      type: relation.type,
      d: `M${a.x},${a.y} C${c1.x},${c1.y} ${c2.x},${c2.y} ${b.x},${b.y}`,
      mid,
      label,
      title: `${from.note.summary} ${label} ${to.note.summary}`,
    };
  });

  const marker = `arrow-${notes[0]?.id ?? "graph"}`;
  const violation = `${marker}-violates`;
  return (
    <figure className={blockFrame}>
      {caption}
      <div className={cn("overflow-x-auto rounded-lg bg-muted", DOT_SURFACE)}>
        <div className="relative" style={{ width, height }}>
          <svg className="absolute inset-0" width={width} height={height} viewBox={`0 0 ${width} ${height}`} aria-hidden="true">
            <defs>
              <marker id={marker} viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse" orient="auto-start-reverse">
                <path d="M1,1.2 L9,5 L1,8.8 z" className={ARROW_FILL.plain} />
              </marker>
              <marker id={violation} viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse" orient="auto-start-reverse">
                <path d="M1,1.2 L9,5 L1,8.8 z" className={ARROW_FILL.cycle} />
              </marker>
            </defs>
            {drawn.map((edge) => (
              <g key={edge.key}>
                <path className={cn("fill-none stroke-[1.25]", EDGE_STROKE.plain, EDGE[edge.type])} d={edge.d} markerEnd={`url(#${edge.type === "violates" ? violation : marker})`}>
                  <title>{edge.title}</title>
                </path>
                {/* The relation name as a small label, like the weights on the canvases. */}
                <rect className="fill-card stroke-border" x={edge.mid.x - edge.label.length * 3.1 - 6} y={edge.mid.y - 8.5} width={edge.label.length * 6.2 + 12} height={17} rx={5} />
                <text className={cn("font-mono text-[11px]", edge.type === "violates" ? "fill-destructive" : "fill-muted-foreground")} x={edge.mid.x} y={edge.mid.y + 3} textAnchor="middle">
                  {edge.label}
                </text>
              </g>
            ))}
          </svg>
          {[...placed.values()].map((node) => {
            const type = thinkerTypes[node.note.thinker];
            return (
              <div key={node.note.id} className={cn(NODE_BASE, "absolute flex flex-col gap-1.5 overflow-hidden border-l-[3px] px-2.5 py-2", type ? AUTHOR[type] : undefined)} style={{ left: node.x, top: node.y, width: NODE.width, height: NODE.height }}>
                <span className="flex min-w-0 gap-1">
                  <LevelChip level={node.note.level} />
                  <KindChip kind={node.note.kind} />
                </span>
                <NoteLink repo={repo} id={node.note.id} className="truncate text-[13px] leading-tight font-medium" title={node.note.summary}>
                  {node.note.summary || node.note.id}
                </NoteLink>
              </div>
            );
          })}
        </div>
      </div>
      {drawn.length === 0 ? <p className="text-xs text-muted-foreground">These notes have no relation to each other. Each note opens its own trace.</p> : null}
    </figure>
  );
}

"use client";

import { EdgeLabelRenderer, getBezierPath, type Edge, type EdgeProps } from "@xyflow/react";
import { createContext, useContext } from "react";

import { cn } from "@/lib/utils";

import { ARROW_FILL, EDGE_HALO, EDGE_LABEL, EDGE_STROKE, EDGE_TONES, FADED, type EdgeTone } from "./marks";

export type FlowEdgeData = {
  tone: EdgeTone;
  /** Stroke width in canvas pixels. */
  width: number;
  /** Faded while another part of the graph is in focus. */
  faded?: boolean;
  /** Small pill at the middle of the edge, for example its weight. */
  label?: string;
  /** Native tooltip on the edge. */
  title?: string;
  /** Vertical shift of the start and end along the side of the card, so edges of one side do not meet in a point. */
  sourceOffset?: number;
  targetOffset?: number;
  /** A red band under the edge: it is part of a cycle that appeared. */
  halo?: boolean;
};

export type FlowEdgeType = Edge<FlowEdgeData, "flow">;

/**
 * Marker ids must be unique in the document, and a page can hold more than one canvas
 * (a briefing with a map and an answer with a graph), so each canvas prefixes its own.
 */
export const MarkerPrefix = createContext("flow");

export function markerId(prefix: string, tone: EdgeTone): string {
  return `${prefix}-arrow-${tone}`;
}

/** One arrowhead per tone. Fixed size in canvas units, so a heavier edge does not get a giant head. */
export function FlowMarkers({ prefix }: { prefix: string }) {
  return (
    <svg className="pointer-events-none absolute size-0 overflow-hidden" aria-hidden="true" focusable="false">
      <defs>
        {EDGE_TONES.map((tone) => (
          <marker
            key={tone}
            id={markerId(prefix, tone)}
            viewBox="0 0 10 10"
            refX="8.5"
            refY="5"
            markerWidth="10"
            markerHeight="10"
            markerUnits="userSpaceOnUse"
            orient="auto-start-reverse"
          >
            <path d="M1,1.2 L9,5 L1,8.8 z" className={ARROW_FILL[tone]} />
          </marker>
        ))}
      </defs>
    </svg>
  );
}

/** Distance below the middle of the lower card at which a back edge runs; clears the tallest card. */
const LOOP_DROP = 40;
const LOOP_REACH = 28;

function loopPath(sx: number, sy: number, tx: number, ty: number): [string, number, number] {
  const below = Math.max(sy, ty) + LOOP_DROP;
  const path = [
    `M${sx},${sy}`,
    `C${sx + LOOP_REACH},${sy} ${sx + LOOP_REACH},${below} ${sx},${below}`,
    `L${tx},${below}`,
    `C${tx - LOOP_REACH},${below} ${tx - LOOP_REACH},${ty} ${tx},${ty}`,
  ].join(" ");
  return [path, (sx + tx) / 2, below];
}

/** A bezier edge from the right side of its source to the left side of its target, styled by tone. */
export function FlowEdge({ id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, data }: EdgeProps<FlowEdgeType>) {
  const prefix = useContext(MarkerPrefix);
  const tone = data?.tone ?? "plain";
  const ends = {
    sourceX,
    sourceY: sourceY + (data?.sourceOffset ?? 0),
    targetX,
    targetY: targetY + (data?.targetOffset ?? 0),
    sourcePosition,
    targetPosition,
  };
  // A back edge (its target left of its source, as in a cycle) drawn as a bezier would swing far out
  // of the picture or cut through both cards; it loops out of the source, runs below the two cards
  // and comes back into the target from the left.
  const [path, labelX, labelY] = targetX < sourceX ? loopPath(ends.sourceX, ends.sourceY, ends.targetX, ends.targetY) : getBezierPath({ ...ends, curvature: 0.3 });
  const faded = data?.faded === true;

  return (
    <>
      <g className={cn("transition-opacity duration-150", faded && FADED)}>
        {data?.halo ? <path d={path} className={cn("fill-none [stroke-linecap:round]", EDGE_HALO)} style={{ strokeWidth: (data.width ?? 1.25) + 6 }} /> : null}
        <path
          id={id}
          d={path}
          className={cn("react-flow__edge-path fill-none [stroke-linecap:round] transition-[stroke] duration-150", EDGE_STROKE[tone])}
          style={{ strokeWidth: data?.width ?? 1.25 }}
          markerEnd={`url(#${markerId(prefix, tone)})`}
        />
        {/* A wide invisible stroke, so a thin edge is still easy to point at and click. */}
        <path d={path} className="react-flow__edge-interaction fill-none stroke-transparent" strokeWidth={18}>
          {data?.title ? <title>{data.title}</title> : null}
        </path>
      </g>
      {data?.label && !faded ? (
        <EdgeLabelRenderer>
          <span
            className={cn(
              "nodrag nopan pointer-events-none absolute rounded-sm border border-border bg-card px-1.5 py-px font-mono text-[11px] leading-4 font-medium tabular-nums",
              EDGE_LABEL[tone],
            )}
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}
          >
            {data.label}
          </span>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}

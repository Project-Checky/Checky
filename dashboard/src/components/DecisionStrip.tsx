"use client";

import { MinusIcon, PlusIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";

import { surfaceInset } from "@/components/surface";
import { Button } from "@/components/ui/button";
import { DOT_RADIUS, MIN_SPAN, RANGE_EVENT, fullRange, layoutStrip, panRange, zoomRange, type StripLane, type StripRange } from "@/lib/decisionStrip";
import { cn } from "@/lib/utils";

export interface StripDecision {
  id: string;
  adrId: string;
  title: string;
  date: string;
  origin: "documented" | "derived" | "confirmed";
  lane: StripLane;
}

export interface StripLink {
  from: string;
  to: string;
  type: "supersedes" | "patches";
}

interface DecisionStripProps {
  decisions: readonly StripDecision[];
  /** Time windows in which the module structure changed most. */
  windows: ReadonlyArray<{ from: string; to: string }>;
  /** Relations that change a decision. They are drawn for the decision the reader points at. */
  links: readonly StripLink[];
}

const LANE_LABEL: Record<StripLane, string> = { reviewed: "Reviewed", reasoned: "Reason stated", guess: "Guesses" };

// A documented or confirmed decision is a solid blue mark. A draft is hollow, dashed and amber: Checky wrote it with a model.
const MARKER: Record<StripDecision["origin"], string> = {
  documented: "fill-chart-1 stroke-muted",
  confirmed: "fill-chart-1 stroke-muted",
  derived: "fill-llm-bg stroke-llm-strong [stroke-dasharray:3_2]",
};
const ARC: Record<StripLink["type"], string> = { supersedes: "stroke-[2]", patches: "[stroke-dasharray:3_3]" };
const LABEL_CHARS = 46;
/** How much one unit of wheel or pinch movement changes the span. */
const ZOOM_PER_STEP = 0.004;
/** The list waits this long after the last zoom or move before it follows. */
const LIST_FOLLOWS_AFTER_MS = 300;

/**
 * The decisions on a true time axis, in three lanes by how far each can be trusted. Decisions close in
 * time stack upwards. The strip is quiet until the reader points at a decision: then its title and the
 * relations that change it appear. A click goes to the decision below.
 */
export function DecisionStrip({ decisions, windows, links }: DecisionStripProps) {
  const [active, setActive] = useState<string | null>(null);
  // null: the whole span. The reader zooms with the buttons, with Ctrl and the wheel, and pans by dragging.
  const [range, setRange] = useState<StripRange | null>(null);
  const full = useMemo(() => fullRange(decisions), [decisions]);
  // The lanes keep the height they have with every decision shown. So a zoom moves the marks and nothing
  // else: the strip, the axis and the list below stay where they are.
  const heights = useMemo(() => {
    const whole = layoutStrip(decisions, windows, 1000);
    return Object.fromEntries(whole.lanes.map((lane) => [lane.lane, lane.bottom - lane.top]));
  }, [decisions, windows]);
  const layout = useMemo(() => layoutStrip(decisions, windows, 1000, range ?? undefined, heights), [decisions, windows, range, heights]);
  const svg = useRef<SVGSVGElement>(null);
  const drag = useRef<{ x: number; range: StripRange } | null>(null);
  // fingers on the strip, and the pinch two of them make
  const fingers = useRef(new Map<number, number>());
  const pinch = useRef<{ gap: number; range: StripRange; anchor: number } | null>(null);
  const zoomed = range !== null;

  const show = (next: StripRange) => setRange(next.from <= full.from && next.to >= full.to ? null : next);
  const zoom = (factor: number, anchor = 0.5) => show(zoomRange(range ?? full, full, factor, anchor));

  // The list below shows the decisions of the span the strip shows. It follows once the reader has
  // stopped zooming: a list that changes under every step of a pinch would make the page jump.
  useEffect(() => {
    const day = (at: number) => new Date(at).toISOString().slice(0, 10);
    const timer = window.setTimeout(() => {
      window.dispatchEvent(new CustomEvent(RANGE_EVENT, { detail: range ? { from: day(range.from), to: day(range.to) } : null }));
    }, LIST_FOLLOWS_AFTER_MS);
    return () => window.clearTimeout(timer);
  }, [range]);

  /** Where a point of the screen lies on the time axis, as a share of its width from 0 to 1. */
  const anchorAt = (clientX: number, element: Element) => {
    const box = element.getBoundingClientRect();
    const at = ((clientX - box.left) / box.width) * layout.width;
    return Math.min(1, Math.max(0, (at - layout.left) / (layout.right - layout.left)));
  };

  // A pinch on a trackpad reaches the page as a wheel event with the Ctrl key set, in Chrome, Edge and
  // Firefox. Ctrl or Cmd with a real wheel is the same event. Both zoom around the pointer, by as much as
  // the fingers or the wheel moved. Without the key the page scrolls as always.
  useEffect(() => {
    const element = svg.current;
    if (!element) return;
    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) {
        // A sideways swipe, or Shift with the wheel, moves a zoomed strip through time. Up and down is
        // left to the page.
        const sideways = event.shiftKey ? event.deltaY || event.deltaX : Math.abs(event.deltaX) > Math.abs(event.deltaY) ? event.deltaX : 0;
        if (!range || sideways === 0) return;
        event.preventDefault();
        const box = element.getBoundingClientRect();
        const plot = ((layout.right - layout.left) / layout.width) * box.width;
        show(panRange(range, full, (sideways / plot) * (range.to - range.from)));
        return;
      }
      event.preventDefault();
      // gentle on purpose: a pinch sends many small steps, a wheel notch one large one, and neither should
      // jump. One event changes the span by 15 % at most.
      const step = Math.max(-35, Math.min(35, event.deltaY));
      show(zoomRange(range ?? full, full, Math.exp(step * ZOOM_PER_STEP), anchorAt(event.clientX, element)));
    };
    // Safari on a Mac reports a trackpad pinch as a gesture with a scale, not as a wheel event.
    let before: StripRange | null = null;
    const onGestureStart = (event: Event) => {
      event.preventDefault();
      before = range ?? full;
    };
    const onGestureChange = (event: Event) => {
      event.preventDefault();
      const { scale, clientX } = event as Event & { scale: number; clientX: number };
      if (before && scale > 0) show(zoomRange(before, full, 1 / scale, anchorAt(clientX, element)));
    };
    element.addEventListener("wheel", onWheel, { passive: false });
    element.addEventListener("gesturestart", onGestureStart);
    element.addEventListener("gesturechange", onGestureChange);
    return () => {
      element.removeEventListener("wheel", onWheel);
      element.removeEventListener("gesturestart", onGestureStart);
      element.removeEventListener("gesturechange", onGestureChange);
    };
  });

  const onPointerDown = (event: ReactPointerEvent<SVGSVGElement>) => {
    if (event.pointerType === "touch") {
      fingers.current.set(event.pointerId, event.clientX);
      if (fingers.current.size === 2) {
        // two fingers: a pinch. It zooms around the point between them.
        const [a = 0, b = 0] = [...fingers.current.values()];
        pinch.current = { gap: Math.max(Math.abs(a - b), 1), range: range ?? full, anchor: anchorAt((a + b) / 2, event.currentTarget) };
        drag.current = null;
        return;
      }
    }
    if (!range || (event.target as Element).closest("a")) return;
    drag.current = { x: event.clientX, range };
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const onPointerMove = (event: ReactPointerEvent<SVGSVGElement>) => {
    if (fingers.current.has(event.pointerId)) fingers.current.set(event.pointerId, event.clientX);
    const two = pinch.current;
    if (two && fingers.current.size === 2) {
      const [a = 0, b = 0] = [...fingers.current.values()];
      show(zoomRange(two.range, full, two.gap / Math.max(Math.abs(a - b), 1), two.anchor));
      return;
    }
    const start = drag.current;
    if (!start) return;
    const box = event.currentTarget.getBoundingClientRect();
    const plot = ((layout.right - layout.left) / layout.width) * box.width;
    show(panRange(start.range, full, (-(event.clientX - start.x) / plot) * (start.range.to - start.range.from)));
  };
  const onPointerUp = (event: ReactPointerEvent<SVGSVGElement>) => {
    fingers.current.delete(event.pointerId);
    pinch.current = null;
    drag.current = null;
  };

  const info = new Map(decisions.map((decision) => [decision.id, decision]));
  const at = new Map(layout.dots.map((dot) => [dot.id, dot]));
  const shown = active ? links.filter((link) => (link.from === active || link.to === active) && at.has(link.from) && at.has(link.to)) : [];
  const lit = new Set(shown.flatMap((link) => [link.from, link.to]));
  const dot = active ? at.get(active) : undefined;
  const decision = active ? info.get(active) : undefined;

  let label = null;
  if (dot && decision) {
    const title = decision.title.length > LABEL_CHARS ? `${decision.title.slice(0, LABEL_CHARS - 1)}…` : decision.title;
    const sub = `${decision.date} · ${decision.adrId}`;
    const width = Math.max(title.length * 6.1, sub.length * 5.6) + 18;
    const height = 34;
    // The label must not hide what it explains: the first place beside, above or below the mark that
    // lies inside the strip and covers none of the decisions the arcs lead to.
    const beside = Math.max(2, Math.min(dot.y - height / 2, layout.axisY - height - 2));
    const centred = Math.max(layout.left, Math.min(dot.x - width / 2, layout.width - width - 4));
    const places = [
      { x: dot.x + 14, y: beside },
      { x: dot.x - 14 - width, y: beside },
      { x: centred, y: dot.y - 14 - height },
      { x: centred, y: dot.y + 14 },
    ];
    const others = [...lit].filter((id) => id !== active).map((id) => at.get(id)).filter((entry) => entry !== undefined);
    const inside = (place: { x: number; y: number }) => place.x >= 2 && place.x + width <= layout.width - 2 && place.y >= 2 && place.y + height <= layout.axisY;
    const covers = (place: { x: number; y: number }) =>
      others.some((entry) => entry.x > place.x - 8 && entry.x < place.x + width + 8 && entry.y > place.y - 8 && entry.y < place.y + height + 8);
    const { x, y } = places.find((place) => inside(place) && !covers(place)) ?? places.find(inside) ?? { x: dot.x + 14, y: beside };
    label = (
      <g pointerEvents="none">
        <rect className="fill-popover stroke-border" x={x} y={y} width={width} height={height} rx={5} />
        <text className="fill-foreground text-[11px] font-medium" x={x + 9} y={y + 14}>
          {title}
        </text>
        <text className="fill-muted-foreground font-mono text-[11px] tabular-nums" x={x + 9} y={y + 27}>
          {sub}
        </text>
      </g>
    );
  }

  return (
    <div className={cn("flex flex-col gap-1.5", surfaceInset)}>
      <div className="flex flex-wrap items-center justify-end gap-1.5 text-xs text-muted-foreground">
        {zoomed ? (
          <span className="mr-auto flex flex-wrap items-center gap-x-3">
            <span className="font-mono tabular-nums">
              {new Date(layout.start).toISOString().slice(0, 10)} to {new Date(layout.end).toISOString().slice(0, 10)}
            </span>
            <span>
              {layout.earlier} earlier, {layout.later} later
            </span>
          </span>
        ) : (
          <span className="mr-auto">Pinch to zoom into a busy period, or use the buttons. Swipe sideways or drag to move.</span>
        )}
        <Button type="button" size="icon-xs" variant="secondary" aria-label="Zoom out" disabled={!zoomed} onClick={() => zoom(2)}>
          <MinusIcon />
        </Button>
        <Button type="button" size="icon-xs" variant="secondary" aria-label="Zoom in" disabled={(range ?? full).to - (range ?? full).from <= MIN_SPAN} onClick={() => zoom(0.5)}>
          <PlusIcon />
        </Button>
        <Button type="button" size="xs" variant="secondary" disabled={!zoomed} onClick={() => setRange(null)}>
          Show all
        </Button>
      </div>
      <div className="overflow-x-auto">
        <svg
          ref={svg}
          className={cn("block w-full min-w-[640px] touch-pan-y select-none", zoomed && "cursor-grab active:cursor-grabbing")}
          viewBox={`0 0 ${layout.width} ${layout.height}`}
          role="group"
          aria-label="Decisions on a time axis, in lanes by how far each can be trusted"
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={onPointerUp}
        >
          <defs>
            <marker id="strip-arrow" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M1,1.5 L9,5 L1,8.5" className="fill-none stroke-muted-foreground stroke-[1.6]" />
            </marker>
          </defs>
          {layout.bands.map((band) => (
            <rect key={band.x} className="fill-foreground/[0.07]" x={band.x} y={layout.top} width={Math.max(band.width, 2)} height={layout.axisY - layout.top} />
          ))}
          {layout.lanes.map((lane, index) => (
            <g key={lane.lane}>
              {index > 0 ? <line className="stroke-border" x1={layout.left - 4} x2={layout.right} y1={lane.top} y2={lane.top} /> : null}
              <text className="fill-muted-foreground text-[11px]" x={4} y={lane.baseline + 4}>
                {LANE_LABEL[lane.lane]}
              </text>
              {lane.count === 0 ? (
                <text className="fill-faint text-[11px]" x={layout.left + 6} y={lane.baseline + 4}>
                  none yet
                </text>
              ) : null}
            </g>
          ))}
          <line className="stroke-border-strong stroke-[1.5]" x1={layout.left - 4} x2={layout.right} y1={layout.axisY} y2={layout.axisY} />
          {layout.ticks.map((tick) => (
            <g key={tick.label}>
              <line className="stroke-border-strong" x1={tick.x} x2={tick.x} y1={layout.axisY} y2={layout.axisY + 5} />
              <text className="fill-faint font-mono text-[11px] tabular-nums" x={tick.x} y={layout.axisY + 19} textAnchor="middle">
                {tick.label}
              </text>
            </g>
          ))}
          {shown.map((link) => {
            const from = at.get(link.from);
            const to = at.get(link.to);
            if (!from || !to) return null;
            // an arc over the dots between two columns, a bulge to the left inside one column
            const apart = Math.abs(from.x - to.x);
            const lift = Math.min(Math.min(from.y, to.y) - layout.top - 4, 22 + apart * 0.1);
            const control = apart < 24 ? `${Math.min(from.x, to.x) - 34},${(from.y + to.y) / 2}` : `${(from.x + to.x) / 2},${Math.min(from.y, to.y) - lift}`;
            return (
              <path
                key={`${link.from}|${link.to}|${link.type}`}
                className={cn("fill-none stroke-muted-foreground stroke-[1.5]", ARC[link.type])}
                d={`M${from.x},${from.y} Q${control} ${to.x},${to.y}`}
                markerEnd="url(#strip-arrow)"
                pointerEvents="none"
              />
            );
          })}
          {layout.more.map((entry) => (
            // more decisions than the column has rows: the count zooms into that time
            <g
              key={`${entry.lane}:${entry.x}`}
              role="button"
              tabIndex={0}
              aria-label={`${entry.count} more decisions here. Zoom in.`}
              className="cursor-zoom-in outline-none"
              onClick={() => zoom(0.4, (entry.x - layout.left) / (layout.right - layout.left))}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") zoom(0.4, (entry.x - layout.left) / (layout.right - layout.left));
              }}
            >
              <title>{`${entry.count} more decisions at this time. Click to zoom in.`}</title>
              <text className="fill-llm text-[11px] font-medium tabular-nums" x={entry.x} y={entry.y + 3.5} textAnchor="middle">
                +{entry.count}
              </text>
            </g>
          ))}
          {layout.dots.map((entry) => {
            const one = info.get(entry.id);
            if (!one) return null;
            const dimmed = active !== null && entry.id !== active && !lit.has(entry.id);
            return (
              <a
                key={entry.id}
                href={`#adr-${entry.id}`}
                aria-label={`${one.date}: ${one.title}`}
                className="outline-none"
                onMouseEnter={() => setActive(entry.id)}
                onMouseLeave={() => setActive((current) => (current === entry.id ? null : current))}
                onFocus={() => setActive(entry.id)}
                onBlur={() => setActive((current) => (current === entry.id ? null : current))}
              >
                {/* Sideways the mark follows the finger at once. Up and down it glides, so a mark that
                    changes its row while zooming does not hop. */}
                <g style={{ transform: `translateX(${entry.x}px)` }}>
                  <g style={{ transform: `translateY(${entry.y}px)`, transition: "transform 180ms ease-out" }}>
                    {/* a larger target than the mark, so a dense column is still easy to point at */}
                    <circle className="fill-transparent" r={DOT_RADIUS + 1.5} />
                    {entry.id === active ? <circle className="fill-none stroke-ring stroke-2" r={DOT_RADIUS + 3.5} /> : null}
                    <circle className={cn("stroke-[1.5] transition-opacity", MARKER[one.origin], dimmed && "opacity-35")} r={DOT_RADIUS} />
                  </g>
                </g>
              </a>
            );
          })}
          {label}
        </svg>
      </div>
      {/* Where the shown span lies in the whole history. Always there, so its row never appears or goes. */}
      <div className="relative h-1 rounded-full bg-border" aria-hidden="true">
        <i
          className="absolute inset-y-0 rounded-full bg-muted-foreground"
          style={{
            left: `${(((range ?? full).from - full.from) / (full.to - full.from)) * 100}%`,
            width: `${(((range ?? full).to - (range ?? full).from) / (full.to - full.from)) * 100}%`,
          }}
        />
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
          <i className="size-2.5 rounded-full bg-chart-1" />
          documented or confirmed
        </span>
        <span className="inline-flex items-center gap-1.5 whitespace-nowrap" title="Checky wrote this draft with a model, from the history. No human has confirmed it.">
          <i className="size-2.5 rounded-full border-[1.5px] border-dashed border-llm-strong bg-llm-bg" />
          draft by Checky
        </span>
        {layout.bands.length > 0 ? (
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
            <i className="h-3 w-3.5 bg-foreground/[0.12]" />
            the module structure changed most
          </span>
        ) : null}
        {links.length > 0 ? (
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
            <i className="h-0 w-6 border-t-[1.5px] border-dashed border-muted-foreground" />
            point at a decision to see what it changes
          </span>
        ) : null}
      </div>
    </div>
  );
}

"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";

import { AppLink } from "@/components/AppLink";
import { RING_PATH } from "@/components/Mark";
import { RankNumeral } from "@/components/ScoreBadge";
import { overlay } from "@/components/surface";
import { DEMO, currentPath } from "@/lib/demo";
import { cn } from "@/lib/utils";

import { RANGE_PARAM, rangeLabel, rangeParam, type ScoreRange } from "./bands";
import { useChart, type DotInfo } from "./ChartState";
import { Glyph } from "./Glyph";

/** The layout of one frame as the server computed it in dotLayout.ts. The island only maps it to pixels. */
export interface Geometry {
  width: number;
  height: number;
  base: number;
  inset: number;
  right: number;
  /** Hundredths per bin, and the width of a bin in viewBox units. */
  step: number;
  bin: number;
  end: number;
  radius: number;
  cell: number;
  ticks: readonly number[];
  /** Flat triples: cx, cy and the index of the finding in the shared info. */
  dots: readonly number[];
}

/** Pointer travel before a press on the plot becomes a range drag rather than a click or a scroll. */
const DRAG_START = 6;
/** A handle moved by keys applies once the keys have rested this long, so a held key navigates once. */
const KEY_SETTLE = 450;

const REASON: Record<DotInfo["status"], string> = {
  0: "",
  1: "Not in the current selection: outside the chosen scores.",
  2: "Not in the list: hidden by the filters.",
};

interface Drag {
  pointer: number;
  x: number;
  y: number;
  from: number;
  to: number;
  active: boolean;
}

interface DotPlotProps {
  geom: Geometry;
  /** The chosen band or free range in hundredths, null for all. */
  selection: ScoreRange | null;
  /** Text alternative of the chart. */
  label: string;
}

/** The dots of one layout, with the card, the range drag and the handles on top of real links. */
export function DotPlot({ geom, selection, label }: DotPlotProps) {
  const { info, currentPage, marked, dim, linkCard } = useChart();
  const router = useRouter();
  const wrap = useRef<HTMLDivElement>(null);
  const svg = useRef<SVGSVGElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const anchors = useRef(new Map<number, HTMLAnchorElement | SVGAElement>());
  const pointerType = useRef("mouse");
  const drag = useRef<Drag | null>(null);
  const settle = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [hover, setHover] = useState<number | null>(null);
  const [focus, setFocus] = useState<number | null>(null);
  const [pinned, setPinned] = useState<number | null>(null);
  const [draft, setDraft] = useState<ScoreRange | null>(null);
  const [cardAt, setCardAt] = useState<{ left: number; top: number } | null>(null);

  // A committed draft stays on screen until the page arrives with it as the selection, so the tint does not
  // jump back to the old range while the server renders.
  const selectionKey = selection ? `${selection.lo}..${selection.hi}` : "";
  const [seenKey, setSeenKey] = useState(selectionKey);
  if (seenKey !== selectionKey) {
    setSeenKey(selectionKey);
    setDraft(null);
  }

  const count = geom.dots.length / 3;
  const dot = useCallback((index: number) => ({ cx: geom.dots[index * 3]!, cy: geom.dots[index * 3 + 1]!, info: info[geom.dots[index * 3 + 2]!]! }), [geom.dots, info]);
  const bins = Math.floor(geom.end / geom.step) + 1;
  const top = Math.min(100, bins * geom.step - 1);
  const x = (at: number) => Math.min(geom.right, geom.inset + (at / geom.step) * geom.bin);

  // Faded dots first, so the dots of the list are drawn on top.
  const order = useMemo(() => Array.from({ length: count }, (_, index) => index).sort((a, b) => Number(dot(a).info.status === 0) - Number(dot(b).info.status === 0)), [count, dot]);
  const byId = useMemo(() => new Map(Array.from({ length: count }, (_, index) => [dot(index).info.id, index])), [count, dot]);

  // Columns along the axis, each bottom up, for the arrow keys.
  const grid = useMemo(() => {
    const columns = new Map<number, number[]>();
    for (let index = 0; index < count; index++) {
      const key = Math.round(dot(index).cx * 10);
      columns.set(key, [...(columns.get(key) ?? []), index]);
    }
    const keys = [...columns.keys()].sort((a, b) => a - b);
    const cols = keys.map((key) => columns.get(key)!.sort((a, b) => dot(b).cy - dot(a).cy));
    const where = new Map<number, { c: number; r: number }>();
    cols.forEach((col, c) => col.forEach((index, r) => where.set(index, { c, r })));
    return { cols, where };
  }, [count, dot]);

  const [tabStop, setTabStop] = useState(() => {
    let best = 0;
    for (let index = 0; index < count; index++) {
      const rank = dot(index).info.rank ?? Infinity;
      const current = dot(best).info.rank ?? Infinity;
      if (dot(index).info.status === 0 && (dot(best).info.status !== 0 || rank < current)) best = index;
    }
    return best;
  });

  const shown = pinned ?? hover ?? focus;
  const markedIndex = marked ? byId.get(marked) : undefined;

  useEffect(() => {
    linkCard(shown === null ? null : dot(shown).info.id);
  }, [shown, dot, linkCard]);
  useEffect(() => () => linkCard(null), [linkCard]);

  // Place the card next to its dot: above when there is room in the window, else below, never over the dot
  // and never past the sides of the chart.
  useLayoutEffect(() => {
    if (shown === null || !wrap.current || !card.current) {
      setCardAt(null);
      return;
    }
    const box = wrap.current.getBoundingClientRect();
    const scale = box.width / geom.width;
    const { cx, cy } = dot(shown);
    const px = cx * scale;
    const py = cy * scale;
    const gap = geom.radius * 2.2 * scale + 8;
    const { offsetWidth: width, offsetHeight: height } = card.current;
    const above = box.top + py - gap - height > 8;
    setCardAt({
      left: Math.max(0, Math.min(box.width - width, px - width / 2)),
      top: above ? py - gap - height : py + gap,
    });
    // pinned changes the card's height (the link appears) without changing the dot, so it re-measures too.
  }, [shown, pinned, dot, geom.width, geom.radius]);

  useEffect(() => {
    if (pinned === null) return;
    const close = (event: Event) => {
      const target = event.target as Element | null;
      if (target?.closest?.("[data-dot]") || card.current?.contains(target as Node)) return;
      setPinned(null);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [pinned]);

  const navigate = (params: URLSearchParams) => {
    const text = params.toString();
    router.push(`${currentPath()}${text ? `?${text}` : ""}`, { scroll: false });
  };

  /** Applies a range through the URL: it replaces a band, starts again at page 1 and keeps everything else. */
  const commit = (range: ScoreRange) => {
    if (selection && selection.lo === range.lo && selection.hi === range.hi) {
      setDraft(null);
      return;
    }
    setDraft(range);
    const params = new URLSearchParams(window.location.search);
    params.set(RANGE_PARAM, rangeParam(range));
    params.delete("band");
    params.delete("page");
    navigate(params);
  };

  const binAt = (clientX: number) => {
    const box = svg.current!.getBoundingClientRect();
    const at = ((clientX - box.left) / box.width) * geom.width;
    return Math.max(0, Math.min(bins - 1, Math.floor((at - geom.inset) / geom.bin)));
  };
  const edgeAt = (clientX: number) => {
    const box = svg.current!.getBoundingClientRect();
    const at = ((clientX - box.left) / box.width) * geom.width;
    return Math.max(0, Math.min(bins, Math.round((at - geom.inset) / geom.bin)));
  };
  const fromBins = (a: number, b: number): ScoreRange => ({ lo: Math.min(a, b) * geom.step, hi: Math.min(top, Math.max(a, b) * geom.step + geom.step - 1) });

  const onPointerDown = (event: PointerEvent<SVGSVGElement>) => {
    pointerType.current = event.pointerType;
    // The demo has a page for every band, but not for every range.
    if (DEMO || event.button !== 0 || (event.target as Element).closest("[data-dot]")) return;
    const bin = binAt(event.clientX);
    drag.current = { pointer: event.pointerId, x: event.clientX, y: event.clientY, from: bin, to: bin, active: false };
  };
  const onPointerMove = (event: PointerEvent<SVGSVGElement>) => {
    const state = drag.current;
    if (!state || state.pointer !== event.pointerId) return;
    if (!state.active) {
      const dx = Math.abs(event.clientX - state.x);
      const dy = Math.abs(event.clientY - state.y);
      // A vertical swipe is the page scrolling. touch-action leaves it to the browser.
      if (dy > DRAG_START && dy >= dx) {
        drag.current = null;
        return;
      }
      if (dx <= DRAG_START) return;
      state.active = true;
      svg.current?.setPointerCapture(event.pointerId);
      setPinned(null);
      setHover(null);
    }
    state.to = binAt(event.clientX);
    setDraft(fromBins(state.from, state.to));
  };
  const onPointerUp = (event: PointerEvent<SVGSVGElement>) => {
    const state = drag.current;
    drag.current = null;
    if (!state || state.pointer !== event.pointerId || !state.active) return;
    // The last move decides, so the list gets exactly the range the live label showed.
    commit(fromBins(state.from, state.to));
  };
  const onPointerCancel = () => {
    drag.current = null;
    setDraft(null);
  };

  const open = (index: number) => router.push(dot(index).info.href);
  const onDotClick = (event: MouseEvent<Element>, index: number) => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
    event.preventDefault();
    // No hover on touch: the first tap shows the card, the second one opens the finding.
    if (pointerType.current === "touch" && event.detail > 0 && pinned !== index) {
      setPinned(index);
      return;
    }
    open(index);
  };

  const moveFocus = (index: number) => {
    setTabStop(index);
    anchors.current.get(index)?.focus();
  };
  const onDotKey = (event: KeyboardEvent<Element>, index: number) => {
    const at = grid.where.get(index);
    if (!at) return;
    const column = (c: number) => grid.cols[Math.max(0, Math.min(grid.cols.length - 1, c))]!;
    let next: number | undefined;
    if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
      const col = column(at.c + (event.key === "ArrowLeft" ? -1 : 1));
      next = col[Math.min(at.r, col.length - 1)];
    } else if (event.key === "ArrowUp") next = grid.cols[at.c]![at.r + 1];
    else if (event.key === "ArrowDown") next = grid.cols[at.c]![at.r - 1];
    else if (event.key === "Home") next = grid.cols[0]![0];
    else if (event.key === "End") next = grid.cols.at(-1)![0];
    else if (event.key === "Enter") {
      event.preventDefault();
      open(index);
      return;
    } else if (event.key === "Escape") {
      setPinned(null);
      setFocus(null);
      wrap.current?.focus();
      return;
    } else return;
    event.preventDefault();
    if (next !== undefined) moveFocus(next);
  };

  // The handles are two sliders on the edges of the selection. Keys move them a bin at a time and the list
  // follows once the keys rest. A pointer drag applies on release.
  const range = draft ?? selection;
  const handleKey = (event: KeyboardEvent<HTMLDivElement>, end: "lo" | "hi") => {
    const base = draft ?? selection;
    if (!base) return;
    const dir = event.key === "ArrowLeft" || event.key === "ArrowDown" ? -1 : event.key === "ArrowRight" || event.key === "ArrowUp" ? 1 : 0;
    if (dir === 0) return;
    event.preventDefault();
    if (settle.current) clearTimeout(settle.current);
    const step = geom.step;
    let next: ScoreRange;
    if (end === "lo") {
      const lo = dir < 0 ? (Math.ceil(base.lo / step) - 1) * step : (Math.floor(base.lo / step) + 1) * step;
      next = { lo: Math.max(0, Math.min(base.hi, lo)), hi: base.hi };
    } else {
      const edge = base.hi + 1;
      const moved = dir < 0 ? (Math.ceil(edge / step) - 1) * step : (Math.floor(edge / step) + 1) * step;
      next = { lo: base.lo, hi: Math.min(top, Math.max(base.lo, moved - 1)) };
    }
    setDraft(next);
  };
  const handleKeyUp = () => {
    if (!draft) return;
    if (settle.current) clearTimeout(settle.current);
    const pending = draft;
    settle.current = setTimeout(() => commit(pending), KEY_SETTLE);
  };
  useEffect(() => () => {
    if (settle.current) clearTimeout(settle.current);
  }, []);
  const handlePointer = (end: "lo" | "hi") => ({
    onPointerDown: (event: PointerEvent<HTMLElement>) => {
      event.preventDefault();
      event.currentTarget.setPointerCapture(event.pointerId);
    },
    onPointerMove: (event: PointerEvent<HTMLElement>) => {
      if (!event.currentTarget.hasPointerCapture(event.pointerId) || !selection) return;
      const base = draft ?? selection;
      const edge = edgeAt(event.clientX) * geom.step;
      setDraft(end === "lo" ? { lo: Math.min(edge, base.hi), hi: base.hi } : { lo: base.lo, hi: Math.min(top, Math.max(base.lo, edge - 1)) });
    },
    onPointerUp: (event: PointerEvent<HTMLElement>) => {
      if (!event.currentTarget.hasPointerCapture(event.pointerId)) return;
      event.currentTarget.releasePointerCapture(event.pointerId);
      if (draft) commit(draft);
    },
  });

  const percent = (value: number) => `${((value / geom.width) * 100).toFixed(3)}%`;
  const inDraft = draft ? info.filter((entry) => entry.h >= draft.lo && entry.h <= draft.hi).length : 0;
  const draftLeft = draft ? x(draft.lo) : 0;
  const draftRight = draft ? x(draft.hi + 1) : 0;
  const highlighted = [shown, markedIndex].filter((index): index is number => index !== null && index !== undefined);
  // The finding the list opens with: the highest score that is in the selection.
  const first = order.filter((index) => dot(index).info.status === 0).sort((a, b) => (dot(a).info.rank ?? Infinity) - (dot(b).info.rank ?? Infinity))[0];
  const current = shown === null ? null : dot(shown).info;

  return (
    <div ref={wrap} tabIndex={-1} className="relative outline-none">
      <svg
        ref={svg}
        role="group"
        aria-label={label}
        viewBox={`0 0 ${geom.width} ${geom.height}`}
        className={cn("block h-auto w-full touch-pan-y overflow-visible select-none", draft ? "cursor-ew-resize" : !DEMO && "cursor-crosshair")}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerCancel}
      >
        {range ? <rect className="fill-secondary" x={x(range.lo)} y={0} width={Math.max(0, x(range.hi + 1) - x(range.lo))} height={geom.base} /> : null}
        {order.map((index) => {
          const { cx, cy, info: entry } = dot(index);
          const on = highlighted.includes(index);
          const faded = entry.status !== 0;
          const name = `Rank ${entry.rank ?? "n/a"}: ${entry.title}, score ${entry.score} ${entry.band.toLowerCase()}${faded ? ", not in the current selection" : ""}${entry.dismissed !== null ? ", dismissed" : ""}`;
          return (
            <a
              key={entry.id}
              ref={(element) => {
                if (element) anchors.current.set(index, element);
                else anchors.current.delete(index);
              }}
              href={entry.href}
              data-dot=""
              tabIndex={index === tabStop ? 0 : -1}
              aria-label={name}
              className="cursor-pointer outline-none"
              onClick={(event) => onDotClick(event, index)}
              onKeyDown={(event) => onDotKey(event, index)}
              onPointerDown={(event) => {
                pointerType.current = event.pointerType;
              }}
              onPointerEnter={(event) => {
                if (event.pointerType !== "touch" && !drag.current?.active) setHover(index);
              }}
              onPointerLeave={() => setHover((value) => (value === index ? null : value))}
              onFocus={() => {
                setTabStop(index);
                setFocus(index);
              }}
              onBlur={() => setFocus((value) => (value === index ? null : value))}
            >
              {/* The cell of the dot: the dots tile the plot, so each hit area is as large as it can be without overlap. */}
              <rect className="fill-transparent" x={cx - geom.cell / 2} y={cy - geom.cell / 2} width={geom.cell} height={geom.cell} />
              <g
                className={cn(
                  "origin-center transition-[scale,opacity] duration-150 [transform-box:fill-box]",
                  faded && "opacity-25",
                  // A legend hover shows where its whole category sits, inside the selection or not.
                  dim !== null && (entry.glyph === dim ? "opacity-100" : "opacity-10"),
                  on && "scale-150 opacity-100",
                )}
              >
                <Glyph glyph={entry.glyph} cx={cx} cy={cy} r={geom.radius} />
              </g>
            </a>
          );
        })}
        {/* Checky's pen: the first finding of the list, or the one under the pointer. */}
        {(highlighted.length > 0 ? highlighted : first === undefined ? [] : [first]).map((index) => {
          const { cx, cy } = dot(index);
          const size = Math.max(geom.radius * 5, 20);
          return (
            // The box of the ring is 100 x 100; the scale brings it to the size of the dot.
            <g key={`ring-${index}`} className="pointer-events-none" transform={`translate(${cx - size / 2} ${cy - size / 2}) scale(${size / 100})`}>
              <path className={cn("fill-none stroke-marker", highlighted.length === 0 && "mark-ring")} pathLength={100} vectorEffect="non-scaling-stroke" strokeWidth={3} d={RING_PATH} />
            </g>
          );
        })}
        <line className="stroke-border-strong" x1={geom.inset} x2={geom.right} y1={geom.base + 0.5} y2={geom.base + 0.5} />
        {geom.ticks.map((tick) => (
          <line key={tick} className="stroke-border-strong" x1={tick} x2={tick} y1={geom.base} y2={geom.base + 5} />
        ))}
      </svg>

      {range && !DEMO ? (
        <>
          {(["lo", "hi"] as const).map((end) => {
            const at = end === "lo" ? x(range.lo) : x(range.hi + 1);
            const value = end === "lo" ? range.lo : range.hi;
            return (
              <div
                key={end}
                role="slider"
                tabIndex={0}
                aria-label={end === "lo" ? "Lowest score of the selection" : "Highest score of the selection"}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={value}
                aria-valuetext={String(value)}
                // Only the grip takes the pointer: the line would sit on top of the dots at the edge of the range.
                className="group/handle pointer-events-none absolute top-0 flex w-6 -translate-x-1/2 justify-center outline-none"
                style={{ left: percent(at), height: `${((geom.base / geom.height) * 100).toFixed(3)}%` }}
                onKeyDown={(event) => handleKey(event, end)}
                onKeyUp={handleKeyUp}
              >
                <span aria-hidden="true" className="h-full w-0.5 bg-secondary-foreground/60" />
                <span aria-hidden="true" className="pointer-events-auto absolute top-1/2 flex h-10 w-6 -translate-y-1/2 cursor-ew-resize touch-none items-center justify-center" {...handlePointer(end)}>
                  <span className="h-6 w-2.5 rounded-full border-2 border-secondary-foreground bg-card transition-colors group-hover/handle:bg-secondary group-focus-visible/handle:ring-3 group-focus-visible/handle:ring-ring/40" />
                </span>
              </div>
            );
          })}
        </>
      ) : null}

      {draft ? (
        <span
          aria-live="polite"
          className="pointer-events-none absolute top-1 rounded-sm bg-secondary-foreground px-2.5 py-0.5 text-xs font-semibold whitespace-nowrap text-secondary tabular-nums"
          style={draftLeft / geom.width > 0.55 ? { right: `calc(100% - ${percent(draftRight)})` } : { left: percent(draftLeft) }}
        >
          {rangeLabel(draft)}, {inDraft} {inDraft === 1 ? "finding" : "findings"}
        </span>
      ) : null}

      {current ? (
        <div
          ref={card}
          aria-hidden={pinned === null ? "true" : undefined}
          className={cn(
            overlay,
            "absolute z-20 w-72 max-w-full p-3",
            pinned === null && "pointer-events-none",
            cardAt ? "visible" : "invisible",
          )}
          style={cardAt ? { left: cardAt.left, top: cardAt.top } : { left: 0, top: 0 }}
        >
          <div className="flex items-start gap-3">
            {current.rank !== null ? <RankNumeral rank={current.rank} size="sm" /> : <span className="w-7 text-right font-mono text-xs text-faint">n/a</span>}
            <div className="flex min-w-0 flex-col gap-0.5">
              <p className="line-clamp-2 text-sm leading-snug font-semibold text-foreground [overflow-wrap:anywhere]">{current.title}</p>
              {current.kind || current.where ? (
                <p className="truncate text-xs text-muted-foreground">
                  {current.kind}
                  {current.where ? `${current.kind ? " in " : "In "}${current.where}` : ""}
                </p>
              ) : null}
            </div>
          </div>
          <div className="mt-2 flex flex-wrap items-baseline gap-x-1.5 pl-10 text-xs">
            <span className="text-muted-foreground">Score</span>
            <span className="text-base leading-none text-foreground tabular-nums">{current.score}</span>
            <span className="font-semibold text-foreground">{current.band}</span>
          </div>
          {current.dismissed !== null ? (
            <p className="mt-1.5 pl-10 text-xs text-muted-foreground">Dismissed{current.dismissed ? `: ${current.dismissed}` : "."}</p>
          ) : null}
          {current.status !== 0 ? (
            <p className="mt-1.5 pl-10 text-xs text-muted-foreground">{REASON[current.status]}</p>
          ) : current.page !== null && current.page !== currentPage ? (
            <p className="mt-1.5 pl-10 text-xs text-muted-foreground">On page {current.page} of the list.</p>
          ) : null}
          {pinned !== null ? (
            <AppLink href={current.href} className="mt-2 ml-10 inline-flex text-sm link-line">
              Open finding
            </AppLink>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

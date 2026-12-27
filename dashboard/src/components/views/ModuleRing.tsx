"use client";

import { memo, useCallback, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

import { overlay } from "@/components/surface";
import { cn } from "@/lib/utils";

import type { MapData } from "./mapTypes";

// The picture of the module map: the modules of one part on a circle, every reference a chord.
// It needs no layout run, so the same graph gives the same picture at once and at every size.

/** One ring: the modules of a group, or all modules when the groups share edges. */
export interface RingPart {
  /** Name of the group, or "" for the whole graph. */
  title: string;
  /** Indexes into data.nodes, in the order they stand on the ring. */
  members: number[];
  /** Indexes into data.edges. Both ends are members. */
  edges: number[];
}

export interface ModuleRingProps {
  data: MapData;
  part: RingPart;
  /** The names on the ring and the room they need, from ringLabels. Rings next to each other get the same room, so they are the same size. */
  labels: RingLabels;
  reach: number;
  /** The heaviest edge and the largest module of the whole graph, so two rings share one scale. */
  maxWeight: number;
  maxLoc: number;
  /** The graph has cycles, so a dot says whether its module is in one. Without any cycle every dot is filled. */
  cycles: boolean;
  /** The module under the pointer, in focus or selected. */
  active: string | null;
  /** The module that stays selected. While there is one, only its chords take the pointer. */
  pinned: string | null;
  /** Something is in focus: everything outside `keep` and `near` fades. */
  dimming: boolean;
  keep: ReadonlySet<string>;
  /** Indexes of the edges of the active module. */
  near: ReadonlySet<number>;
  marked: ReadonlySet<string>;
  /** Index of the selected edge, or -1. */
  selectedEdge: number;
  /** Index of an edge pointed at outside the ring (a row of the panel), or -1. */
  hotEdge: number;
  onHover: (id: string | null) => void;
  onFocus: (id: string | null) => void;
  onSelect: (id: string) => void;
  onPickEdge: (index: number) => void;
  onClear: () => void;
  /** A measure colours the dots: per node of data.nodes, 0..1 from its lowest to its highest value, null without a value (hollow). */
  shade?: readonly (number | null)[];
  /** The value of each node as words, for its label. */
  shadeText?: readonly string[];
  /** The chords are pairs that change together, not uses: no direction, and a pair without a dependency is drawn in the second series colour. */
  pairs?: RingPairs;
}

export interface RingPairs {
  /** Per edge of data.edges: neither module uses the other. */
  loose: readonly boolean[];
  /** Per edge: its counts, for the tip. */
  detail: readonly string[];
}

/** The fill of a dot on the single-hue scale, from nearly the card (low) to the full blue (high). Works in both themes. */
const shadeFill = (level: number) => `color-mix(in oklab, var(--chart-1) ${Math.round(14 + 86 * level)}%, var(--card))`;

const INT = new Intl.NumberFormat("en-US");
const references = (weight: number) => `${INT.format(weight)} ${weight === 1 ? "reference" : "references"}`;

/** Geist Mono at 12px is about 7.25px per character. */
const CHAR = 7.25;
const MAX_NAME = 26;
const MIN_NAME = 12;
/** From the ring to the start of a name. */
const LABEL_GAP = 18;
const MIN_RADIUS = 110;
/** Width assumed until the ring has measured its place. */
const FALLBACK_WIDTH = 560;
const SEPARATORS = ["-", ".", "_", "/"];

/** Node and the browser differ in the last digits of a sine, so every coordinate is rounded before it is drawn. */
const round = (value: number) => Math.round(value * 100) / 100;

/** A few pairs hold most of the references, so strength follows the logarithm of the weight. */
const share = (weight: number, maxWeight: number) => Math.min(1, Math.log(1 + weight) / Math.log(1 + Math.max(1, maxWeight)));

export interface RingLabels {
  /** The first word that was left out of the names, or "". */
  prefix: string;
  /** Index of the module to its name on the ring. */
  names: Map<number, string>;
  /** Room from the ring to the end of the longest name, in pixels. */
  reach: number;
}

/**
 * The names as they stand on the ring. A first word that nearly every name shares ("client-", "hadoop-")
 * is left out: it does not tell the modules of one ring apart, and its length is taken from the radius.
 * Names far longer than the rest are cut for the same reason. The full name is in the panel.
 */
export function ringLabels(data: MapData, members: readonly number[]): RingLabels {
  const full = members.map((index) => data.nodes[index]?.id ?? "");
  const firstWord = (name: string) => {
    const cut = Math.min(...SEPARATORS.map((mark) => name.indexOf(mark)).filter((at) => at > 0));
    return Number.isFinite(cut) ? name.slice(0, cut + 1) : "";
  };
  const counts = new Map<string, number>();
  for (const name of full) {
    const word = firstWord(name);
    if (word !== "") counts.set(word, (counts.get(word) ?? 0) + 1);
  }
  let prefix = [...counts].sort((a, b) => b[1] - a[1])[0]?.[0] ?? "";
  if (full.length < 5 || (counts.get(prefix) ?? 0) < full.length * 0.8) prefix = "";
  const strip = (name: string) => (prefix !== "" && name.startsWith(prefix) && name.length > prefix.length ? name.slice(prefix.length) : name);
  // Without the first word two names may be the same. Then it stays.
  if (new Set(full.map(strip)).size !== full.length) prefix = "";
  const lengths = full.map((name) => strip(name).length).sort((a, b) => a - b);
  const usual = lengths[Math.floor((lengths.length - 1) * 0.9)] ?? 0;
  const cut = (cap: number) => full.map((name) => strip(name)).map((name) => (name.length > cap ? `${name.slice(0, cap - 1)}…` : name));
  let drawn = cut(Math.min(MAX_NAME, Math.max(MIN_NAME, usual + 2)));
  // Two cut names may be the same too. Then the longer limit applies.
  if (new Set(drawn).size !== drawn.length) drawn = cut(MAX_NAME);
  const names = new Map(members.map((index, at) => [index, drawn[at] ?? ""]));
  const longest = Math.max(0, ...[...names.values()].map((name) => name.length));
  return { prefix, names, reach: Math.ceil(LABEL_GAP + longest * CHAR + 6) };
}

interface Place {
  x: number;
  y: number;
  angle: number;
}

interface Shape {
  /** The chord as a filled needle: wide at the module that uses, a point at the module that is used. */
  needle: string;
  /** Its centre line, for the pointer. */
  line: string;
  strength: number;
}

function chordShape(a: Place, b: Place, weight: number, maxWeight: number): Shape {
  let apart = Math.abs(a.angle - b.angle);
  if (apart > Math.PI) apart = 2 * Math.PI - apart;
  // The control points lie on the radii of the two ends, so a chord leaves the ring at a right angle.
  // Neighbours get a shallow arc, opposite modules a curve through the middle.
  // The two directions between a pair bend a little differently, so "a uses b" and "b uses a" are two
  // lines that can be told apart and picked, and a pair that uses each other reads as a double line.
  const pull = 0.82 - 0.62 * (apart / Math.PI) + (a.angle < b.angle ? 0.035 : -0.035);
  const strength = share(weight, maxWeight);
  const halfWidth = (1 + 3.4 * strength) / 2;
  const tx = -Math.sin(a.angle) * halfWidth;
  const ty = Math.cos(a.angle) * halfWidth;
  const c1x = a.x * pull;
  const c1y = a.y * pull;
  const c2 = `${round(b.x * pull)} ${round(b.y * pull)}`;
  const end = `${b.x} ${b.y}`;
  return {
    needle:
      `M${round(a.x + tx)} ${round(a.y + ty)}C${round(c1x + tx)} ${round(c1y + ty)} ${c2} ${end}` +
      `C${c2} ${round(c1x - tx)} ${round(c1y - ty)} ${round(a.x - tx)} ${round(a.y - ty)}Z`,
    line: `M${a.x} ${a.y}C${round(c1x)} ${round(c1y)} ${c2} ${end}`,
    strength,
  };
}

interface ChordsProps {
  data: MapData;
  edges: readonly number[];
  shapes: ReadonlyMap<number, Shape>;
  activeIndex: number;
  near: ReadonlySet<number>;
  selectedEdge: number;
  /** The chord under the pointer or named by the panel, or -1. */
  hot: number;
  dimming: boolean;
  /** A module is selected: only its chords take the pointer, so one of them can be picked. */
  precise: boolean;
  onEnter: (index: number, event: PointerEvent) => void;
  onMove: (event: PointerEvent) => void;
  onLeave: () => void;
  onPick: (index: number) => void;
  pairs?: RingPairs;
}

const CHORD = "transition-[fill-opacity,stroke-opacity] duration-200 motion-reduce:transition-none";
const TONE_USES = "fill-chart-1 stroke-chart-1";
const TONE_USED_BY = "fill-muted-foreground stroke-muted-foreground";
const TONE_SELECTED = "fill-primary stroke-primary";
const TONE_PAIR = "stroke-chart-1";
const TONE_LOOSE = "stroke-chart-2";

/** All chords of one ring. Memoised: the pointer moving over the ring redraws them only when the focus changes. */
const Chords = memo(function Chords({ data, edges, shapes, activeIndex, near, selectedEdge, hot, dimming, precise, onEnter, onMove, onLeave, onPick, pairs }: ChordsProps) {
  // Drawn in this order, so the chords in focus lie above the rest and the selected one on top.
  const rank = (index: number) => (index === selectedEdge ? 3 : index === hot ? 2 : near.has(index) ? 1 : 0);
  const ordered = [...edges].sort((a, b) => rank(a) - rank(b));
  const hotInFocus = hot !== -1 && near.has(hot);

  return (
    <g strokeLinejoin="round">
      {ordered.map((index) => {
        const shape = shapes.get(index);
        if (!shape) return null;
        const dst = data.edges[index]![1];
        const isSelected = index === selectedEdge;
        const isHot = index === hot;
        const isNear = near.has(index);
        const lit = isSelected || isHot || isNear;
        const opacity = isSelected || isHot ? 1 : isNear ? (hotInFocus ? 0.3 : 0.9) : dimming ? 0.035 : round(0.09 + 0.46 * shape.strength * shape.strength);
        const taken = !precise || lit;
        const handlers = taken
          ? { onPointerEnter: (event: PointerEvent) => onEnter(index, event), onPointerMove: onMove, onPointerLeave: onLeave, onClick: () => onPick(index) }
          : {};
        return (
          <g key={index} className={taken ? "cursor-pointer" : "pointer-events-none"} {...handlers}>
            {pairs ? (
              // A pair has no direction: a band as wide as its shared changes.
              <path
                d={shape.line}
                fill="none"
                strokeLinecap="round"
                className={cn(CHORD, pairs.loose[index] ? TONE_LOOSE : TONE_PAIR)}
                strokeOpacity={opacity}
                strokeWidth={round(1 + 4.5 * shape.strength + (isHot ? 1 : 0))}
              />
            ) : (
              <path
                d={shape.needle}
                className={cn(CHORD, isSelected ? TONE_SELECTED : isNear && dst === activeIndex ? TONE_USED_BY : TONE_USES)}
                fillOpacity={opacity}
                strokeOpacity={opacity}
                strokeWidth={isSelected || isHot ? 1.6 : 0.6}
              />
            )}
            {/* A chord in focus is a few pixels wide at most. This band makes it easy to hit. */}
            {lit ? <path d={shape.line} fill="none" stroke="transparent" strokeWidth={12} /> : null}
          </g>
        );
      })}
    </g>
  );
});

function activate(event: KeyboardEvent, run: () => void) {
  if (event.key !== "Enter" && event.key !== " ") return;
  event.preventDefault();
  run();
}

/** The modules on a circle, most used at the top and then clockwise, every reference a chord. */
export function ModuleRing({ data, part, labels, reach, maxWeight, maxLoc, cycles, active, pinned, dimming, keep, near, marked, selectedEdge, hotEdge, onHover, onFocus, onSelect, onPickEdge, onClear, shade, shadeText, pairs }: ModuleRingProps) {
  const frame = useRef<HTMLDivElement>(null);
  const tip = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState<number | null>(null);
  const [chord, setChord] = useState(-1);

  // The ring takes the width it gets, so a name is drawn at its real size instead of being scaled with the picture.
  useLayoutEffect(() => {
    const element = frame.current;
    if (!element) return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setWidth(Math.round(entry.contentRect.width));
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const count = part.members.length;
  const { prefix, names } = labels;
  // Large enough that neighbours do not touch, small enough that one ring fits a screen.
  const widest = Math.min(250, Math.max(170, count * 9));
  const radius = Math.round(Math.min(widest, Math.max(MIN_RADIUS, (width ?? FALLBACK_WIDTH) / 2 - reach)));
  const half = radius + reach;

  const place = useMemo(() => {
    const out = new Map<number, Place>();
    part.members.forEach((index, at) => {
      const angle = -Math.PI / 2 + (2 * Math.PI * at) / Math.max(1, count);
      out.set(index, { x: round(radius * Math.cos(angle)), y: round(radius * Math.sin(angle)), angle });
    });
    return out;
  }, [part.members, count, radius]);

  const shapes = useMemo(() => {
    const out = new Map<number, Shape>();
    for (const index of part.edges) {
      const [src, dst, weight] = data.edges[index]!;
      const a = place.get(src);
      const b = place.get(dst);
      if (a && b) out.set(index, chordShape(a, b, weight, maxWeight));
    }
    return out;
  }, [data, part.edges, place, maxWeight]);

  const moveTip = useCallback((event: PointerEvent) => {
    const box = frame.current?.getBoundingClientRect();
    const element = tip.current;
    if (!box || !element) return;
    const x = event.clientX - box.left;
    // Right of the pointer, and left of it near the right edge, so the text stays inside the ring's place.
    const flip = x > box.width - 190;
    element.style.transform = `translate(${Math.round(x + (flip ? -12 : 14))}px, ${Math.round(event.clientY - box.top + 16)}px) translateX(${flip ? "-100%" : "0"})`;
  }, []);
  const enterChord = useCallback(
    (index: number, event: PointerEvent) => {
      moveTip(event);
      setChord(index);
    },
    [moveTip],
  );
  const leaveChord = useCallback(() => setChord(-1), []);

  const activeIndex = active ? data.nodes.findIndex((node) => node.id === active) : -1;
  const hot = chord !== -1 ? chord : hotEdge;
  const named = hot !== -1 ? data.edges[hot] : selectedEdge !== -1 ? data.edges[selectedEdge] : undefined;
  const tipEdge = chord !== -1 ? data.edges[chord] : undefined;
  const inCycle = part.members.filter((index) => data.nodes[index]?.cycle !== -1).length;

  return (
    <figure className="m-0 flex min-w-0 flex-col gap-2">
      {part.title !== "" || prefix !== "" ? (
        <figcaption className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
          {part.title !== "" ? (
            <>
              <span className="text-sm font-semibold text-foreground">{part.title}</span>
              <span className="font-mono text-xs text-muted-foreground tabular-nums">
                {count} modules · {INT.format(part.edges.length)} edges{inCycle > 0 ? ` · ${inCycle} in a cycle` : ""}
              </span>
            </>
          ) : null}
          {prefix !== "" ? (
            <span className="text-xs text-faint">
              names without <span className="font-mono">{prefix}</span>
            </span>
          ) : null}
        </figcaption>
      ) : null}

      <div ref={frame} className="relative min-w-0">
        <svg
          viewBox={`${-half} ${-half} ${2 * half} ${2 * half}`}
          className="mx-auto block h-auto w-full select-none"
          style={{ maxWidth: 2 * half }}
          role="group"
          aria-label={`Ring of ${count} modules${part.title ? ` of ${part.title}` : ""}, the most used at the top. The table below lists the same modules.`}
        >
          {/* Takes the click beside every mark, which lets a selection go. */}
          <rect x={-half} y={-half} width={2 * half} height={2 * half} fill="transparent" onClick={onClear} />
          <circle r={radius} fill="none" className="pointer-events-none stroke-border" strokeWidth={1} />

          <Chords
            data={data}
            edges={part.edges}
            shapes={shapes}
            activeIndex={activeIndex}
            near={near}
            selectedEdge={selectedEdge}
            hot={hot}
            dimming={dimming}
            precise={pinned !== null}
            onEnter={enterChord}
            onMove={moveTip}
            onLeave={leaveChord}
            onPick={onPickEdge}
            pairs={pairs}
          />

          {part.members.map((index) => {
            const node = data.nodes[index]!;
            const at = place.get(index)!;
            const degrees = round((at.angle * 180) / Math.PI);
            const left = Math.cos(at.angle) < -1e-6;
            const size = round(3.5 + 6.5 * Math.sqrt(node.loc / Math.max(1, maxLoc)));
            const isActive = node.id === active;
            const isPinned = node.id === pinned;
            const level = shade ? (shade[index] ?? null) : undefined;
            // With a measure the dot says its value, and a module without one is hollow. Otherwise it says the cycle.
            const filled = level !== undefined ? level !== null : !cycles || node.cycle !== -1;
            const strong = isActive || isPinned || marked.has(node.id) || (named !== undefined && (named[0] === index || named[1] === index));
            const faded = dimming && !keep.has(node.id) && !strong;
            return (
              <g
                key={node.id}
                transform={`rotate(${degrees})`}
                className={cn(
                  "group/module cursor-pointer outline-none transition-opacity duration-200 motion-reduce:transition-none",
                  faded && "opacity-25 hover:opacity-100 focus-visible:opacity-100",
                )}
                role="button"
                tabIndex={0}
                aria-pressed={isPinned}
                aria-label={`${node.id}: used by ${node.fanIn} modules, uses ${node.fanOut}${node.cycle !== -1 ? ", part of a cycle" : ""}${shadeText?.[index] ? `, ${shadeText[index]}` : ""}`}
                onPointerEnter={() => onHover(node.id)}
                onPointerLeave={() => onHover(null)}
                onFocus={() => onFocus(node.id)}
                onBlur={() => onFocus(null)}
                onClick={() => onSelect(node.id)}
                onKeyDown={(event) => activate(event, () => onSelect(node.id))}
              >
                <title>{shadeText?.[index] ? `${node.id}: ${shadeText[index]}` : node.id}</title>
                {/* The dot and the whole name take the pointer, not only the glyphs. */}
                <rect x={radius - 11} y={-9} width={reach + 9} height={18} fill="transparent" />
                {marked.has(node.id) ? <circle cx={radius} r={size + 4.5} className="fill-chart-1/25" /> : null}
                {isPinned || isActive ? <circle cx={radius} r={size + 3.5} fill="none" className="stroke-primary" strokeWidth={1.5} /> : null}
                <circle
                  cx={radius}
                  r={size}
                  // The outline in the colour of the card lifts the dot off the chords that end in it.
                  className={cn(
                    "transition-[r] duration-150 group-focus-visible/module:stroke-primary",
                    typeof level === "number" ? "stroke-chart-1" : filled ? "fill-chart-1 stroke-card" : "fill-card stroke-border-strong",
                  )}
                  // A shaded dot keeps a blue outline, so its lowest value still stands out from the card. One without a value is dashed.
                  style={typeof level === "number" ? { fill: shadeFill(level) } : undefined}
                  strokeWidth={typeof level === "number" ? 1 : 1.5}
                  strokeDasharray={level === null ? "2.5 2" : undefined}
                />
                <text
                  x={radius + LABEL_GAP}
                  transform={left ? `rotate(180 ${radius + LABEL_GAP} 0)` : undefined}
                  textAnchor={left ? "end" : "start"}
                  dominantBaseline="central"
                  className={cn(
                    "font-mono text-xs transition-[fill] duration-150 group-hover/module:fill-primary group-focus-visible/module:fill-primary",
                    strong ? "fill-foreground font-semibold" : filled ? "fill-muted-foreground" : "fill-faint",
                  )}
                >
                  {names.get(index)}
                </text>
              </g>
            );
          })}
        </svg>

        <div
          ref={tip}
          role="status"
          className={cn(
            overlay,
            "pointer-events-none absolute top-0 left-0 z-10 flex flex-col gap-0.5 px-2.5 py-1.5 whitespace-nowrap transition-opacity duration-100",
            tipEdge ? "opacity-100" : "opacity-0",
          )}
        >
          {tipEdge ? (
            <>
              <span className="font-mono text-xs font-semibold text-foreground">
                {data.nodes[tipEdge[0]]?.id}
                <span className="font-normal text-muted-foreground">{pairs ? " and " : " uses "}</span>
                {data.nodes[tipEdge[1]]?.id}
              </span>
              <span className="text-xs text-muted-foreground tabular-nums">{pairs ? pairs.detail[chord] : `${references(tipEdge[2])} · click for the lines`}</span>
            </>
          ) : null}
        </div>
      </div>
    </figure>
  );
}

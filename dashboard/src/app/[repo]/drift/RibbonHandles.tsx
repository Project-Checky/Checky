"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

import { currentPath } from "@/lib/demo";
import { cn } from "@/lib/utils";

export interface RibbonGeometry {
  /** Width and height of the viewBox of the chart this overlay sits on. */
  W: number;
  H: number;
  PAD: number;
  TOP: number;
  BASE: number;
  BAR_BASE: number;
  /** x of every snapshot in viewBox units, as the server drew them. */
  xs: readonly number[];
}

interface RibbonHandlesProps {
  geometry: RibbonGeometry;
  /** Snapshot labels, as written in the `pair` param, and their dates in words. */
  labels: readonly string[];
  dates: readonly string[];
  /** The period the page shows, as snapshot indices; null when it shows the whole history. */
  selected: { from: number; to: number } | null;
  /** The `pair` value of the whole history, an exported pair when the export has one. */
  everything: string;
}

/** After the last arrow key goes up, so holding a key moves the handle without a navigation per step. */
const KEY_SETTLE_MS = 350;

/**
 * The two handles of the ribbon, the tinted period between them and the muting outside it. The chart
 * under it stays server-rendered; this island only follows a drag or a key live and, once the reader
 * lets go, navigates to the new period through the `pair` search param.
 */
export function RibbonHandles({ geometry, labels, dates, selected, everything }: RibbonHandlesProps) {
  const { W, H, PAD, TOP, BASE, BAR_BASE, xs } = geometry;
  const n = xs.length;
  const last = n - 1;
  const initial = selected ?? { from: 0, to: last };
  const router = useRouter();
  const [range, setRange] = useState(initial);
  const [focused, setFocused] = useState<"from" | "to" | null>(null);
  const rangeRef = useRef(initial);
  const box = useRef<HTMLDivElement>(null);
  const dragging = useRef<"from" | "to" | null>(null);
  const timer = useRef<number | undefined>(undefined);
  const sent = useRef(`${initial.from}-${initial.to}`);

  // A navigation brings a new period from the server: follow it, as HashTabs follows a new default.
  const shown = `${initial.from}-${initial.to}`;
  const [lastShown, setLastShown] = useState(shown);
  if (lastShown !== shown) {
    setLastShown(shown);
    setRange(initial);
  }
  const { from: shownFrom, to: shownTo } = initial;
  useEffect(() => {
    rangeRef.current = { from: shownFrom, to: shownTo };
    sent.current = `${shownFrom}-${shownTo}`;
  }, [shownFrom, shownTo]);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  const move = (which: "from" | "to", index: number) => {
    const current = rangeRef.current;
    // The handles never cross or share a snapshot.
    const next = which === "from" ? { from: Math.max(0, Math.min(index, current.to - 1)), to: current.to } : { from: current.from, to: Math.min(last, Math.max(index, current.from + 1)) };
    if (next.from === current.from && next.to === current.to) return;
    rangeRef.current = next;
    setRange(next);
  };

  const commit = () => {
    const { from, to } = rangeRef.current;
    const key = `${from}-${to}`;
    if (key === sent.current) return;
    sent.current = key;
    const pair = from === 0 && to === last ? everything : `${labels[from]}..${labels[to]}`;
    const params = new URLSearchParams(window.location.search);
    params.set("pair", pair);
    router.push(`${currentPath()}?${params.toString()}${window.location.hash}`, { scroll: false });
  };

  const nearest = (clientX: number) => {
    const rect = box.current?.getBoundingClientRect();
    if (!rect || rect.width === 0) return 0;
    const unit = ((clientX - rect.left) / rect.width) * W;
    let best = 0;
    for (let index = 1; index < n; index++) if (Math.abs((xs[index] ?? 0) - unit) < Math.abs((xs[best] ?? 0) - unit)) best = index;
    return best;
  };

  const pointer = (which: "from" | "to") => ({
    onPointerDown: (event: PointerEvent<HTMLDivElement>) => {
      event.preventDefault();
      event.currentTarget.setPointerCapture(event.pointerId);
      // Focus without a ring: a click is not keyboard navigation.
      event.currentTarget.focus({ focusVisible: false } as FocusOptions);
      dragging.current = which;
    },
    onPointerMove: (event: PointerEvent<HTMLDivElement>) => {
      if (dragging.current === which) move(which, nearest(event.clientX));
    },
    onPointerUp: () => {
      if (dragging.current !== which) return;
      dragging.current = null;
      commit();
    },
    onPointerCancel: () => {
      dragging.current = null;
      commit();
    },
  });

  const keys = (which: "from" | "to") => ({
    onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => {
      const at = rangeRef.current[which];
      const target =
        event.key === "ArrowLeft" || event.key === "ArrowDown" ? at - 1 : event.key === "ArrowRight" || event.key === "ArrowUp" ? at + 1 : event.key === "Home" ? 0 : event.key === "End" ? last : null;
      if (target === null) return;
      event.preventDefault();
      window.clearTimeout(timer.current);
      move(which, target);
    },
    onKeyUp: () => {
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(commit, KEY_SETTLE_MS);
    },
  });

  const whole = range.from === 0 && range.to === last;
  const left = xs[range.from] ?? PAD;
  const right = xs[range.to] ?? W - PAD;
  const caption = whole
    ? `Whole history: ${dates[0] || labels[0]} to ${dates[last] || labels[last]}`
    : dates[range.from] && dates[range.from] === dates[range.to]
      ? `Selected: ${labels[range.from]} to ${labels[range.to]}, ${dates[range.to]}`
      : `Selected: ${dates[range.from] || labels[range.from]} to ${dates[range.to] || labels[range.to]}`;
  const percent = (value: number, of: number) => `${(value / of) * 100}%`;

  return (
    // Three layers around the server chart: the band and the handle lines under it, so dots and labels stay
    // readable on top of them; the veil over it; the grips on top. Only the grips take the pointer, so the
    // bars under the overlay stay links.
    <div ref={box} className="pointer-events-none absolute inset-0">
      <svg className="absolute inset-0 z-0 h-full w-full overflow-visible" viewBox={`0 0 ${W} ${H}`} aria-hidden="true">
        {whole ? null : <rect className="fill-primary/7" x={left} y={TOP} width={right - left} height={BAR_BASE - TOP} />}
        {(["from", "to"] as const).map((which) => {
          const at = which === "from" ? left : right;
          return (
            <g key={which} className={cn(whole ? "stroke-primary/45" : "stroke-primary", focused === which ? "[stroke-width:3.5]" : "[stroke-width:2]")}>
              <line x1={at} x2={at} y1={TOP} y2={BASE} />
              <line x1={at} x2={at} y1={BASE} y2={BAR_BASE} />
            </g>
          );
        })}
      </svg>
      <svg className="absolute inset-0 z-20 h-full w-full overflow-visible" viewBox={`0 0 ${W} ${H}`} aria-hidden="true">
        {/* The rest of the history is veiled rather than redrawn, so the chart below stays server-rendered. */}
        {whole ? null : (
          <>
            {/* Kept 2 units off the handles, so the veil never dims half of a handle line. */}
            <rect className="fill-card/55" x={0} y={TOP - 6} width={Math.max(0, left - 2)} height={BAR_BASE - TOP + 12} />
            <rect className="fill-card/55" x={right + 2} y={TOP - 6} width={Math.max(0, W - right - 2)} height={BAR_BASE - TOP + 12} />
          </>
        )}
      </svg>
      {/* Above the chart rather than in it, so it never runs under a grip on a narrow screen. */}
      <p className="absolute inset-x-0 bottom-full mb-1 truncate text-center text-[13px] font-semibold text-secondary-foreground max-sm:text-xs">
        {caption}
      </p>
      {(["from", "to"] as const).map((which) => {
        const index = range[which];
        return (
          <div
            key={which}
            role="slider"
            tabIndex={0}
            aria-label={which === "from" ? "Start of the period" : "End of the period"}
            aria-valuemin={0}
            aria-valuemax={last}
            aria-valuenow={index}
            aria-valuetext={`${labels[index]}${dates[index] ? `, ${dates[index]}` : ""}`}
            // The hit area is large and invisible. Focus shows on the grip, for the keyboard only.
            className="group pointer-events-auto absolute top-0 z-30 -ml-[22px] w-11 cursor-grab touch-none outline-none select-none focus-visible:outline-none active:cursor-grabbing"
            style={{ left: percent(xs[index] ?? 0, W), height: percent(BASE, H) }}
            onFocus={(event) => setFocused(event.currentTarget.matches(":focus-visible") ? which : null)}
            onBlur={() => setFocused(null)}
            {...pointer(which)}
            {...keys(which)}
          >
            <span
              className={cn(
                "absolute left-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-card",
                "group-focus-visible:scale-125 group-focus-visible:outline-2 group-focus-visible:outline-offset-2 group-focus-visible:outline-ring",
                whole ? "bg-primary/60" : "bg-primary",
              )}
              style={{ top: percent(TOP, H) }}
            />
          </div>
        );
      })}
    </div>
  );
}

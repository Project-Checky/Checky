"use client";

import { X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { cn } from "@/lib/utils";

import { Glyph } from "./Glyph";

/** What the island knows about one finding of the chart. The server sends it once for both layouts. */
export interface DotInfo {
  id: string;
  /** The finding page, with the persona already in it. */
  href: string;
  rank: number | null;
  title: string;
  /** "Hotspot", the detector in plain words. */
  kind: string;
  /** "clients and server", the modules. */
  where: string;
  /** The printed score and its band word. */
  score: string;
  band: string;
  /** The printed score in hundredths, for counting a dragged range. */
  h: number;
  glyph: number;
  /** 0: in the list, 1: outside the chosen scores, 2: hidden by the other filters. */
  status: 0 | 1 | 2;
  /** Page of the list that shows it, null when it is not in the list. */
  page: number | null;
  /** Only present while dismissed findings are shown: the reason, "" when none was given. */
  dismissed: string | null;
}

interface ChartContextValue {
  info: readonly DotInfo[];
  currentPage: number;
  /** Id of the finding whose card in the list is under the pointer or has focus. */
  marked: string | null;
  /** Glyph of the legend entry under the pointer: the other categories dim. */
  dim: number | null;
  setDim: (glyph: number | null) => void;
  /** Marks the list card of this finding, or none. */
  linkCard: (id: string | null) => void;
}

const ChartContext = createContext<ChartContextValue | null>(null);

export function useChart(): ChartContextValue {
  const value = useContext(ChartContext);
  if (!value) throw new Error("useChart outside ChartState");
  return value;
}

const CARD = "[data-finding-card]";

/** Shared state of the chart: the findings, the legend hover, and the link to the cards of the list. */
export function ChartState({ info, currentPage, children }: { info: readonly DotInfo[]; currentPage: number; children: ReactNode }) {
  const [marked, setMarked] = useState<string | null>(null);
  const [dim, setDim] = useState<number | null>(null);
  const linked = useRef<Element | null>(null);

  // The list is server-rendered outside this island, so it is reached through the DOM: one delegated
  // listener for the whole page instead of a client component per card.
  useEffect(() => {
    const from = (target: EventTarget | null) => (target instanceof Element ? (target.closest(CARD)?.getAttribute("data-finding-card") ?? null) : null);
    const over = (event: Event) => setMarked(from(event.target));
    const out = (event: FocusEvent) => setMarked(from(event.relatedTarget));
    document.addEventListener("pointerover", over);
    document.addEventListener("focusin", over);
    document.addEventListener("focusout", out);
    return () => {
      document.removeEventListener("pointerover", over);
      document.removeEventListener("focusin", over);
      document.removeEventListener("focusout", out);
    };
  }, []);

  const linkCard = useCallback((id: string | null) => {
    const next = id ? document.querySelector(`${CARD}[data-finding-card="${CSS.escape(id)}"]`) : null;
    if (linked.current === next) return;
    linked.current?.removeAttribute("data-linked");
    next?.setAttribute("data-linked", "true");
    linked.current = next;
  }, []);

  const value = useMemo(() => ({ info, currentPage, marked, dim, setDim, linkCard }), [info, currentPage, marked, dim, linkCard]);
  return <ChartContext.Provider value={value}>{children}</ChartContext.Provider>;
}

export interface LegendEntry {
  glyph: number;
  label: string;
  count: number;
  /** The list filtered to this category, or back to all when it is the active one. null: no single category. */
  href: string | null;
  active: boolean;
}

/** The legend as a control: hover or focus shows where a category sits, a click filters the list to it. */
export function Legend({ entries }: { entries: readonly LegendEntry[] }) {
  const { setDim } = useChart();
  const hover = (glyph: number | null) => ({
    onPointerEnter: () => setDim(glyph),
    onPointerLeave: () => setDim(null),
    onFocus: () => setDim(glyph),
    onBlur: () => setDim(null),
  });
  return (
    <ul aria-label="Categories" className="m-0 -mx-2 flex list-none flex-wrap items-center gap-x-1 gap-y-1 p-0 text-[13px] text-foreground">
      {entries.map((entry) => {
        const body = (
          <>
            <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" className="shrink-0">
              <Glyph glyph={entry.glyph} cx={6} cy={6} r={4.5} />
            </svg>
            <span>
              {entry.label} <span className={cn("tabular-nums", entry.active ? "" : "text-muted-foreground")}>{entry.count}</span>
            </span>
            {entry.active ? <X aria-hidden="true" className="size-3.5" /> : null}
          </>
        );
        const base = "inline-flex h-8 items-center gap-2 rounded-md px-2.5";
        return (
          <li key={entry.glyph}>
            {entry.href ? (
              <AppLink
                href={entry.href}
                scroll={false}
                aria-current={entry.active ? "true" : undefined}
                title={entry.active ? "Show all categories" : `Show only ${entry.label.toLowerCase()} in the list`}
                className={cn(
                  base,
                  "no-underline transition-colors",
                  entry.active ? "bg-secondary font-semibold text-secondary-foreground hover:text-primary" : "text-foreground hover:bg-accent hover:text-primary",
                )}
                {...hover(entry.glyph)}
              >
                {body}
              </AppLink>
            ) : (
              <span className={base} {...hover(entry.glyph)}>
                {body}
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}

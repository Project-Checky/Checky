import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

// Checky's pen (DESIGN.md, "The pen"). It marks one thing per page, what to look at first. The mark
// adds no information to the text, so it is hidden from screen readers.

/** Underlines the words it wraps. They stay on one line because the stroke cannot wrap. */
export function PenLine({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span className={cn("relative inline-block whitespace-nowrap", className)}>
      <span className="relative z-1">{children}</span>
      <svg
        aria-hidden="true"
        viewBox="0 0 300 20"
        preserveAspectRatio="none"
        className="mark-line pointer-events-none absolute -bottom-[0.17em] -left-[1%] h-[0.24em] w-[103%] overflow-visible fill-marker"
      >
        <path d="M3 9 C60 4 150 1.5 299 5 L296 12 C190 8.5 90 11 5 19 L0 16Z" />
      </svg>
    </span>
  );
}

/** The path of the ring in a box of 100 x 100, not quite closed. A chart draws it inside its own svg. */
export const RING_PATH = "M78 4 C52 -4 12 8 4 42 C-3 74 24 97 54 96 C86 94 103 68 95 38 C88 13 58 1 26 13";

/** Circles the box it is placed in: the parent is `relative`, `className` sets how far the ring stands off. */
export function PenRing({ className }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 100 100" preserveAspectRatio="none" className={cn("pointer-events-none absolute overflow-visible fill-none stroke-marker", className)}>
      <path className="mark-ring" pathLength={100} vectorEffect="non-scaling-stroke" strokeWidth={3.5} d={RING_PATH} />
    </svg>
  );
}

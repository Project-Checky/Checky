import type { ComponentProps, ReactNode } from "react";

import { cn } from "@/lib/utils";

import { InfoTip } from "./InfoTip";
import { surface, surfacePad } from "./surface";

export interface TileItem {
  label: string;
  value: ReactNode;
  /** Short line under the value. */
  hint?: ReactNode;
  /** Longer explanation behind an info icon next to the label. */
  info?: ReactNode;
}

/** The big number of a key figure. Every tile of every page uses it, so a figure has one size and one colour. */
export const statValue = "text-[28px] leading-tight font-semibold text-foreground tabular-nums sm:text-[34px]";

interface StatCardProps extends Omit<ComponentProps<"dl">, "children"> {
  label: ReactNode;
  value: ReactNode;
  hint?: ReactNode;
  info?: ReactNode;
  /** Keeps the hint at the lower edge, so the hints of a row of tiles with different contents line up. */
  hintAtBottom?: boolean;
  /** Reserves two lines for the label from `lg`, where the tiles of a row stand side by side and their numbers should align. */
  twoLineLabel?: boolean;
}

/** One key figure: a quiet label, a big number, and an optional hint. */
export function StatCard({ label, value, hint, info, hintAtBottom = false, twoLineLabel = false, className, ...rest }: StatCardProps) {
  return (
    <dl className={cn(surface, surfacePad, "flex min-w-0 flex-col gap-1", className)} {...rest}>
      {/* A long label wraps to a second line rather than losing its end; the number below stays on one. */}
      <dt className={cn("flex min-w-0 items-start gap-1 text-sm leading-snug text-muted-foreground", twoLineLabel && "lg:min-h-[2lh]")}>
        <span className="line-clamp-2 [overflow-wrap:anywhere]">{label}</span>
        {info ? <InfoTip label={typeof label === "string" ? `About ${label}` : undefined}>{info}</InfoTip> : null}
      </dt>
      <dd className={cn(statValue, "[overflow-wrap:anywhere]")}>{value}</dd>
      {hint ? <dd className={cn("text-sm text-muted-foreground", hintAtBottom && "mt-auto")}>{hint}</dd> : null}
    </dl>
  );
}

interface TilesProps extends Omit<ComponentProps<"div">, "children"> {
  items: readonly TileItem[];
}

/** A row of key figures above the panels of a page. Wraps onto more rows on narrow screens. */
export function Tiles({ items, className, ...rest }: TilesProps) {
  return (
    <div className={cn("grid grid-cols-[repeat(auto-fit,minmax(min(100%,10rem),1fr))] gap-4", className)} {...rest}>
      {items.map((item) => (
        <StatCard key={item.label} label={item.label} value={item.value} hint={item.hint} info={item.info} />
      ))}
    </div>
  );
}

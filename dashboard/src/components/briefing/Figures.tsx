import type { CSSProperties } from "react";

import { surfaceInset } from "@/components/surface";
import { PenRing } from "@/components/Mark";
import { StatCard } from "@/components/Tiles";
import { figureSources } from "@/lib/checkySources";
import type { Figure } from "@/lib/today";
import { cn } from "@/lib/utils";

import { Spark } from "./Spark";
import { formatCount, usualText } from "./words";

/** One key figure. A figure that was not measured is a quiet grey tile without a number and shows only why. */
function FigureCard({ figure, index, factsId, marked }: { figure: Figure; index: number; factsId?: string; marked: boolean }) {
  const usual = usualText(figure.usual);
  // What Checky reads as notable (docs/adr/0302): a new rule break, or a value marked against its usual one.
  // The hint of the rule breaks names the rules checked, not why the count is marked.
  const newBreaks = figure.id === "rule_breaks" && figure.value !== null && figure.value > 0;
  const delay = { animationDelay: `${index * 60}ms` };

  if (figure.value === null) {
    // The muted fill sets it apart from the white tiles; the grid row gives it their height.
    return (
      <dl className={cn(surfaceInset, "shadow-card briefing-in flex min-w-0 flex-col gap-1 px-5 py-4 max-sm:last:odd:col-span-2")} style={delay}>
        <dt className="text-sm leading-snug text-muted-foreground lg:min-h-[2lh]">{figure.label}</dt>
        <dd className="text-sm text-muted-foreground">{figure.hint || "Not measured"}</dd>
      </dl>
    );
  }

  // Each card is a box of its own, so a drop on "Merged changes" is about that figure and its line, not
  // about the whole row (docs/adr/0301). The tour still takes the row as one box: it walks outer boxes.
  // The card names the measured fact behind its number, so he can say what stands behind it (docs/adr/0324).
  // The line sits under the number inside the value, so the hint stays the last entry and can stand at the lower edge.
  return (
    <StatCard
      className="briefing-in max-sm:last:odd:col-span-2"
      twoLineLabel
      hintAtBottom
      style={delay}
      data-checky-box=""
      data-checky-title={figure.label}
      data-checky-sources={factsId ? figureSources(factsId, figure.id) : undefined}
      label={figure.label}
      value={
        <>
          <span className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
            <span>
              {/* The count animation (Motion.tsx) rewrites the text of its element, so the ring has to be outside it. */}
              <span className={cn("relative inline-block", marked && "mr-2.5")}>
                {marked ? <PenRing className="-top-0.5 -left-3.5 h-[calc(100%+0.25rem)] w-[calc(100%+1.75rem)]" /> : null}
                <span data-briefing-count={figure.value} data-checky-tone={newBreaks ? "new" : undefined}>
                  {formatCount(figure.value)}
                </span>
              </span>
              {figure.of !== null ? <span className="text-sm font-medium text-muted-foreground"> of {formatCount(figure.of)}</span> : null}
            </span>
            {usual ? (
              <span
                className={cn("text-[13px]", figure.state === "watch" ? "font-semibold text-warning" : "font-normal text-muted-foreground")}
                title={figure.usual?.basis || undefined}
                data-checky-tone={figure.state === "watch" ? "alert" : undefined}
              >
                {usual}
              </span>
            ) : null}
          </span>
          {figure.series.length > 1 ? <Spark points={figure.series} label={figure.label} className="mt-1" /> : null}
        </>
      }
      // Without a usual value next to the number, the hint carries the colour of a figure to watch.
      // It stands at the lower edge of the card, two lines at most, so the cards of a row end alike.
      hint={
        figure.hint ? (
          <span
            title={figure.hint}
            className={cn("line-clamp-2 pt-1 text-[13px] leading-snug", figure.state === "watch" && !usual ? "font-semibold text-warning" : "text-muted-foreground")}
            data-checky-tone={figure.state === "watch" && !usual && !newBreaks ? "alert" : undefined}
          >
            {figure.hint}
          </span>
        ) : undefined
      }
    />
  );
}

/**
 * The fixed key figures. The row hangs over the lower edge of the hero, like the picker of the start page.
 * A phone shows two columns, a laptop one column per figure. `factsId` is the note of the facts the figures
 * come from: each card names it as its source for Checky.
 */
export function Figures({ figures, factsId, marked }: { figures: readonly Figure[]; factsId?: string; /** The figure Checky circles (words.ts, markedFigure). */ marked?: string | null }) {
  if (figures.length === 0) return null;
  return (
    <section
      data-checky-target="figures"
      aria-label="Key figures"
      className="relative -mt-[52px] grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-[repeat(var(--figures),minmax(0,1fr))] lg:gap-4"
      style={{ "--figures": figures.length } as CSSProperties}
    >
      {figures.map((figure, index) => (
        <FigureCard key={figure.id} figure={figure} index={index} factsId={factsId} marked={figure.id === marked} />
      ))}
    </section>
  );
}

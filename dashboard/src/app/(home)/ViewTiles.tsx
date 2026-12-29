import { ActivityIcon, BookOpenTextIcon, CalendarRangeIcon, ChartColumnIcon, GitCompareArrowsIcon, ListChecksIcon, MapIcon, PuzzleIcon, ScrollTextIcon, TriangleAlertIcon, UsersIcon, type LucideIcon } from "lucide-react";

import { AppLink } from "@/components/AppLink";
import { shellContainer } from "@/components/shell";
import { surface } from "@/components/surface";
import { sectionTitle } from "@/components/type";
import { navFor } from "@/lib/nav";
import type { Persona } from "@/lib/persona";
import { cn } from "@/lib/utils";

// The icons of the header (components/MainNav.tsx); an unknown id falls back to a neutral icon.
const ICONS: Record<string, LucideIcon> = {
  briefing: BookOpenTextIcon,
  findings: TriangleAlertIcon,
  drift: GitCompareArrowsIcon,
  map: MapIcon,
  adrs: ScrollTextIcon,
  insights: ChartColumnIcon,
  bonus: CalendarRangeIcon,
  team: UsersIcon,
  plugins: PuzzleIcon,
  runs: ActivityIcon,
};

interface ViewTilesProps {
  repo: string;
  displayName: string;
  kinds: Record<string, number>;
  persona: Persona;
  /** One line per view, by nav id (viewFacts.ts). */
  facts: Readonly<Record<string, string>>;
}

/** The views of the repository that have data, as one panel of cells with a line on what each one holds. */
export function ViewTiles({ repo, displayName, kinds, persona, facts }: ViewTilesProps) {
  // Same links as the header. Questions (marked `search`) is left out because you ask Checky directly.
  const links = navFor(repo, kinds, persona).filter((link) => !link.search);
  if (links.length === 0) return null;

  return (
    <section className={cn(shellContainer, "mt-14 flex flex-col gap-4")} aria-labelledby="views-heading">
      <h2 id="views-heading" className={sectionTitle}>
        Start with a view of {displayName}
      </h2>
      {/* The cells draw their right and lower line, and the panel clips the ones on its edge. */}
      <div className={cn(surface, "overflow-hidden")}>
        <ul className="-mr-px -mb-px grid grid-cols-2 lg:grid-cols-4">
          {links.map((link) => {
            const Icon = ICONS[link.id] ?? ListChecksIcon;
            return (
              <li key={link.id} className="border-r border-b border-border">
                <AppLink
                  href={link.href}
                  className="flex h-full min-h-24 flex-col gap-2 px-3.5 py-4 text-foreground no-underline transition-colors hover:bg-surface-hover focus-visible:-outline-offset-2 sm:px-5"
                >
                  <span className="flex items-start gap-2.5 text-base leading-snug font-semibold">
                    <Icon className="mt-px size-5 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                    <span className="min-w-0 break-words">{link.label}</span>
                  </span>
                  {facts[link.id] ? <span className="text-sm leading-snug text-muted-foreground">{facts[link.id]}</span> : null}
                </AppLink>
              </li>
            );
          })}
        </ul>
      </div>
    </section>
  );
}

"use client";

import { ActivityIcon, BookOpenTextIcon, CalendarRangeIcon, ChartColumnIcon, GitCompareArrowsIcon, MapIcon, MessageCircleQuestionIcon, PuzzleIcon, ScrollTextIcon, TriangleAlertIcon, UsersIcon, type LucideIcon } from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useRef } from "react";

import { isNavActive, shownTo, type NavIconId, type NavLink } from "@/lib/nav";
import { DEFAULT_PERSONA, PERSONA_PARAM, parsePersona, type Persona } from "@/lib/persona";
import { cn } from "@/lib/utils";

import { AppLink } from "./AppLink";
import { headerFocus } from "./shell";

interface MainNavProps {
  /** Path of the repo start page, "/<repo>". */
  root: string;
  /** Links from lib/nav.ts, already filtered by the data. The questions get no chip: one asks Checky, and his chip "History" opens his desk with them. */
  links: readonly NavLink[];
}

// Icons stay on this side of the boundary: NavLink carries only the id, a component function cannot be passed from the server TopBar.
const ICONS: Record<NavIconId, LucideIcon> = {
  briefing: BookOpenTextIcon,
  insights: ChartColumnIcon,
  findings: TriangleAlertIcon,
  drift: GitCompareArrowsIcon,
  map: MapIcon,
  adrs: ScrollTextIcon,
  ask: MessageCircleQuestionIcon,
  bonus: CalendarRangeIcon,
  team: UsersIcon,
  plugins: PuzzleIcon,
  runs: ActivityIcon,
};

const item =
  "inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-2.5 text-sm font-medium whitespace-nowrap no-underline transition-colors [&_svg]:size-[17px] [&_svg]:shrink-0";
const idle = "text-muted-foreground hover:bg-accent hover:text-foreground";
const current = "bg-secondary font-semibold text-foreground";

/** Second header row: every view of one repo, the open one on a light tint. */
export function MainNav(props: MainNavProps) {
  return (
    <Suspense fallback={<Chips {...props} persona={DEFAULT_PERSONA} />}>
      <LiveChips {...props} />
    </Suspense>
  );
}

// The role is a search param, which the server TopBar does not see: the links of other roles are dropped here.
function LiveChips(props: MainNavProps) {
  return <Chips {...props} persona={parsePersona(useSearchParams().get(PERSONA_PARAM))} />;
}

function Chips({ root, links, persona }: MainNavProps & { persona: Persona }) {
  const pathname = usePathname();
  const navRef = useRef<HTMLElement>(null);

  // On a narrow screen the row scrolls sideways; keep the current view in sight instead of cut off at the edge.
  useEffect(() => {
    navRef.current?.querySelector<HTMLElement>("[aria-current=page]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [pathname]);

  return (
    <nav ref={navRef} aria-label="Views" className="flex w-max items-center gap-1">
      {links
        .filter((link) => !link.search && shownTo(link, persona))
        .map((link) => {
          const Icon = ICONS[link.icon];
          const active = isNavActive(pathname, root, link.href);
          return (
            <AppLink
              key={link.id}
              href={link.href}
              className={cn(item, headerFocus, active ? current : idle)}
              aria-current={active ? "page" : undefined}
              data-checky-nav={link.id}
            >
              <Icon aria-hidden="true" />
              {link.label}
            </AppLink>
          );
        })}
    </nav>
  );
}

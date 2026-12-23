"use client";

import { CheckIcon, UserRoundIcon } from "lucide-react";
import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { Badge } from "@/components/ui/badge";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DEFAULT_PERSONA, PERSONA_PARAM, PERSONAS, parsePersona, personaInfo, type Persona } from "@/lib/persona";
import { cn } from "@/lib/utils";

import { headerFocus, headerGhost, headerItem, headerItemLabel } from "./shell";

function Menu({ pathname, query, active }: { pathname: string; query: string; active: Persona }) {
  // Builds the current URL with another persona. A plain Link on purpose: AppLink
  // would put the current persona back on the link for the default persona.
  const href = (persona: Persona) => {
    const params = new URLSearchParams(query);
    if (persona === DEFAULT_PERSONA) params.delete(PERSONA_PARAM);
    else params.set(PERSONA_PARAM, persona);
    const text = params.toString();
    return text ? `${pathname}?${text}` : pathname;
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Reading as ${personaInfo(active).label}. Change role`}
        title="Read the dashboard as"
        className={cn(headerItem, headerGhost, headerFocus)}
      >
        <UserRoundIcon aria-hidden="true" />
        <span className={headerItemLabel}>{personaInfo(active).label}</span>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-52 p-1.5">
        <DropdownMenuLabel className="px-2.5 pt-1.5 pb-1 text-xs font-normal">Read the dashboard as</DropdownMenuLabel>
        {PERSONAS.map((persona) => {
          const selected = persona.id === active;
          return (
            <DropdownMenuItem key={persona.id} asChild className="items-center gap-2.5 px-2.5 py-2">
              <Link href={href(persona.id)} scroll={false} aria-current={selected ? "true" : undefined} className="text-foreground no-underline">
                <CheckIcon className={cn("text-primary", !selected && "invisible")} aria-hidden="true" />
                <span className={cn("font-medium", selected && "font-semibold")}>{persona.label}</span>
              </Link>
            </DropdownMenuItem>
          );
        })}
        {/* Not built yet. It is named so the reader knows it comes: no link, and not a role in PERSONAS. */}
        <DropdownMenuItem disabled className="items-center gap-2.5 px-2.5 py-2 data-disabled:opacity-100">
          <CheckIcon className="invisible" aria-hidden="true" />
          <span className="flex items-center gap-2 font-medium text-muted-foreground">
            Operator
            <Badge variant="neutral">soon</Badge>
          </span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Live() {
  const pathname = usePathname();
  const params = useSearchParams();
  return <Menu pathname={pathname} query={params.toString()} active={parsePersona(params.get(PERSONA_PARAM))} />;
}

/** Chooses the reading role. The choice is the search param "persona" and stays on every link. */
export function PersonaSwitch() {
  return (
    <Suspense fallback={<Menu pathname="/" query="" active={DEFAULT_PERSONA} />}>
      <Live />
    </Suspense>
  );
}

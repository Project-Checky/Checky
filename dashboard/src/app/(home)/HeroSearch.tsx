"use client";

import { ChevronDownIcon, GitBranchIcon } from "lucide-react";
import { useState } from "react";

import { AppLink } from "@/components/AppLink";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";

export interface HeroRepo {
  name: string;
  displayName: string;
  /** "owner/name" on GitHub, empty when the export does not say. */
  slug: string;
}

const segment = "flex min-w-0 items-center gap-3.5 px-4 md:px-3";
const segmentIcon = "size-5 shrink-0 text-muted-foreground";

/** Picks among the repositories that are already analysed: the dashboard reads an export and cannot analyse a new address. */
export function HeroSearch({ repos, action }: { repos: readonly HeroRepo[]; action: string }) {
  const [chosen, setChosen] = useState(repos[0]?.name ?? "");
  const repo = repos.find((entry) => entry.name === chosen) ?? repos[0];
  if (!repo) return null;

  return (
    <div className="flex flex-col rounded-lg border-2 border-foreground bg-card text-foreground md:min-h-20 md:flex-row md:items-stretch md:p-2.5">
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={`Repository: ${repo.displayName}. Choose another repository`}
          className={cn(
            segment,
            "h-[68px] shrink-0 rounded-md text-left transition-colors outline-none hover:bg-surface-hover focus-visible:ring-3 focus-visible:ring-ring/40 aria-expanded:bg-surface-hover",
            "md:h-auto md:flex-1",
          )}
        >
          <GitBranchIcon className={segmentIcon} aria-hidden="true" />
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="truncate text-lg leading-tight font-semibold">{repo.displayName}</span>
            <span className="truncate font-mono text-[13px] text-muted-foreground">{repo.slug || repo.name}</span>
          </span>
          <ChevronDownIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="p-1.5">
          <DropdownMenuLabel className="px-2.5 pt-1.5 pb-1 text-xs font-normal">Analysed repositories</DropdownMenuLabel>
          <DropdownMenuRadioGroup value={repo.name} onValueChange={setChosen}>
            {repos.map((entry) => (
              <DropdownMenuRadioItem key={entry.name} value={entry.name} className="py-2 pr-9 pl-2.5">
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="font-medium">{entry.displayName}</span>
                  {entry.slug ? <span className="truncate font-mono text-xs text-muted-foreground">{entry.slug}</span> : null}
                </span>
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>

      <div className="p-3 pt-0 md:ml-3 md:p-0">
        <Button asChild size="lg" className="h-12 w-full text-base md:h-full md:w-auto md:px-7">
          <AppLink href={`/${repo.name}`}>{action}</AppLink>
        </Button>
      </div>
    </div>
  );
}

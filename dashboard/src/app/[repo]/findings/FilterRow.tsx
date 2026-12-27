import { X } from "lucide-react";
import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Button } from "@/components/ui/button";

import { FilterMenu, type FilterOption } from "./FilterMenu";

export interface ActiveFilter {
  label: string;
  /** The same page without this filter. */
  removeHref: string;
}

export interface FilterGroup {
  param: string;
  label: string;
  tip?: ReactNode;
  value: string;
  options: readonly FilterOption[];
}

interface FilterRowProps {
  active: readonly ActiveFilter[];
  groups: readonly FilterGroup[];
  clearHref: string;
  /** Quiet note at the end of the row, for the order of the list. */
  end?: ReactNode;
}

/** The filters as one row: what is set, as removable chips, then a menu per filter. It wraps on a phone. */
export function FilterRow({ active, groups, clearHref, end }: FilterRowProps) {
  return (
    <div role="search" aria-label="Filters" className="flex flex-wrap items-center gap-2.5">
      {active.length > 0 ? <span className="text-[13px] text-muted-foreground">Showing</span> : null}
      {active.map((filter) => (
        // A set filter has the light tint of a selection, at the height of the menus next to it.
        <span key={filter.label} className="inline-flex h-8 max-w-full items-center rounded-md bg-secondary pl-3 text-[13px] font-medium text-primary">
          <span className="truncate">{filter.label}</span>
          <Button asChild variant="ghost" size="icon-sm" className="text-primary">
            <AppLink href={filter.removeHref} scroll={false} aria-label={`Remove filter: ${filter.label}`}>
              <X aria-hidden="true" />
            </AppLink>
          </Button>
        </span>
      ))}
      {groups.map((group) => (
        <FilterMenu key={group.param} label={group.label} tip={group.tip} value={group.value} options={group.options} />
      ))}
      {active.length > 1 ? (
        <Button asChild variant="ghost" size="xs">
          <AppLink href={clearHref} scroll={false}>
            Clear all
          </AppLink>
        </Button>
      ) : null}
      {end ? <div className="ml-auto">{end}</div> : null}
    </div>
  );
}

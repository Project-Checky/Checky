import { cn } from "@/lib/utils";

import { AppLink } from "./AppLink";

// Same visual language as the tabs (ui/tabs.tsx): a hairline track with the active item in ink, just smaller.
export const segmentTrackClass =
  "inline-flex max-w-full flex-wrap items-center gap-0.5 rounded-lg bg-card p-[3px] text-foreground shadow-[inset_0_0_0_1px_var(--border)]";

export const segmentItemClass =
  "inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-[13px] font-medium whitespace-nowrap text-foreground no-underline transition-colors hover:bg-accent aria-[current=true]:bg-primary aria-[current=true]:text-primary-foreground aria-[current=true]:[&_*]:text-inherit";

interface SegmentedProps {
  /** What the switch chooses, for example "Pair". Also the accessible name of the group. */
  label: string;
  /** Show the label in front of the track. Default: shown. */
  showLabel?: boolean;
  options: readonly { label: string; href: string; active: boolean; title?: string }[];
  className?: string;
}

/** A row of links of which one is active, for example the pair of snapshots. The choice lives in the URL. */
export function Segmented({ label, showLabel = true, options, className }: SegmentedProps) {
  return (
    <nav className={cn("flex items-center gap-2", className)} aria-label={label}>
      {showLabel ? <span className="text-[13px] whitespace-nowrap text-muted-foreground">{label}</span> : null}
      <div className={segmentTrackClass}>
        {options.map((option) => (
          <AppLink
            key={option.href}
            href={option.href}
            scroll={false}
            className={segmentItemClass}
            aria-current={option.active ? "true" : undefined}
            title={option.title}
          >
            {option.label}
          </AppLink>
        ))}
      </div>
    </nav>
  );
}

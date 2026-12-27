import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { InfoTip } from "@/components/InfoTip";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

// Pieces of a result row, shared by the findings list and the fix-first cards of the briefing.

interface LabelChipProps {
  /** "brand" for what the briefing names, "neutral" for a plain fact such as "new since t0". */
  tone?: "brand" | "neutral";
  /** Text of the info tip. Without it the chip has no icon. */
  tip?: ReactNode;
  title?: string;
  children: ReactNode;
}

/** The label at the top of a result card. Only for facts the data states, never for a marketing claim. */
export function LabelChip({ tone = "brand", tip, title, children }: LabelChipProps) {
  return (
    <span
      title={title}
      className={cn(
        "inline-flex h-[22px] max-w-full items-center gap-0.5 rounded-sm px-2 text-[13px] leading-none font-medium whitespace-nowrap",
        tone === "brand" ? "bg-secondary text-secondary-foreground" : "bg-muted text-muted-foreground",
      )}
    >
      {children}
      {tip ? (
        <InfoTip label={`About "${typeof children === "string" ? children : "this label"}"`} className="-mr-1 text-current hover:text-current">
          {tip}
        </InfoTip>
      ) : null}
    </span>
  );
}

/**
 * The action of a result card: a 32px button, full width on a phone. Filled for the one primary action, "outline"
 * for the same action on the other cards of a list, so every row has the same shape.
 */
export function ResultAction({ href, children, className, variant = "default" }: { href: string; children: ReactNode; className?: string; variant?: "default" | "outline" }) {
  return (
    <Button asChild size="sm" variant={variant} className={cn("w-full md:w-auto md:min-w-[140px]", className)}>
      <AppLink href={href}>{children}</AppLink>
    </Button>
  );
}

/** The secondary action at the bottom left of a result card, a plain text link. */
export const RESULT_LINK = "text-sm font-normal link-line underline-offset-2";

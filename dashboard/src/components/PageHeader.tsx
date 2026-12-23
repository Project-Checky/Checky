import type { ComponentProps, ReactNode } from "react";

import { cn } from "@/lib/utils";

import { pageTitle } from "./type";

interface PageHeaderProps extends Omit<ComponentProps<"header">, "title"> {
  /** Small line above the title, for example the name of the view or a few chips. */
  eyebrow?: ReactNode;
  /** Breadcrumb above everything else. */
  breadcrumb?: ReactNode;
  title: ReactNode;
  /** One sentence below the title that says what the page is for. */
  description?: ReactNode;
  /** One line of small facts below the title. Wrap ids in `font-mono`. */
  meta?: ReactNode;
  /** Controls at the right end, for example a filter. */
  actions?: ReactNode;
  /** Same as `actions`; `actions` wins when both are set. */
  children?: ReactNode;
}

/** Title block at the top of a page. */
export function PageHeader({ eyebrow, breadcrumb, title, description, meta, actions, children, className, ...rest }: PageHeaderProps) {
  const side = actions ?? children;
  return (
    <header className={cn("flex flex-wrap items-end justify-between gap-x-6 gap-y-3", className)} {...rest}>
      <div className="flex min-w-0 flex-col gap-1">
        {breadcrumb ? <div className="mb-1">{breadcrumb}</div> : null}
        {eyebrow ? <div className="flex flex-wrap items-center gap-1.5 text-[13px] text-muted-foreground">{eyebrow}</div> : null}
        <h1 className={cn(pageTitle, "max-w-[52ch] [overflow-wrap:anywhere]")}>{title}</h1>
        {description ? <p className="max-w-[80ch] text-sm text-muted-foreground">{description}</p> : null}
        {meta ? <div className="mt-0.5 flex flex-wrap items-center gap-x-3.5 gap-y-1 text-xs text-muted-foreground">{meta}</div> : null}
      </div>
      {side ? <div className="flex max-w-full min-w-0 flex-wrap items-center gap-2.5 sm:shrink-0">{side}</div> : null}
    </header>
  );
}

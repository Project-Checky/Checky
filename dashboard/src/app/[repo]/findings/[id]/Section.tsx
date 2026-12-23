import type { ReactNode } from "react";

import { sectionTitle } from "@/components/type";

interface SectionProps {
  /** The anchor other pages link to, for example "code". */
  id: string;
  number: number;
  title: ReactNode;
  /** The title Checky knows the part by, when the heading alone does not name its subject. */
  checkyTitle?: string;
  children: ReactNode;
}

/**
 * One numbered part of the finding article. The scroll margin keeps the heading clear of the top bar
 * when a #hash lands here.
 */
export function Section({ id, number, title, checkyTitle, children }: SectionProps) {
  const heading = `${id}-heading`;
  return (
    <section id={id} data-checky-box="" data-checky-title={checkyTitle} aria-labelledby={heading} className="flex min-w-0 scroll-mt-24 flex-col gap-5 border-t pt-10 first:border-t-0 first:pt-0">
      <div className="flex items-center gap-3">
        <span aria-hidden="true" className="flex size-6 shrink-0 items-center justify-center rounded-full bg-brand text-[13px] font-semibold text-brand-foreground tabular-nums">
          {number}
        </span>
        <h2 id={heading} className={sectionTitle}>
          {title}
        </h2>
      </div>
      {children}
    </section>
  );
}

/** A quiet line so an old #anchor still lands somewhere when its part has nothing to show. */
export function Absent({ id, children }: { id: string; children: ReactNode }) {
  return (
    <p id={id} className="scroll-mt-24 text-[13px] text-muted-foreground">
      {children}
    </p>
  );
}

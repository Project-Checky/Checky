"use client";

import { useEffectEvent, useLayoutEffect, useState, type ReactNode } from "react";

import { surface } from "@/components/surface";
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from "@/components/ui/accordion";

export interface ChangeGroup {
  /** Anchor id of the group; other pages link to `#<id>`. */
  id: string;
  title: ReactNode;
  /** Quiet facts at the right end of the trigger, such as counts. */
  summary?: ReactNode;
  content: ReactNode;
}

/**
 * The drift item groups as an accordion. A hash that names a group opens it, so links such as
 * `?show=hotspots#hotspots` and older `#usages` links land on an open table.
 */
export function ChangeGroups({ groups, defaultOpen }: { groups: readonly ChangeGroup[]; defaultOpen?: string }) {
  const [open, setOpen] = useState<string[]>(defaultOpen ? [defaultOpen] : []);

  // A new `show` param after a client navigation brings a new default; follow it like HashTabs does.
  const [lastDefault, setLastDefault] = useState(defaultOpen);
  if (lastDefault !== defaultOpen) {
    setLastDefault(defaultOpen);
    if (defaultOpen) setOpen((current) => (current.includes(defaultOpen) ? current : [...current, defaultOpen]));
  }

  const follow = useEffectEvent(() => {
    const hash = decodeURIComponent(window.location.hash.slice(1));
    if (groups.some((group) => group.id === hash)) setOpen((current) => (current.includes(hash) ? current : [...current, hash]));
  });

  // A layout effect, so a hash naming a group opens it before the first paint after hydration.
  // The hash exists only in the browser, so it cannot seed the state without a hydration mismatch.
  useLayoutEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    follow();
    const onHashChange = () => follow();
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  return (
    <Accordion type="multiple" value={open} onValueChange={setOpen} className={surface}>
      {groups.map((group) => (
        <AccordionItem key={group.id} value={group.id} id={group.id} className="scroll-mt-24 border-border [&>[data-slot=accordion-content][data-state=closed]]:hidden">
          <AccordionTrigger className="items-center gap-4 rounded-none px-5 py-3.5 text-base font-semibold hover:text-foreground hover:no-underline **:data-[slot=accordion-trigger-icon]:ml-0">
            <span className="min-w-0 flex-1">{group.title}</span>
            {group.summary ? <span className="flex shrink-0 items-center gap-3 text-[13px] font-normal">{group.summary}</span> : null}
          </AccordionTrigger>
          {/* forceMount keeps closed tables in the server HTML; the item hides them, since Radix only marks them with data-state. */}
          <AccordionContent forceMount className="flex flex-col pb-3">
            {group.content}
          </AccordionContent>
        </AccordionItem>
      ))}
    </Accordion>
  );
}

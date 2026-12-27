import type { ReactNode } from "react";

import type { MascotMood, MascotVariant } from "@/lib/mascot";
import { cn } from "@/lib/utils";
import type { Note } from "@/lib/types";

import { AppLink } from "./AppLink";
import { Mascot } from "./Mascot";
import { NoteLink } from "./NoteLink";
import { surface, surfacePad } from "./surface";

interface MascotCalloutProps {
  /** Needed to build the link to the note. */
  repo?: string;
  /** The note Checky points at, or its id. Without a note the bubble is plain text. */
  note?: Note | string | null;
  mood?: MascotMood;
  /** What Checky says. Default: the summary of the note. */
  text?: ReactNode;
  /** A second, quieter line below the sentence, for example why Checky is in this mood. */
  detail?: ReactNode;
  /** Where the sentence links to instead of the note trace, for example the finding page. */
  href?: string;
  variant?: MascotVariant;
  size?: number;
  /** false drops the card surface, for a callout that already sits inside a card. */
  framed?: boolean;
  className?: string;
  /** Classes of the speech bubble, for example a card surface when the callout sits on the plain page. */
  bubbleClassName?: string;
}

/** Checky with a speech bubble. The sentence in the bubble links to the note it is about. */
export function MascotCallout({ repo, note, mood = "attentive", text, detail, href, variant, size = 72, framed = true, className, bubbleClassName }: MascotCalloutProps) {
  const id = typeof note === "string" ? note : note?.id;
  const full = typeof note === "object" && note !== null ? note : null;
  const sentence = text ?? full?.summary ?? "";
  const sentenceClass = "text-sm leading-snug font-semibold text-foreground [overflow-wrap:anywhere]";
  const linkClass = cn(sentenceClass, "link-line");

  return (
    <div className={cn("flex min-w-0 items-center gap-4 max-sm:items-start", framed && [surface, surfacePad], className)}>
      <Mascot mood={mood} variant={variant} size={size} perch />
      {/* The tail is a rotated square in the bubble colour; it sits behind the bubble so only its tip shows. */}
      <div
        className={cn(
          "relative flex max-w-[78ch] min-w-0 flex-col gap-1 rounded-lg bg-muted px-4 py-3 before:absolute before:top-1/2 before:-left-1.5 before:size-3 before:-translate-y-1/2 before:rotate-45 before:bg-muted max-sm:before:top-6",
          bubbleClassName,
        )}
      >
        {href ? (
          // The companion leads this click: he presses the link before it opens (components/checky).
          <AppLink href={href} className={linkClass} data-checky-go="">
            {sentence}
          </AppLink>
        ) : repo && id ? (
          <NoteLink repo={repo} id={id} className={linkClass}>
            {sentence}
          </NoteLink>
        ) : (
          <p className={sentenceClass}>{sentence}</p>
        )}
        {detail ? <p className="text-[13px] text-muted-foreground">{detail}</p> : null}
        {!href && repo && id ? (
          <NoteLink repo={repo} id={id} className="w-fit text-xs text-muted-foreground no-underline hover:text-primary hover:underline">
            Show the trace
          </NoteLink>
        ) : null}
      </div>
    </div>
  );
}

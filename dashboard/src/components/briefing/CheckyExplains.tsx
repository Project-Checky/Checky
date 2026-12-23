"use client";

import { useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";

import { AppLink } from "@/components/AppLink";
import { Mascot } from "@/components/Mascot";
import { surface, surfacePad } from "@/components/surface";
import { cardTitle } from "@/components/type";
import { answerWithin, type BoxAnswer } from "@/lib/checkyExplainClient";
import type { MascotMood } from "@/lib/mascot";
import { PERSONA_PARAM, parsePersona } from "@/lib/persona";
import { cn } from "@/lib/utils";

interface CheckyExplainsProps {
  repo: string;
  /** The subject, as the page names it. */
  title: string;
  /** What the page shows about it, as text: the sentence, the key figures, the items. */
  text: string;
  /** The notes behind the page (lib/checkySources.ts). The server reads them for the explanation. */
  sources: readonly string[];
  /** What he says until the explanation is there, and when none comes: the sentence of the briefing. */
  initial: string;
  mood?: MascotMood;
}

/** The answer of the server may take about 5 s; after this time the first sentences stay. */
const WAIT_MS = 20_000;

/** A long answer in paragraphs of three sentences, so it reads as an explanation and not as one block. */
export function paragraphs(text: string): string[] {
  const sentences = text.split(/(?<=[.!?…])\s+(?=[A-Z#"“])/).filter(Boolean);
  if (sentences.length <= 4) return [text];
  const out: string[] = [];
  for (let index = 0; index < sentences.length; index += 3) out.push(sentences.slice(index, index + 3).join(" "));
  return out;
}

/**
 * Checky's explanation at the top of the page of a topic (docs/adr/0330). The page shows his sentence of the
 * briefing at once. Then the server reads the notes behind the page and he explains the topic in full: what
 * happened, how far it reaches, what stands out, where to look first. Under it stand the sources he used.
 */
export function CheckyExplains({ repo, title, text, sources, initial, mood = "attentive" }: CheckyExplainsProps) {
  const persona = parsePersona(useSearchParams().get(PERSONA_PARAM));
  const [answer, setAnswer] = useState<BoxAnswer | null>(null);
  const [waiting, setWaiting] = useState(sources.length > 0);
  const refs = sources.join(" ");

  useEffect(() => {
    if (!refs) return;
    let live = true;
    void answerWithin(repo, { title, text, page: "briefing topic" }, persona, { mode: "page", sources: refs.split(" ") }, WAIT_MS).then((found) => {
      if (!live) return;
      setAnswer(found);
      setWaiting(false);
    });
    return () => {
      live = false;
    };
  }, [repo, title, text, persona, refs]);

  return (
    <section aria-label="Checky explains" className={cn("flex min-w-0 items-start gap-4 sm:gap-5", surface, surfacePad)}>
      <Mascot mood={mood} size={72} />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <h2 className={cardTitle}>Checky explains</h2>
        <div className="flex max-w-[100ch] flex-col gap-2 text-sm leading-relaxed [overflow-wrap:anywhere]" aria-live="polite">
          {paragraphs(answer?.line ?? initial).map((paragraph) => (
            <p key={paragraph}>{paragraph}</p>
          ))}
        </div>
        {waiting ? <p className="text-[13px] text-muted-foreground">Let me read the sources behind this…</p> : null}
        {answer && answer.sources.length > 0 ? (
          <ul className="m-0 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-[13px]">
            {answer.sources.map((source) => (
              <li key={source.href} className="min-w-0">
                {source.external ? (
                  <a href={source.href} target="_blank" rel="noreferrer" className="link-line">
                    {source.title}
                  </a>
                ) : (
                  <AppLink href={source.href} className="link-line">
                    {source.title}
                  </AppLink>
                )}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
    </section>
  );
}

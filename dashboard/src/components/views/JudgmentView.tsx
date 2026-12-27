import { Chip, type ChipTone } from "@/components/Chip";
import { KindChip } from "@/components/KindChip";
import { LevelChip } from "@/components/LevelChip";
import { NoteLink } from "@/components/NoteLink";
import { surfaceInset } from "@/components/surface";
import type { Finding } from "@/lib/findings";
import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

import { ModelBlock } from "./ModelBlock";
import { CodeSpans } from "@/components/CodeSpans";

const text = (value: unknown): string => (typeof value === "string" ? value : "");

const VERDICT: Record<string, { label: string; tone: ChipTone }> = {
  confirmed: { label: "Confirmed", tone: "neutral" },
  disputed: { label: "Disputed", tone: "danger" },
  needs_context: { label: "Needs context", tone: "warning" },
};

interface JudgmentViewProps {
  repo: string;
  finding: Finding;
  /** Also lists the evidence Checky cited, with its quotes. */
  detail?: boolean;
  /** Notes by id, to show the summary of a cited note. */
  notes?: ReadonlyMap<string, Note>;
}

/**
 * Checky's review of a finding: claim (interpretation), impact and action (proposal). A model wrote it,
 * so it is always drawn as model output. A finding without a judgment is a normal state and is said plainly.
 */
export function JudgmentView({ repo, finding, detail = false, notes }: JudgmentViewProps) {
  const judgment = finding.judgment;

  if (!judgment) {
    const rejected = finding.rejectedJudgment;
    return (
      <div className={cn(surfaceInset, "flex flex-col items-start gap-1 text-[13px] text-muted-foreground")}>
        <span className="font-medium text-foreground">{rejected ? "Review refused" : "No review"}</span>
        <p>
          {rejected
            ? "Checky wrote a review, and the write gate refused it. The finding stays with its measurements."
            : finding.notAnalysed
              ? "Nothing was analysed here, so there is nothing for Checky to review."
              : "Checky did not review this finding. The measurements stand on their own."}
        </p>
        {rejected ? <NoteLink repo={repo} id={rejected.id} /> : null}
      </div>
    );
  }

  const payload = judgment.payload;
  const verdict = text(payload.verdict);
  const confidence = text(payload.confidence);
  const evidence = (Array.isArray(payload.evidence) ? payload.evidence : []).filter(
    (item): item is Record<string, unknown> => typeof item === "object" && item !== null,
  );
  const verdictEntry = verdict ? (VERDICT[verdict] ?? { label: verdict, tone: "neutral" as const }) : null;
  const parts: { label: string; value: string }[] = [
    { label: "Claim", value: text(payload.claim) },
    { label: "Impact", value: text(payload.impact) },
    { label: "Action", value: text(payload.action) },
  ].filter((part) => part.value.length > 0);

  return (
    <ModelBlock
      source="llm"
      label="Interpretation and proposal"
      model={text(payload.model) || null}
      aside={
        <>
          {verdictEntry ? <Chip tone={verdictEntry.tone}>{verdictEntry.label}</Chip> : null}
          {confidence ? <span className="text-xs text-muted-foreground">confidence {confidence}</span> : null}
        </>
      }
    >
      {parts.length === 0 ? (
        <NoteLink repo={repo} id={judgment.id}>
          {judgment.summary}
        </NoteLink>
      ) : (
        <div className="flex max-w-[86ch] flex-col gap-3">
          {parts.map((part) => (
            <div key={part.label} className="flex flex-col gap-0.5">
              <span className="text-xs font-semibold text-muted-foreground">{part.label}</span>
              <p className="leading-relaxed [overflow-wrap:anywhere]">
                <CodeSpans text={part.value} />
              </p>
            </div>
          ))}
        </div>
      )}

      {verdict === "disputed" ? (
        <p className="text-[13px] text-muted-foreground">Checky disputes the finding. The rank stays: no model takes part in the order.</p>
      ) : null}
      {verdict === "needs_context" ? <p className="text-[13px] text-muted-foreground">Checky could not decide from the evidence he was given.</p> : null}

      {detail ? (
        <div className="flex flex-col gap-1.5 border-t border-border pt-2">
          <span className="text-xs font-semibold text-foreground">Cited evidence</span>
          {evidence.length === 0 ? (
            <p className="text-[13px] text-muted-foreground">The review cites no note.</p>
          ) : (
            <ul className="m-0 flex list-none flex-col gap-2 p-0">
              {evidence.map((item, index) => {
                const id = text(item.note);
                const cited = notes?.get(id);
                const quote = text(item.quote);
                return (
                  <li key={`${id}:${index}`} className="flex min-w-0 flex-col gap-1">
                    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5">
                      {cited ? (
                        <>
                          <LevelChip level={cited.level} />
                          <KindChip kind={cited.kind} />
                        </>
                      ) : null}
                      {id ? (
                        <NoteLink repo={repo} id={id}>
                          {cited?.summary || id}
                        </NoteLink>
                      ) : (
                        <span className="text-faint">no note id</span>
                      )}
                    </span>
                    {quote ? (
                      <blockquote className="m-0 overflow-x-auto rounded-sm bg-code-bg px-2.5 py-1.5 font-mono text-xs whitespace-pre text-code-fg" title="Quote from the cited note, checked word for word by the write gate">
                        {quote}
                      </blockquote>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      ) : null}

      <div className="flex justify-end">
        <NoteLink repo={repo} id={judgment.id} className="text-xs link-line">
          Open the judgment note
        </NoteLink>
      </div>
    </ModelBlock>
  );
}

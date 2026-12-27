import { AppLink } from "@/components/AppLink";
import { Chip, type ChipTone } from "@/components/Chip";
import { CodeSpans } from "@/components/CodeSpans";
import { Fold } from "@/components/Fold";
import { Mascot } from "@/components/Mascot";
import { MODEL_FRAME, ModelTag, modelTitle } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { cardTitle, subTitle } from "@/components/type";
import { capitalize } from "@/lib/detectors";
import type { Finding } from "@/lib/findings";
import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

import { plural, text } from "./words";

const VERDICT: Record<string, { label: string; tone: ChipTone; note?: string }> = {
  confirmed: { label: "Confirmed", tone: "neutral" },
  disputed: { label: "Disputed", tone: "danger", note: "Checky disputes the finding. The rank stays: no model takes part in the order." },
  needs_context: { label: "Needs context", tone: "warning", note: "Checky could not decide from the evidence he was given." },
};

/** The verdict of a review in words, for example "Needs context". Empty when there is none. */
export function verdictLabel(verdict: string): string {
  if (!verdict) return "";
  return VERDICT[verdict]?.label ?? capitalize(verdict.replace(/_/g, " "));
}

const numberText = (value: unknown): string => (typeof value === "number" ? value.toFixed(2) : "not set");

/** True when the rail has something a model wrote about this finding. */
export function hasModelContent(finding: Finding): boolean {
  return Boolean(finding.judgment || finding.rejectedJudgment || finding.triage);
}

function Part({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex flex-col gap-1">
      <h3 className={cn(subTitle, "text-llm")}>{label}</h3>
      <p className="leading-relaxed [overflow-wrap:anywhere]">
        <CodeSpans text={value} />
      </p>
    </div>
  );
}

function Evidence({ repo, judgment, notes }: { repo: string; judgment: Note; notes: ReadonlyMap<string, Note> }) {
  const evidence = (Array.isArray(judgment.payload.evidence) ? judgment.payload.evidence : []).filter(
    (item): item is Record<string, unknown> => typeof item === "object" && item !== null,
  );
  if (evidence.length === 0) return <p className="text-[13px] text-muted-foreground">The review cites no note.</p>;
  return (
    <Fold summary="Cited evidence" count={evidence.length}>
      <ul className="m-0 flex list-none flex-col gap-3 p-0">
        {evidence.map((item, index) => {
          const id = text(item.note);
          const quote = text(item.quote);
          return (
            <li key={`${id}:${index}`} className="flex min-w-0 flex-col gap-1">
              {id ? (
                <NoteLink repo={repo} id={id} className="text-[13px] [overflow-wrap:anywhere]">
                  {notes.get(id)?.summary || id}
                </NoteLink>
              ) : (
                <span className="text-[13px] text-faint">a note without id</span>
              )}
              {quote ? (
                <blockquote
                  className="m-0 overflow-x-auto rounded-md bg-code-bg px-3 py-2 font-mono text-xs whitespace-pre-wrap text-code-fg"
                  title="Quote from the cited note, checked word for word by the write gate"
                >
                  {quote}
                </blockquote>
              ) : null}
            </li>
          );
        })}
      </ul>
    </Fold>
  );
}

/**
 * The rail part "Checky's review", or "No review" with the reason, and the pre-sorting of the decision
 * model. Checky says everything here and a model wrote it, so it carries the model frame and Checky's mark.
 */
export function ModelSays({ repo, finding, notes, refused }: { repo: string; finding: Finding; notes: ReadonlyMap<string, Note>; refused: number }) {
  const { judgment, rejectedJudgment, triage } = finding;
  const payload = judgment?.payload ?? {};
  const verdict = text(payload.verdict);
  const entry = verdict ? (VERDICT[verdict] ?? { label: verdictLabel(verdict), tone: "neutral" as const }) : null;
  const confidence = text(payload.confidence);
  const parts = [
    { label: "Claim", value: text(payload.claim) },
    { label: "Impact", value: text(payload.impact) },
    { label: "Action", value: text(payload.action) },
  ].filter((part) => part.value.length > 0);
  const llm = Boolean(judgment || rejectedJudgment);

  return (
    <section
      id="interpretation"
      data-checky-box=""
      aria-labelledby="interpretation-heading"
      className={cn("flex min-w-0 scroll-mt-24 flex-col gap-4 rounded-r-lg px-5 py-4", MODEL_FRAME[llm ? "llm" : "decision_model"])}
    >
      {/* A review names Checky in its heading, so his face stands in for the mark; without one the mark stays. */}
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5" title={judgment ? modelTitle("llm", text(payload.model) || undefined) : undefined}>
        {judgment ? <Mascot still size={22} /> : null}
        <h2 id="interpretation-heading" className={cardTitle}>
          {judgment ? "Checky's review" : "No review"}
        </h2>
        {judgment ? null : <ModelTag type={llm ? "llm" : "decision_model"} />}
      </div>

      {judgment ? (
        <>
          {entry ? (
            <div className="flex flex-wrap items-center gap-2">
              {/* Checky walks to red and yellow badges on his own. A neutral tone keeps him away from a verdict. */}
              <Chip tone={entry.tone} data-checky-tone="same">
                {entry.label}
              </Chip>
              {entry.note ? <span className="text-[13px] text-muted-foreground">{entry.note}</span> : null}
            </div>
          ) : null}
          {parts.length > 0 ? (
            parts.map((part) => <Part key={part.label} label={part.label} value={part.value} />)
          ) : (
            <p className="leading-relaxed">{judgment.summary}</p>
          )}
          <div className="flex flex-col gap-2 border-t border-border pt-3 text-[13px]">
            {confidence ? <p className="text-llm">Confidence: {confidence}.</p> : null}
            <Evidence repo={repo} judgment={judgment} notes={notes} />
            <NoteLink repo={repo} id={judgment.id} className="text-[13px]">
              Open the review with its trace
            </NoteLink>
          </div>
        </>
      ) : rejectedJudgment ? (
        <div className="flex flex-col gap-1.5 text-[13px]">
          <p className="text-foreground">Checky wrote a review, and the write gate refused it. The finding stays with its measurements.</p>
          <NoteLink repo={repo} id={rejectedJudgment.id}>
            Open the refused review
          </NoteLink>
        </div>
      ) : (
        <p className="text-[13px] text-muted-foreground">
          <NoReview repo={repo} finding={finding} refused={refused} />
        </p>
      )}

      {judgment && !triage ? <p className="text-sm text-muted-foreground">No pre-sorting by the decision model for this finding.</p> : null}
      {triage ? (
        <div className={cn("flex flex-col gap-2", llm && "border-t border-border pt-3")}>
          <div className="flex flex-wrap items-center gap-2">
            <h3 className={subTitle}>Pre-sorting</h3>
            {llm ? <ModelTag type="decision_model" /> : null}
          </div>
          <dl className="m-0 grid grid-cols-[minmax(0,1fr)_max-content] gap-x-4 gap-y-1 text-[13px]">
            {[
              ["Plausible", numberText(triage.payload.plausible)],
              ["Severity", numberText(triage.payload.severity_score)],
              ["Confidence of the severity", numberText(triage.payload.severity_confidence)],
            ].map(([label, value]) => (
              <div key={label} className="col-span-full grid grid-cols-subgrid">
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="m-0 text-right font-mono tabular-nums">{value}</dd>
              </div>
            ))}
          </dl>
          <NoteLink repo={repo} id={triage.id} className="text-[13px]">
            Open the pre-sorting with its trace
          </NoteLink>
        </div>
      ) : null}
    </section>
  );
}

/** Why there is no review: nothing analysed, or no model ran, and what the export knows about refused reviews. */
export function NoReview({ repo, finding, refused }: { repo: string; finding: Finding; refused: number }) {
  if (finding.notAnalysed) return <>Nothing was analysed here, so there is nothing for Checky to review.</>;
  return (
    <>
      Checky did not review this finding. The measurements stand on their own.
      {refused > 0 ? (
        <>
          {" "}
          The write gate refused {plural(refused, "review", "reviews")} of this snapshot. The export does not say which findings they were about.{" "}
          <AppLink href={`/${encodeURIComponent(repo)}/runs`}>Runs and cost</AppLink>
        </>
      ) : null}
    </>
  );
}

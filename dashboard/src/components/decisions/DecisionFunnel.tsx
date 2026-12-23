import { Panel } from "@/components/Panel";
import { subTitle } from "@/components/type";
import { decisionFunnel, funnelSentence, kindBars, kindSentence } from "@/lib/decisionFunnel";
import type { Coverage, Decision } from "@/lib/decisions";
import { formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";

interface DecisionFunnelProps {
  /** The adr.coverage note. Without it, or when it counts no change, nothing is drawn. */
  coverage: Coverage | null;
  /** Every decision note, restated drafts included, as adr.coverage counts them: the confirmed ones and the kinds are counted from them. */
  decisions: readonly Pick<Decision, "origin" | "kind">[];
}

// As in the history chart: a counted bar is blue, a count of drafts is hollow, dashed and amber, because Checky
// wrote those drafts with a model (docs/adr/0109).
const SOLID = "bg-chart-1";
const DRAFT = "border border-dashed border-llm-strong bg-llm-bg";

function Bar({ value, max, draft }: { value: number; max: number; draft: boolean }) {
  const share = max > 0 ? Math.min(1, Math.max(0, value / max)) : 0;
  return (
    <span aria-hidden="true" className="block h-2 overflow-hidden rounded-full bg-muted">
      {value > 0 ? <i className={cn("block h-full min-w-1 rounded-full", draft ? DRAFT : SOLID)} style={{ width: `${(share * 100).toFixed(2)}%` }} /> : null}
    </span>
  );
}

/**
 * From the changes of the history to the decisions: how many changes a model's first sort passed on, how many
 * a decision cites, how many decisions were written from them and how many a person confirmed, all on one
 * scale. Beside it the decisions by kind. Every number is counted; the sort and the drafts are model work.
 */
export function DecisionFunnel({ coverage, decisions }: DecisionFunnelProps) {
  const funnel = decisionFunnel(coverage?.note.payload, decisions.filter((decision) => decision.origin === "confirmed").length);
  if (!coverage || !funnel) return null;
  const kinds = kindBars(decisions.map((decision) => decision.kind));
  const since = coverage.since;
  const steps = funnelSentence(funnel);
  const byKind = kinds.length > 0 ? kindSentence(kinds) : "";
  const kindMax = Math.max(0, ...kinds.map((bar) => bar.count));
  const open = [
    funnel.unsorted > 0 ? `${formatInt(funnel.unsorted)} changes are not sorted yet` : "",
    funnel.waiting > 0 ? `${formatInt(funnel.waiting)} passed-on changes still wait for the closer reading` : "",
  ].filter(Boolean);
  return (
    <Panel
      title="From changes to decisions"
      description={since ? `Counted from the history since ${since}` : "Counted from the history"}
      info="A model sorts every change of the history first and passes on the ones that may hold an architecture decision. A larger model reads those closely and writes draft decisions from them. A draft is a decision of the team only once a person confirms it. The numbers here are counts of that work, not model text."
      data-checky-sources={coverage.note.id}
    >
      <div className={cn("grid min-w-0 gap-x-10 gap-y-6", kinds.length > 0 && "lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]")}>
        <figure className="m-0 flex min-w-0 flex-col gap-2" data-checky-data={steps}>
          <figcaption className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
            <h3 className={subTitle}>Each step on one scale</h3>
            <span className="inline-flex items-center gap-1.5 text-xs whitespace-nowrap text-muted-foreground" title="Checky wrote these drafts with a model, from the history.">
              <i className={cn("size-2.5 rounded-sm", DRAFT)} />
              drafts by Checky
            </span>
          </figcaption>
          <ol className="m-0 flex list-none flex-col gap-2.5 p-0" role="img" aria-label={`From changes to decisions: ${steps}`}>
            {funnel.steps.map((step) => (
              <li key={step.id} className="flex min-w-0 flex-col gap-1">
                <span className="flex flex-wrap items-baseline justify-between gap-x-3 text-[13px]">
                  <span className="min-w-0">
                    <b className="font-semibold text-foreground tabular-nums">{formatInt(step.value)}</b> <span className="text-muted-foreground">{step.label}</span>
                  </span>
                  {step.share ? <span className="text-xs whitespace-nowrap text-faint tabular-nums">{step.share}</span> : null}
                </span>
                <Bar value={step.value} max={funnel.max} draft={step.draft} />
              </li>
            ))}
          </ol>
          {open.length > 0 ? <p className="m-0 text-xs text-muted-foreground">{open.join(". ")}.</p> : null}
        </figure>

        {kinds.length > 0 ? (
          <figure className="m-0 flex min-w-0 flex-col gap-2" data-checky-data={byKind}>
            <figcaption className="flex flex-col gap-0.5">
              <h3 className={subTitle}>Decisions by kind</h3>
              <span className="text-xs text-muted-foreground">The kind a model gave each decision</span>
            </figcaption>
            <ul className="m-0 flex list-none flex-col gap-2.5 p-0" role="img" aria-label={byKind}>
              {kinds.map((bar) => (
                <li key={bar.kind} className="grid min-w-0 grid-cols-[minmax(0,7rem)_minmax(2rem,1fr)_auto] items-center gap-x-2.5 text-[13px]">
                  <span className="truncate text-muted-foreground">{bar.kind}</span>
                  <Bar value={bar.count} max={kindMax} draft={false} />
                  <span className="font-medium text-foreground tabular-nums">{formatInt(bar.count)}</span>
                </li>
              ))}
            </ul>
          </figure>
        ) : null}
      </div>
    </Panel>
  );
}

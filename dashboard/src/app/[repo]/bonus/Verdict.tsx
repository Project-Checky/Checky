import { NoteLink } from "@/components/NoteLink";
import { RESULT_LINK } from "@/components/ResultCard";
import { surface, surfacePad } from "@/components/surface";
import { cardTitle, sectionTitle } from "@/components/type";
import { Badge } from "@/components/ui/badge";
import { ToneBadge } from "@/components/views/ToneBadge";
import { sourcesAttr } from "@/lib/checkySources";
import { formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { Ledger } from "@/lib/verdict";

import { plural } from "./numbers";
import { FOOTNOTE } from "./parts";
import type { Counts } from "./Structure";

interface NoVerdictProps {
  repo: string;
  month: string;
  pairLabel: string | null;
  /** The ledger of the report's pair when its note exists but measured nothing. */
  ledger: Ledger | null;
  /** The drift counts of the pair, offered as the evidence the export does hold. Null without a pair. */
  counts: Counts | null;
  /** Why the periods are not compared, or empty when they are. */
  notComparable: string;
  /** The id of the cohort report the page is drawn from. */
  report: string;
}

/**
 * The answer to "better or worse?" when the export holds none: says so, names the command that writes
 * verdict.balance, and shows the measured directions of the drift as what there is. It computes no verdict:
 * a count of directions does not weigh one measure against another. It keeps the frame of the verdict ledger
 * (question and answer on the left, the measured rows on the right), so both states read as the same card.
 */
export function NoVerdict({ repo, month, pairLabel, ledger, counts, notComparable, report }: NoVerdictProps) {
  const worse = counts?.direction("worse") ?? 0;
  const better = counts?.direction("better") ?? 0;
  const total = counts?.total ?? 0;
  const evidence = counts !== null && total > 0 && notComparable === "";
  const rows = ledger?.rows.length ?? 0;
  const question = `Better or worse than before ${month}?`;
  return (
    <section
      id="verdict"
      data-checky-target="verdict"
      data-checky-box=""
      data-checky-title={question}
      data-checky-sources={sourcesAttr(ledger?.note.id, report)}
      aria-labelledby="no-verdict-title"
      className={cn(surface, surfacePad, "grid min-w-0 scroll-mt-24 gap-x-8 gap-y-4 lg:grid-cols-12")}
    >
      {/* The right padding keeps the top right corner free for Checky, as on the ledger. */}
      <header className="flex min-w-0 flex-col gap-1.5 pr-[70px] lg:col-span-4 lg:pr-0">
        <h3 id="no-verdict-title" className="flex flex-col gap-1">
          <span className={cardTitle}>{question}</span>
          {/* Muted, as the ledger draws a value that was not compared. It is a statement, not a figure, so it takes a heading size. */}
          <span className={cn(sectionTitle, "text-muted-foreground")}>No answer.</span>
        </h3>
        <p className="text-sm text-muted-foreground">{ledger ? "The verdict note of this pair compared none of its measures." : "This export holds no verdict."}</p>
        {ledger ? (
          <div className="mt-1.5">
            <NoteLink repo={repo} id={ledger.note.id} className={RESULT_LINK} title="Open the verdict.balance note with its trace">
              Source note
            </NoteLink>
          </div>
        ) : null}
      </header>

      <div className="flex min-w-0 flex-col gap-3 lg:col-span-8">
        <p className="text-sm leading-snug text-pretty text-foreground">
          {ledger ? (
            <>
              The <span className="font-mono text-[13px]">verdict.balance</span> note of {pairLabel ?? "this pair"} compared none of its {formatInt(rows)} measures, so it gives no answer. Each
              measure says why in the{" "}
              <NoteLink repo={repo} id={ledger.note.id} title="Open the verdict.balance note with its trace">
                note
              </NoteLink>
              .
            </>
          ) : (
            <>
              This export holds no <span className="font-mono text-[13px]">verdict.balance</span> note for {pairLabel ?? "the pair of this report"}, so the page gives no answer.{" "}
              <code className="rounded-md bg-code-bg px-1.5 py-0.5 font-mono text-xs whitespace-nowrap text-code-fg">checky run {repo}</code> writes it.
            </>
          )}
        </p>
        {evidence ? (
          <div className="flex flex-col" data-checky-data={`no verdict; drift of ${pairLabel}: ${formatInt(worse)} worse, ${formatInt(better)} better of ${formatInt(total)}`}>
            <span className="pb-1.5 text-xs text-muted-foreground">What the export does measure</span>
            <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 border-t border-border py-2.5">
              <span className="text-sm leading-snug text-foreground">
                Drift of {pairLabel}
                <span className="text-xs text-muted-foreground"> · {plural(total, "difference", "differences")}</span>
              </span>
              <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
                <ToneBadge tone="red" data-checky-tone="worse">
                  {formatInt(worse)} worse
                </ToneBadge>
                <ToneBadge tone="green" data-checky-tone="better">
                  {formatInt(better)} better
                </ToneBadge>
                <Badge variant="det" title="drift.diff set the direction of every difference from the two snapshots">
                  deterministic
                </Badge>
              </span>
            </div>
            <p className={FOOTNOTE}>
              A count of directions, not a verdict: it does not weigh one measure against another. The rest are just different. <a href="#drift">See the drift</a>
            </p>
          </div>
        ) : counts !== null && notComparable ? (
          <p className={FOOTNOTE}>The drift counts are not offered as evidence here: {notComparable}.</p>
        ) : null}
      </div>
    </section>
  );
}

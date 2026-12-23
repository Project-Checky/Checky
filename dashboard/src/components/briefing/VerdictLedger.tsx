import { AppLink } from "@/components/AppLink";
import { VerdictChip } from "@/components/DriftMarks";
import { ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { RESULT_LINK } from "@/components/ResultCard";
import { surface, surfacePad } from "@/components/surface";
import { statValue } from "@/components/Tiles";
import { cardTitle } from "@/components/type";
import { Badge } from "@/components/ui/badge";
import { getManifest, getNoteIndex, getNotes } from "@/lib/board";
import { joinClauses } from "@/lib/chartSummary";
import { VERDICT_LABEL } from "@/lib/drift";
import { formatInt, formatPercent } from "@/lib/format";
import { rec, str } from "@/lib/payload";
import { answer, columnHead, formatValue, ledgerLinks, pickBalance, question, sharedReason, STATUS_WORD, subLine, toLedger, unitLine, valueTitle, type Ledger, type LedgerLinks, type LedgerRow, type LedgerValue, type RowStatus } from "@/lib/verdict";
import { cn } from "@/lib/utils";

const PILL: Record<RowStatus, "success" | "neutral" | "warning" | "outline"> = {
  better: "success",
  same: "neutral",
  worse: "warning",
  not_comparable: "outline",
  not_measured: "outline",
};

/** The tone Checky reads from a status pill (docs/adr/0302). A row that was not compared states none. */
const CHECKY_TONE: Partial<Record<RowStatus, string>> = { better: "better", same: "same", worse: "worse" };

function Value({ row, side, loc, at, head, first }: { row: LedgerRow; side: LedgerValue; loc: number | null; at: string; head: string; first: boolean }) {
  return (
    <>
      {/* A phone stacks the values under the label, far from the column heads, so each value carries its date. */}
      <span className="block text-[11px] leading-tight font-normal text-muted-foreground sm:hidden" aria-hidden="true">
        {head}
      </span>
      <span className="sr-only">{first ? "from " : " to "}</span>
      {side.value === null ? (
        <span className="sr-only">not measured</span>
      ) : (
        <span title={valueTitle(row.basis, side, loc, at)}>
          {side.atLeast ? <span className="text-xs font-normal text-muted-foreground">at least </span> : null}
          {formatValue(row.basis, side.value)}
        </span>
      )}
    </>
  );
}

const CELL = "text-right text-sm leading-snug font-semibold whitespace-nowrap text-foreground tabular-nums";

interface RowProps {
  repo: string;
  row: LedgerRow;
  ledger: Ledger;
  links: LedgerLinks;
  known: { has(id: string): boolean };
  /** The reason is shown once under the headline, so the row does not repeat it. */
  reasonShown: boolean;
  heads: { from: string; to: string };
}

function Row({ repo, row, ledger, links, known, reasonShown, heads }: RowProps) {
  const unit = unitLine(row);
  const fromAt = row.id === "files_per_change" ? "before the cutoff" : `${ledger.from.label || "the start"} (${ledger.from.date})`;
  const toAt = row.id === "files_per_change" ? "from the cutoff on" : `${ledger.to.label || "the end"} (${ledger.to.date})`;
  const open = row.status === "not_comparable" || row.status === "not_measured";
  const empty = row.from.value === null && row.to.value === null;
  const pillTitle = open
    ? row.reason || undefined
    : row.status === "same" && ledger.sameBand !== null
      ? `Within ${formatPercent(ledger.sameBand)} of the earlier value`
      : `${row.good === "lower" ? "Lower" : "Higher"} is better`;
  return (
    <div role="row" data-ledger-row={row.id} className="col-span-4 grid grid-cols-subgrid items-start gap-y-1 border-t border-border py-2.5">
      <div role="rowheader" className="col-span-4 flex min-w-0 flex-col gap-0.5 sm:col-span-1">
        <span className="text-sm leading-snug [overflow-wrap:anywhere]">
          {links.findings ? (
            <AppLink href={links.findings} className="text-foreground no-underline hover:text-primary hover:underline" title="Open the findings behind this count">
              {row.label}
              <span className="text-primary" aria-hidden="true">
                {" ›"}
              </span>
            </AppLink>
          ) : (
            row.label
          )}
          {unit ? <span className="text-xs text-muted-foreground"> · {unit}</span> : null}
          {links.compare ? (
            <>
              <span className="text-xs text-muted-foreground"> · </span>
              <AppLink href={links.compare} className="text-xs link-line">
                compare the periods
              </AppLink>
            </>
          ) : null}
        </span>
        {open && row.reason && !reasonShown ? <span className="text-xs text-muted-foreground">{row.reason}</span> : null}
        {row.verdicts.length > 0 ? (
          <ul className="m-0 mt-0.5 flex list-none flex-col gap-1 p-0" aria-label="Verdicts of the decision model">
            {row.verdicts.map((entry) => {
              const chip = <VerdictChip value={entry.verdict} label={VERDICT_LABEL[entry.verdict] ?? entry.verdict} />;
              return (
                // The title hangs under itself, not under the chip, however long the chip's word is.
                <li key={`${entry.note}|${entry.driftItem}`} className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-2 text-xs">
                  {entry.note && known.has(entry.note) ? (
                    <NoteLink repo={repo} id={entry.note} title="Open the verdict of the decision model with its basis">
                      {chip}
                    </NoteLink>
                  ) : (
                    chip
                  )}
                  {entry.driftItem && known.has(entry.driftItem) ? (
                    <NoteLink repo={repo} id={entry.driftItem} className="min-w-0 text-muted-foreground [overflow-wrap:anywhere] hover:text-primary" title="Open the drift item">
                      {entry.title || "drift item"}
                    </NoteLink>
                  ) : (
                    <span className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{entry.title}</span>
                  )}
                </li>
              );
            })}
          </ul>
        ) : null}
      </div>
      {/* Values that were not compared stay quiet, so they do not read as a step. A row with no value leaves both cells to the pill. */}
      <div role="cell" className={cn(CELL, "max-sm:col-start-2", open && "font-normal text-muted-foreground")}>
        {empty ? <span className="sr-only">not measured</span> : <Value row={row} side={row.from} loc={ledger.loc.from} at={fromAt} head={heads.from} first />}
      </div>
      <div role="cell" className={cn(CELL, open && "font-normal text-muted-foreground")}>
        {empty ? (
          <span className="sr-only">not measured</span>
        ) : (
          <span className="inline-flex items-end gap-1">
            <span className="font-normal text-muted-foreground" aria-hidden="true">
              →
            </span>
            <span>
              <Value row={row} side={row.to} loc={ledger.loc.to} at={toAt} head={heads.to} first={false} />
            </span>
          </span>
        )}
      </div>
      <div role="cell" className="flex justify-end max-sm:self-end">
        <Badge variant={PILL[row.status]} data-checky-tone={CHECKY_TONE[row.status]} className={cn("w-full min-w-[3.25rem]", open && "text-muted-foreground")} title={pillTitle}>
          {STATUS_WORD[row.status]}
        </Badge>
      </div>
    </div>
  );
}

/**
 * The project now against before, in one card: the answer, the counts behind it, and one row per measure
 * from the verdict.balance note. The card words the note and computes nothing. Without the note it renders
 * nothing, so an older export shows the page as before. The top right corner stays free of links for Checky.
 */
export async function VerdictLedger({ repo, className }: { repo: string; className?: string }) {
  const notes = await getNotes(repo, "verdict.balance");
  const ledger = toLedger(pickBalance(notes));
  if (!ledger) return null;
  const [manifest, known, ranked] = await Promise.all([getManifest(repo), getNoteIndex(repo), getNotes(repo, "finding.ranked")]);
  // Only the findings of head: the link opens the findings page, which shows head.
  const headFrame = `snap:${ledger.to.commit.slice(0, 12)}`;
  const detectors = new Set(ranked.filter((note) => note.frame === headFrame).map((note) => str(rec(note.payload).detector)).filter(Boolean));
  const name = manifest?.display_name || repo;
  const kinds = manifest?.kinds ?? {};
  const heads = { from: columnHead(ledger.from), to: columnHead(ledger.to) };
  const said = answer(ledger.verdict, ledger.counts);
  const shared = sharedReason(ledger.rows);
  const links = new Map(ledger.rows.map((row) => [row.id, ledgerLinks(repo, row, kinds, detectors)]));
  const modelSays = ledger.rows.some((row) => row.verdicts.length > 0);
  const perKloc = ledger.rows.some((row) => row.basis === "per_kloc" && (row.from.value !== null || row.to.value !== null));
  const footnote = [
    perKloc && ledger.loc.from !== null && ledger.loc.to !== null ? `The code went from ${formatInt(ledger.loc.from)} to ${formatInt(ledger.loc.to)} lines, so counts are per 1,000 lines.` : "",
    [...links.values()].some((entry) => entry.findings) ? "A measure marked › opens the findings behind its count." : "",
  ].filter(Boolean);

  // What Checky reads of the table: the worse rows with their two values first, then the better ones, then the rest counted.
  const step = (row: LedgerRow) => `${row.label} ${formatValue(row.basis, row.from.value) || "none"} to ${formatValue(row.basis, row.to.value) || "none"}${row.basis === "per_kloc" ? " per 1,000 lines" : ""}`;
  const of = (status: RowStatus) => ledger.rows.filter((row) => row.status === status);
  const data = joinClauses([
    of("worse").length > 0 ? `worse: ${of("worse").map(step).join(", ")}` : "nothing worse",
    of("better").length > 0 ? `better: ${of("better").map(step).join(", ")}` : "",
    of("same").length > 0 ? `${of("same").length} the same` : "",
    of("not_comparable").length + of("not_measured").length > 0 ? `${of("not_comparable").length + of("not_measured").length} not compared` : "",
  ]);

  return (
    <section
      data-checky-target="ledger"
      data-checky-data={data}
      aria-labelledby="verdict-ledger-title"
      className={cn("briefing-in grid min-w-0 gap-x-8 gap-y-4 lg:grid-cols-12", surface, surfacePad, className)}
    >
      <header className="flex min-w-0 flex-col gap-1.5 pr-[70px] lg:col-span-4 lg:pr-0">
        <h2 id="verdict-ledger-title" className="flex flex-col gap-1">
          <span className={cn(cardTitle, "[overflow-wrap:anywhere]")}>{question(name, ledger.from)}</span>
          <span className="flex flex-wrap items-baseline gap-x-2" data-ledger-verdict={ledger.verdict}>
            <span className={statValue}>{said.word}</span>
            {said.rest ? <span className="text-base font-semibold">{said.rest}</span> : null}
          </span>
        </h2>
        <p className="text-sm text-muted-foreground">{subLine(ledger)}</p>
        {shared ? <p className="text-sm text-foreground">{shared}</p> : null}
        <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <NoteLink repo={repo} id={ledger.note.id} className={RESULT_LINK} title="Open the verdict.balance note with its trace">
            Source note
          </NoteLink>
          <Badge variant="det" title="The program counted every row and set its status from the two snapshots">
            deterministic
          </Badge>
          {modelSays ? (
            <ModelTag
              type="decision_model"
              note="verdicts on the worse rows"
              title="The verdicts under the worse rows are the decision model's reading of the changes and decisions. The counts are not"
            />
          ) : null}
        </div>
      </header>

      <div className="flex min-w-0 flex-col gap-2.5 lg:col-span-8">
        <div role="table" aria-label={`Measures in ${heads.from} and ${heads.to}`} className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto_auto_auto] gap-x-4 lg:gap-x-6">
          <div role="row" className="col-span-4 grid grid-cols-subgrid pb-1.5 text-xs text-muted-foreground max-sm:sr-only">
            <span role="columnheader">Measure</span>
            <span role="columnheader" className="text-right" title={`${ledger.from.label} · ${ledger.from.date}`}>
              {heads.from}
            </span>
            <span role="columnheader" className="text-right" title={`${ledger.to.label} · ${ledger.to.date}`}>
              {heads.to}
            </span>
            <span role="columnheader" className="sr-only">
              Status
            </span>
          </div>
          {ledger.rows.map((row) => (
            <Row key={row.id} repo={repo} row={row} ledger={ledger} links={links.get(row.id) ?? { findings: null, compare: null }} known={known} reasonShown={shared !== ""} heads={heads} />
          ))}
        </div>
        {footnote.length > 0 ? <p className="border-t border-dashed border-border pt-2.5 text-xs text-faint">{footnote.join(" ")}</p> : null}
      </div>
    </section>
  );
}

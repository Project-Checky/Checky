import { Mascot } from "@/components/Mascot";
import { surface, surfaceInset, surfacePad } from "@/components/surface";
import { cardTitle } from "@/components/type";
import { shortDay, unitFor, type Candidate, type Facts } from "@/lib/today";
import { cn } from "@/lib/utils";

import { TrendRow } from "./TrendRow";
import { formatCount, typeName } from "./words";

/** The structure lines of the facts, in the order of the strip. */
const LINES: readonly { id: string; label: string }[] = [
  { id: "repo.module_edges", label: "Dependencies between modules" },
  { id: "modules_in_cycle", label: "Modules in a cycle" },
  { id: "repo.file_cycle_count", label: "File cycles" },
  { id: "repo.files", label: "Files" },
];

/** One compact row per candidate: its type, its measured sentence, and its number with the unit. */
function Rows({ candidates }: { candidates: readonly Candidate[] }) {
  return (
    <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
      {candidates.map((candidate, index) => (
        <li key={`${candidate.type}:${index}`} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 py-2 first:pt-0 last:pb-0">
          <span className="min-w-0 [overflow-wrap:anywhere]">
            <span className="mr-2 text-[13px] text-muted-foreground">{typeName(candidate.type)}</span>
            {candidate.title}
          </span>
          {candidate.value !== null ? (
            <span className="ml-auto shrink-0 font-semibold whitespace-nowrap text-foreground tabular-nums">
              {formatCount(candidate.value)}
              <span className="font-normal text-muted-foreground">
                {candidate.of !== null ? ` of ${formatCount(candidate.of)}` : ""}
                {candidate.unit ? ` ${unitFor(candidate.unit, candidate.of ?? candidate.value)}` : ""}
              </span>
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

interface UsualStripProps {
  facts: Facts;
  /** The candidates without a tile that the facts measured as unusual, in the order of the facts. */
  news: readonly Candidate[];
  /** The candidates without a tile that are not unusual, in the order of the facts. */
  usual: readonly Candidate[];
  className?: string;
}

/**
 * What the tiles do not show: the news that got no tile, the candidates and standing facts within the usual
 * range, the structure over the last 14 days, and what Checky does not watch yet. Each part has its own
 * heading, so a value that was measured as unusual, or a structure line that rose, never stands under
 * "Within the usual range".
 */
export function UsualStrip({ facts, news, usual, className }: UsualStripProps) {
  const lines = LINES.flatMap((line) => {
    const points = facts.lines[line.id] ?? [];
    const last = points.at(-1);
    return last ? [{ ...line, points, last }] : [];
  });

  return (
    <section data-checky-target="usual" data-checky-sources={facts.note.id} className={cn("flex min-w-0 flex-col gap-4", surface, surfacePad, className)}>
      {news.length > 0 ? (
        <div className="flex min-w-0 flex-col gap-3">
          <h2 className={cardTitle}>More news, not in a tile</h2>
          <Rows candidates={news} />
        </div>
      ) : null}

      {usual.length > 0 || facts.known.length > 0 ? (
        <div className="flex min-w-0 flex-col gap-3">
          <h2 className={cardTitle}>Within the usual range</h2>
          {usual.length > 0 ? <Rows candidates={usual} /> : null}
          {facts.known.length > 0 ? (
            <ul className="m-0 flex list-none flex-col gap-1 p-0 text-[13px] text-muted-foreground">
              {facts.known.map((sentence) => (
                <li key={sentence}>{sentence}</li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      {lines.length > 0 ? (
        <div className="flex min-w-0 flex-col gap-1">
          <h2 className={cardTitle}>
            The structure from {shortDay(lines[0]!.points[0]!.date)} to {shortDay(lines[0]!.last.date)}
            <span className="ml-2 text-[13px] font-normal text-muted-foreground">first and last value</span>
          </h2>
          <ul className="m-0 grid list-none p-0 lg:grid-cols-2 lg:gap-x-10">
            {lines.map((line) => (
              <li key={line.id} className="min-w-0 border-t border-border">
                <TrendRow metric={line.id} label={line.label} points={line.points} />
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <div className={cn("flex items-center gap-3 text-[13px] text-muted-foreground", surfaceInset)}>
        <Mascot mood="sleepy" size={28} still />
        <p>
          <span className="font-semibold">Operations · coming soon</span>
          <span className="max-sm:block sm:ml-2">I watch the code, not the running platform yet.</span>
        </p>
      </div>
    </section>
  );
}

import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { compact } from "@/components/OverTime";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { niceTicks } from "@/components/views/values";
import { getNotes } from "@/lib/board";
import { fileMix, mixSummary, ratioSentence, ratioText, ROLE_WORDS, rolesPresent, stack, testRatio, type MixPoint, type Role } from "@/lib/fileMix";
import { formatDate, formatInt } from "@/lib/format";

// The size of the charts next to it (components/OverTime.tsx), so the labels render at the same size.
const SIZE = { width: 300, height: 170 };
const MARGIN = { top: 12, right: 14, bottom: 36, left: 44 };
const PLOT = { width: SIZE.width - MARGIN.left - MARGIN.right, height: SIZE.height - MARGIN.top - MARGIN.bottom };

// Data marks are blue (chart-1) for the code and the tests, grey for the rest. Spelled out so Tailwind sees every class.
const FILL: Record<Role, string> = {
  production: "fill-chart-1",
  test: "fill-chart-1/45",
  generated: "fill-chart-5/70",
  other: "fill-chart-5/30",
};
const SWATCH: Record<Role, string> = {
  production: "bg-chart-1",
  test: "bg-chart-1/45",
  generated: "bg-chart-5/70",
  other: "bg-chart-5/30",
};

function monthYear(time: number): string {
  return new Date(time).toLocaleString("en-US", { month: "short", year: "numeric", timeZone: "UTC" });
}

function hoverText(point: MixPoint, roles: readonly Role[]): string {
  const parts = roles.map((role) => `${ROLE_WORDS[role]} ${point.counts[role] === null ? "none" : formatInt(point.counts[role] ?? 0)}`);
  return `${formatDate(point.date)}: ${parts.join(", ")}`;
}

/**
 * The files of the repository by role at every snapshot, as stacked areas on the time axis of the repo
 * metrics, with the test files per production file at the first and the newest snapshot. Draws nothing
 * when the export has no repo.snapshot note with by_role.
 */
export async function FileMix({ repo }: { repo: string }) {
  const points = fileMix(await getNotes(repo, "repo.snapshot"));
  const first = points[0];
  const last = points.at(-1);
  if (!first || !last || points.length < 2) return null;
  const roles = rolesPresent(points);
  const bands = stack(points, roles);

  const times = points.map((point) => Date.parse(point.date));
  const min = Math.min(...times);
  const max = Math.max(...times);
  const x = (time: number) => (max === min ? MARGIN.left + PLOT.width / 2 : MARGIN.left + ((time - min) / (max - min)) * PLOT.width);
  const ticks = niceTicks(0, Math.max(...points.map((point) => point.total)), 3);
  const yMax = ticks.at(-1) ?? 1;
  const y = (value: number) => MARGIN.top + PLOT.height - (value / (yMax || 1)) * PLOT.height;
  const bottom = MARGIN.top + PLOT.height;
  const years: number[] = [];
  for (let year = new Date(min).getUTCFullYear() + 1; Date.UTC(year, 0, 1) <= max; year++) years.push(year);
  const xs = times.map(x);

  const area = (edges: { low: number; high: number }[]) => {
    const top = edges.map((edge, index) => `${index === 0 ? "M" : "L"}${(xs[index] ?? 0).toFixed(1)},${y(edge.high).toFixed(1)}`);
    const back = edges.map((edge, index) => `L${(xs[index] ?? 0).toFixed(1)},${y(edge.low).toFixed(1)}`).reverse();
    return `${top.join(" ")} ${back.join(" ")} Z`;
  };

  const sentence = ratioSentence(points, formatDate);
  const from = testRatio(first);
  const to = testRatio(last);
  const newest = roles.map((role) => `${ROLE_WORDS[role].toLowerCase()} ${formatInt(last.counts[role] ?? 0)}`).join(", ");

  return (
    <div className="flex min-w-0 flex-col gap-4 border-t border-border pt-4">
      <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,13rem),1fr))] gap-x-6 gap-y-5">
        <figure className="m-0 flex min-w-0 flex-col gap-1" data-checky-data={mixSummary(points, formatDate)}>
          <figcaption className="flex flex-wrap items-baseline gap-x-2">
            <span className="basis-full text-[13px] text-muted-foreground">Files by role</span>
            <span className="text-lg font-semibold text-foreground tabular-nums">{formatInt(last.total)}</span>
            {from !== null && to !== null ? (
              <span className="text-xs text-muted-foreground">
                {ratioText(from)} to {ratioText(to)} test files per production file
              </span>
            ) : null}
          </figcaption>
          <svg
            className="block h-auto w-full overflow-visible"
            viewBox={`0 0 ${SIZE.width} ${SIZE.height}`}
            role="img"
            aria-label={`Files by role at ${points.length} snapshots from ${formatDate(first.date)} to ${formatDate(last.date)}: ${formatInt(first.total)} files at first, ${formatInt(last.total)} at the newest, ${newest}`}
          >
            {ticks.map((tick) => (
              <g key={tick}>
                <line className="stroke-border" x1={MARGIN.left} x2={SIZE.width - MARGIN.right} y1={y(tick)} y2={y(tick)} />
                <text className="fill-muted-foreground text-[11px] tabular-nums" x={MARGIN.left - 7} y={y(tick) + 3.5} textAnchor="end">
                  {compact(tick)}
                </text>
              </g>
            ))}
            {bands.map((band) => (
              <path key={band.role} className={FILL[band.role]} d={area(band.edges)} />
            ))}
            {years.map((year) => {
              const at = x(Date.UTC(year, 0, 1));
              return (
                <g key={year}>
                  <line className="stroke-border-strong" x1={at} x2={at} y1={bottom} y2={bottom + 4} />
                  <text className="fill-muted-foreground text-[11px] tabular-nums" x={at} y={bottom + 14} textAnchor="middle">
                    {year}
                  </text>
                </g>
              );
            })}
            <text className="fill-muted-foreground text-[11px] tabular-nums" x={xs[0] ?? MARGIN.left} y={SIZE.height - 4} textAnchor="start">
              {`from ${monthYear(min)}`}
            </text>
            {/* One strip per snapshot, from halfway to the one before to halfway to the one after, holds its numbers. */}
            {points.map((point, index) => {
              const at = xs[index] ?? 0;
              const left = index === 0 ? at - 4 : (at + (xs[index - 1] ?? at)) / 2;
              const right = index === points.length - 1 ? at + 4 : (at + (xs[index + 1] ?? at)) / 2;
              return (
                <rect key={point.noteId} className="fill-transparent hover:fill-foreground/10" x={left} y={MARGIN.top} width={Math.max(1, right - left)} height={PLOT.height}>
                  <title>{hoverText(point, roles)}</title>
                </rect>
              );
            })}
          </svg>
        </figure>
        <div className="flex min-w-0 flex-col gap-2 text-xs text-muted-foreground">
          <p className="m-0 flex flex-wrap gap-x-5 gap-y-1 [&>span]:inline-flex [&>span]:items-center [&>span]:gap-2">
            {[...roles].reverse().map((role) => (
              <span key={role}>
                <i className={`block size-3 rounded-sm ${SWATCH[role]}`} />
                {ROLE_WORDS[role]} files
              </span>
            ))}
          </p>
          {sentence ? <p className="m-0 text-[13px] text-foreground">{sentence}</p> : null}
          <p className="m-0">Counted in the file tree of each snapshot.{roles.includes("generated") && first.counts.generated === null ? " Old snapshots have no count of generated files." : ""}</p>
        </div>
      </div>
      <Fold summary="Show the data" count={points.length} className="text-[13px]" contentClassName="mt-2">
        <Table className="text-[13px]">
          <TableHeader>
            <TableRow>
              <TableHead scope="col" className="pl-0">
                Snapshot
              </TableHead>
              {roles.map((role) => (
                <TableHead key={role} scope="col" className="text-right">
                  {ROLE_WORDS[role]}
                </TableHead>
              ))}
              <TableHead scope="col" className="text-right">
                All files
              </TableHead>
              <TableHead scope="col" className="pr-0 text-right">
                Test per production
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {points.map((point) => {
              const ratio = testRatio(point);
              return (
                <TableRow key={point.noteId}>
                  <TableCell className="pl-0 tabular-nums">
                    <NoteLink repo={repo} id={point.noteId} title="Open the snapshot note with its trace">
                      {formatDate(point.date)}
                    </NoteLink>
                  </TableCell>
                  {roles.map((role) => (
                    <TableCell key={role} className="text-right tabular-nums">
                      {point.counts[role] === null ? <span className="text-faint">none</span> : formatInt(point.counts[role] ?? 0)}
                    </TableCell>
                  ))}
                  <TableCell className="text-right tabular-nums">{formatInt(point.total)}</TableCell>
                  <TableCell className="pr-0 text-right tabular-nums">{ratio === null ? <span className="text-faint">none</span> : ratioText(ratio)}</TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </Fold>
    </div>
  );
}

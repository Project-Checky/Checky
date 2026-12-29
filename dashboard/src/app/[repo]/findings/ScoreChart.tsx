import { AppLink } from "@/components/AppLink";
import { surface, surfacePad } from "@/components/surface";
import { cardCaption, cardTitle } from "@/components/type";
import { Button } from "@/components/ui/button";
import { joinClauses, topList } from "@/lib/chartSummary";
import { DEMO } from "@/lib/demo";
import { detectorName } from "@/lib/detectors";
import type { Finding } from "@/lib/findings";
import { SCORE_BANDS, formatScore, scoreBand, type ScoreBand } from "@/lib/scoreBand";
import { cn } from "@/lib/utils";

import { bandCounts, bandRangeLabel, hundredths, rangeLabel, type ScoreRange } from "./bands";
import { ChartState, Legend, type DotInfo, type LegendEntry } from "./ChartState";
import { INSET, NARROW, WIDE, categories, place, type Frame } from "./dotLayout";
import { DotPlot, type Geometry } from "./DotPlot";

const plural = (count: number) => `${count} ${count === 1 ? "finding" : "findings"}`;
const round = (value: number) => Math.round(value * 100) / 100;

function where(modules: readonly string[]): string {
  const shown = modules.slice(0, 3);
  const more = modules.length - shown.length;
  if (shown.length === 0) return "";
  const list = shown.length === 1 ? shown[0]! : `${shown.slice(0, -1).join(", ")}${more > 0 ? ", " : " and "}${shown.at(-1)}`;
  return more > 0 ? `${list} +${more}` : list;
}

interface ScoreChartProps {
  /** Every ranked finding of the snapshot, before any filter. */
  findings: readonly Finding[];
  /** The lowest band of the selection, null for none. */
  band: ScoreBand | null;
  /** A free score range. It wins over the band. */
  range: ScoreRange | null;
  /** Ids of the findings the list shows, in list order: in the selection and through the other filters. */
  listed: readonly string[];
  /** Cards per page of the list, and the page shown. */
  pageSize: number;
  currentPage: number;
  /** True when a filter other than the scores is set. */
  filtered: boolean;
  /** True when the finding is inside the chosen band or range, whatever the other filters say. */
  inScores: (finding: Finding) => boolean;
  /** The finding page, with the persona in it. */
  hrefOf: (finding: Finding) => string;
  /** The page with this band as the lowest one, null for all bands. */
  bandHref: (band: ScoreBand | null) => string;
  /** The page filtered to this category. The active one leads back to all. */
  categoryHref: (category: string) => string;
  activeCategory: string;
  /** The reason a finding was dismissed ("" when none was given), null when it is not dismissed. */
  dismissalOf: (finding: Finding) => string | null;
}

/**
 * "All findings by score", the chart at the top of the findings page. It is server-rendered with real links,
 * so it works without script. The DotPlot island adds the card, the range drag and the keys.
 */
export function ScoreChart(props: ScoreChartProps) {
  const { findings, band, range, listed, pageSize, currentPage, filtered, inScores, hrefOf, bandHref, categoryHref, activeCategory, dismissalOf } = props;
  const { entries, glyphOf } = categories(findings);
  const counts = bandCounts(findings.map((finding) => finding.score));
  const position = new Map(listed.map((id, index) => [id, index]));
  const inSelection = band || range ? findings.filter(inScores).length : findings.length;
  const scores = findings.map((finding) => finding.score).filter((score): score is number => score !== null);
  const span = scores.length > 0 ? `from ${formatScore(Math.min(...scores))} to ${formatScore(Math.max(...scores))}` : "";

  const info: DotInfo[] = findings.map((finding) => {
    const at = position.get(finding.id);
    return {
      id: finding.id,
      href: hrefOf(finding),
      rank: finding.rank,
      title: finding.title,
      kind: finding.detector ? detectorName(finding.detector, finding.names) : "",
      where: where(finding.modules),
      score: finding.score === null ? "" : formatScore(finding.score),
      band: finding.score === null ? "" : (scoreBand(finding.score)?.label ?? ""),
      h: finding.score === null ? -1 : hundredths(finding.score),
      glyph: glyphOf(finding),
      status: at !== undefined ? 0 : inScores(finding) ? 2 : 1,
      page: at !== undefined ? Math.floor(at / pageSize) + 1 : null,
      dismissed: dismissalOf(finding),
    };
  });
  const index = new Map(findings.map((finding, at) => [finding.id, at]));

  const chosen = range ? `score ${rangeLabel(range)}` : band ? bandRangeLabel(band) : "";
  const selection = `Selected: ${chosen ? `${plural(inSelection)}, ${chosen}` : `all ${plural(findings.length)}`}`;
  const matching = filtered ? `, ${listed.length} ${listed.length === 1 ? "matches" : "match"} the filters` : "";
  const unscored = findings.length - scores.length;
  const label = [
    `Dot chart of the ${plural(findings.length)} by score${span ? `, ${span}` : ""}.`,
    SCORE_BANDS.map((entry, at) => `${counts[at]} ${entry.label.toLowerCase()}`).join(", ") + ".",
    `${selection}${matching}.`,
    chosen || filtered ? "Findings outside the selection are faded." : "",
    unscored > 0 ? `${plural(unscored)} without a score are not drawn.` : "",
    "Each dot is a link to its finding. Arrow keys move between dots.",
  ]
    .filter(Boolean)
    .join(" ");

  const legend: LegendEntry[] = entries.map((entry) => ({
    glyph: entry.glyph,
    label: entry.label,
    count: entry.count,
    href: entry.category ? categoryHref(entry.category) : null,
    active: entry.category !== null && entry.category === activeCategory,
  }));
  const selected: ScoreRange | null = range ?? (band ? { lo: Math.round(band.min * 100), hi: 100 } : null);
  const plot = { findings, glyphOf, index, band: range ? null : band, selected, counts, label, bandHref };

  // What Checky reads of the dots: the finding with the highest score, the bands, the range and the largest categories.
  const top = findings.filter((finding) => finding.score !== null).sort((a, b) => b.score! - a.score! || a.id.localeCompare(b.id))[0];
  const data = joinClauses([
    top ? `highest score ${formatScore(top.score!)}: ${top.title}` : "no finding has a score",
    SCORE_BANDS.map((entry, at) => `${counts[at]} ${entry.label.toLowerCase()}`).join(", "),
    `${plural(findings.length)}${span ? ` ${span}` : ""}`,
    entries.length > 1 ? `most of a kind: ${topList(entries.map((entry) => ({ name: entry.label, value: entry.count })), 2)}` : "",
  ]);

  return (
    <ChartState info={info} currentPage={currentPage}>
      <section data-checky-target="score-chart" data-checky-data={data} aria-labelledby="score-dots-title" className={cn(surface, surfacePad, "flex min-w-0 flex-col gap-4")}>
        <div className="flex flex-wrap items-start justify-between gap-x-8 gap-y-3">
          <div className="flex min-w-0 flex-col gap-0.5">
            <h2 id="score-dots-title" className={cardTitle}>
              All findings by score
            </h2>
            <p className={cn(cardCaption, "max-w-[62ch]")}>
              Each dot is one ranked finding, placed by its score. Point at a dot to see it{DEMO ? " or" : ", drag across the chart or"} choose a band to narrow the list.
            </p>
          </div>
          {legend.length > 0 ? <Legend entries={legend} /> : null}
        </div>

        <p className={cn("flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm font-semibold", chosen ? "text-secondary-foreground" : "text-foreground")}>
          <span className="tabular-nums">
            {selection}
            {matching}
          </span>
          {chosen ? (
            <Button asChild variant="link" size="sm" className="font-normal">
              <AppLink href={bandHref(null)} scroll={false}>
                Show all
              </AppLink>
            </Button>
          ) : null}
        </p>

        {/* Two layouts of the same dots: a phone gets its own narrow drawing, so the whole axis fits without scrolling. */}
        <Plot className="max-sm:hidden" frame={WIDE} {...plot} />
        <Plot className="sm:hidden" frame={NARROW} narrow {...plot} />
        {unscored > 0 ? <p className="text-xs text-muted-foreground">{plural(unscored)} without a score are not drawn.</p> : null}
      </section>
    </ChartState>
  );
}

interface PlotProps {
  frame: Frame;
  narrow?: boolean;
  className?: string;
  findings: readonly Finding[];
  glyphOf: (finding: Finding) => number;
  /** Position of each finding in the shared info. */
  index: ReadonlyMap<string, number>;
  /** The chosen band, for the brackets; null when none or a free range is chosen. */
  band: ScoreBand | null;
  selected: ScoreRange | null;
  counts: readonly number[];
  label: string;
  bandHref: (band: ScoreBand | null) => string;
}

/** The island with the dots for one frame, and under it the axis labels and the band brackets as plain links. */
function Plot({ frame, narrow = false, className, findings, glyphOf, index, band, selected, counts, label, bandHref }: PlotProps) {
  const chart = place(findings, glyphOf, frame);
  const percent = (x: number) => `${((x / chart.width) * 100).toFixed(3)}%`;
  const ticks = Array.from({ length: chart.end / 10 + 1 }, (_, at) => at * 10);
  const geom: Geometry = {
    width: chart.width,
    height: chart.height,
    base: chart.base,
    inset: INSET,
    right: chart.right,
    step: chart.step,
    bin: chart.bin,
    end: chart.end,
    radius: round(chart.radius),
    cell: round(chart.cell),
    ticks: ticks.map((at) => round(chart.tick(at))),
    dots: chart.placed.flatMap((entry) => [round(entry.cx), round(entry.cy), index.get(entry.finding.id) ?? 0]),
  };
  // Lowest band first, the way the axis reads.
  const brackets = SCORE_BANDS.map((entry, at) => ({ band: entry, count: counts[at] ?? 0, from: Math.round(entry.min * 100), to: at === 0 ? null : Math.round(SCORE_BANDS[at - 1]!.min * 100) })).reverse();

  return (
    <div className={className}>
      <DotPlot geom={geom} selection={selected} label={label} />
      <div aria-hidden="true" className="relative h-5 text-xs text-muted-foreground tabular-nums">
        {ticks.map((at) => (
          <span key={at} className="absolute top-0.5 -translate-x-1/2" style={{ left: percent(chart.tick(at)) }}>
            {String(at)}
          </span>
        ))}
      </div>
      <nav aria-label="Score bands" className={cn("relative mt-1", narrow ? "h-14" : "h-12")}>
        {brackets.map(({ band: entry, count, from, to }) => {
          const left = chart.edge(from);
          const right = to === null ? chart.right : chart.edge(to);
          // The lowest band starts at 0, so "low and above" is the whole list: its link clears the band.
          const target = entry.min > 0 ? entry : null;
          const reach = counts.slice(0, SCORE_BANDS.indexOf(entry) + 1).reduce((sum, value) => sum + value, 0);
          const chosen = band ? entry.min >= band.min : false;
          const span = to === null ? `${formatScore(entry.min)} and above` : `${formatScore(entry.min)} to ${formatScore((to - 1) / 100)}`;
          const body = (
            <>
              <span aria-hidden="true" className="mx-0.5 block h-1.5 border-x border-b border-current opacity-70" />
              {/* On a phone the name and the count stack, so a narrow band still shows both. */}
              <span className={cn("mt-1.5 block px-0.5 text-center", narrow ? "text-[11px] leading-tight" : "truncate px-1 text-xs")}>
                <span className={cn("font-semibold", narrow && "block whitespace-nowrap")}>{entry.label}</span>
                {narrow ? null : " "}
                <span className={cn("tabular-nums", narrow && "block", chosen ? "" : "text-muted-foreground")}>{count}</span>
              </span>
            </>
          );
          const box = { left: percent(left), width: percent(right - left) };
          const tone = chosen ? "text-secondary-foreground" : "text-foreground";
          return reach > 0 ? (
            <AppLink
              key={entry.label}
              href={bandHref(target)}
              scroll={false}
              // Only a chosen band is current. With none chosen the Low link means "all bands", which the
              // "Selected" line above states; marking Low current would claim a choice the reader never made.
              aria-current={band === entry ? "true" : undefined}
              aria-label={`${entry.label}, score ${span}: ${plural(count)}. Show ${target ? bandRangeLabel(target) : "all bands"}, ${plural(reach)}.`}
              title={`${entry.label}: score ${span}`}
              className={cn("absolute top-0 block rounded-sm no-underline hover:text-primary", narrow ? "h-14" : "h-11", tone)}
              style={box}
            >
              {body}
            </AppLink>
          ) : (
            <span key={entry.label} title={`${entry.label}: score ${span}, no finding`} className={cn("absolute top-0 block", narrow ? "h-14" : "h-11", tone)} style={box}>
              {body}
            </span>
          );
        })}
      </nav>
    </div>
  );
}

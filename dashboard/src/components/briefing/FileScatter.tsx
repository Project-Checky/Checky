import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Panel, type PanelSpan } from "@/components/Panel";
import { subTitle } from "@/components/type";
import { joinClauses, topList } from "@/lib/chartSummary";
import { getFindings } from "@/lib/findings";
import { formatInt } from "@/lib/format";
import { findingHref } from "@/lib/links";
import { num, recList, str } from "@/lib/payload";
import { comparisonPhrase, type Facts } from "@/lib/today";
import { cn } from "@/lib/utils";

// "Files to be careful with": every file of the facts as a dot, by how often it changed and how
// large it is: its functions plus decision points, the field "complexity" (docs/adr/0322). The data is the
// field "files" of the news.facts note (internal/kind/news.go).
// The axes and the zone come from the whole list, so a dot keeps its place when a module is chosen.

interface ChartFile {
  path: string;
  module: string;
  /** Commits in the last twelve months. */
  commits: number;
  /** Functions plus decision points of the file. */
  complexity: number;
  /** Rank of the ranked hotspot finding of the file, or null. */
  hotspot: number | null;
  /** A merged change of the comparison touched the file. */
  touched: boolean;
}

function chartFiles(facts: Facts): ChartFile[] {
  return recList(facts.note.payload.files).flatMap((entry) => {
    const path = str(entry.path);
    const commits = num(entry.commits);
    const complexity = num(entry.complexity);
    if (!path || commits === null || complexity === null) return [];
    return [{ path, module: str(entry.module), commits: Math.max(0, commits), complexity: Math.max(0, complexity), hotspot: num(entry.hotspot), touched: entry.touched === true }];
  });
}

/** Below this many files of a module the chart of the module says nothing; the page shows the whole repository dimmed. */
const FEW_FILES = 3;
/** The list holds the 300 files with the highest hotspot value, plus the files of ranked hotspots. */
const MOST_ACTIVE = 300;
/** The zone "Changes often and is large" starts at this share of the files, on both axes. */
const ZONE_SHARE = 0.9;

/** The value that the given share of the values does not exceed (nearest rank). */
function percentile(values: readonly number[], share: number): number {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.max(0, Math.ceil(share * sorted.length) - 1)] ?? 0;
}

/** The end of an axis: the largest value rounded up to 1, 2, 4 or 8 times a power of ten. */
function axisEnd(largest: number): number {
  const power = 10 ** Math.floor(Math.log10(Math.max(1, largest)));
  return ([1, 2, 4, 8, 10].find((factor) => factor * power >= largest) ?? 10) * power;
}

/** Ticks of the x axis: equal steps. */
function linearTicks(end: number): number[] {
  const step = end / 4;
  return [0, step, 2 * step, 3 * step, end];
}

/** Ticks of the y axis: the end halved three times. On a square-root scale they sit well apart. */
function rootTicks(end: number): number[] {
  const ticks = [end];
  while (ticks.length < 4 && Number.isInteger(ticks.at(-1)! / 2)) ticks.push(ticks.at(-1)! / 2);
  return [0, ...ticks.reverse()];
}

interface Scale {
  xEnd: number;
  yEnd: number;
  /** Place of a value on its axis, 0 to 1. */
  x: (commits: number) => number;
  y: (complexity: number) => number;
  zoneX: number;
  zoneY: number;
}

function scaleOf(files: readonly ChartFile[]): Scale {
  const xEnd = axisEnd(Math.max(...files.map((file) => file.commits), 1));
  const yEnd = axisEnd(Math.max(...files.map((file) => file.complexity), 1));
  return {
    xEnd,
    yEnd,
    x: (commits) => Math.min(1, commits / xEnd),
    y: (complexity) => Math.min(1, Math.sqrt(complexity / yEnd)),
    zoneX: percentile(files.map((file) => file.commits), ZONE_SHARE),
    zoneY: percentile(files.map((file) => file.complexity), ZONE_SHARE),
  };
}

const percent = (share: number): string => `${(share * 100).toFixed(2)}%`;
const baseName = (path: string): string => path.split("/").at(-1) ?? path;

// ---------------------------------------------------------------------------
// Names next to the dots
// ---------------------------------------------------------------------------

interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

const overlaps = (a: Box, b: Box): boolean => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;

interface Placed {
  file: ChartFile;
  /** The side of the dot the name stands on. */
  side: "left" | "right";
  /** Shift up (negative) or down, in px. */
  shift: number;
}

/** One layout of the names: for a narrow plot (a phone) and for a wide one. `width` is the smallest plot of each. */
interface Layout {
  width: number;
  /** A longer name is cut with an ellipsis. */
  chars: number;
  /** Shows the layout by the width of the plot (a container query), not of the screen. */
  className: string;
}

/** Height of the plot in px, the same on every screen. */
const HEIGHT = 280;
const NARROW: Layout = { width: 236, chars: 18, className: "@md:hidden" };
const WIDE: Layout = { width: 440, chars: 30, className: "@max-md:hidden" };
/** Width of one character of the mono font at 11 px, and the height of a line. */
const CHAR = 6.7;
const LINE = 14;
const GAP = 9;
/** Width of the label of the zone on one line, in px. */
const ZONE_LABEL = 180;

/**
 * Names for the ranked hotspots, best rank first. A name is left out when it would cover another name,
 * another hotspot dot or the label of the zone, or would leave the plot: so no name crosses an axis.
 */
function placeNames(hotspots: readonly ChartFile[], scale: Scale, layout: Layout, zoneLabel: Box): Placed[] {
  const at = (file: ChartFile) => ({ x: scale.x(file.commits) * layout.width, y: (1 - scale.y(file.complexity)) * HEIGHT });
  const taken: Box[] = [zoneLabel];
  const dots = hotspots.map((file) => {
    const { x, y } = at(file);
    return { file, box: { left: x - 7, top: y - 7, right: x + 7, bottom: y + 7 } };
  });
  const placed: Placed[] = [];
  for (const file of hotspots) {
    const { x, y } = at(file);
    const width = Math.min(baseName(file.path).length, layout.chars) * CHAR + 2;
    const sides: ("left" | "right")[] = x > layout.width / 2 ? ["left", "right"] : ["right", "left"];
    const others = dots.filter((dot) => dot.file !== file).map((dot) => dot.box);
    search: for (const shift of [0, -LINE, LINE]) {
      for (const side of sides) {
        const left = side === "right" ? x + GAP : x - GAP - width;
        const box: Box = { left, top: y + shift - LINE / 2, right: left + width, bottom: y + shift + LINE / 2 };
        if (box.left < 2 || box.right > layout.width || box.top < -LINE / 2 || box.bottom > HEIGHT - 2) continue;
        if ([...taken, ...others].some((other) => overlaps(box, other))) continue;
        taken.push(box);
        placed.push({ file, side, shift });
        break search;
      }
    }
  }
  return placed;
}

// ---------------------------------------------------------------------------
// The chart
// ---------------------------------------------------------------------------

const DOT_AT = "absolute -translate-x-1/2 translate-y-1/2";
/** A ring with a gap around the dot: the file changed in the comparison. */
const RING = "shadow-[0_0_0_2px_var(--card),0_0_0_3.5px_var(--chart-1)]";

function describe(file: ChartFile, since: string): string {
  return [
    file.path,
    `${formatInt(file.commits)} commits in the last twelve months`,
    `${formatInt(file.complexity)} functions plus decision points`,
    file.hotspot !== null ? `ranked hotspot, rank ${formatInt(file.hotspot)}` : "",
    file.touched ? `changed ${since}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

function LegendRow({ mark, children }: { mark: ReactNode; children: ReactNode }) {
  return (
    <li className="flex items-start gap-3">
      <span className="flex h-[21px] w-5 shrink-0 items-center justify-center" aria-hidden="true">
        {mark}
      </span>
      <span className="min-w-0">{children}</span>
    </li>
  );
}

/** "None of the 4 ranked hotspot files of exam changed since Thursday." */
function hotspotSentence(changed: number, ranked: number, where: string, since: string): string {
  if (ranked === 0) return `No file${where} is a ranked hotspot.`;
  if (ranked === 1) return `The one ranked hotspot file${where} ${changed === 1 ? "changed" : "did not change"} ${since}.`;
  return `${changed === 0 ? "None" : formatInt(changed)} of the ${formatInt(ranked)} ranked hotspot files${where} changed ${since}.`;
}

interface FileScatterProps {
  repo: string;
  /** The facts of the chosen comparison. Their field "files" is the data of the chart. */
  facts: Facts;
  /** The chosen module. Empty: the whole repository. */
  module?: string;
  span?: PanelSpan;
}

/** The scatter of the most active files. It draws nothing when the facts hold no files. */
export async function FileScatter({ repo, facts, module = "", span = 12 }: FileScatterProps) {
  const all = chartFiles(facts);
  if (all.length === 0) return null;

  const mine = module ? all.filter((file) => file.module === module) : all;
  /** The module has too few files in the list: the whole repository is shown, dimmed. */
  const few = module !== "" && mine.length < FEW_FILES;
  const shown = few ? all : mine;
  const phrase = comparisonPhrase(facts);
  const since = phrase.startsWith("the ") ? `in ${phrase}` : phrase;
  const mostActive = formatInt(Math.min(MOST_ACTIVE, all.length));

  const scale = scaleOf(all);
  const zoneLeft = scale.x(scale.zoneX);
  const zoneBottom = scale.y(scale.zoneY);
  const inZone = shown.filter((file) => file.commits >= scale.zoneX && file.complexity >= scale.zoneY).length;

  const hotspots = shown.filter((file) => file.hotspot !== null).sort((a, b) => a.hotspot! - b.hotspot! || a.path.localeCompare(b.path));
  const plain = shown.filter((file) => file.hotspot === null);
  const findings = hotspots.length > 0 ? (await getFindings(repo)).ranked.filter((finding) => finding.detector === "hotspot") : [];
  const findingOf = new Map(findings.flatMap((finding) => finding.files.map((path) => [path, finding.id] as const)));

  // The label of the zone sits in its top left corner and wraps in a narrow zone; a name must not cover it.
  const zoneLabel = (layout: Layout): Box => {
    const left = zoneLeft * layout.width;
    const lines = Math.max(1, Math.ceil(ZONE_LABEL / Math.max(1, layout.width - left - 12)));
    return { left, top: 0, right: Math.min(layout.width, left + ZONE_LABEL + 12), bottom: lines * LINE + 8 };
  };
  const layouts = [NARROW, WIDE].map((layout) => ({ layout, names: placeNames(hotspots, scale, layout, zoneLabel(layout)) }));

  const rankedOfModule = mine.filter((file) => file.hotspot !== null);
  const sentence = hotspotSentence(rankedOfModule.filter((file) => file.touched).length, rankedOfModule.length, module ? ` of ${module}` : "", since);

  // What Checky reads of the dots: the files in the zone, the ranked hotspots, and the extremes of both axes.
  const zoneFiles = shown.filter((file) => file.commits >= scale.zoneX && file.complexity >= scale.zoneY);
  const data = joinClauses([
    zoneFiles.length > 0
      ? `${zoneFiles.length} of ${shown.length} files change often and are complex, most commits: ${topList(zoneFiles.map((file) => ({ name: baseName(file.path), value: file.commits })), 3)}`
      : `none of ${shown.length} files both changes often and is complex`,
    hotspots.length > 0 ? `ranked hotspots: ${hotspots.slice(0, 3).map((file) => `${baseName(file.path)} rank ${file.hotspot}`).join(", ")}` : "",
    `most commits in 12 months: ${topList(shown.map((file) => ({ name: baseName(file.path), value: file.commits })), 2)}`,
    `most complex: ${topList(shown.map((file) => ({ name: baseName(file.path), value: file.complexity })), 2)}`,
  ]);

  return (
    <Panel
      data-checky-sources={facts.note.id}
      title="Files to be careful with"
      description={module && !few ? `${formatInt(mine.length)} files of ${module}` : `The ${mostActive} most active files of the repository`}
      span={span}
      bodyClassName="@container"
    >
      {/* The legend stands next to the chart when the panel is wide enough, whatever the screen. */}
      <div className="grid gap-x-8 gap-y-4 @3xl:grid-cols-[minmax(0,1fr)_240px]">
        <figure className={cn("m-0 min-w-0 overflow-hidden pt-2 pr-3", few && "opacity-40")} aria-label="Files by commits in the last twelve months and functions plus decision points" data-checky-data={data}>
          <p className="mb-2 text-xs text-muted-foreground">Functions plus decision points (square-root scale)</p>
          <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2">
            <div className="relative min-w-7 text-right text-xs text-muted-foreground tabular-nums" style={{ height: HEIGHT }} aria-hidden="true">
              {rootTicks(scale.yEnd).map((tick) => (
                <span key={tick} className="absolute right-0 translate-y-1/2 leading-none" style={{ bottom: percent(scale.y(tick)) }}>
                  {formatInt(tick)}
                </span>
              ))}
              {/* Keeps the column as wide as the longest tick. */}
              <span className="invisible">{formatInt(scale.yEnd)}</span>
            </div>

            <div className="@container relative border-b border-l border-border-strong" style={{ height: HEIGHT }}>
              {/* The zone comes first, so the grid lines run across its fill like across the rest of the plot. */}
              <div className="absolute top-0 right-0 bg-warning-bg" style={{ left: percent(zoneLeft), bottom: percent(zoneBottom) }}>
                {/* Above the dots, with a halo in the colour of the zone, so a hotspot in its corner does not cover the words and stays visible. A click still reaches the dot. */}
                <p className="pointer-events-none relative z-20 px-1.5 py-1 text-[11px] leading-[14px] font-semibold text-warning [text-shadow:0_0_2px_var(--warning-bg),0_0_3px_var(--warning-bg),0_0_4px_var(--warning-bg)]">
                  Changes often and is large
                </p>
              </div>
              {rootTicks(scale.yEnd)
                .slice(1)
                .map((tick) => (
                  <span key={`y${tick}`} className="absolute inset-x-0 border-t border-border" style={{ bottom: percent(scale.y(tick)) }} aria-hidden="true" />
                ))}
              {linearTicks(scale.xEnd)
                .slice(1)
                .map((tick) => (
                  <span key={`x${tick}`} className="absolute inset-y-0 border-l border-border" style={{ left: percent(scale.x(tick)) }} aria-hidden="true" />
                ))}

              <div aria-hidden="true">
                {plain.map((file) => (
                  <span
                    key={file.path}
                    title={describe(file, since)}
                    className={cn(DOT_AT, "size-[5px] rounded-full bg-chart-5/70", file.touched && RING)}
                    style={{ left: percent(scale.x(file.commits)), bottom: percent(scale.y(file.complexity)) }}
                  />
                ))}
              </div>

              {hotspots.map((file) => {
                const finding = findingOf.get(file.path);
                const place = { left: percent(scale.x(file.commits)), bottom: percent(scale.y(file.complexity)) };
                const dot = <span className={cn("block size-[10px] rounded-full bg-chart-1", file.touched && RING)} />;
                const text = describe(file, since);
                // The link is larger than the dot, so a finger hits it.
                return finding ? (
                  <AppLink key={file.path} href={findingHref(repo, finding)} title={text} aria-label={text} className={cn(DOT_AT, "z-10 flex size-6 items-center justify-center rounded-full")} style={place}>
                    {dot}
                  </AppLink>
                ) : (
                  <span key={file.path} title={text} className={cn(DOT_AT, "z-10 flex size-6 items-center justify-center")} style={place}>
                    {dot}
                  </span>
                );
              })}

              {layouts.map(({ layout, names }) => (
                <div key={layout.className} className={cn("pointer-events-none", layout.className)} aria-hidden="true">
                  {names.map(({ file, side, shift }) => (
                    <span
                      key={file.path}
                      // A light ground in the colour of the card keeps a name readable where it crosses the dots and rings of other files.
                      className="absolute truncate rounded-sm bg-card/80 font-mono text-[11px] leading-[14px] text-foreground"
                      style={{
                        left: percent(scale.x(file.commits)),
                        bottom: percent(scale.y(file.complexity)),
                        maxWidth: `${layout.chars}ch`,
                        transform: `translate(${side === "right" ? `${GAP}px` : `calc(-100% - ${GAP}px)`}, calc(50% + ${shift}px))`,
                      }}
                    >
                      {baseName(file.path)}
                    </span>
                  ))}
                </div>
              ))}
            </div>

            <span />
            <div className="relative h-5 text-xs text-muted-foreground tabular-nums" aria-hidden="true">
              {linearTicks(scale.xEnd).map((tick) => (
                <span key={tick} className="absolute top-1.5 -translate-x-1/2 leading-none" style={{ left: percent(scale.x(tick)) }}>
                  {formatInt(tick)}
                </span>
              ))}
            </div>
            <span />
            <p className="mt-1.5 text-center text-xs text-muted-foreground">Commits in the last twelve months</p>
          </div>
        </figure>

        <div className="flex min-w-0 flex-col gap-3 text-sm">
          <h3 className={subTitle}>Legend</h3>
          <ul className="flex list-none flex-col gap-2.5 p-0">
            <LegendRow mark={<span className="size-[5px] rounded-full bg-chart-5/70" />}>{module && !few ? `A file of ${module}` : "A file"}</LegendRow>
            <LegendRow mark={<span className="size-[10px] rounded-full bg-chart-1" />}>A ranked hotspot, named where there is room</LegendRow>
            <LegendRow mark={<span className={cn("size-[10px] rounded-full bg-chart-1", RING)} />}>A file that changed {since}</LegendRow>
            <LegendRow mark={<span className="size-2.5 rounded-sm bg-warning-bg" />}>
              From {formatInt(scale.zoneX)} commits and {formatInt(scale.zoneY)} functions plus decision points. 9 of 10 files in the list are at or below each value.
            </LegendRow>
          </ul>
          <div className="flex flex-col gap-2 border-t border-border pt-3 text-foreground">
            {few ? <p>{`Few files of ${module} are in the ${mostActive} most active files.`}</p> : null}
            <p>{sentence}</p>
            {few ? null : (
              <p className="text-muted-foreground">
                {module ? `Only the files of ${module} among the ${mostActive} most active files are shown. ` : ""}
                {inZone === 0 ? "No file is" : inZone === 1 ? "1 file is" : `${formatInt(inZone)} files are`} in the zone.
              </p>
            )}
          </div>
        </div>
      </div>
    </Panel>
  );
}

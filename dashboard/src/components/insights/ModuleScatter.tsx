import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Panel, type PanelSpan } from "@/components/Panel";
import { subTitle } from "@/components/type";
import { getManifest, getNotes } from "@/lib/board";
import { joinClauses, topList } from "@/lib/chartSummary";
import { formatDate, formatInt, headSnapshot } from "@/lib/format";
import { moduleHref } from "@/lib/links";
import { linearTicks, moduleHotspots, moduleScale, namedModules, placeNames, rootTicks, type ModulePoint, type ModuleScale } from "@/lib/moduleHotspots";
import { cn } from "@/lib/utils";

// "Modules to be careful with": the picture of "Files to be careful with" (briefing/FileScatter.tsx) one
// level up. One dot per module of the newest snapshot with module metrics (lib/moduleHotspots.ts): commits
// in the twelve months before, functions plus decision points, lines of code as the size of the dot, and a
// full dot for a module in a dependency cycle. All of it is measured by metric.structure; no model is involved.

/** Height of the plot in px, the same on every screen. */
const HEIGHT = 280;

/** One layout of the names: for a narrow plot (a phone) and for a wide one. `width` is the smallest plot of each. */
interface Layout {
  width: number;
  /** A longer name is cut with an ellipsis. */
  chars: number;
  /** How many modules far out get a name. */
  count: number;
  /** Shows the layout by the width of the plot (a container query), not of the screen. */
  className: string;
}

const NARROW: Layout = { width: 236, chars: 16, count: 4, className: "@md:hidden" };
const WIDE: Layout = { width: 440, chars: 24, count: 7, className: "@max-md:hidden" };

const percent = (share: number): string => `${(share * 100).toFixed(2)}%`;

/** A ring with a gap around the dot: the module chosen in the filter of the page. */
const CHOSEN = "shadow-[0_0_0_2px_var(--card),0_0_0_3.5px_var(--foreground)]";

function describe(point: ModulePoint, date: string): string {
  return [
    point.module,
    `${formatInt(point.commits)} commits in the twelve months before ${date}`,
    `${formatInt(point.complexity)} functions plus decision points`,
    `${formatInt(point.loc)} lines of code`,
    point.inCycle === true ? "in a dependency cycle" : point.inCycle === false ? "in no dependency cycle" : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The fill of a dot: full blue in a dependency cycle, an outline when not. Without cycle data every dot is full. */
function dotClass(point: ModulePoint): string {
  return point.inCycle === false ? "border-[1.5px] border-chart-1 bg-card/60" : "border border-card bg-chart-1/65";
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

function place(point: ModulePoint, scale: ModuleScale) {
  return { left: percent(scale.x(point.commits)), bottom: percent(scale.y(point.complexity)) };
}

interface ModuleScatterProps {
  repo: string;
  /** The module chosen in the filter of the page. Empty: none. Its dot is marked, the others are dimmed. */
  module?: string;
  span?: PanelSpan;
}

/** The scatter of the modules. It draws nothing when the export holds no module metrics. */
export async function ModuleScatter({ repo, module = "", span = 12 }: ModuleScatterProps) {
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "metric.value")]);
  if (!manifest) return null;
  const hotspots = moduleHotspots(notes, manifest.all_snapshots);
  if (!hotspots) return null;

  const { snapshot, modules, hasCycles } = hotspots;
  const date = formatDate(snapshot.date);
  const scale = moduleScale(modules);
  const chosen = modules.find((point) => point.module === module) ?? null;
  // The module page shows the head snapshot by default; another key snapshot goes into the address.
  const label = snapshot.label === headSnapshot(manifest)?.label ? undefined : snapshot.label;
  const inCycle = modules.filter((point) => point.inCycle === true).length;

  // Largest first, so a small dot stays on top of a large one and can be hovered.
  const drawn = [...modules].sort((a, b) => b.loc - a.loc || a.module.localeCompare(b.module));
  const layouts = [NARROW, WIDE].map((layout) => ({ layout, names: placeNames(namedModules(modules, scale, layout.count, chosen?.module), scale, layout.width, HEIGHT, layout.chars) }));
  const pointOf = new Map(modules.map((point) => [point.module, point]));

  const mostCommits = topList(modules.map((point) => ({ name: point.module, value: point.commits })), 3);
  const mostComplex = topList(modules.map((point) => ({ name: point.module, value: point.complexity })), 3);
  const largest = topList(modules.map((point) => ({ name: point.module, value: point.loc })), 2);
  const cycleClause = hasCycles ? `${inCycle} of ${modules.length} modules in a dependency cycle` : "";
  const data = joinClauses([`${modules.length} modules at ${date}`, `most commits in 12 months: ${mostCommits}`, `most complex: ${mostComplex}`, `largest: ${largest}`, cycleClause]);
  const ariaLabel = `${modules.length} modules at ${date} by commits in the twelve months before and functions plus decision points. Most commits: ${mostCommits}. Most functions plus decision points: ${mostComplex}. Most lines of code: ${largest}.${hasCycles ? ` ${inCycle} of ${modules.length} modules are in a dependency cycle.` : ""}`;

  return (
    <Panel title="Modules to be careful with" description={`${formatInt(modules.length)} modules at the snapshot of ${date}`} span={span} bodyClassName="@container">
      {/* The legend stands next to the chart when the panel is wide enough, whatever the screen. */}
      <div className="grid gap-x-8 gap-y-4 @3xl:grid-cols-[minmax(0,1fr)_240px]">
        <figure className="m-0 min-w-0 overflow-hidden pt-2 pr-3" aria-label="Modules by commits in the twelve months before and functions plus decision points" data-checky-data={data}>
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
              <div className="absolute inset-0" role="img" aria-label={ariaLabel}>
                {rootTicks(scale.yEnd)
                  .slice(1)
                  .map((tick) => (
                    <span key={`y${tick}`} className="absolute inset-x-0 border-t border-border" style={{ bottom: percent(scale.y(tick)) }} />
                  ))}
                {linearTicks(scale.xEnd)
                  .slice(1)
                  .map((tick) => (
                    <span key={`x${tick}`} className="absolute inset-y-0 border-l border-border" style={{ left: percent(scale.x(tick)) }} />
                  ))}
              </div>

              {drawn.map((point) => {
                const size = 2 * scale.r(point.loc);
                const text = describe(point, date);
                const isChosen = chosen?.module === point.module;
                // The link is at least 24 px, so a finger hits a small dot.
                return (
                  <AppLink
                    key={point.module}
                    href={moduleHref(repo, point.module, label)}
                    title={text}
                    aria-label={text}
                    className={cn("absolute flex -translate-x-1/2 translate-y-1/2 items-center justify-center rounded-full", isChosen ? "z-20" : "z-10")}
                    style={{ ...place(point, scale), width: Math.max(24, size), height: Math.max(24, size) }}
                  >
                    <span className={cn("block shrink-0 rounded-full", dotClass(point), chosen && !isChosen && "opacity-35", isChosen && CHOSEN)} style={{ width: size, height: size }} />
                  </AppLink>
                );
              })}

              {layouts.map(({ layout, names }) => (
                <div key={layout.className} className={cn("pointer-events-none", layout.className)} aria-hidden="true">
                  {names.map(({ module: name, side, shift, gap }) => {
                    const point = pointOf.get(name)!;
                    return (
                      <span
                        key={name}
                        // A light ground in the colour of the card keeps a name readable where it crosses other dots.
                        className={cn(
                          "absolute z-30 truncate rounded-sm bg-card/80 font-mono text-[11px] leading-[14px] text-foreground",
                          chosen && chosen.module !== name && "text-muted-foreground",
                          chosen?.module === name && "font-semibold",
                        )}
                        style={{
                          ...place(point, scale),
                          maxWidth: `${layout.chars}ch`,
                          transform: `translate(${side === "right" ? `${gap}px` : `calc(-100% - ${gap}px)`}, calc(50% + ${shift}px))`,
                        }}
                      >
                        {name}
                      </span>
                    );
                  })}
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
            <p className="mt-1.5 text-center text-xs text-muted-foreground">Commits in the twelve months before {date}</p>
          </div>
        </figure>

        <div className="flex min-w-0 flex-col gap-3 text-sm">
          <h3 className={subTitle}>Legend</h3>
          <ul className="flex list-none flex-col gap-2.5 p-0">
            {hasCycles ? (
              <>
                <LegendRow mark={<span className="size-3 rounded-full border border-card bg-chart-1/65" />}>A module in a dependency cycle</LegendRow>
                <LegendRow mark={<span className="size-3 rounded-full border-[1.5px] border-chart-1" />}>A module in no dependency cycle</LegendRow>
              </>
            ) : (
              <LegendRow mark={<span className="size-3 rounded-full bg-chart-1/65" />}>A module</LegendRow>
            )}
            <LegendRow
              mark={
                <span className="flex items-end gap-0.5">
                  <span className="size-1.5 rounded-full bg-chart-1/65" />
                  <span className="size-3 rounded-full bg-chart-1/65" />
                </span>
              }
            >
              Larger dot: more lines of code
            </LegendRow>
            {chosen ? <LegendRow mark={<span className={cn("size-3 rounded-full bg-chart-1/65", CHOSEN)} />}>{chosen.module}, the chosen module</LegendRow> : null}
          </ul>
          <div className="flex flex-col gap-2 border-t border-border pt-3 text-foreground">
            {module && chosen ? (
              <p>
                {`${chosen.module}: ${formatInt(chosen.commits)} commits, ${formatInt(chosen.complexity)} functions plus decision points, ${formatInt(chosen.loc)} lines of code.`}
              </p>
            ) : module ? (
              <p>{`No module metrics for ${module} at ${date}.`}</p>
            ) : null}
            {hasCycles ? <p>{inCycle === 0 ? "No module is in a dependency cycle." : `${formatInt(inCycle)} of ${formatInt(modules.length)} modules are in a dependency cycle.`}</p> : null}
            <p className="text-muted-foreground">Named where there is room: the modules farthest to the top right. A dot opens the page of its module.</p>
          </div>
        </div>
      </div>
    </Panel>
  );
}

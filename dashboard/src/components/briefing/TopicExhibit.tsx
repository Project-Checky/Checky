import { ArrowRightIcon } from "lucide-react";
import { Fragment, type ReactNode } from "react";

import { PenRing } from "@/components/Mark";
import { Badge } from "@/components/ui/badge";
import { changeTitle, cycleCounts, endpointCounts, findingCounts, hotFiles, largeLimit, newUsages, ruleBreakCounts, type LookFirst, type Topic } from "@/lib/briefingRows";
import { shortDay, type Facts } from "@/lib/today";
import { cn } from "@/lib/utils";

import { formatCount, markedFigure } from "./words";

// The chart of one topic. Each type of news has one form that fits it, and every number comes from the facts.
// A chart fills the width of its zone: one part across, or two parts side by side.

type Tone = "now" | "flag" | "good" | "quiet";

const FILL: Record<Tone, string> = { now: "bg-chart-1", flag: "bg-warning", good: "bg-success", quiet: "bg-muted-foreground/45" };

/** A bar on its track. `mark` draws a line at a limit, on the same scale. */
function Track({ value, max, tone = "now", mark, className }: { value: number; max: number; tone?: Tone; mark?: number | null; className?: string }) {
  const scale = max > 0 ? max : 1;
  return (
    <span className={cn("relative block h-2 rounded-full bg-muted", className)}>
      <span className={cn("absolute inset-y-0 left-0 rounded-full", FILL[tone])} style={{ width: `${Math.max(1.5, Math.min(100, (value / scale) * 100))}%` }} />
      {mark !== undefined && mark !== null ? <span className="absolute -inset-y-[3px] w-0.5 bg-foreground" style={{ left: `${Math.min(100, (mark / scale) * 100)}%` }} /> : null}
    </span>
  );
}

interface Bar {
  label: ReactNode;
  value: number;
  text: ReactNode;
  tone?: Tone;
}

/** Sorted bars with the label in front and the number behind. */
function Bars({ rows, max }: { rows: readonly Bar[]; max: number }) {
  return (
    <div className="grid grid-cols-[minmax(0,max-content)_minmax(48px,1fr)_minmax(0,max-content)] items-center gap-x-3.5 gap-y-2 text-[13px] tabular-nums">
      {rows.map((row, index) => (
        <Fragment key={index}>
          <span className="max-w-[22rem] min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{row.label}</span>
          <Track value={row.value} max={max} tone={row.tone} />
          <span className="font-semibold">{row.text}</span>
        </Fragment>
      ))}
    </div>
  );
}

function Caption({ children }: { children: ReactNode }) {
  return <p className="text-xs text-muted-foreground">{children}</p>;
}

function Part({ children }: { children: ReactNode }) {
  return <div className="flex min-w-0 flex-col gap-2">{children}</div>;
}

interface Line {
  /** A pull request number or a date, in front of the text. */
  lead?: string;
  text: string;
  badge?: string;
}

function Lines({ items, columns }: { items: readonly Line[]; columns?: boolean }) {
  if (items.length === 0) return null;
  return (
    <ul className={cn("m-0 flex list-none flex-col gap-1.5 p-0 text-[13px]", columns && "sm:grid sm:grid-cols-2 sm:gap-x-10")}>
      {items.map((item, index) => (
        <li key={index} className="min-w-0 [overflow-wrap:anywhere]">
          {item.lead ? <span className="mr-1.5 font-mono text-xs text-muted-foreground">{item.lead}</span> : null}
          {item.text}
          {item.badge ? (
            <Badge variant="warning" className="ml-1.5">
              {item.badge}
            </Badge>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

interface DayPoint {
  date: string;
  value: number;
  /** Inside the period of the briefing. */
  inWindow: boolean;
}

/** One column per day with its number on top. A dashed line marks the usual value of a day. */
function Days({ points, usual, unit, marked = false }: { points: readonly DayPoint[]; usual: number | null; unit: string; /** Circle the largest day of the period: the figure of this chart is the marked one. */ marked?: boolean }) {
  const max = Math.max(...points.map((point) => point.value), usual ?? 0, 1);
  const some = points.some((point) => point.inWindow) && !points.every((point) => point.inWindow);
  const mid = Math.floor(points.length / 2);
  const peak = marked ? points.filter((point) => point.inWindow).sort((a, b) => b.value - a.value)[0] : undefined;
  return (
    <div role="img" aria-label={`${unit} per day: ${points.map((point) => `${shortDay(point.date)} ${point.value}`).join(", ")}`} className="mt-5 flex flex-col gap-1">
      <div className="relative grid h-[120px] auto-cols-fr grid-flow-col items-end gap-1.5 border-b border-border-strong">
        {points.map((point) => (
          <span
            key={point.date}
            className={cn("relative min-h-0.5 rounded-t-sm", !some || point.inWindow ? "bg-chart-1" : "bg-muted-foreground/35")}
            style={{ height: `${Math.max(3, (point.value / max) * 100)}%` }}
          >
            <span className="absolute bottom-full left-1/2 mb-px -translate-x-1/2 text-[11px] font-semibold tabular-nums">
              {point.value}
              {point === peak ? <PenRing className="-inset-x-2 -inset-y-0.5" /> : null}
            </span>
          </span>
        ))}
        {usual !== null ? <span className="absolute inset-x-0 border-t border-dashed border-muted-foreground" style={{ bottom: `${(usual / max) * 100}%` }} /> : null}
      </div>
      <div className="grid auto-cols-fr grid-flow-col gap-1.5 text-[11px] text-muted-foreground">
        {points.map((point, index) => (
          <span key={point.date} className="flex justify-center whitespace-nowrap">
            {index === 0 || index === mid || index === points.length - 1 ? shortDay(point.date) : ""}
          </span>
        ))}
      </div>
    </div>
  );
}

const Two = ({ children }: { children: ReactNode }) => <div className="grid min-w-0 items-start gap-x-10 gap-y-4 xl:grid-cols-2">{children}</div>;
const Wide = ({ children }: { children: ReactNode }) => <div className="flex min-w-0 flex-col gap-2">{children}</div>;

const prNumber = (ref: string): string => ref.replace("pr:", "#");

function CycleBars({ known }: { known: readonly string[] }) {
  const cycle = cycleCounts(known);
  if (!cycle || (cycle.now[0] === 0 && cycle.before[0] === 0)) return null;
  const max = Math.max(cycle.now[1], cycle.before[1]);
  const tone: Tone = cycle.now[0] < cycle.before[0] ? "good" : cycle.now[0] > cycle.before[0] ? "flag" : "now";
  return (
    <Part>
      <Caption>Modules inside a dependency cycle</Caption>
      <Bars
        max={max}
        rows={[
          { label: cycle.when.replace(/ \d{4}$/, ""), value: cycle.before[0], tone: "quiet", text: `${cycle.before[0]} of ${cycle.before[1]}` },
          { label: "now", value: cycle.now[0], tone, text: `${cycle.now[0]} of ${cycle.now[1]}` },
        ]}
      />
    </Part>
  );
}

interface TopicExhibitProps {
  topic: Topic;
  facts: Facts;
}

/** The chart of a topic, by the type of its candidate. Without a form for the type: the measured items as a list. */
export function TopicExhibit({ topic, facts }: TopicExhibitProps) {
  const { candidate } = topic;
  // Only a pull request carries its area in front of the title. An issue keeps its whole title.
  const entries: Line[] = candidate.entries.map((entry) => (entry.ref.startsWith("pr:") ? { lead: prNumber(entry.ref), text: changeTitle(entry.title) } : { text: entry.title.replace(/`/g, "") }));
  const start = (facts.window.eventsFrom || facts.window.fromDate).slice(0, 10);

  switch (candidate.type) {
    case "bug-reports": {
      const figure = facts.figures.find((entry) => entry.id === "bug_reports");
      if (!figure || figure.series.length < 2) break;
      const perDay = candidate.usual?.basis.includes("per day") ?? false;
      const before = !perDay && candidate.usual?.value !== null && candidate.usual?.value !== undefined ? candidate.usual.value : null;
      return (
        <Wide>
          <div className="flex flex-wrap items-baseline justify-between gap-x-5 gap-y-0.5">
            <Caption>
              Bug reports per day, last {figure.series.length} days{perDay && candidate.usual?.value != null ? `. Dashed: the usual ${formatCount(candidate.usual.value)} a day` : ""}
            </Caption>
            {before !== null && candidate.value !== null ? (
              <p className="text-[13px] text-muted-foreground">
                <span className="font-semibold text-foreground">{formatCount(candidate.value)}</span> this period ·{" "}
                <span className="font-semibold text-foreground">{formatCount(before)}</span> {candidate.usual?.basis || "before"}
              </p>
            ) : null}
          </div>
          <Days points={figure.series.map((point) => ({ ...point, inWindow: point.date >= start }))} usual={perDay ? (candidate.usual?.value ?? null) : null} unit="Bug reports" marked={markedFigure(facts, [topic]) === figure.id} />
          {entries.length > 0 ? (
            <>
              <Caption>The newest ones</Caption>
              <Lines items={entries.slice(0, 4)} columns />
            </>
          ) : null}
        </Wide>
      );
    }
    case "ai-marker":
    case "review": {
      if (candidate.value === null || candidate.of === null) break;
      const share = (value: number, of: number) => (of > 0 ? Math.round((value / of) * 1000) / 10 : 0);
      const rows = [{ label: "this period", value: candidate.value, of: candidate.of }];
      if (candidate.usual?.value != null && candidate.usual.of) rows.push({ label: candidate.usual.basis || "before", value: candidate.usual.value, of: candidate.usual.of });
      const top = Math.max(...rows.map((row) => share(row.value, row.of)));
      const max = [5, 10, 25, 50, 100].find((step) => step >= top * 1.15) ?? 100;
      const what = candidate.type === "review" ? "merged pull requests without an approval" : "pull requests opened with an AI marker";
      return (
        <Two>
          <Part>
            <Caption>
              Share of {what}. The scale ends at {max}%
            </Caption>
            <Bars
              max={max}
              rows={rows.map((row, index) => ({
                label: row.label,
                value: share(row.value, row.of),
                tone: index === 0 ? "now" : "quiet",
                text: (
                  <>
                    {formatCount(row.value)} of {formatCount(row.of)} <span className="text-xs font-normal text-muted-foreground">· {share(row.value, row.of)}%</span>
                  </>
                ),
              }))}
            />
          </Part>
          {candidate.entries.length > 0 ? (
            <Part>
              <Caption>{candidate.type === "review" ? "The largest of them" : "The newest of them"}</Caption>
              <Lines
                items={candidate.entries.slice(0, 3).map((entry) => ({
                  lead: prNumber(entry.ref),
                  text: `${changeTitle(entry.title)}${candidate.type === "review" && entry.files ? `, ${formatCount(entry.files)} file paths` : ""}`,
                }))}
              />
            </Part>
          ) : null}
        </Two>
      );
    }
    case "large-change": {
      const limit = largeLimit(candidate);
      const unapproved = new Set(facts.candidates.filter((entry) => entry.type === "review").flatMap((entry) => entry.entries.map((item) => item.ref)));
      const bars = candidate.entries.filter((entry) => entry.files).slice(0, 4);
      if (bars.length === 0) break;
      const max = Math.max(...bars.map((entry) => entry.files ?? 0), limit ?? 0);
      return (
        <Wide>
          <Caption>File paths per change{limit ? `. The line marks ${formatCount(limit)}: 99 of 100 changes stay left of it` : ""}</Caption>
          <div className="flex flex-col gap-3 text-[13px]">
            {bars.map((entry) => (
              <div key={entry.ref} className="grid grid-cols-[minmax(0,1fr)_3.5rem] items-center gap-x-4 gap-y-1.5">
                <span className="col-span-2 min-w-0 [overflow-wrap:anywhere]">
                  <span className="mr-1.5 font-mono text-xs text-muted-foreground">{prNumber(entry.ref)}</span>
                  {changeTitle(entry.title)}
                  {unapproved.has(entry.ref) ? (
                    <Badge variant="warning" className="ml-1.5">
                      no approval
                    </Badge>
                  ) : null}
                </span>
                <Track value={entry.files ?? 0} max={max} tone={unapproved.has(entry.ref) ? "flag" : "now"} mark={limit} />
                <span className="text-right font-semibold tabular-nums">{formatCount(entry.files ?? 0)}</span>
              </div>
            ))}
          </div>
        </Wide>
      );
    }
    case "hotspot-change": {
      const files = hotFiles(candidate).slice(0, 4);
      const share =
        candidate.value !== null && candidate.of !== null ? (
          <Part>
            <Caption>Merged changes that touched a hotspot file</Caption>
            <Bars max={candidate.of} rows={[{ label: "this period", value: candidate.value, text: `${formatCount(candidate.value)} of ${formatCount(candidate.of)}` }]} />
            <Lines items={entries.slice(0, 2)} />
          </Part>
        ) : null;
      if (files.length === 0) return share ? <Wide>{share}</Wide> : null;
      return (
        <Two>
          <Part>
            <Caption>Hotspot files touched most often</Caption>
            <Bars
              max={Math.max(...files.map((file) => file.changes))}
              rows={files.map((file) => ({ label: <span className="font-mono text-xs text-foreground">{file.path}</span>, value: file.changes, text: formatCount(file.changes) }))}
            />
          </Part>
          {share}
        </Two>
      );
    }
    case "structure": {
      if (candidate.direction === "better") {
        const gone = candidate.entries.map((entry) => entry.title.replace(/`/g, "")).filter((title) => title.includes("no longer uses") || title.includes("left"));
        const bars = <CycleBars known={facts.known} />;
        const list =
          gone.length > 0 ? (
            <Part>
              <Caption>Gone since you last looked</Caption>
              <Lines items={gone.slice(0, 4).map((text) => ({ text }))} />
            </Part>
          ) : null;
        if (!cycleCounts(facts.known) || !list) return <Wide>{list ?? bars}</Wide>;
        return (
          <Two>
            {bars}
            {list}
          </Two>
        );
      }
      const usages = newUsages(candidate);
      if (usages.length === 0) break;
      // The modules that are used by the most new ones stand together.
      const times = new Map<string, number>();
      for (const [, target] of usages) times.set(target, (times.get(target) ?? 0) + 1);
      const sorted = [...usages].sort((a, b) => (times.get(b[1]) ?? 0) - (times.get(a[1]) ?? 0)).slice(0, 8);
      const cycle = cycleCounts(facts.known);
      return (
        <Wide>
          <Caption>New since you last looked: the module on the left now uses the one on the right</Caption>
          <ul className="m-0 list-none p-0 text-[13px] sm:columns-2 sm:gap-x-10" aria-label="New dependencies between modules">
            {sorted.map(([source, target]) => (
              <li key={`${source}>${target}`} className="grid break-inside-avoid grid-cols-[minmax(0,1fr)_16px_minmax(0,1fr)] items-center gap-3 border-b border-border py-1.5 font-mono text-xs [overflow-wrap:anywhere]">
                <span>{source}</span>
                <ArrowRightIcon className="size-4 text-muted-foreground" aria-hidden="true" />
                <span className={topic.section === "wrong" ? "text-destructive" : undefined}>{target}</span>
              </li>
            ))}
          </ul>
          {cycle && (cycle.now[0] > 0 || cycle.before[0] > 0) ? (
            <p className="flex flex-wrap justify-between gap-x-5 gap-y-0.5 pt-1 text-[13px] text-muted-foreground">
              <span>Modules inside a dependency cycle</span>
              <span className="font-semibold text-foreground tabular-nums">
                {cycle.before[0]} of {cycle.before[1]} on {cycle.when.replace(/ \d{4}$/, "")} → {cycle.now[0]} of {cycle.now[1]} now
              </span>
            </p>
          ) : null}
        </Wide>
      );
    }
    case "rule-break": {
      const counts = ruleBreakCounts(candidate);
      if (!counts) break;
      return (
        <Wide>
          <Caption>Imports that break the rule</Caption>
          <Bars
            max={Math.max(counts.before, counts.now, 1)}
            rows={[
              { label: "before", value: counts.before, tone: "quiet", text: formatCount(counts.before) },
              { label: "now", value: counts.now, tone: counts.now < counts.before ? "good" : "flag", text: formatCount(counts.now) },
            ]}
          />
        </Wide>
      );
    }
    case "endpoints": {
      const counts = endpointCounts(candidate);
      if (!counts) break;
      return (
        <Two>
          <Part>
            <Caption>Endpoints of the server since you last looked</Caption>
            <Bars
              max={Math.max(counts.added, counts.removed, counts.moved, 1)}
              rows={[
                { label: "added", value: counts.added, text: formatCount(counts.added) },
                { label: "removed", value: counts.removed, text: formatCount(counts.removed) },
                { label: "moved", value: counts.moved, text: formatCount(counts.moved) },
              ]}
            />
          </Part>
          {candidate.entries.length > 0 ? (
            <Part>
              <Caption>For example</Caption>
              <ul className="m-0 flex list-none flex-col gap-1.5 p-0 font-mono text-xs [overflow-wrap:anywhere]">
                {candidate.entries.slice(0, 3).map((entry) => (
                  <li key={`${entry.ref}|${entry.title}`}>{entry.title.replace(/`/g, "")}</li>
                ))}
              </ul>
            </Part>
          ) : null}
        </Two>
      );
    }
    case "findings": {
      const counts = findingCounts(candidate);
      if (!counts) break;
      return (
        <Two>
          <Part>
            <Caption>Findings since you last looked</Caption>
            <Bars
              max={Math.max(counts.fresh, counts.gone, 1)}
              rows={[
                { label: "new", value: counts.fresh, text: formatCount(counts.fresh) },
                { label: "gone", value: counts.gone, tone: "good", text: formatCount(counts.gone) },
              ]}
            />
          </Part>
          {entries.length > 0 ? (
            <Part>
              <Caption>The newest ones</Caption>
              <Lines items={entries.slice(0, 3)} />
            </Part>
          ) : null}
        </Two>
      );
    }
    default:
      break;
  }
  return entries.length > 0 ? (
    <Wide>
      <Caption>Behind it</Caption>
      <Lines items={entries.slice(0, 4)} columns />
    </Wide>
  ) : null;
}

/** The facts of the one change behind "Look first": what it reaches, and who looked at it. */
export function LookFirstFacts({ look }: { look: LookFirst }) {
  const items: { value: string; note: string; share?: number; mark?: number }[] = [
    {
      value: `${formatCount(look.files)} file paths`,
      note: look.limit ? `99 of 100 changes stay under ${formatCount(look.limit)}, the line` : "in this one change",
      share: 100,
      mark: look.limit ? (look.limit / look.files) * 100 : undefined,
    },
  ];
  if (look.modules) {
    items.push({
      value: look.modulesOf ? `${look.modules} of ${look.modulesOf} modules` : `${look.modules} modules`,
      note: "touched by this change",
      share: look.modulesOf ? (look.modules / look.modulesOf) * 100 : undefined,
    });
  }
  if (look.hot && look.hotOf) items.push({ value: `${look.hot} of ${look.hotOf} hotspot files`, note: "touched by this change", share: (look.hot / look.hotOf) * 100 });
  if (look.unapproved) {
    items.push({ value: "No approval", note: `before the merge${look.unapprovedShare ? `. ${formatCount(look.unapprovedShare[0])} of ${formatCount(look.unapprovedShare[1])} merges in this period had none` : ""}` });
  }
  if (look.aiMarker) items.push({ value: "Names an AI tool", note: "in the pull request" });
  return (
    <div className="grid min-w-0 gap-x-10 gap-y-4 tabular-nums sm:grid-cols-2">
      {items.map((item) => (
        <div key={item.value} className="flex min-w-0 flex-col gap-0.5">
          <span className="text-base leading-snug font-semibold">{item.value}</span>
          <span className="text-xs text-muted-foreground">{item.note}</span>
          {item.share !== undefined ? (
            <span className="relative mt-1.5 block h-2 rounded-full bg-muted">
              <span className="absolute inset-y-0 left-0 rounded-full bg-chart-1" style={{ width: `${Math.min(100, item.share)}%` }} />
              {item.mark !== undefined ? <span className="absolute -inset-y-[3px] w-0.5 bg-foreground" style={{ left: `${Math.min(100, item.mark)}%` }} /> : null}
            </span>
          ) : null}
        </div>
      ))}
    </div>
  );
}

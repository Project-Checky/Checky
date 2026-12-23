"use client";

import { useEffect, useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { decisionHistory, historyPosition, type HistoryBucket, type HistoryEntry } from "@/lib/decisionHistory";
import { RANGE_EVENT } from "@/lib/decisionStrip";
import { cn } from "@/lib/utils";

interface HistoryChartProps {
  decisions: readonly HistoryEntry[];
  /** The first and the last snapshot of the analysis, drawn as lines when they lie inside the history. */
  snapshots: ReadonlyArray<{ label: string; date: string }>;
  /** The list below has its controls, so a bar can cut it to the span of that bar. */
  filters: boolean;
  /** What Checky reads of the chart (docs/adr/0301). */
  data: string;
}

/** Up to this many decisions per span each decision is a mark of its own that leads to its row. */
const MARKS_UP_TO = 6;
const BAR_AREA = 112;
/** Height of one mark with its gap. The plot of marks is as high as its fullest column. */
const MARK_STEP = 14;
/** Below this many spans there is no course of time to draw: one sentence says when the decisions were made. */
const FEWEST_SPANS = 3;

// A documented or confirmed decision is solid blue, a draft is hollow, dashed and amber: Checky wrote it (docs/adr/0109).
const SOLID = "bg-chart-1";
const DRAFT = "border border-dashed border-llm-strong bg-llm-bg";

function count(bucket: HistoryBucket): string {
  const all = bucket.entries.length;
  const decisions = `${all} ${all === 1 ? "decision" : "decisions"}`;
  if (bucket.drafts === 0) return decisions;
  return bucket.drafts === all ? `${decisions}, all drafts` : `${decisions}, ${bucket.drafts} of them drafts`;
}

/**
 * When the team decided what: the decisions counted per span of time on a true time axis, drafts stacked
 * on the documented ones. With few decisions per span every decision is its own mark and leads to its
 * row; with many, a bar stands for the span and a click on it cuts the list below to that span.
 */
export function HistoryChart({ decisions, snapshots, filters, data }: HistoryChartProps) {
  const history = useMemo(() => decisionHistory(decisions), [decisions]);
  const [selected, setSelected] = useState<string | null>(null);
  const { buckets, max } = history;
  const marks = max <= MARKS_UP_TO;
  const area = marks ? max * MARK_STEP + 6 : BAR_AREA;
  const chosen = buckets.find((bucket) => bucket.key === selected) ?? null;

  useEffect(() => {
    if (!filters) return;
    window.dispatchEvent(new CustomEvent(RANGE_EVENT, { detail: chosen ? { from: chosen.from, to: chosen.to } : null }));
  }, [chosen, filters]);

  if (buckets.length < FEWEST_SPANS) {
    if (decisions.length < 2 || buckets.length === 0) return null;
    const first = buckets[0]!;
    const last = buckets.at(-1)!;
    return (
      <p className="m-0 text-[13px] text-muted-foreground" data-checky-data={data}>
        All {decisions.length} decisions date from {first === last ? first.label : `${first.label} to ${last.label}`}.
      </p>
    );
  }
  const drafts = decisions.some((decision) => decision.draft);
  const documented = decisions.some((decision) => !decision.draft);
  const lines = snapshots.flatMap((snapshot) => {
    const at = historyPosition(snapshot.date, buckets);
    return at === null ? [] : [{ ...snapshot, at }];
  });

  return (
    <div className="flex flex-col gap-2" data-checky-data={data}>
      <div className="flex min-h-7 flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {documented ? (
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
            <i className={cn("size-2.5 rounded-sm", SOLID)} />
            documented or confirmed
          </span>
        ) : null}
        {drafts ? (
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap" title="Checky wrote this draft with a model, from the history. No human has confirmed it.">
            <i className={cn("size-2.5 rounded-sm", DRAFT)} />
            draft by Checky
          </span>
        ) : null}
        {chosen ? (
          <span className="ml-auto inline-flex items-center gap-2 text-foreground">
            <span>
              <b className="font-semibold">{chosen.label}</b>: {count(chosen)}
            </span>
            <Button type="button" size="xs" variant="secondary" onClick={() => setSelected(null)}>
              Show all
            </Button>
          </span>
        ) : filters && !marks ? (
          <span className="ml-auto">Select a bar to list its decisions</span>
        ) : null}
      </div>

      <div className="overflow-x-auto">
        <div className={cn(buckets.length > 24 && "min-w-[560px]")}>
          {/* The room above the bars holds the labels of the snapshot lines. */}
          <div className="relative pt-5" style={{ height: area + 20 }}>
            {marks ? null : (
              <>
                <div className="pointer-events-none absolute inset-x-0 top-5 border-t border-border" />
                <div className="pointer-events-none absolute inset-x-0 border-t border-dashed border-border" style={{ top: 20 + area / 2 }} />
                <span className="pointer-events-none absolute top-0.5 left-0 text-[11px] leading-none text-faint tabular-nums">{max}</span>
              </>
            )}
            {lines.map((line) => (
              <span
                key={`${line.label}:${line.date}`}
                title={`Snapshot ${line.label}, ${line.date.slice(0, 10)}`}
                className="pointer-events-none absolute inset-y-0 border-l border-border-strong"
                style={{ left: `${line.at * 100}%` }}
              >
                <span className={cn("absolute top-0 px-1 font-mono text-[11px] leading-none whitespace-nowrap text-muted-foreground", line.at > 0.9 ? "right-0" : "left-0")}>{line.label}</span>
              </span>
            ))}
            <div className="relative flex h-full items-end gap-0.5">
              {buckets.map((bucket) => {
                const all = bucket.entries.length;
                const title = `${bucket.label}: ${count(bucket)}`;
                if (all === 0) return <span key={bucket.key} className="min-w-0 flex-1" />;
                if (marks) {
                  return (
                    <span key={bucket.key} className="flex min-w-0 flex-1 flex-col-reverse items-center gap-0.5">
                      {bucket.entries.map((entry) => (
                        <a
                          key={entry.id}
                          href={`#adr-${entry.id}`}
                          title={`${bucket.label}: ${entry.title}`}
                          aria-label={`${bucket.label}: ${entry.title}`}
                          className={cn("block size-3 max-w-full shrink-0 rounded-sm hover:outline-2 hover:outline-offset-1 hover:outline-ring hover:outline-solid", entry.draft ? DRAFT : SOLID)}
                        />
                      ))}
                    </span>
                  );
                }
                const height = Math.max(4, Math.round((all / max) * area));
                // A few documented decisions under hundreds of drafts must stay visible.
                // A few drafts on hundreds of documented ones likewise.
                const share = Math.round(((all - bucket.drafts) / all) * height);
                const solid = all - bucket.drafts === 0 ? 0 : bucket.drafts === 0 ? height : Math.min(Math.max(3, share), Math.max(3, height - 3));
                const bar = (
                  <span className="flex w-full max-w-7 flex-col overflow-hidden rounded-t-[3px]" style={{ height }}>
                    {bucket.drafts > 0 ? <i className={cn("block min-h-0 flex-1", DRAFT, solid > 0 && "border-b-0")} /> : null}
                    {solid > 0 ? <i className={cn("block shrink-0", SOLID)} style={{ height: solid }} /> : null}
                  </span>
                );
                if (!filters) {
                  return (
                    <span key={bucket.key} title={title} className="flex h-full min-w-0 flex-1 items-end justify-center">
                      {bar}
                    </span>
                  );
                }
                return (
                  <button
                    key={bucket.key}
                    type="button"
                    title={title}
                    aria-label={title}
                    aria-pressed={bucket.key === selected}
                    onClick={() => setSelected((current) => (current === bucket.key ? null : bucket.key))}
                    className={cn(
                      "flex h-full min-w-0 flex-1 items-end justify-center rounded-t-[3px] transition-opacity hover:bg-muted",
                      selected !== null && bucket.key !== selected && "opacity-35 hover:opacity-100",
                      bucket.key === selected && "bg-secondary",
                    )}
                  >
                    {bar}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="relative h-5 border-t border-border-strong" aria-hidden="true">
            {buckets.map((bucket, index) =>
              bucket.tick ? (
                <span key={bucket.key} className="absolute top-0 border-l border-border-strong pt-1 pl-1 text-[11px] leading-none whitespace-nowrap text-muted-foreground tabular-nums" style={{ left: `${(index / buckets.length) * 100}%` }}>
                  {bucket.tick}
                </span>
              ) : null,
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

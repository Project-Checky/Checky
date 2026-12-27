import type { CSSProperties } from "react";

import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { Panel } from "@/components/Panel";
import { OTHER, type Bar, type DetectorRow, type FindingsOverTime as Chart } from "@/lib/findingsOverTime";
import { cn } from "@/lib/utils";

// Two blues and ink of the chart tokens, and grey for the smaller detectors.
const FILL = ["bg-chart-1", "bg-chart-2", "bg-chart-3"] as const;
const OTHER_FILL = "bg-chart-5";
/** Stripes in the card colour over a segment whose count sits at the cap of its detector. */
const HATCH: CSSProperties = { backgroundImage: "repeating-linear-gradient(135deg, transparent 0 3px, var(--card) 3px 5px)" };

interface FindingsOverTimeProps {
  chart: Chart;
  /** The findings page for a snapshot label. */
  hrefFor: (label: string) => string;
}

/** One row with a stacked bar per key snapshot with ranked findings, split by detector, oldest first. */
export function FindingsOverTime({ chart, hrefFor }: FindingsOverTimeProps) {
  const { bars, series, rows, cappedNote, label, data } = chart;
  const fillOf = (id: string) => (id === OTHER ? OTHER_FILL : (FILL[series.find((entry) => entry.id === id)?.index ?? 0] ?? OTHER_FILL));
  const nameOf = (id: string) => series.find((entry) => entry.id === id)?.name ?? id;
  const max = Math.max(1, ...bars.map((bar) => bar.total));
  const unlinked = bars.some((bar) => !bar.linked);
  const explanation = [
    "Ranked findings of each key snapshot, split by the detector that found them. A row opens the findings of its snapshot.",
    cappedNote ? `A striped part holds a count at the cap of its detector (${cappedNote}), so that count is a lower bound.` : "",
    unlinked ? "A row without a link is a snapshot this page does not list." : "",
  ]
    .filter(Boolean)
    .join(" ");
  const tip = (bar: Bar) =>
    [`${bar.name}${bar.time ? ` ${bar.time}` : ""}, snapshot ${bar.label}: ${bar.total} ranked`, ...bar.segments.map((segment) => `${nameOf(segment.series)} ${segment.capped ? "at least " : ""}${segment.count}`)].join("\n");

  const tableColumns: Column<DetectorRow>[] = [
    { id: "detector", header: "Detector", nowrap: true, cell: (row) => row.name },
    ...bars.map(
      (bar, at): Column<DetectorRow> => ({
        id: bar.frame,
        header: (
          <span className="flex flex-col items-end">
            <span>{bar.name}</span>
            {bar.time ? <span className="text-xs font-normal text-muted-foreground">{bar.time}</span> : null}
          </span>
        ),
        numeric: true,
        cell: (row) => (row.counts[at] === 0 ? <span className="text-faint">0</span> : row.capped[at] ? `${row.counts[at]} or more` : String(row.counts[at])),
      }),
    ),
  ];

  return (
    <Panel title="Findings over time" description="Split by the detector that found them" info={explanation} className="col-span-1 h-full" bodyClassName="flex-1">
      <figure className="m-0 flex min-w-0 flex-col" data-checky-data={data}>
        <ol aria-label={label} className="m-0 grid list-none grid-cols-[max-content_minmax(0,1fr)_max-content] items-center gap-x-3 gap-y-1 p-0 text-xs tabular-nums">
          {bars.map((bar) => {
            const row = (
              <>
                <span className={cn("leading-tight", bar.current ? "font-semibold text-foreground" : "text-muted-foreground")}>
                  <span className="block">{bar.name}</span>
                  {bar.time ? <span className="block font-normal text-faint">{bar.time}</span> : null}
                </span>
                <span aria-hidden="true" className="flex h-6 gap-0.5" style={{ width: `${Math.max(2, (bar.total / max) * 100)}%` }}>
                  {bar.segments.map((segment) => (
                    <span
                      key={segment.series}
                      className={cn("block h-full min-w-px rounded-[2px]", fillOf(segment.series))}
                      style={{ width: `${(segment.count / bar.total) * 100}%`, ...(segment.capped ? HATCH : {}) }}
                    />
                  ))}
                </span>
                <span className={cn("text-right", bar.current ? "text-sm font-semibold text-foreground" : "text-muted-foreground")}>{bar.total}</span>
              </>
            );
            // The row spans the three columns, so the bars of all rows start at one edge.
            const box = "col-span-3 grid grid-cols-subgrid items-center rounded-sm py-0.5";
            return (
              <li key={bar.frame} className="contents">
                {bar.linked ? (
                  <AppLink
                    href={hrefFor(bar.label)}
                    scroll={false}
                    aria-current={bar.current ? "true" : undefined}
                    aria-label={`${bar.name}${bar.time ? ` ${bar.time}` : ""}: ${bar.total} ranked findings. Show the findings of this snapshot.`}
                    title={tip(bar)}
                    className={cn(box, "text-foreground no-underline transition-colors hover:bg-row-hover")}
                  >
                    {row}
                  </AppLink>
                ) : (
                  <span title={tip(bar)} className={box}>
                    {row}
                  </span>
                )}
              </li>
            );
          })}
        </ol>
      </figure>

      <ul aria-label="Detectors" className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {series.map((entry) => (
          <li key={entry.id} className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className={cn("size-2.5 rounded-[2px]", fillOf(entry.id))} />
            {entry.name}
          </li>
        ))}
        {cappedNote ? (
          <li className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className="size-2.5 rounded-[2px] bg-chart-1" style={HATCH} />
            At the cap: at least this many
          </li>
        ) : null}
      </ul>

      <Fold summary="Counts per detector" tone="quiet" className="mt-auto">
        <DataTable columns={tableColumns} rows={rows} rowKey={(row) => row.detector} />
      </Fold>
    </Panel>
  );
}

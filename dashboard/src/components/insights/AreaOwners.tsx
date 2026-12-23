import type { CSSProperties } from "react";

import { Panel } from "@/components/Panel";
import { statValue } from "@/components/Tiles";
import { areaSentence, CARRIED_BY_ONE, carried, cellWords, monthName, SHARE_STEPS, shareStep, type AreaCell, type Areas, type Carried } from "@/lib/insightsFacts";
import { cn } from "@/lib/utils";

// "Who carries the busiest areas": one row per area, one cell per month. The colour of a cell is the share of
// that month's top author among the merges of the area, and a dot says that this person is the top author of
// the recent months. The label at the right says who carries the area in those months: one person, mostly one
// person or several people, read from the merges (not from the CODEOWNERS file, which says who is responsible
// and seldom changes). The data is the field "areas" of the insights.facts note (internal/kind/news.go).
// The note holds shares, counts and booleans, and no person: the page names nobody (docs/adr/0314, 0326).

// Four steps of the warning colour. A month without a share keeps the quiet colour of an empty cell.
const STEP_TINT = ["bg-warning-strong/15", "bg-warning-strong/40", "bg-warning-strong/70", "bg-warning-strong"] as const;
const EMPTY_TINT = "bg-muted";
// The same columns for every row and for the month axis: the area, one cell per month, who carries it. The name of
// an area gets the room it needs up to --area-width, which is narrow on a phone: many names of one repository
// share their start ("hadoop-yarn-server-..."), and cut short they read the same.
const columns = (months: number, owner: boolean) => `var(--area-width) repeat(${months}, minmax(14px, 26px)) ${owner ? "8.5rem" : ""}`.trim();
// The width of the name column in rem: the longest name, between 10 and 34 characters, at 0.44rem a character
// of the small bold type. In rem, because a width in ch would differ between the rows and the smaller axis.
const nameWidth = (names: readonly string[]) => ((Math.min(34, Math.max(10, ...names.map((name) => name.length))) + 1) * 0.44).toFixed(2);

function Cell({ cell, areas }: { cell: AreaCell; areas: Areas }) {
  return (
    <span title={cellWords(cell, areas)} className={cn("flex h-[18px] items-center justify-center rounded-sm", cell.share === null ? EMPTY_TINT : STEP_TINT[shareStep(cell.share)])}>
      {cell.same ? <span className="size-[5px] rounded-full bg-foreground ring-1 ring-card" /> : null}
    </span>
  );
}

/** The share of the area's top author among its merges of the recent months: a bar and the number. */
function Share({ by }: { by: Carried | null }) {
  if (!by) return <span />;
  const percent = Math.round(by.share * 100);
  return (
    <span aria-hidden title={`${by.label}: ${percent}% of the merges`} className="flex items-center gap-2 pl-3">
      <span className="relative block h-2 flex-1 rounded-full bg-muted">
        <span className={cn("absolute inset-y-0 left-0 rounded-full", by.label === "several people" ? "bg-chart-1" : by.label === "one person" ? "bg-warning-strong" : "bg-warning-strong/60")} style={{ width: `${percent}%` }} />
      </span>
      <span className="w-8 text-right text-[11px] font-semibold tabular-nums">{percent}%</span>
    </span>
  );
}

function Figure({ label, value, hint }: { label: string; value: { areas: number; of: number }; hint: string }) {
  return (
    <dl className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className={cn(statValue, "text-warning")}>
        {value.areas} of {value.of}
      </dd>
      <dd className="text-sm text-muted-foreground">{hint}</dd>
    </dl>
  );
}

interface AreaOwnersProps {
  areas: Areas;
  /** The module the page is filtered to, and its area (areaOf). The row of the area is marked. */
  module?: string;
  area?: string;
}

export function AreaOwners({ areas, module = "", area = "" }: AreaOwnersProps) {
  const marked = areas.rows.some((row) => row.area === area) ? area : "";
  // A module is part of an area with another name when its group was cut from the front: "client-exam" is "exam".
  const markedWords = !module ? "" : marked ? `${marked} is marked${marked === module ? "" : `: ${module} is part of this area`}.` : `${area || module} is not among the ${areas.rows.length} busiest areas.`;
  const by = new Map(areas.rows.map((row) => [row.area, carried(row, areas)] as const));
  const owner = [...by.values()].some((entry) => entry !== null);
  const byOne = { areas: [...by.values()].filter((entry) => entry?.label === "one person").length, of: areas.rows.length };
  const grid = { gridTemplateColumns: columns(areas.months.length, owner) };
  const since = monthName(areas.recentFrom);
  const sinceLong = monthName(areas.recentFrom, true);
  const last = areas.months.length - 1;
  const recentMonths = areas.months.filter((month) => month >= areas.recentFrom).length;
  // The axis names the first month, every January and the last month.
  const axis = (month: string, index: number) => (index === 0 || month.endsWith("-01") ? monthName(month, true) : index === last ? monthName(month) : "");

  return (
    <Panel
      data-checky-target="areas"
      title={`Who carries the ${areas.rows.length} busiest areas`}
      info={`An area is a module; the server part and the client part of a module are one area. A merge counts for every area it changed. The author of a merge is the author of its pull request, else the first author of the change. Bots are left out. A month with fewer than ${areas.minMonthMerges} merges shows no share. No person is named.`}
      bodyClassName="gap-4"
    >
      <p className="text-sm text-muted-foreground">
        A cell is one month: the share of that month&apos;s top author among the merges of the area. A dot: the same person is the top author of the area since {sinceLong}, the last {recentMonths} months.
      </p>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span>Share of the top author:</span>
        {SHARE_STEPS.map((step, index) => (
          <span key={step.words} className="flex items-center gap-1.5 whitespace-nowrap">
            <span aria-hidden className={cn("size-2.5 rounded-sm", STEP_TINT[index])} />
            {step.words}
          </span>
        ))}
        <span className="flex items-center gap-1.5 whitespace-nowrap">
          <span aria-hidden className={cn("size-2.5 rounded-sm", EMPTY_TINT)} />
          fewer than {areas.minMonthMerges} merges
        </span>
        <span className="flex items-center gap-1.5 whitespace-nowrap">
          <span aria-hidden className="size-[5px] rounded-full bg-foreground" />
          the same person as since {since}
        </span>
      </div>
      {markedWords ? <p className="text-[13px] text-foreground">{markedWords}</p> : null}
      <div className="flex min-w-0 flex-col gap-4 xl:flex-row xl:items-start xl:gap-10">
      {/* A wide matrix scrolls inside this box, never the page. */}
      <div className="min-w-0 overflow-x-auto">
        <div className="flex w-fit min-w-full flex-col gap-[3px] [--area-width:min(8rem,var(--area-names))] sm:[--area-width:var(--area-names)]" style={{ "--area-names": `${nameWidth(areas.rows.map((row) => row.area))}rem` } as CSSProperties}>
          <ol className="flex flex-col gap-[3px]">
            {areas.rows.map((row) => (
              <li key={row.area} aria-current={row.area === marked ? "true" : undefined} className={cn("grid items-center gap-x-[2px]", row.area === marked && "rounded-sm outline-2 outline-offset-2 outline-foreground")} style={grid}>
                <span aria-hidden className="sticky left-0 z-10 truncate bg-card pr-2 text-xs font-semibold" title={row.area}>
                  {row.area}
                </span>
                <span className="sr-only">{areaSentence(row, areas)}</span>
                {row.cells.map((cell) => (
                  <Cell key={cell.month} cell={cell} areas={areas} />
                ))}
                {owner ? <Share by={by.get(row.area) ?? null} /> : null}
              </li>
            ))}
          </ol>
          <div aria-hidden className="grid gap-x-[2px] text-[11px] text-muted-foreground" style={grid}>
            <span />
            {areas.months.map((month, index) => (
              <span key={month} className={cn("whitespace-nowrap", index === last ? "justify-self-end" : "")}>
                {axis(month, index)}
              </span>
            ))}
            {owner ? <span className="pl-3 whitespace-nowrap">top author since {since}</span> : null}
          </div>
        </div>
      </div>
      {areas.sameTop || owner ? (
        <div className="flex flex-wrap gap-x-10 gap-y-4 xl:w-72 xl:shrink-0 xl:flex-col">
          {areas.sameTop ? <Figure label={`Same top author since ${since}`} value={areas.sameTop} hint={`areas with ${areas.busyMerges}+ merges since ${since}`} /> : null}
          {owner ? <Figure label={`One person makes ${Math.round(CARRIED_BY_ONE * 100)}% or more of the merges`} value={byOne} hint={`busiest areas, since ${since}`} /> : null}
        </div>
      ) : null}
      </div>
      {owner ? (
        <p className="text-xs text-muted-foreground">
          The bar at the right: the share of the area&apos;s top author among its merges since {sinceLong}. A merge counts for every area it changed, so a person whose merges reach many areas leads in many of them.
        </p>
      ) : null}
    </Panel>
  );
}

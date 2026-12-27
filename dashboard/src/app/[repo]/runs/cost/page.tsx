import type { Metadata } from "next";

import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { PageGrid } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { ThinkerChip } from "@/components/ThinkerChip";
import { Tiles } from "@/components/Tiles";
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from "@/components/ui/accordion";
import { BudgetBars } from "@/components/views/BudgetBars";
import { RunTable } from "@/components/views/RunTable";
import { ToneBadge } from "@/components/views/ToneBadge";
import { getManifest } from "@/lib/board";
import { formatCost, formatDateTime, formatInt, formatPercent, formatSeconds } from "@/lib/format";
import { roundSums, runSeconds } from "@/lib/pipeline";
import type { Run, ThinkerType } from "@/lib/types";
import { cn } from "@/lib/utils";

export const metadata: Metadata = { title: "Cost" };

interface Sum {
  name: string;
  type?: ThinkerType;
  runs: number;
  input: number;
  output: number;
  cost: number;
}

const ROUND_GRID = "grid min-w-[860px] grid-cols-[minmax(170px,1.2fr)_minmax(120px,1fr)_84px_56px_104px_104px_88px_20px] items-center gap-x-3 px-5";
const NUM = "text-right tabular-nums whitespace-nowrap";

export default async function CostPage(props: PageProps<"/[repo]/runs/cost">) {
  const { repo } = await props.params;
  const manifest = await getManifest(repo);
  const back = <AppLink href={`/${repo}/runs`}>Runs and cost</AppLink>;

  if (!manifest || manifest.runs.length === 0) {
    return (
      <PageGrid>
        <PageHeader breadcrumb={back} title="Cost" description={`Cost and tokens of every round and every run of the ${manifest?.display_name ?? repo} analysis.`} />
        <EmptyState title="No run recorded yet" command="checky run">
          <p>After a run, this page lists what every round and every run cost.</p>
        </EmptyState>
      </PageGrid>
    );
  }

  const rounds = roundSums(manifest);
  const usage = manifest.usage;
  const analysis = manifest.usage_analysis;
  const today = Object.values(manifest.budget).reduce((sum, provider) => sum + provider.spent_today_usd, 0);

  const runs = manifest.runs;
  const sums = (key: (run: Run) => string | null) => {
    const found = new Map<string, Sum>();
    for (const run of runs) {
      const name = key(run);
      if (!name) continue;
      const sum = found.get(name) ?? { name, type: run.type, runs: 0, input: 0, output: 0, cost: 0 };
      sum.runs += 1;
      sum.input += run.input_tokens;
      sum.output += run.output_tokens;
      sum.cost += run.cost_usd;
      found.set(name, sum);
    }
    return [...found.values()].sort((a, b) => b.cost - a.cost || b.input + b.output - (a.input + a.output) || a.name.localeCompare(b.name));
  };
  const share = (row: Sum) => (usage.cost_usd > 0 && row.cost > 0 ? formatPercent(row.cost / usage.cost_usd) : "");
  const sumColumns = (title: string, name: (row: Sum) => React.ReactNode): Column<Sum>[] => [
    { id: "name", header: title, nowrap: true, cell: name },
    { id: "runs", header: "Runs", numeric: true, cell: (row) => formatInt(row.runs) },
    { id: "input", header: "Input tokens", numeric: true, cell: (row) => formatInt(row.input) },
    { id: "output", header: "Output tokens", numeric: true, cell: (row) => formatInt(row.output) },
    { id: "cost", header: "Cost", numeric: true, cell: (row) => formatCost(row.cost) },
    { id: "share", header: "Share", numeric: true, cell: share },
  ];

  return (
    <PageGrid>
      <PageHeader
        breadcrumb={back}
        title="Cost"
        description={`Cost and tokens of every round and every run of the ${manifest.display_name} analysis.`}
        meta={manifest.generated_at ? <span>exported {formatDateTime(manifest.generated_at)}</span> : null}
      />

      <Tiles
        data-checky-box=""
        data-checky-title="Cost at a glance"
        items={[
          {
            label: "Analysis shown",
            value: formatCost(analysis?.cost_usd ?? usage.cost_usd),
            hint: analysis ? `${formatInt(analysis.runs)} runs` : undefined,
            info: "Cost of the runs whose output the pages show. Replaced runs and failed attempts are not in it.",
          },
          { label: "Spent on this board", value: formatCost(usage.cost_usd), hint: `${formatInt(manifest.runs.length)} runs`, info: "Every run ever made on this board, with replaced runs and failed attempts." },
          { label: "Input tokens", value: formatInt(usage.input_tokens), hint: "all runs" },
          { label: "Output tokens", value: formatInt(usage.output_tokens), hint: "all runs" },
          ...(Object.keys(manifest.budget).length > 0
            ? [{ label: "Spent today", value: formatCost(today), hint: "all boards of this machine", info: "From the usage log, for the current day in UTC, as of this export. The log counts every board of the machine." }]
            : []),
        ]}
      />

      {Object.keys(manifest.budget).length > 0 ? (
        <Panel title="Budget" description="per model provider, as of this export" info="A call stops when 90% of the budget is spent or reserved. One usage log serves every board of the machine.">
          <BudgetBars budget={manifest.budget} />
        </Panel>
      ) : null}

      <Panel
        title="Rounds"
        description="one command that ran at least one thinker, newest first"
        info="A round is one checky run, one round of the watcher, one question or one review. Open a round to see its runs. Runs from before rounds were recorded are grouped by day."
        flush
      >
        <div className="overflow-x-auto text-[13px]">
          <div className={cn(ROUND_GRID, "h-10 border-b font-semibold whitespace-nowrap text-muted-foreground")}>
            <span>Started</span>
            <span>Started by</span>
            <span className="text-right">Time</span>
            <span className="text-right">Runs</span>
            <span className="text-right">Input tokens</span>
            <span className="text-right">Output tokens</span>
            <span className="text-right">Cost</span>
            <span aria-hidden="true" />
          </div>
          <Accordion type="multiple">
            {rounds.map((round) => (
              <AccordionItem key={round.id} value={round.id}>
                <AccordionTrigger className={cn(ROUND_GRID, "w-full rounded-none py-2 text-[13px] font-normal hover:bg-row-hover hover:text-foreground")}>
                  <span className="tabular-nums">{round.started_at ? formatDateTime(round.started_at) : "time not recorded"}</span>
                  <span className="flex min-w-0 flex-wrap items-center gap-x-2">
                    <span className={round.round ? "font-mono" : "text-muted-foreground"}>{round.label}</span>
                    {round.trouble > 0 ? <ToneBadge tone="warn" className="text-xs">{round.trouble} not done</ToneBadge> : null}
                  </span>
                  <span className={NUM}>{round.round ? formatSeconds(runSeconds(round)) : ""}</span>
                  <span className={NUM}>{formatInt(round.runs.length)}</span>
                  <span className={NUM}>{formatInt(round.input_tokens)}</span>
                  <span className={NUM}>{formatInt(round.output_tokens)}</span>
                  <span className={NUM}>{formatCost(round.cost_usd)}</span>
                </AccordionTrigger>
                <AccordionContent>
                  <div className="bg-muted py-2">
                    <RunTable runs={round.runs} limit={60} />
                  </div>
                </AccordionContent>
              </AccordionItem>
            ))}
          </Accordion>
        </div>
      </Panel>

      <Panel title="Every run" description="sort by a column, or filter" flush id="runs">
        <div className="pt-1">
          <RunTable runs={manifest.runs} filter limit={50} />
        </div>
      </Panel>

      <Panel title="Per thinker" description="all runs, sorted by cost" span={6} flush>
        <DataTable columns={sumColumns("Thinker", (row) => <ThinkerChip thinker={row.name} type={row.type} />)} rows={sums((run) => run.thinker)} rowKey={(row) => row.name} />
      </Panel>
      <Panel title="Per model" description="runs that named a model" span={6} flush>
        <DataTable columns={sumColumns("Model", (row) => <span className="font-mono">{row.name}</span>)} rows={sums((run) => run.model)} rowKey={(row) => row.name} empty="No run named a model." />
      </Panel>
    </PageGrid>
  );
}

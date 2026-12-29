import type { Metadata } from "next";

import { AppLink } from "@/components/AppLink";
import { EmptyState } from "@/components/EmptyState";
import { ModelUsePanel } from "@/components/ModelUsePanel";
import { PageGrid } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { ThinkerChip } from "@/components/ThinkerChip";
import { PluginsPanel } from "@/components/PluginsPanel";
import { Tiles } from "@/components/Tiles";
import { Alert } from "@/components/ui/alert";
import { StatusDot, statusText } from "@/components/views/PipelineCanvas";
import { DemoPanel } from "@/components/views/DemoPanel";
import { LiveProvider } from "@/components/views/LiveContext";
import { RebuildPanel } from "@/components/views/RebuildPanel";
import { StopBadge } from "@/components/views/StopBadge";
import { SystemState } from "@/components/views/SystemState";
import { getManifest, getNotes, listRepos } from "@/lib/board";
import { getCatalogue, withCatalogue } from "@/lib/catalog";
import { getFindings } from "@/lib/findings";
import { formatCost, formatDateTime, formatInt, headSnapshot, shortCommit } from "@/lib/format";
import { idleReason } from "@/lib/idle";
import { replayRuns, roundSums, thinkerStates } from "@/lib/pipeline";
import { pluginRows } from "@/lib/plugins";
import { lastCommand, roundRunning } from "@/lib/runNow";
import { canReview, currentViewer } from "@/lib/viewer";

export const metadata: Metadata = { title: "Runs and cost" };

/** A last attempt with one of these did not get through: the thinker has work left. */
const OPEN = new Set(["failed", "partial", "waits"]);

export default async function RunsPage(props: PageProps<"/[repo]/runs">) {
  const { repo } = await props.params;
  const exported = await getManifest(repo);

  if (!exported || exported.runs.length === 0) {
    const known = exported ? undefined : (await listRepos()).find((entry) => entry.name === repo);
    // No run yet, but the pipeline is code: every thinker is drawn as never ran, and the first round shows live.
    const catalogue = await getCatalogue();
    return (
      <LiveProvider repo={repo}>
        <PageGrid>
          <PageHeader title="Runs and cost" description={`Steps, state and cost of the ${exported?.display_name ?? known?.display_name ?? repo} analysis.`} />
          <EmptyState title="No run recorded yet" command="checky run">
            <p>After a run, this page shows every thinker, what it did and what it cost.</p>
          </EmptyState>
          {catalogue ? (
            <SystemState
              repo={repo}
              states={thinkerStates({
                ...catalogue,
                runs: [],
                all_snapshots: [],
                all_pairs: [],
                board_kinds: {},
              })}
              sources={catalogue.sources}
              levels={catalogue.levels}
              replay={null}
              lastRound={null}
              budget={exported?.budget ?? {}}
              canRun={canReview((await currentViewer())?.role)}
              started={roundRunning(repo)}
            />
          ) : null}
        </PageGrid>
      </LiveProvider>
    );
  }

  // the pipeline is drawn from the catalogue of the running code, the state of each thinker from the export
  const manifest = await withCatalogue(exported);
  const states = thinkerStates(manifest);
  // the frames whose last attempt did not get through, with the reason the run gave
  const open = states.flatMap((state) => state.dots.filter((dot) => OPEN.has(dot.status)).map((dot) => ({ state, dot })));
  const [findings, metricNotes] = await Promise.all([getFindings(repo), getNotes(repo, "metric.value")]);
  const plugins = pluginRows(states, findings.ranked, metricNotes, OPEN, manifest.broken_plugins);
  const openThinkers = new Set(open.map((item) => item.state.thinker.id)).size;
  const head = headSnapshot(manifest);
  const usage = manifest.usage;
  const analysis = manifest.usage_analysis;
  const today = Object.values(manifest.budget).reduce((sum, provider) => sum + provider.spent_today_usd, 0);
  const perDay = Object.values(manifest.budget).reduce<number | null>((sum, provider) => (provider.per_day_usd === null ? sum : (sum ?? 0) + provider.per_day_usd), null);
  const last = roundSums(manifest).find((round) => round.round !== null);
  const waiting = manifest.reviews_waiting.pending;
  const admin = canReview((await currentViewer())?.role);
  // for the panel on what was sent to a model: the notes of current runs, and those no model wrote
  const currentRuns = manifest.runs.filter((run) => run.current);
  const notes = currentRuns.reduce((sum, run) => sum + run.notes, 0);
  const withoutModel = currentRuns.filter((run) => run.type === "deterministic" || run.type === "feeder").reduce((sum, run) => sum + run.notes, 0);
  const byCost = Object.entries(usage.by_thinker)
    .sort(([, a], [, b]) => (b.cost_usd ?? 0) - (a.cost_usd ?? 0))
    .map(([thinker]) => thinker);

  return (
    <LiveProvider repo={repo}>
      <PageGrid>
        <PageHeader
          title="Runs and cost"
          description={`Steps, state and cost of the ${manifest.display_name} analysis.`}
          meta={manifest.generated_at ? <span>exported {formatDateTime(manifest.generated_at)}</span> : null}
        />

        <Tiles
          data-checky-box=""
          data-checky-title="State of the analysis"
          items={[
            {
              label: "Head analysed",
              value: head ? <span className="font-mono">{shortCommit(head.commit)}</span> : "none",
              hint: head ? `commit of ${formatDateTime(head.date)}` : undefined,
              info: "The newest commit the analysis has seen. The watcher fetches the repository and moves this on.",
            },
            {
              label: "Open",
              value: formatInt(openThinkers),
              hint: [
                openThinkers === 1 ? "thinker has work left" : "thinkers have work left",
                manifest.idle.length > 0 ? `${manifest.idle.length} with no input` : "",
                waiting > 0 ? `${waiting} reviewed decisions wait` : "",
              ]
                .filter(Boolean)
                .join(", "),
              info: "A thinker has work left when its last attempt on a snapshot failed, was stopped early, or wrote only a part. The list below says why.",
            },
            {
              label: "Cost of the analysis",
              value: formatCost(analysis?.cost_usd ?? usage.cost_usd),
              hint: <AppLink href={`/${repo}/runs/cost`}>{formatCost(usage.cost_usd)} on this board in all, every run</AppLink>,
              info: "Cost of the runs whose output the pages show. The cost page lists every round and every run with its tokens.",
            },
            ...(Object.keys(manifest.budget).length > 0
              ? [
                  {
                    label: "Spent today",
                    value: formatCost(today),
                    hint: perDay !== null ? `of ${formatCost(perDay)} per day` : "no limit per day",
                    info: "From the usage log for the current day in UTC, as of this export. The log counts every board of this machine.",
                  },
                ]
              : []),
          ]}
        />

        {manifest.levels.length === 0 ? (
          <Alert variant="warning" className="block">
            The catalogue of the thinkers is not at hand, so the pipeline cannot be drawn. The dashboard asks <code>checky catalog --pipeline</code> for it, and that command did not answer: the server
            log says why. The <AppLink href={`/${repo}/runs/cost`}>cost page</AppLink> works with this export.
          </Alert>
        ) : (
          <SystemState
            repo={repo}
            states={states}
            sources={manifest.sources}
            levels={manifest.levels}
            replay={replayRuns(manifest)}
            lastRound={
              last?.round
                ? {
                    source: last.round.source,
                    finished_at: last.round.finished_at,
                    runs: last.runs.length,
                    cost_usd: last.cost_usd,
                  }
                : null
            }
            budget={manifest.budget}
            canRun={admin}
            started={roundRunning(repo)}
          />
        )}

        {open.length > 0 ? (
          <Panel title="Work that is left" description="the last attempt did not get through, and why" id="open">
            <ul className="m-0 flex list-none flex-col gap-2.5 p-0 text-[13px]">
              {open.map(({ state, dot }) => (
                <li key={`${state.thinker.id}:${dot.frame}`} className="flex flex-col items-start gap-x-3 gap-y-1 sm:flex-row sm:items-baseline">
                  <span className="flex shrink-0 items-center gap-2">
                    <StatusDot status={dot.status} />
                    <ThinkerChip thinker={state.thinker.id} type={state.thinker.type} />
                    <span className="font-mono text-muted-foreground">{dot.label}</span>
                  </span>
                  <span className="flex flex-col items-start gap-1 [overflow-wrap:anywhere]">
                    <StopBadge error={dot.run?.error} />
                    <span className={dot.status === "failed" ? "text-destructive" : "text-muted-foreground"}>
                      {dot.run?.error ?? (dot.run && dot.run.rejected > 0 ? `the write gate refused ${dot.run.rejected} of its notes, the next run asks for them again` : statusText(dot.status))}
                      {dot.run && !dot.run.current ? " The pages show the output of an earlier run." : ""}
                    </span>
                  </span>
                </li>
              ))}
            </ul>
          </Panel>
        ) : null}

        <ModelUsePanel sent={analysis?.input_tokens ?? usage.input_tokens} source={manifest.head_source} thinkers={manifest.thinkers} order={byCost} notes={notes} withoutModel={withoutModel} />

        {manifest.idle.length > 0 ? (
          <Panel title="Thinkers with nothing to work on" description="they never ran on this board, and why" id="idle">
            <ul className="m-0 flex list-none flex-col gap-3 p-0 text-[13px]">
              {manifest.idle.map((entry) => (
                <li key={entry.thinker} className="flex flex-col items-start gap-1 sm:flex-row sm:gap-3">
                  <ThinkerChip thinker={entry.thinker} type={entry.type} className="shrink-0" />
                  <span className="text-muted-foreground [overflow-wrap:anywhere]">{idleReason(entry)}</span>
                </li>
              ))}
            </ul>
          </Panel>
        ) : null}

        <PluginsPanel repo={repo} rows={plugins} names={new Map(findings.ranked.map((finding) => [finding.detector, finding.names]))} />

        {manifest.switched_off.length > 0 ? (
          <Panel title="Switched off" description="features that do not run in this installation" id="switched-off">
            <ul className="m-0 flex list-none flex-col gap-2 p-0 text-[13px]">
              {manifest.switched_off.map((entry) => (
                <li key={entry.id} className="flex flex-col items-start gap-x-3 sm:flex-row sm:items-baseline">
                  <span className="shrink-0 font-medium">{entry.label}</span>
                  {entry.reason.startsWith("needs ") ? <span className="text-muted-foreground">{entry.reason}</span> : null}
                </li>
              ))}
            </ul>
          </Panel>
        ) : null}

        {admin && manifest.demo ? <DemoPanel repo={repo} /> : null}
        {admin ? <RebuildPanel repo={repo} name={manifest.display_name} spent={usage.cost_usd} backups={manifest.backups} last={lastCommand(repo)} /> : null}
      </PageGrid>
    </LiveProvider>
  );
}

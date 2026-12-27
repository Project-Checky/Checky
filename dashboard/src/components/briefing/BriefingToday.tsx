import { shellWideAlign } from "@/components/shell";
import { getNotes } from "@/lib/board";
import { lookFirst, topicsOf } from "@/lib/briefingRows";
import { getModuleGraph } from "@/lib/graph";
import type { Persona } from "@/lib/persona";
import { withParams } from "@/lib/snapshots";
import { comparisonLabel, cutToModule, monthLabel, shortDay, withAllStructure, type Facts, type Today, type TodayBriefing } from "@/lib/today";
import { cn } from "@/lib/utils";

import { ModulePicker } from "./EngineerMap";
import { Figures } from "./Figures";
import { Hero, ModuleChip } from "./Hero";
import { BriefingMotion } from "./Motion";
import { DecidedRow, decidedSince, LookFirstPanel, TopicGroup, TopicRow } from "./TopicRows";
import { UsualStrip } from "./UsualStrip";
import { VerdictLedger } from "./VerdictLedger";
import { forRole, markedFigure, standingFor } from "./words";

const MAX_TILES = 3;

/** The start of the period in a heading: "Friday", "28 Oct", "Feb 2025". */
export function sinceWord(facts: Facts): string {
  if (facts.compare === "prev") return comparisonLabel(facts).replace(/^Since /, "");
  if (facts.compare === "t0") return monthLabel(facts.window.fromDate) || facts.window.fromDay;
  return shortDay(facts.window.fromDate) || facts.window.fromDay;
}

interface BriefingTodayProps {
  repo: string;
  role: Persona;
  today: Today & { briefing: TodayBriefing };
  /** Search param "module": the module the Engineer cut the page to. */
  module?: string;
}

/**
 * The start page of a repository for one role and one comparison (docs/adr/0254, 0325): what Checky says, the
 * key figures, the one change to look at first, and the topics under three questions: what is wrong, what to
 * keep an eye on, what happened since the reader last looked. The model wrote the hero text and the sentences
 * of the topics it chose; every number and every chart comes from the facts note. The analysis charts are on
 * the Insights page.
 */
export async function BriefingToday({ repo, role, today, module }: BriefingTodayProps) {
  const { facts, briefing, comparisons, manifest } = today;
  const cto = role !== "engineer";
  const [graph, drift, decisions] = await Promise.all([cto ? null : getModuleGraph(repo), cto || !module ? [] : getNotes(repo, "drift.item"), getNotes(repo, "adr")]);

  const mine = forRole(facts.candidates, role);
  // The Engineer can cut the page to one module: a module of the newest snapshot, or one the facts name.
  const moduleNames = cto ? [] : [...new Set([...(graph?.modules ?? []).map((entry) => entry.name), ...mine.flatMap((candidate) => candidate.modules)])].sort((a, b) => a.localeCompare(b));
  const chosen = module && moduleNames.includes(module) ? module : "";
  // The facts keep the largest changes of the module graph. The cut to one module reads all of them.
  const shown = chosen ? cutToModule(withAllStructure(mine, drift, facts.note.frame), briefing.tiles, chosen) : { candidates: mine, tiles: briefing.tiles };

  const tiles = shown.tiles.filter((tile) => tile.type).slice(0, MAX_TILES);
  const topics = topicsOf(shown.candidates, tiles, chosen ? shown.candidates : facts.candidates, standingFor(role));
  const rows = [...topics.wrong, ...topics.watch, ...topics.happened];
  // The change to look at first and the decisions are about the whole repository.
  const look = chosen ? null : lookFirst(facts);
  const decided = chosen ? null : decidedSince(decisions, facts.window.eventsFrom || facts.window.fromDate);

  // The comparison shown by default stays out of the address.
  const since = facts.compare === today.byDefault ? undefined : facts.compare;
  const address = (params: { since?: string; module?: string }) => withParams(`/${repo}`, { since, module: chosen || undefined, ...params });
  const from = sinceWord(facts);
  const row = (topic: (typeof rows)[number]) => <TopicRow key={topic.key} repo={repo} topic={topic} facts={facts} since={since} briefingId={briefing.note.id} />;

  return (
    <div data-shell-wide className="flex min-w-0 flex-col">
      <BriefingMotion stamp={manifest.generated_at} view={`${role}|${facts.compare}|${chosen}`} />
      <Hero
        repo={repo}
        facts={facts}
        briefing={briefing}
        comparisons={comparisons}
        hrefFor={(compare) => address({ since: compare === today.byDefault ? undefined : compare })}
        firstTile={rows[0]?.key}
      >
        {chosen ? <ModuleChip module={chosen} clearHref={address({ module: undefined })} /> : null}
      </Hero>

      <div className={cn(shellWideAlign, "flex min-w-0 flex-col gap-4 lg:gap-5")}>
        <Figures figures={facts.figures} factsId={facts.note.id} marked={markedFigure(facts, rows)} />

        {cto ? null : (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <ModulePicker modules={moduleNames} module={chosen} />
          </div>
        )}

        {look ? <LookFirstPanel repo={repo} look={look} since={since} factsId={facts.note.id} /> : null}

        {/* Over the long period the first question is whether the repository got better: the counted answer. */}
        {facts.compare === "t0" && !chosen ? <VerdictLedger repo={repo} /> : null}

        {rows.length === 0 && !decided ? (
          <TopicGroup
            title={chosen ? `Nothing about ${chosen} since ${from}` : `All quiet since ${from}`}
            count={0}
            empty={chosen ? "No news of this comparison names this module." : "Nothing measured is wrong, and nothing needs watching."}
          />
        ) : (
          <>
            <TopicGroup title="What is wrong" count={topics.wrong.length} empty="Nothing measured is wrong right now.">
              {topics.wrong.map(row)}
            </TopicGroup>
            <TopicGroup title="Keep an eye on" count={topics.watch.length} empty="Nothing needs watching.">
              {topics.watch.map(row)}
            </TopicGroup>
            {topics.happened.length > 0 || decided ? (
              <TopicGroup title={`What happened since ${from}`} count={topics.happened.length + (decided ? 1 : 0)}>
                {topics.happened.map(row)}
                {decided ? <DecidedRow repo={repo} decided={decided} since={from} param={since} factsId={facts.note.id} /> : null}
              </TopicGroup>
            ) : null}
          </>
        )}

        <UsualStrip facts={facts} news={[]} usual={topics.usual} />
      </div>
    </div>
  );
}

import { ChevronRightIcon, TriangleAlert, XIcon } from "lucide-react";

import { AppLink } from "@/components/AppLink";
import { sinceWords, type Landed } from "@/components/briefing/ChangeTreemap";
import { topicHref } from "@/components/briefing/TopicRows";
import { Panel } from "@/components/Panel";
import { subTitle } from "@/components/type";
import { Button } from "@/components/ui/button";
import { changeTitle, measuredTopic, topicKey } from "@/lib/briefingRows";
import { formatInt } from "@/lib/format";
import { changeName, changesOf, type ByModule, type ModuleChange } from "@/lib/insightsFacts";
import { moduleHref } from "@/lib/links";
import { shortDay, type Candidate, type Facts } from "@/lib/today";

// The module a reader chose on the map "Changes by module" (docs/adr/0334): its numbers, the topics of the
// briefing that name it, and its merged changes of the comparison. The list of changes is the field
// "by_module" of the insights.facts note (internal/kind/news.go): the export holds a part of the changes
// only, so the page cannot list them itself.

/** The rows of the list that stand open. The others are behind "Show n more". */
const FIRST_ROWS = 8;

const plural = (count: number, word: string) => `${formatInt(count)} ${word}${count === 1 ? "" : "s"}`;

/** The mark of the module filter in the header of the page. The cross clears the filter. */
export function ModuleFilter({ module, clearHref }: { module: string; clearHref: string }) {
  return (
    <span className="inline-flex min-h-7 max-w-full items-center gap-1 rounded-sm bg-muted py-0.5 pr-0.5 pl-2.5 text-xs text-foreground">
      <span className="min-w-0 [overflow-wrap:anywhere]">
        Filtered to <span className="font-mono font-semibold">{module}</span>
      </span>
      <AppLink
        href={clearHref}
        scroll={false}
        aria-label={`Clear the filter ${module}`}
        title="Show the whole repository"
        className="inline-flex size-6 shrink-0 items-center justify-center rounded-full text-foreground transition-colors hover:bg-border focus-visible:outline-2"
      >
        <XIcon className="size-3.5" aria-hidden="true" />
      </AppLink>
    </span>
  );
}

/**
 * The topics of the briefing about a module, one per topic page, each with whether the map marks the module
 * for it. They are the candidates the role sees that name the module, and the news the map marks it for (a
 * new rule break, a change of structure): the red frame of a tile always has its sentence here.
 */
function topicsOf(facts: Facts, role: string, module: Landed): { key: string; candidate: Candidate; warn: boolean }[] {
  const names = (candidate: Candidate) => candidate.modules.includes(module.module);
  const marks = (candidate: Candidate) => module.news.includes(candidate.type) && candidate.direction !== "better";
  const out = new Map<string, { key: string; candidate: Candidate; warn: boolean }>();
  for (const candidate of facts.candidates) {
    if (candidate.type === "decision") continue;
    // The map marks a module that joined a cycle, which the candidate of the structure may not name itself.
    const marked = marks(candidate) && (names(candidate) || !facts.candidates.some((other) => other.type === candidate.type && marks(other) && names(other)));
    if (!marked && !(names(candidate) && candidate.roles.includes(role))) continue;
    const key = topicKey(candidate);
    if (!out.has(key)) out.set(key, { key, candidate, warn: marked });
  }
  return [...out.values()].sort((a, b) => Number(b.warn) - Number(a.warn));
}

function ChangeRow({ change }: { change: ModuleChange }) {
  const title = change.ref.startsWith("pr:") ? changeTitle(change.title) : change.title.replace(/`/g, "");
  return (
    <li className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 py-2 first:pt-0 last:pb-0">
      {change.url ? (
        <a href={change.url} target="_blank" rel="noreferrer" className="min-w-0 flex-1 basis-[16rem] font-medium text-foreground no-underline [overflow-wrap:anywhere] hover:text-primary hover:underline">
          {title}
        </a>
      ) : (
        <span className="min-w-0 flex-1 basis-[16rem] font-medium [overflow-wrap:anywhere]">{title}</span>
      )}
      <span className="shrink-0 text-xs whitespace-nowrap text-muted-foreground tabular-nums">
        {changeName(change.ref)} · {shortDay(change.day) || change.day}
      </span>
    </li>
  );
}

interface ModulePanelProps {
  repo: string;
  facts: Facts;
  /** The role of the reader: the topics are the ones the briefing of this role can show. */
  role: string;
  module: Landed;
  /** The lists of changes of the note. null: the note was written before it held them, or there is no note. */
  byModule: ByModule | null;
  /** The search param "since" of the page, or undefined for the comparison shown by default. */
  since: string | undefined;
}

export function ModulePanel({ repo, facts, role, module, byModule, since }: ModulePanelProps) {
  const when = sinceWords(facts);
  const topics = topicsOf(facts, role, module);
  const changes = byModule ? changesOf(byModule, module.module) : [];
  const first = changes.slice(0, FIRST_ROWS);
  const more = changes.slice(FIRST_ROWS);
  const data = `${module.module}: ${formatInt(module.loc)} lines of code, ${plural(module.changes, "merged change")} ${when}${topics.length > 0 ? `, named by ${plural(topics.length, "topic")} of the briefing` : ""}`;

  return (
    <Panel
      id="module"
      data-checky-target="module"
      data-checky-title={module.module}
      data-checky-data={data}
      data-checky-sources={facts.note.id}
      title={<span className="font-mono [overflow-wrap:anywhere]">{module.module}</span>}
      description={`${formatInt(module.loc)} lines of code · ${plural(module.changes, "merged change")}`}
      className="scroll-mt-4"
      actions={
        <Button asChild variant="outline" size="sm">
          <AppLink href={moduleHref(repo, module.module)}>
            Open on Map
            <ChevronRightIcon data-icon="inline-end" aria-hidden="true" />
          </AppLink>
        </Button>
      }
      bodyClassName="grid gap-x-10 gap-y-5 lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]"
    >
      <section className="flex min-w-0 flex-col gap-2">
        <h3 className={subTitle}>In the briefing</h3>
        {topics.length === 0 ? (
          <p className="text-sm text-muted-foreground">No topic of this comparison names this module.</p>
        ) : (
          <ul className="m-0 flex list-none flex-col divide-y divide-border p-0 text-[13px]">
            {topics.map(({ key, candidate, warn }) => (
              <li key={key} className="py-2 first:pt-0 last:pb-0">
                <AppLink href={topicHref(repo, key, since)} className="group flex items-start gap-2 text-foreground no-underline">
                  {warn ? <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-destructive" aria-hidden="true" /> : null}
                  <span className="min-w-0 flex-1 [overflow-wrap:anywhere] group-hover:text-primary group-hover:underline">{measuredTopic(candidate).statement}</span>
                  <ChevronRightIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                </AppLink>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="flex min-w-0 flex-col gap-2">
        <h3 className={subTitle}>Merged changes</h3>
        {module.changes === 0 ? (
          <p className="text-sm text-muted-foreground">No merged change touched this module {when}.</p>
        ) : changes.length === 0 ? (
          <p className="text-sm text-muted-foreground">This export does not list the changes of a module yet. The list appears after the next run.</p>
        ) : (
          <>
            <ul className="m-0 flex list-none flex-col divide-y divide-border p-0 text-[13px]">
              {first.map((change) => (
                <ChangeRow key={change.ref} change={change} />
              ))}
            </ul>
            {more.length > 0 ? (
              <details className="text-[13px]">
                <summary className="w-fit cursor-pointer link-line">Show {formatInt(more.length)} more</summary>
                <ul className="m-0 mt-2 flex list-none flex-col divide-y divide-border border-t border-border p-0 pt-2">
                  {more.map((change) => (
                    <ChangeRow key={change.ref} change={change} />
                  ))}
                </ul>
              </details>
            ) : null}
            {module.changes > changes.length ? (
              <p className="text-xs text-muted-foreground">
                The newest {formatInt(changes.length)} of {formatInt(module.changes)} merged changes.
              </p>
            ) : null}
          </>
        )}
      </section>
    </Panel>
  );
}

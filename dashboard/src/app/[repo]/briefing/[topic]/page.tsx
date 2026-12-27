import { ChevronLeftIcon } from "lucide-react";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { AppLink } from "@/components/AppLink";
import { sinceWord } from "@/components/briefing/BriefingToday";
import { CheckyExplains } from "@/components/briefing/CheckyExplains";
import { LookFirstFacts, TopicExhibit } from "@/components/briefing/TopicExhibit";
import { topicHref } from "@/components/briefing/TopicRows";
import { formatCount, forRole, standingFor, typeName, usualText } from "@/components/briefing/words";
import { Chip } from "@/components/Chip";
import { decisionHref } from "@/components/DecisionRow";
import { noteHref, NoteLink } from "@/components/NoteLink";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { RESULT_LINK } from "@/components/ResultCard";
import { Tiles, type TileItem } from "@/components/Tiles";
import { Badge } from "@/components/ui/badge";
import { lead, said } from "@/lib/agenda";
import { getNoteIndex } from "@/lib/board";
import { changeTitle, lookFirst, measuredTopic, topicKey, topicsOf, type Topic } from "@/lib/briefingRows";
import { changeDetail, openFor } from "@/lib/changeDetail";
import { cleanRefs } from "@/lib/checkySources";
import { findingsHref } from "@/lib/links";
import { parsePersona } from "@/lib/persona";
import { firstParam, withParams } from "@/lib/snapshots";
import { comparisonPhrase, getToday, shortDay, type Candidate, type FactEntry } from "@/lib/today";

export const metadata: Metadata = { title: "Briefing topic" };

/** The page that shows everything of one type of news, with the words of its link. null: only the items themselves go deeper. */
function deeper(repo: string, candidate: Candidate, pair: string | undefined): { href: string; label: string } | null {
  switch (candidate.type) {
    case "rule-break":
      return { href: findingsHref(repo, { detector: "rule_violation" }), label: "Open the findings of the rule" };
    case "structure":
    case "endpoints":
      return { href: withParams(`/${repo}/drift`, { pair }), label: "Open in Drift" };
    case "findings":
      return { href: findingsHref(repo), label: "Open the findings" };
    case "large-change":
    case "hotspot-change":
    case "bug-reports":
    case "ai-marker":
    case "review":
      return { href: `/${repo}/insights`, label: "Open in Insights" };
    case "team":
      return { href: `/${repo}/team`, label: "Open the team page" };
    default:
      return null;
  }
}

/** One measured item with the one click that leads further: its note in the app, or its page on GitHub. */
function Item({ repo, entry, known }: { repo: string; entry: FactEntry; known: { has(id: string): boolean } }) {
  return (
    <li className="flex flex-wrap items-baseline justify-between gap-x-5 gap-y-1 py-2.5 first:pt-0 last:pb-0">
      <span className="min-w-0 flex-1 basis-[24rem] [overflow-wrap:anywhere]">
        <span className="font-medium">{entry.ref.startsWith("pr:") ? changeTitle(entry.title) : entry.title.replace(/`/g, "")}</span>
        {entry.detail ? <span className="block text-[13px] text-muted-foreground">{entry.detail.replace(/`/g, "")}</span> : null}
      </span>
      <span className="flex flex-none flex-wrap items-baseline gap-x-4 gap-y-1">
        {entry.url ? (
          <a href={entry.url} target="_blank" rel="noreferrer" className={RESULT_LINK}>
            Open on GitHub
          </a>
        ) : null}
        {entry.note && known.has(entry.note) ? (
          <NoteLink repo={repo} id={entry.note} className={RESULT_LINK}>
            Open the note
          </NoteLink>
        ) : null}
      </span>
    </li>
  );
}

/** Rows of a name, a bar and a count, the largest first. `max` is the count of the full bar. */
function Bars({ rows, max, unit }: { rows: readonly { name: string; value: number; href?: string }[]; max: number; unit: string }) {
  return (
    <div className="grid grid-cols-[minmax(0,max-content)_minmax(48px,1fr)_minmax(0,max-content)] items-center gap-x-3.5 gap-y-2 text-[13px] tabular-nums">
      {rows.map((row) => (
        <div key={row.name} className="contents">
          {row.href ? (
            <a href={row.href} target="_blank" rel="noreferrer" className="min-w-0 font-mono text-xs link-line [overflow-wrap:anywhere]">
              {row.name}
            </a>
          ) : (
            <span className="min-w-0 [overflow-wrap:anywhere]">{row.name}</span>
          )}
          <span className="relative block h-2 rounded-full bg-muted">
            <span className="absolute inset-y-0 left-0 rounded-full bg-chart-1" style={{ width: `${Math.max(1.5, (row.value / Math.max(1, max)) * 100)}%` }} />
          </span>
          <span className="font-semibold">
            {formatCount(row.value)} <span className="font-normal text-muted-foreground">{unit}</span>
          </span>
        </div>
      ))}
    </div>
  );
}

/** The last part of a path, with the folder in front of it when the name alone says little. */
function fileName(path: string): string {
  const parts = path.split("/");
  const name = parts.at(-1) ?? path;
  return /^index\.[a-z]+$/.test(name) && parts.length > 1 ? `${parts.at(-2)}/${name}` : name;
}

/**
 * One topic of the briefing, one level deeper (docs/adr/0325): the sentence and why it matters, the chart, every
 * measured item with the click that leads further, and the pages that show more. The panels are named by what
 * they hold, not by a question, and nothing says who wrote a sentence.
 */
export default async function BriefingTopicPage(props: PageProps<"/[repo]/briefing/[topic]">) {
  const [{ repo, topic: key }, searchParams] = await Promise.all([props.params, props.searchParams]);
  const role = parsePersona(searchParams.persona);
  const today = await getToday(repo, role, firstParam(searchParams.since));
  if (!today) notFound();
  const { facts, briefing, manifest } = today;
  const since = facts.compare === today.byDefault ? undefined : facts.compare;
  const known = await getNoteIndex(repo);
  const back = (
    <AppLink href={withParams(`/${repo}`, { since })} className="inline-flex items-center gap-1 text-[13px] link-line">
      <ChevronLeftIcon className="size-4" aria-hidden="true" />
      Briefing, {comparisonPhrase(facts)}
    </AppLink>
  );

  if (key === "look-first") {
    const look = lookFirst(facts);
    if (!look) notFound();
    // Every candidate that names the change, with what it measured about it.
    const signs = facts.candidates.flatMap((candidate) => candidate.entries.filter((entry) => entry.ref === look.ref).map((entry) => ({ candidate, entry })));
    const detail = await changeDetail(repo, Number(look.number.replace(/\D/g, "")));
    const code = look.url.replace(/\/pull\/\d+.*$/, "");
    const figures: TileItem[] = [
      ...(detail && detail.additions !== null && detail.deletions !== null
        ? [{ label: "Lines changed", value: `+${formatCount(detail.additions)} / −${formatCount(detail.deletions)}`, hint: `in ${formatCount(look.files)} file paths` }]
        : [{ label: "File paths changed", value: formatCount(look.files), hint: look.limit ? `99 of 100 changes stay under ${formatCount(look.limit)}` : undefined }]),
      ...(detail && detail.approvals !== null
        ? [
            {
              label: "Approvals before the merge",
              value: formatCount(detail.approvals),
              hint: [detail.reviewComments !== null ? `${formatCount(detail.reviewComments)} review comment${detail.reviewComments === 1 ? "" : "s"}` : "", detail.conversationComments !== null ? `${formatCount(detail.conversationComments)} comments in the thread` : ""].filter(Boolean).join(", "),
            },
          ]
        : []),
      ...(detail && detail.minutesToMerge !== null
        ? [{ label: "Open for", value: openFor(detail.minutesToMerge), hint: detail.selfMerge ? "from opening to the merge; merged by its author" : "from opening to the merge" }]
        : []),
      ...(detail?.checks ? [{ label: "Check runs", value: formatCount(detail.checks.runs), hint: `${formatCount(detail.checks.failed)} failed` }] : []),
      ...(detail?.mergedAt ? [{ label: "Merged", value: shortDay(detail.mergedAt) || detail.mergedAt.slice(0, 10), hint: `inside ${comparisonPhrase(facts)}` }] : []),
    ];
    const modules = detail?.modules ?? [];
    const files = detail?.files ?? [];
    // The review note counts added lines in production files, in at most 300 files of a commit (internal/kind/change.go).
    const counted = look.files > 300 ? "Production code, counted in the first 300 files of the commit" : "Production code";
    const explainText = [look.title, look.why, ...figures.map((figure) => `${figure.label}: ${String(figure.value)}${figure.hint ? ` (${String(figure.hint)})` : ""}`), ...signs.map(({ candidate, entry }) => `${candidate.title}: ${entry.detail}`)].join("\n");
    const explainSources = cleanRefs([`${facts.note.id}#${look.ref}`, detail?.notes.change, detail?.notes.review, detail?.notes.pull, ...(detail?.decisions.map((decision) => decision.id) ?? [])].filter(Boolean));
    const boxSources = explainSources.join(" ");
    return (
      <PageStack>
        <PageHeader breadcrumb={back} title={`${look.number} · ${look.title}`} description={look.why} />
        <CheckyExplains repo={repo} title={`Pull request ${look.number}: ${look.title}`} text={explainText} sources={explainSources} initial={look.why} mood="alarmed" />
        {figures.length > 1 ? <Tiles items={figures} data-checky-box="" data-checky-title="Measured for this change" data-checky-sources={boxSources} /> : null}
        <PageGrid>
          <div className="col-span-12 flex min-w-0 flex-col gap-4 lg:col-span-8 lg:gap-5">
            <Panel data-checky-sources={boxSources} title="Reach of the change">
              <LookFirstFacts look={look} />
            </Panel>
            {modules.length > 0 ? (
              <Panel data-checky-sources={boxSources} title="Added lines per module" description={modules.length > 10 ? `${counted} · the 10 largest of ${modules.length} modules` : counted}>
                <Bars rows={modules.slice(0, 10).map(([name, value]) => ({ name, value }))} max={modules[0]![1]} unit="lines" />
              </Panel>
            ) : null}
            {files.length > 0 ? (
              <Panel data-checky-sources={boxSources} title="Files with the most added lines" description={files.length > 8 ? `${counted} · the 8 largest of ${formatCount(files.length)} files` : counted}>
                <Bars
                  rows={files.slice(0, 8).map(([path, value]) => ({ name: fileName(path), value, href: code && detail?.mergeCommit ? `${code}/blob/${detail.mergeCommit}/${path}` : undefined }))}
                  max={files[0]![1]}
                  unit="lines"
                />
              </Panel>
            ) : null}
            <Panel data-checky-sources={boxSources} title="Warning signs" description={`${signs.length} warning sign${signs.length === 1 ? "" : "s"} name this change`}>
              <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
                {signs.map(({ candidate, entry }) => (
                  <li key={candidate.type} className="flex flex-wrap items-baseline justify-between gap-x-5 gap-y-1 py-2.5 first:pt-0 last:pb-0">
                    <span className="min-w-0 flex-1 basis-[24rem]">
                      <span className="font-medium">{candidate.title.replace(/`/g, "")}</span>
                      {entry.detail ? <span className="block text-[13px] text-muted-foreground">{entry.detail.replace(/`/g, "")}</span> : null}
                    </span>
                    <AppLink href={topicHref(repo, topicKey(candidate), since)} className={RESULT_LINK}>
                      Open the topic
                    </AppLink>
                  </li>
                ))}
              </ul>
            </Panel>
          </div>
          <div className="col-span-12 flex min-w-0 flex-col gap-4 lg:col-span-4 lg:gap-5">
            {detail?.description ? (
              <Panel data-checky-sources={boxSources} title="Description of the pull request">
                <p className="text-[13px] leading-relaxed [overflow-wrap:anywhere]">{lead(detail.description, 620)}</p>
              </Panel>
            ) : null}
            {detail && detail.decisions.length > 0 ? (
              <Panel data-checky-sources={boxSources} title={detail.decisions.length === 1 ? "Decision read out of this change" : "Decisions read out of this change"}>
                <ul className="m-0 flex list-none flex-col gap-4 p-0">
                  {detail.decisions.map((decision) => (
                    <li key={decision.id} className="flex flex-col items-start gap-1.5">
                      <span className="font-medium [overflow-wrap:anywhere]">{decision.title}</span>
                      <span className="text-[13px] leading-relaxed text-muted-foreground [overflow-wrap:anywhere]">{lead(said(decision.decision), 260)}</span>
                      <AppLink href={decisionHref(repo, decision.id)} className={RESULT_LINK}>
                        Open the brief
                      </AppLink>
                    </li>
                  ))}
                </ul>
              </Panel>
            ) : null}
            <Panel title="Links">
              <div className="flex flex-col items-start gap-2.5 text-[13px]">
                {look.url ? (
                  <>
                    <a href={look.url} target="_blank" rel="noreferrer" className={RESULT_LINK}>
                      Pull request on GitHub
                    </a>
                    <a href={`${look.url}/files`} target="_blank" rel="noreferrer" className={RESULT_LINK}>
                      Changed files on GitHub
                    </a>
                  </>
                ) : null}
                {code && detail?.mergeCommit ? (
                  <a href={`${code}/commit/${detail.mergeCommit}`} target="_blank" rel="noreferrer" className={RESULT_LINK}>
                    Merge commit <span className="font-mono text-xs">{detail.mergeCommit.slice(0, 7)}</span>
                  </a>
                ) : null}
                {detail?.notes.change && known.has(detail.notes.change) ? (
                  <AppLink href={noteHref(repo, detail.notes.change)} className={RESULT_LINK}>
                    Note of the change, with its trace
                  </AppLink>
                ) : null}
                {detail?.notes.review && known.has(detail.notes.review) ? (
                  <AppLink href={noteHref(repo, detail.notes.review)} className={RESULT_LINK}>
                    Note of the review
                  </AppLink>
                ) : null}
                <AppLink href={`/${repo}/insights`} className={RESULT_LINK}>
                  All changes of the period in Insights
                </AppLink>
              </div>
            </Panel>
          </div>
        </PageGrid>
      </PageStack>
    );
  }

  const topics = topicsOf(forRole(facts.candidates, role), (briefing?.tiles ?? []).filter((tile) => tile.type).slice(0, 3), facts.candidates, standingFor(role));
  const candidate = facts.candidates.find((entry) => topicKey(entry) === key);
  const topic: Topic | undefined = [...topics.wrong, ...topics.watch, ...topics.happened].find((entry) => entry.key === key) ?? (candidate ? measuredTopic(candidate) : undefined);
  if (!topic) notFound();
  const pair = manifest.all_pairs.find((entry) => entry.frame === facts.note.frame)?.label;
  const more = deeper(repo, topic.candidate, pair);
  const items = topic.candidate.entries;
  const measured = topic.candidate;
  const from = sinceWord(facts);
  const stated = measured.facts.map((fact) => fact.replace(/`/g, "")).filter(Boolean);
  const figures: TileItem[] = [
    ...(measured.value !== null
      ? [{ label: `Measured since ${from}`, value: measured.of !== null ? `${formatCount(measured.value)} of ${formatCount(measured.of)}` : formatCount(measured.value), hint: measured.unit || undefined }]
      : []),
    ...(measured.usual && measured.usual.value !== null
      ? [{ label: "Usual", value: measured.usual.of !== null ? `${formatCount(measured.usual.value)} of ${formatCount(measured.usual.of)}` : formatCount(measured.usual.value), hint: measured.usual.basis || undefined }]
      : []),
    { label: "Mark", value: measured.direction === "worse" ? "Worse" : measured.direction === "better" ? "Better" : measured.unusual ? "Unusual" : "As usual", hint: measured.unusual ? "outside the usual range" : "inside the usual range" },
    ...(items.length > 0 ? [{ label: "Items listed", value: formatCount(items.length), hint: measured.more > 0 ? `${formatCount(measured.more)} more not listed` : "all of them" }] : []),
    ...(measured.modules.length > 0 ? [{ label: "Modules named", value: formatCount(measured.modules.length) }] : []),
  ];
  const explainText = [topic.statement, topic.why, measured.title, usualText(measured.usual), ...stated, ...items.slice(0, 8).map((entry) => `${entry.title}: ${entry.detail}`)].filter(Boolean).join("\n");
  const explainSources = cleanRefs([`${facts.note.id}#${measured.type}`, briefing ? `${briefing.note.id}#${measured.type}` : "", ...items.map((entry) => entry.note ?? "").filter((id) => id && known.has(id)).slice(0, 6)].filter(Boolean));
  const boxSources = explainSources.join(" ");

  return (
    <PageStack>
      <PageHeader breadcrumb={back} title={topic.statement} description={topic.why || undefined} />
      <CheckyExplains
        repo={repo}
        title={topic.statement}
        text={explainText}
        sources={explainSources}
        initial={[topic.statement, topic.why].filter(Boolean).join(" ")}
        mood={topic.good ? "happy" : measured.direction === "worse" ? "alarmed" : "attentive"}
      />
      <Tiles items={figures} data-checky-box="" data-checky-title="Measured for this topic" data-checky-sources={boxSources} />
      <PageGrid>
        <div className="col-span-12 flex min-w-0 flex-col gap-4 lg:col-span-8 lg:gap-5">
          <Panel data-checky-sources={boxSources} title={typeName(topic.candidate.type)}>
            <TopicExhibit topic={topic} facts={facts} />
          </Panel>
          {stated.length > 2 ? (
            <Panel data-checky-sources={boxSources} title="Measured facts">
              <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
                {stated.map((fact) => (
                  <li key={fact} className="py-2 first:pt-0 last:pb-0 [overflow-wrap:anywhere]">
                    {fact}
                  </li>
                ))}
              </ul>
            </Panel>
          ) : null}
          {topic.rows.length > 0 || items.length > 0 ? (
            <Panel data-checky-sources={boxSources} title="Measured items" description={items.length > 0 ? `${items.length} measured item${items.length === 1 ? "" : "s"}${topic.candidate.more > 0 ? `, ${topic.candidate.more} more not listed` : ""}` : undefined}>
              <div className="flex flex-col gap-4">
                {topic.rows.length > 0 ? (
                  <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
                    {topic.rows.map((row, index) => (
                      <li key={index} className="flex items-start justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
                        {row.note && known.has(row.note) ? (
                          <NoteLink repo={repo} id={row.note} className="min-w-0 text-foreground [overflow-wrap:anywhere] hover:text-primary">
                            {row.text}
                            <span className="text-primary" aria-hidden="true">
                              {" ›"}
                            </span>
                          </NoteLink>
                        ) : (
                          <span className="min-w-0 [overflow-wrap:anywhere]">{row.text}</span>
                        )}
                        <Badge variant={row.tag === "better" ? "success" : row.tag === "watch" ? "warning" : "neutral"}>{row.tag}</Badge>
                      </li>
                    ))}
                  </ul>
                ) : null}
                {items.length > 0 ? (
                  <ul className="m-0 flex list-none flex-col divide-y divide-border p-0">
                    {items.map((entry) => (
                      <Item key={`${entry.ref}|${entry.title}`} repo={repo} entry={entry} known={known} />
                    ))}
                  </ul>
                ) : null}
              </div>
            </Panel>
          ) : null}
        </div>
        <div className="col-span-12 flex min-w-0 flex-col gap-4 lg:col-span-4 lg:gap-5">
          {measured.modules.length > 0 ? (
            <Panel data-checky-sources={boxSources} title="Modules named" description={measured.modules.length > 14 ? `14 of ${measured.modules.length}` : undefined}>
              <ul className="m-0 flex list-none flex-wrap gap-1.5 p-0">
                {measured.modules.slice(0, 14).map((name) => (
                  <li key={name}>
                    <Chip mono>{name}</Chip>
                  </li>
                ))}
              </ul>
            </Panel>
          ) : null}
          <Panel title="Related pages">
          <div className="flex flex-col items-start gap-2.5 text-[13px]">
            {more ? (
              <AppLink href={more.href} className={RESULT_LINK}>
                {more.label}
              </AppLink>
            ) : null}
            {briefing ? (
              <NoteLink repo={repo} id={briefing.note.id} className={RESULT_LINK}>
                Source note of the briefing
              </NoteLink>
            ) : null}
            {known.has(facts.note.id) ? (
              <NoteLink repo={repo} id={facts.note.id} className={RESULT_LINK}>
                Note of the measured facts
              </NoteLink>
            ) : null}
          </div>
          </Panel>
        </div>
      </PageGrid>
    </PageStack>
  );
}

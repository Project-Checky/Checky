import { ChevronRightIcon } from "lucide-react";
import type { ReactNode } from "react";

import { DecisionStrip } from "@/components/DecisionStrip";
import { Fold } from "@/components/Fold";
import { MODEL_EDGE, ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { NoteRef } from "@/components/NoteRef";
import { OpenOnHash } from "@/components/OpenOnHash";
import { ReviewForm } from "@/components/ReviewForm";
import { surfaceInset } from "@/components/surface";
import { subTitle } from "@/components/type";
import { getManifest } from "@/lib/board";
import { loadDecisions, violationsByTarget, type Decision, type DecisionBounds, type DecisionLink } from "@/lib/decisions";
import { groupSources, sourceSummary, type SourceRow } from "@/lib/decisionSources";
import { changepoints, sourceLabel, sourceTitle } from "@/lib/drift";
import { githubUrl, headSnapshot } from "@/lib/format";
import { cn } from "@/lib/utils";

import { BlockEmpty } from "./blocks";
import { ToneBadge, type BadgeTone } from "./ToneBadge";

interface AdrTimelineProps {
  repo: string;
  /** Ids of adr notes. An unbounded timeline can show every decision. */
  notes?: readonly string[];
  bounds?: DecisionBounds;
  /** Show the form for a verdict on every derived decision. Only the decisions page does. */
  review?: boolean;
  /** Ids of decisions the page shows in another list. A relation to one of them is still named. */
  linkable?: readonly string[];
  /** false: the page draws one strip for all its lists itself. */
  strip?: boolean;
}

// A documented decision is a solid blue mark. A derived one is hollow, dashed and amber: a model wrote it.
const DOT: Record<Decision["origin"], string> = {
  documented: "bg-chart-1",
  confirmed: "bg-chart-1",
  derived: "border-[1.5px] border-dashed border-llm-strong bg-llm-bg",
};

/**
 * The time strip above a list of decisions: where each one sits in time, in the lane of its tier, with
 * the windows in which the module structure changed most behind them. The server lays it out, the
 * browser draws it and shows a title and the changing relations for the decision the reader points at.
 */
export async function DecisionStripFor({ repo, decisions, links }: { repo: string; decisions: readonly Decision[]; links: readonly DecisionLink[] }) {
  const windows = (await changepoints(repo)).map((point) => ({ from: point.windowFrom, to: point.windowTo }));
  return (
    <DecisionStrip
      windows={windows}
      decisions={decisions.map((decision) => ({
        id: decision.note.id,
        adrId: decision.adrId,
        title: decision.title,
        date: decision.date,
        origin: decision.origin,
        lane: decision.tier,
      }))}
      links={links.filter((link): link is DecisionLink & { type: "supersedes" | "patches" } => link.type !== "relates_to").map(({ from, to, type }) => ({ from, to, type }))}
    />
  );
}

const STATUS_TONE: Partial<Record<string, BadgeTone>> = { accepted: "green", superseded: "muted", proposed: "muted" };

/** One labelled line under a decision: File, Written from, Relations, Violated by. */
function Line({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-1 gap-x-3 gap-y-0.5 sm:grid-cols-[96px_minmax(0,1fr)] sm:items-baseline">
      <span className="text-xs text-muted-foreground">{label}</span>
      {children}
    </div>
  );
}

const LIST = "m-0 flex list-none flex-col gap-1 p-0 [&>li]:flex [&>li]:flex-wrap [&>li]:items-baseline [&>li]:gap-x-2 [&>li]:gap-y-0.5";

// A short key in a fixed column (a pull request number, a date), then the text: the texts line up.
const ROWS = "m-0 flex list-none flex-col gap-1 p-0 [&>li]:grid [&>li]:grid-cols-[84px_minmax(0,1fr)] [&>li]:items-baseline [&>li]:gap-x-2";

/** Measured differences listed under a decision before "and N more". */
const MEASUREMENTS_SHOWN = 3;

/** One kind of source of a decision: a label, then one row per pull request, issue or commit. */
function SourceList({ title, rows, repo }: { title: string; rows: readonly SourceRow[]; repo: string }) {
  if (rows.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs text-muted-foreground">{title}</span>
      <ul className={ROWS}>
        {rows.map((row) => (
          <li key={row.note.id}>
            <NoteRef repo={repo} note={row.note} id={row.note.id} label={row.label} bare />
            <span className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <span>{row.title}</span>
              {row.statesReason ? (
                <ToneBadge tone="green" className="text-xs" title="The decision takes its reason from this source">
                  states the reason
                </ToneBadge>
              ) : null}
              {row.url ? (
                <a href={row.url} target="_blank" rel="noreferrer" className="text-xs whitespace-nowrap">
                  on GitHub
                </a>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** The other decisions of a decision, by what the relation means for a reader. Empty groups are left out. */
function relationGroups(id: string, related: readonly DecisionLink[], byId: ReadonlyMap<string, Decision>): Array<{ label: string; others: Decision[] }> {
  const groups: Array<{ label: string; match: (link: DecisionLink) => boolean }> = [
    { label: "Replaces", match: (link) => link.type === "supersedes" && link.from === id },
    { label: "Replaced by", match: (link) => link.type === "supersedes" && link.to === id },
    { label: "Changes a part of", match: (link) => link.type === "patches" && link.from === id },
    { label: "Changed in part by", match: (link) => link.type === "patches" && link.to === id },
    { label: "About the same part of the system", match: (link) => link.type === "relates_to" },
  ];
  return groups
    .map((group) => ({
      label: group.label,
      others: related
        .filter(group.match)
        .map((link) => byId.get(link.from === id ? link.to : link.from))
        .filter((other): other is Decision => other !== undefined)
        .sort((a, b) => a.date.localeCompare(b.date) || a.adrId.localeCompare(b.adrId)),
    }))
    .filter((group) => group.others.length > 0);
}

/** The decisions of a repository on a time line: documented ones and derived ones, with their relations. */
export async function AdrTimeline({ repo, notes, bounds, review = false, linkable, strip = true }: AdrTimelineProps) {
  const [{ decisions, links, hasNamedDecision, others }, violations, manifest] = await Promise.all([
    loadDecisions(repo, notes, bounds, linkable),
    bounds ? null : violationsByTarget(repo),
    getManifest(repo),
  ]);
  if (decisions.length === 0) {
    // "notes" given: the view names its decisions. An empty list, or named ones outside the view, match nothing.
    let message = "The export holds no decision.";
    if (notes) {
      message = notes.length === 0 || hasNamedDecision ? "No decision matches this view." : "None of the named decisions is in the export.";
    }
    return <BlockEmpty>{message}</BlockEmpty>;
  }
  const byId = new Map([...decisions, ...others].map((decision) => [decision.note.id, decision]));
  const head = headSnapshot(manifest);
  const commit = head?.commit;

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <OpenOnHash prefix="adr-" />
      {/* One decision alone has no order and no relation to draw. */}
      {strip && decisions.length > 1 ? <DecisionStripFor repo={repo} decisions={decisions} links={links} /> : null}
      {/* The rail is drawn by the list, so it runs behind every dot without a gap. */}
      <ol className="relative m-0 flex list-none flex-col gap-2 p-0 before:absolute before:top-2 before:bottom-2 before:left-[5px] before:w-px before:bg-border">
        {decisions.map((decision) => {
          const derived = decision.origin === "derived";
          const related = links.filter((link) => link.from === decision.note.id || link.to === decision.note.id);
          // a finding belongs to one snapshot: the entry shows what breaks the decision at the newest one
          const broken = (violations?.get(decision.note.id) ?? []).filter((violation) => !head || violation.frame === head.frame);
          const fileUrl = decision.path && !bounds?.asOf
            ? (decision.note.locator?.url ?? githubUrl(manifest?.github, { commit, path: decision.path }))
            : null;
          // a derived decision also says why: the reason a pull request or issue states, and the alternatives
          const fromHistory = decision.origin !== "documented";
          // Closed, a card says what was decided and why. These blocks wait behind "Show details".
          const rest: Array<[string, string]> = [
            ["Context", decision.context],
            ...(fromHistory && decision.kindReason ? ([["Kind of decision", decision.kindReason]] as Array<[string, string]>) : []),
            ...(fromHistory && decision.alternatives ? ([["Alternatives", decision.alternatives]] as Array<[string, string]>) : []),
            ["Consequences", decision.consequences],
          ];
          // the amber edge runs along what a model wrote, and along nothing else (docs/adr/0109)
          const edge = fromHistory ? MODEL_EDGE.llm : "";
          const hasFoot = Boolean(decision.path) || broken.length > 0;
          const groups = groupSources(decision.sources, decision.reasonSourceIds, manifest?.github ?? undefined);
          const relations = relationGroups(decision.note.id, related, byId);
          const evidence = sourceSummary(groups);
          const relationCount = relations.reduce((sum, group) => sum + group.others.length, 0);
          return (
            <li
              key={decision.note.id}
              id={`adr-${decision.note.id}`}
              className="group/adr relative scroll-mt-24 pl-7"
              // what the search and the sort order above the list read
              data-decision={decision.note.id}
              data-date={decision.date}
              data-title={decision.title}
              data-search={[decision.title, decision.adrId, decision.decision, decision.reason, decision.alternatives, ...groups.pulls.map((row) => row.label), ...groups.issues.map((row) => row.label)]
                .join(" ")
                .toLowerCase()}
            >
              <span className={cn("absolute top-[15px] left-0 size-[11px] rounded-full ring-4 ring-card", DOT[decision.origin])} aria-hidden="true" />
              <details className="group/card rounded-lg px-3 py-2.5 transition-colors group-target/adr:bg-accent">
                <summary className="flex cursor-pointer list-none flex-col gap-1.5 rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/40 [&::-webkit-details-marker]:hidden">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                    <span className="font-mono tabular-nums">{decision.date}</span>
                    {fromHistory ? (
                      <ModelTag type="llm" model={decision.model} />
                    ) : (
                      <ToneBadge tone={STATUS_TONE[decision.status] ?? "muted"} className="text-xs">
                        {decision.status}
                      </ToneBadge>
                    )}
                    {derived ? <span title="A reasoned guess written from the history. No human has confirmed it, so it cannot cause a rule violation.">derived, not confirmed</span> : null}
                    {decision.review ? (
                      <ToneBadge tone="green" className="text-xs" title="Derived from the history and accepted by a human">
                        confirmed by {decision.review.reviewer} on {decision.review.at.slice(0, 10)}
                      </ToneBadge>
                    ) : decision.origin === "confirmed" ? (
                      <span title="Derived from the history and accepted by a human">derived, confirmed</span>
                    ) : null}
                    {derived && decision.tier === "guess" ? (
                      <span className="text-faint" title="No pull request or issue states a reason. Someone who was there can add it.">
                        guess, no stated reason
                      </span>
                    ) : null}
                    {fromHistory && decision.kind ? (
                      <span title={decision.kindReason || "The criterion of an architecture decision this one meets"}>
                        {decision.kind}
                        {decision.kindUnsure ? ", unsure: no change of the module graph was measured" : ""}
                      </span>
                    ) : null}
                    {broken.length > 0 ? (
                      <ToneBadge tone="red" className="text-xs">
                        {broken.length} {broken.length === 1 ? "violation" : "violations"}
                      </ToneBadge>
                    ) : null}
                    {decision.removedAfter ? <span title="The newest snapshot no longer holds this file">removed after {decision.removedAfter}</span> : null}
                  </div>
                  <div className="flex items-start gap-3">
                    <h3 className={cn("m-0 min-w-0 flex-1", subTitle)}>{decision.title}</h3>
                    {/* The whole summary opens the card. This is the visible handle for it, drawn as a quiet Fold summary. */}
                    <span className="inline-flex flex-none items-center gap-1 pt-0.5 text-xs font-medium whitespace-nowrap text-muted-foreground group-hover/card:text-foreground">
                      <ChevronRightIcon className="size-3.5 shrink-0 transition-transform group-open/card:rotate-90" aria-hidden="true" />
                      <span className="group-open/card:hidden">Show details</span>
                      <span className="hidden group-open/card:inline">Hide details</span>
                    </span>
                  </div>
                  <div className={cn("flex min-w-0 flex-col gap-1", edge)}>
                    <p className="m-0 line-clamp-2 text-sm leading-snug text-foreground [overflow-wrap:anywhere] group-open/card:line-clamp-none">
                      {decision.decision || <span className="text-faint">The record states no decision.</span>}
                    </p>
                    {fromHistory ? (
                      <p className="m-0 line-clamp-1 text-[13px] leading-snug text-muted-foreground [overflow-wrap:anywhere] group-open/card:line-clamp-none">
                        <span className="mr-1.5 text-xs font-medium text-foreground">Reason</span>
                        {decision.reason || <span className="text-faint">no pull request or issue states one</span>}
                      </p>
                    ) : null}
                  </div>
                </summary>
                <div className="mt-2.5 flex min-w-0 flex-col gap-3">
                <dl className={cn("m-0 grid grid-cols-1 gap-x-7 gap-y-2.5 lg:grid-cols-2", edge)}>
                  {rest.map(([label, value]) => (
                    <div key={label} className="flex min-w-0 flex-col gap-0.5">
                      <dt className="text-xs font-medium text-faint">{label}</dt>
                      <dd className="m-0 text-[13px] leading-normal text-muted-foreground [overflow-wrap:anywhere]">{value || <span className="text-faint">not stated</span>}</dd>
                    </div>
                  ))}
                </dl>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                  <span className="font-mono">{decision.adrId}</span>
                  {!fromHistory ? null : <span>{decision.status}</span>}
                  <NoteLink repo={repo} id={decision.note.id}>
                    Open the note with its trace
                  </NoteLink>
                </div>
                {decision.review ? (
                  <div className="flex flex-col gap-1.5 text-[13px]">
                    {decision.review.comment ? (
                      <Line label="Reviewer">
                        <span>{decision.review.comment}</span>
                      </Line>
                    ) : null}
                    {decision.reviewerReason ? (
                      <Line label="Their reason">
                        <span>{decision.reviewerReason}</span>
                      </Line>
                    ) : null}
                    {decision.reviewerAlternatives ? (
                      <Line label="Alternatives">
                        <span>{decision.reviewerAlternatives}</span>
                      </Line>
                    ) : null}
                  </div>
                ) : null}

                {hasFoot ? (
                  <div className="flex flex-col gap-1.5 text-[13px]">
                    {decision.path ? (
                      <Line label="File">
                        {fileUrl ? (
                          <a href={fileUrl} target="_blank" rel="noreferrer" className="font-mono text-xs [overflow-wrap:anywhere]">
                            {decision.path}
                          </a>
                        ) : (
                          <span className="font-mono text-xs [overflow-wrap:anywhere]">{decision.path}</span>
                        )}
                      </Line>
                    ) : null}
                    {broken.length > 0 ? (
                      <Line label="Violated by">
                        <ul className={LIST}>
                          {broken.map((violation) => {
                            const target = violation.ranked ?? violation.finding;
                            return (
                              <li key={violation.finding.id}>
                                <NoteRef repo={repo} note={target} id={target.id} label={violation.title} bare />
                              </li>
                            );
                          })}
                        </ul>
                      </Line>
                    ) : null}
                  </div>
                ) : null}
                {evidence || relationCount > 0 || decision.missingSources > 0 ? (
                  // Where a decision comes from and what it touches is detail: one line until the reader asks.
                  <Fold
                    tone="quiet"
                    className="text-[13px]"
                    contentClassName="mt-2"
                    summary={
                      <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-0.5">
                        <span>Sources and relations</span>
                        {evidence ? <span className="font-normal">{evidence}</span> : null}
                        {evidence && relationCount > 0 ? <span aria-hidden="true">·</span> : null}
                        {relationCount > 0 ? (
                          <span className="font-normal">
                            {relationCount} related {relationCount === 1 ? "decision" : "decisions"}
                          </span>
                        ) : null}
                      </span>
                    }
                  >
                    <div className={cn(surfaceInset, "grid grid-cols-1 gap-x-8 gap-y-4 lg:grid-cols-2")}>
                      <section className="flex min-w-0 flex-col gap-2.5">
                        <h4 className={cn("m-0", subTitle)}>Written from</h4>
                        {evidence ? null : <p className="m-0 text-muted-foreground">No source is in the export.</p>}
                        <SourceList title="Pull requests" rows={groups.pulls} repo={repo} />
                        <SourceList title="Issues" rows={groups.issues} repo={repo} />
                        <SourceList title="Commits" rows={groups.commits} repo={repo} />
                        {groups.changepoints.length + groups.measurements.length > 0 ? (
                          <div className="flex flex-col gap-1">
                            <span className="text-xs text-muted-foreground">Measured in the code</span>
                            <ul className={LIST}>
                              {groups.changepoints.map((point) => (
                                <li key={point.id}>
                                  <NoteRef repo={repo} note={point} id={point.id} label={sourceLabel(point)} bare />
                                  <span className="text-muted-foreground">the module structure changed most here</span>
                                </li>
                              ))}
                              {groups.measurements.slice(0, MEASUREMENTS_SHOWN).map((item) => (
                                <li key={item.id}>
                                  <NoteRef repo={repo} note={item} id={item.id} label={sourceTitle(item)} bare />
                                </li>
                              ))}
                              {groups.measurements.length > MEASUREMENTS_SHOWN ? (
                                <li className="text-muted-foreground">and {groups.measurements.length - MEASUREMENTS_SHOWN} more measured differences</li>
                              ) : null}
                            </ul>
                          </div>
                        ) : null}
                        {decision.missingSources > 0 ? <p className="m-0 text-xs text-muted-foreground">{decision.missingSources} more sources are not in the export.</p> : null}
                      </section>
                      <section className="flex min-w-0 flex-col gap-2.5">
                        <h4 className={cn("m-0", subTitle)}>Other decisions</h4>
                        {relationCount === 0 ? <p className="m-0 text-muted-foreground">No other decision is related to this one.</p> : null}
                        {relations.map((group) => (
                          <div key={group.label} className="flex flex-col gap-1">
                            <span className="text-xs text-muted-foreground">{group.label}</span>
                            <ul className={ROWS}>
                              {group.others.map((other) => (
                                <li key={other.note.id}>
                                  <span className="font-mono text-xs text-muted-foreground tabular-nums">{other.date}</span>
                                  <a href={`#adr-${other.note.id}`}>{other.title}</a>
                                </li>
                              ))}
                            </ul>
                          </div>
                        ))}
                      </section>
                    </div>
                  </Fold>
                ) : null}
                {review && fromHistory ? <ReviewForm repo={repo} adrId={decision.adrId} reviewed={decision.origin === "confirmed"} stamp={`${decision.origin}:${decision.review?.at ?? ""}`} /> : null}
                </div>
              </details>
            </li>
          );
        })}
      </ol>
    </div>
  );
}

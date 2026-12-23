import { ChevronRightIcon } from "lucide-react";
import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { surfaceInset } from "@/components/surface";
import { buttonVariants } from "@/components/ui/button";
import type { Decision } from "@/lib/decisions";
import { groupSources, sourceSummary, type SourceGroups } from "@/lib/decisionSources";
import { formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Pull requests, issues and commits listed in an open row before "N more". The details page lists more. */
const SOURCES_SHOWN = 4;

export const decisionHref = (repo: string, id: string) => `/${encodeURIComponent(repo)}/adrs/${encodeURIComponent(id)}`;

export const monthOf = (date: string) => (date ? new Date(date).toLocaleDateString("en-GB", { month: "short", year: "numeric", timeZone: "UTC" }) : "undated");

/** A labelled block of an open decision. Lives in a <dl>. */
export function DecisionField({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
      <dd className="m-0 text-[13px] leading-normal [overflow-wrap:anywhere]">{children}</dd>
    </div>
  );
}

/** Where a decision comes from, as one chip: a draft, a confirmed draft or a documented record. */
export function DecisionChip({ decision }: { decision: Decision }) {
  if (decision.origin === "derived") return <ModelTag note="draft" title="Checky wrote this draft with a model, from the history. No human has confirmed it" />;
  if (decision.origin === "confirmed") return <Chip tone="success">Confirmed</Chip>;
  // A superseded record no longer holds, so it is not "good": it stays neutral.
  if (decision.status === "superseded") return <Chip tone="neutral">Superseded</Chip>;
  return <Chip tone="success">Documented</Chip>;
}

/** The quiet line next to the chip: when, and what the reader most needs to know about the reason. */
export function DecisionMeta({ decision }: { decision: Decision }) {
  const note =
    decision.origin === "derived"
      ? decision.reason
        ? "reason stated in a PR"
        : "no reason stated yet"
      : decision.review
        ? `confirmed by ${decision.review.reviewer}`
        : decision.origin === "documented"
          ? decision.status
          : "";
  return (
    <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <DecisionChip decision={decision} />
      <span className="tabular-nums">{monthOf(decision.date)}</span>
      {note ? (
        <>
          <span aria-hidden="true">·</span>
          <span>{note}</span>
        </>
      ) : null}
    </span>
  );
}

/** Pull requests, issues and commits a decision was written from, the first `shown` of them. */
export function DecisionSources({ groups, shown }: { groups: SourceGroups; shown: number }) {
  const rows = [...groups.pulls, ...groups.issues, ...groups.commits];
  const measured = groups.changepoints.length + groups.measurements.length;
  const rest = [
    rows.length > shown ? `${formatInt(rows.length - shown)} more` : "",
    measured > 0 ? `${formatInt(measured)} ${measured === 1 ? "measurement" : "measurements"} of the module structure` : "",
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {rows.slice(0, shown).map((row) => (
        <li key={row.note.id} className="grid grid-cols-[76px_minmax(0,1fr)] items-baseline gap-x-2">
          <span className="font-mono text-xs text-muted-foreground">{row.label}</span>
          <span className="flex flex-wrap items-baseline gap-x-2">
            {row.title}
            {row.statesReason ? <Chip tone="success">states the reason</Chip> : null}
            {row.url ? (
              <a href={row.url} target="_blank" rel="noreferrer" className="text-xs whitespace-nowrap link-line">
                on GitHub
              </a>
            ) : null}
          </span>
        </li>
      ))}
      {rest ? <li className="text-xs text-muted-foreground">{rest}</li> : null}
    </ul>
  );
}

interface DecisionRowProps {
  repo: string;
  decision: Decision;
  github?: string;
  /** The viewer may confirm or reject: a draft's button then reads "Review". */
  reviewer: boolean;
}

/**
 * One decision in the list of the Decisions page. Closed: what was decided, in two lines. Open: where it
 * comes from and what follows. The button leads to the details page, where a reviewer confirms or rejects.
 * The id "adr-<id>" is the anchor other pages link to; OpenOnHash opens the row it points at.
 */
export function DecisionRow({ repo, decision: d, github, reviewer }: DecisionRowProps) {
  const sources = groupSources(d.sources, d.reasonSourceIds, github);
  const summary = sourceSummary(sources);
  const draft = d.origin === "derived";
  return (
    <li
      id={`adr-${d.note.id}`}
      className="flex scroll-mt-24 flex-col gap-3 border-t border-border py-3.5 first:border-t-0 first:pt-0 sm:flex-row sm:items-start"
      // what the search and the sort order above the list read
      data-decision={d.note.id}
      data-date={d.date}
      data-title={d.title}
      // only a draft is a guess: a confirmed or documented decision passes the confidence filter
      data-confidence={draft ? (d.confidence ?? undefined) : undefined}
      data-search={[d.title, d.adrId, d.decision, d.reason, d.alternatives, ...sources.pulls.map((row) => row.label), ...sources.issues.map((row) => row.label)].join(" ").toLowerCase()}
    >
      <details className="group/row min-w-0 flex-1">
        <summary className="flex cursor-pointer list-none flex-col gap-1.5 rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/40 [&::-webkit-details-marker]:hidden">
          <DecisionMeta decision={d} />
          <span className="text-sm leading-snug font-medium text-primary group-hover/row:underline">{d.title}</span>
          <p className="m-0 line-clamp-2 max-w-[80ch] text-sm text-muted-foreground group-open/row:line-clamp-none group-open/row:text-foreground">
            {d.decision || "The record states no decision."}
          </p>
          {/* Drawn as a quiet Fold summary; the whole row stays the toggle, so a click on the title opens it too. */}
          <span className="inline-flex items-center gap-1 text-xs font-medium text-muted-foreground group-hover/row:text-foreground">
            <ChevronRightIcon className="size-3.5 shrink-0 transition-transform group-open/row:rotate-90" aria-hidden="true" />
            <span className="group-open/row:hidden">Show details{summary ? ` · ${summary}` : ""}</span>
            <span className="hidden group-open/row:inline">Hide details</span>
          </span>
        </summary>
        <div className={cn("mt-3 flex max-w-[96ch] flex-col gap-3.5", surfaceInset)}>
          <dl className="m-0 flex flex-col gap-3.5">
            {summary ? (
              <DecisionField label="Written from">
                <DecisionSources groups={sources} shown={SOURCES_SHOWN} />
              </DecisionField>
            ) : null}
            {d.reason || d.kind || d.alternatives ? (
              <div className="grid grid-cols-1 gap-x-8 gap-y-3 sm:grid-cols-2">
                {d.reason ? <DecisionField label="Reason">{d.reason}</DecisionField> : null}
                {d.kind ? (
                  <DecisionField label="Kind of decision">
                    <Chip className="mr-1.5">{d.kind}</Chip>
                    {d.kindReason}
                  </DecisionField>
                ) : null}
                {d.alternatives ? <DecisionField label="Alternatives">{d.alternatives}</DecisionField> : null}
              </div>
            ) : null}
            {d.consequences ? (
              <DecisionField label="Consequences">
                <span className="line-clamp-3 text-muted-foreground">{d.consequences}</span>
              </DecisionField>
            ) : null}
          </dl>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-border pt-2.5 text-xs text-muted-foreground">
            {d.model ? (
              <span>
                Written by <span className="font-mono">{d.model}</span>
              </span>
            ) : null}
            {d.path ? <span className="font-mono [overflow-wrap:anywhere]">{d.path}</span> : null}
            <NoteLink repo={repo} id={d.note.id}>
              Open the full trace
            </NoteLink>
          </div>
        </div>
      </details>
      <AppLink href={decisionHref(repo, d.note.id)} className={cn(buttonVariants({ size: "sm", variant: "outline" }), "self-start no-underline")}>
        {draft && reviewer ? "Review" : "Open"}
      </AppLink>
    </li>
  );
}

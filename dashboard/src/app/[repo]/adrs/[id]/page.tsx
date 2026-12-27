import { ArrowLeftIcon, ArrowRightIcon } from "lucide-react";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { decisionHref, DecisionField, DecisionMeta, DecisionSources } from "@/components/DecisionRow";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { NoteRef } from "@/components/NoteRef";
import { PageGrid, PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import { ReviewForm } from "@/components/ReviewForm";
import { surface, surfacePad } from "@/components/surface";
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from "@/components/ui/breadcrumb";
import { buttonVariants } from "@/components/ui/button";
import { getManifest } from "@/lib/board";
import { loadDecisions, violationsByTarget } from "@/lib/decisions";
import { groupSources, sourceSummary } from "@/lib/decisionSources";
import { githubUrl, headSnapshot } from "@/lib/format";
import { cn } from "@/lib/utils";
import { canReview, currentViewer } from "@/lib/viewer";

export const metadata: Metadata = { title: "Decision" };

/**
 * One decision on a page of its own: what was decided, what it was written from, why and what follows.
 * A draft is confirmed or rejected here, and the reviewer walks on to the next draft.
 */
export default async function DecisionPage(props: PageProps<"/[repo]/adrs/[id]">) {
  const { repo, id } = await props.params;
  const [manifest, { decisions: every }, violations, viewer] = await Promise.all([getManifest(repo), loadDecisions(repo), violationsByTarget(repo), currentViewer()]);
  const d = every.find((entry) => entry.note.id === id);
  if (!d) notFound();

  const reviewer = canReview(viewer?.role);
  const fromHistory = d.origin !== "documented";
  const head = headSnapshot(manifest);
  const sources = groupSources(d.sources, d.reasonSourceIds, manifest?.github ?? undefined);
  const summary = sourceSummary(sources);
  const broken = (violations.get(d.note.id) ?? []).filter((violation) => !head || violation.frame === head.frame);
  const fileUrl = d.path ? (d.note.locator?.url ?? githubUrl(manifest?.github, { commit: head?.commit, path: d.path })) : null;
  // the queue a reviewer walks through: the drafts in the order of the list
  const drafts = every.filter((entry) => entry.restates === null && entry.origin === "derived");
  const at = drafts.findIndex((entry) => entry.note.id === id);
  const prev = at > 0 ? drafts[at - 1] : null;
  const next = at >= 0 && at < drafts.length - 1 ? drafts[at + 1] : null;
  const list = `/${encodeURIComponent(repo)}/adrs`;

  return (
    <PageStack>
      <PageHeader
        breadcrumb={
          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem>
                <BreadcrumbLink asChild>
                  <AppLink href={list}>Decisions</AppLink>
                </BreadcrumbLink>
              </BreadcrumbItem>
              <BreadcrumbSeparator />
              <BreadcrumbItem>
                <BreadcrumbPage>{at >= 0 ? `Draft ${at + 1} of ${drafts.length}` : d.adrId}</BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
        }
        title={d.title}
        description={<DecisionMeta decision={d} />}
      />

      <PageGrid>
        <PageStack className="col-span-12 lg:col-span-8">
          <Panel title="Decision" data-checky-title={d.title}>
            <p className="m-0 max-w-[80ch] text-sm leading-relaxed [overflow-wrap:anywhere]">{d.decision || "The record states no decision."}</p>
            {broken.length > 0 ? (
              <div className="flex flex-col gap-1 text-[13px]">
                <span className="text-xs font-medium text-muted-foreground">Violated at {head?.label ?? "head"} by</span>
                <ul className="m-0 flex list-none flex-col gap-1 p-0">
                  {broken.map((violation) => {
                    const target = violation.ranked ?? violation.finding;
                    return (
                      <li key={violation.finding.id}>
                        <NoteRef repo={repo} note={target} id={target.id} label={violation.title} bare />
                      </li>
                    );
                  })}
                </ul>
              </div>
            ) : null}
          </Panel>

          {summary ? (
            <Panel title="Written from" description={summary}>
              <DecisionSources groups={sources} shown={12} />
            </Panel>
          ) : null}

          <Panel title={fromHistory ? "Reason and consequences" : "Context and consequences"}>
            <dl className="m-0 flex max-w-[80ch] flex-col gap-4">
              {fromHistory ? (
                <DecisionField label="Reason">{d.reason || <span className="text-muted-foreground">No pull request or issue states a reason. If you know it, add it with your review.</span>}</DecisionField>
              ) : null}
              {d.kind ? (
                <DecisionField label="Kind of decision">
                  <Chip className="mr-1.5">{d.kind}</Chip>
                  {d.kindReason}
                  {d.kindUnsure ? <span className="mt-1 block text-xs text-muted-foreground">Unsure: no change of the module graph was measured for it.</span> : null}
                </DecisionField>
              ) : null}
              {d.alternatives ? <DecisionField label="Alternatives">{d.alternatives}</DecisionField> : null}
              {!fromHistory && d.context ? <DecisionField label="Context">{d.context}</DecisionField> : null}
              {d.consequences ? <DecisionField label="Consequences">{d.consequences}</DecisionField> : null}
              {d.review?.comment ? <DecisionField label={`Comment of ${d.review.reviewer}`}>{d.review.comment}</DecisionField> : null}
              {d.reviewerReason ? <DecisionField label="Reason, as the reviewer knows it">{d.reviewerReason}</DecisionField> : null}
            </dl>
            {fromHistory && d.context ? (
              <Fold tone="quiet" className="text-[13px]" contentClassName="mt-2" summary="Module graph at the time">
                <p className="m-0 max-w-[80ch] leading-normal text-muted-foreground [overflow-wrap:anywhere]">{d.context}</p>
              </Fold>
            ) : null}
          </Panel>
        </PageStack>

        <aside className="col-span-12 flex min-w-0 flex-col gap-4 lg:sticky lg:top-24 lg:col-span-4 lg:gap-5">
          {fromHistory ? (
            <Panel
              title="Your review"
              description={d.origin === "confirmed" ? "Confirmed. You can take it back." : "Did the team really decide this?"}
            >
              {reviewer ? (
                <>
                  {/* the sidebar is narrow: name and note each take a line, the verdicts the line below */}
                  <div className="[&_input]:basis-full">
                    <ReviewForm repo={repo} adrId={d.adrId} reviewed={d.origin === "confirmed"} stamp={`${d.origin}:${d.review?.at ?? ""}`} />
                  </div>
                  <p className="m-0 text-xs text-muted-foreground">A confirmed draft counts in rule checks after the next analysis run.</p>
                </>
              ) : (
                <p className="m-0 text-[13px] text-muted-foreground">Only a reviewer can confirm or reject a draft.</p>
              )}
            </Panel>
          ) : null}

          <div className={cn("flex flex-col gap-1.5 text-[13px] text-muted-foreground", surface, surfacePad)}>
            {d.model ? (
              <span>
                Written by <span className="font-mono text-foreground">{d.model}</span>
              </span>
            ) : null}
            {d.confidence !== null ? <span>Confidence {Math.round(d.confidence * 100)}%</span> : null}
            {d.path ? (
              fileUrl ? (
                <a href={fileUrl} target="_blank" rel="noreferrer" className="font-mono text-xs link-line [overflow-wrap:anywhere]">
                  {d.path}
                </a>
              ) : (
                <span className="font-mono text-xs [overflow-wrap:anywhere]">{d.path}</span>
              )
            ) : null}
            <NoteLink repo={repo} id={d.note.id}>
              Open the full trace
            </NoteLink>
          </div>

          {prev || next ? (
            <nav className="flex items-center justify-between gap-2" aria-label="Other drafts">
              {prev ? (
                <AppLink href={decisionHref(repo, prev.note.id)} className={cn(buttonVariants({ size: "sm", variant: "ghost" }), "no-underline")}>
                  <ArrowLeftIcon aria-hidden="true" /> Previous draft
                </AppLink>
              ) : (
                <span />
              )}
              {next ? (
                <AppLink href={decisionHref(repo, next.note.id)} className={cn(buttonVariants({ size: "sm", variant: "ghost" }), "no-underline")}>
                  Next draft <ArrowRightIcon aria-hidden="true" />
                </AppLink>
              ) : null}
            </nav>
          ) : null}
        </aside>
      </PageGrid>
    </PageStack>
  );
}

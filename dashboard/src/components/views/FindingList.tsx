import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { Mascot } from "@/components/Mascot";
import { MODEL_EDGE } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { LabelChip } from "@/components/ResultCard";
import { RankNumeral, ScoreBadge } from "@/components/ScoreBadge";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { getManifest } from "@/lib/board";
import { detectorName } from "@/lib/detectors";
import { FACTORS, getFindingsById, type Finding } from "@/lib/findings";
import { findingHref, moduleHref } from "@/lib/links";
import { num, str } from "@/lib/payload";
import { getDismissals, getOpenIssues, triageKey, type Dismissal, type IssueRef } from "@/lib/triage";
import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

interface FindingListProps {
  repo: string;
  /** Ids of finding.ranked notes (ids of candidates work too), in the order to show. */
  notes: string[];
  /** Reading role. The engineer also sees the files of a finding. */
  persona?: string;
  /** Only answers can show their historical evidence. */
  replaced?: ReadonlyMap<string, Note>;
}

const MAX_MODULES = 4;
const MAX_FILES = 3;

const baseName = (path: string): string => path.split("/").at(-1) ?? path;

// Two columns on a phone (rank, text) with the score in a row of its own under the text, three from md on.
// The rank column fits three digits, so rank 114 does not run into the title.
const ITEM =
  "grid grid-cols-[3.5rem_minmax(0,1fr)] items-start gap-x-4 gap-y-3 px-5 py-4 transition-colors hover:bg-row-hover md:grid-cols-[3.5rem_minmax(0,1fr)_max-content]";
const TITLE = "text-base leading-snug font-semibold text-foreground [overflow-wrap:anywhere] no-underline hover:text-primary hover:underline underline-offset-2";
const NA = "pt-1 text-right font-mono text-xs text-faint";

function Dot() {
  return (
    <span aria-hidden="true" className="text-faint">
      ·
    </span>
  );
}

/** Label of the snapshot a finding belongs to, for the links into the map. */
function labelOf(frames: Map<string, string>, finding: Finding): string | undefined {
  return frames.get(finding.frame);
}

function scoreTitle(finding: Finding): string {
  const factors = FACTORS.map((factor) => {
    const value = finding.factors[factor];
    const text = typeof value === "number" ? value.toFixed(2) : "not set";
    return `${factor.charAt(0).toUpperCase()}${factor.slice(1)} ${text}${finding.missing.includes(factor) ? " (default, not measured)" : ""}`;
  });
  return ["score = severity × reach × activity × confidence", ...factors].join("\n");
}

interface Triaged {
  dismissal?: Dismissal;
  issues: IssueRef[];
}

function Row({ repo, finding, showFiles, snapshot, triaged }: { repo: string; finding: Finding; showFiles: boolean; snapshot?: string; triaged: Triaged }) {
  const claim = finding.judgment ? (typeof finding.judgment.payload.claim === "string" ? finding.judgment.payload.claim : finding.judgment.summary) : "";
  const unranked = finding.notAnalysed || finding.rank === null;
  const noteId = (finding.ranked ?? finding.candidate)?.id ?? finding.id;
  const chips = [
    finding.newSince ? (
      <LabelChip key="new" tone="neutral" title={`No finding with this key existed at ${finding.newSince}.`}>
        new since {finding.newSince}
      </LabelChip>
    ) : null,
    finding.notAnalysed ? (
      <Chip key="na" tone="warning">
        not analysed
      </Chip>
    ) : null,
    ...triaged.issues.map((issue) => (
      <a key={`issue-${issue.number}`} href={issue.url} target="_blank" rel="noreferrer" title={`Open issue: ${issue.title}`} className="no-underline">
        <Chip tone="info">issue #{issue.number}</Chip>
      </a>
    )),
    triaged.dismissal ? (
      <Chip key="dismissed" tone="neutral" title={triaged.dismissal.reason || "Dismissed"}>
        dismissed
      </Chip>
    ) : null,
  ].filter(Boolean);
  return (
    <li className={cn(ITEM, triaged.dismissal && "opacity-60")}>
      {unranked ? (
        <span className={NA} title={finding.notAnalysed ? "Not analysed, so it has no rank" : "This finding has no rank"}>
          n/a
        </span>
      ) : (
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} className={cn("cursor-help rounded-sm text-right", chips.length > 0 ? "pt-[33px]" : "pt-0.5")}>
              <RankNumeral rank={finding.rank ?? ""} />
            </span>
          </TooltipTrigger>
          <TooltipContent side="right" className="block max-w-72 text-left text-[13px] leading-snug font-normal whitespace-normal">
            Rank {finding.rank}: the place of this finding when all findings of the snapshot are sorted by Checky Score, highest first. The score says how serious a
            finding is on its own; the rank compares it with the others.
          </TooltipContent>
        </Tooltip>
      )}

      <div className="flex min-w-0 flex-col gap-2">
        {chips.length > 0 ? <div className="flex flex-wrap items-center gap-2">{chips}</div> : null}
        <AppLink href={findingHref(repo, finding.id)} className={TITLE} title={noteId}>
          {finding.title}
        </AppLink>
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
          {finding.detector ? <span title="Detector: deterministic, no model involved">{detectorName(finding.detector, finding.names)}</span> : null}
          {finding.category ? (
            <>
              {finding.detector ? <Dot /> : null}
              <span className="whitespace-nowrap">{finding.category.replace(/_/g, " ")}</span>
            </>
          ) : null}
          {finding.modules.length > 0 ? (
            <>
              <Dot />
              <span className="inline-flex min-w-0 flex-wrap items-baseline gap-x-1.5">
                {finding.modules.slice(0, MAX_MODULES).map((name, index) => (
                  <span key={name}>
                    <AppLink href={moduleHref(repo, name, snapshot)} className="text-foreground no-underline hover:text-primary hover:underline">
                      {name}
                    </AppLink>
                    {index < Math.min(finding.modules.length, MAX_MODULES) - 1 ? "," : null}
                  </span>
                ))}
                {finding.modules.length > MAX_MODULES ? <span className="text-faint">+{finding.modules.length - MAX_MODULES}</span> : null}
              </span>
            </>
          ) : null}
          {showFiles && finding.files.length > 0 ? (
            <>
              <Dot />
              <span className="inline-flex min-w-0 flex-wrap items-baseline gap-x-1.5">
                {finding.files.slice(0, MAX_FILES).map((file) => (
                  <span key={file} className="font-mono text-[13px] text-foreground" title={file}>
                    {baseName(file)}
                  </span>
                ))}
                {finding.files.length > MAX_FILES ? <span className="text-faint">+{finding.files.length - MAX_FILES}</span> : null}
              </span>
            </>
          ) : null}
          {!showFiles && finding.files.length > 0 ? (
            <>
              <Dot />
              <span className="whitespace-nowrap">
                {finding.files.length} {finding.files.length === 1 ? "file" : "files"}
              </span>
            </>
          ) : null}
        </div>
        {finding.judgment && claim ? (
          // The gold bar and Checky's face mark model text, so it never reads as a measurement.
          <p
            className={cn(MODEL_EDGE.llm, "flex max-w-full min-w-0 items-baseline gap-2 self-start py-0.5 text-sm text-muted-foreground")}
            title="Checky wrote this with a model, from measured facts. It is an interpretation, not a measurement"
          >
            <span className="self-center" aria-hidden="true">
              <Mascot still size={16} />
            </span>
            <span className="sr-only">Checky says:</span>
            <NoteLink
              repo={repo}
              id={finding.judgment.id}
              className="min-w-0 truncate text-muted-foreground no-underline hover:text-primary hover:underline"
              title="Open the judgment note with its trace"
            >
              {claim}
            </NoteLink>
          </p>
        ) : null}
      </div>

      {/* On a phone the score sits right aligned under the text. */}
      <div className="col-span-2 flex justify-end md:col-span-1 md:col-start-3 md:row-start-1">
        {finding.notAnalysed || finding.score === null ? (
          <span className="text-sm text-faint">no score</span>
        ) : (
          // The factors are in the hover text only; bars repeated on every row are too small to read.
          <span title={scoreTitle(finding)}>
            <ScoreBadge score={finding.score} />
          </span>
        )}
      </div>
    </li>
  );
}

/**
 * Findings in a fixed order: rank, title, detector, category, the score (its four factors on hover),
 * modules and files, and the claim of the model when a judgment exists. Each row opens the finding page.
 */
export async function FindingList({ repo, notes, persona, replaced }: FindingListProps) {
  const [findings, manifest] = await Promise.all([getFindingsById(repo, notes), getManifest(repo)]);
  const issues = await getOpenIssues(manifest?.github);
  const dismissals = getDismissals(repo);
  const byId = new Map<string, Finding>();
  for (const finding of findings) {
    byId.set(finding.id, finding);
    if (finding.candidate) byId.set(finding.candidate.id, finding);
  }
  const frames = new Map((manifest?.snapshots ?? []).map((snapshot) => [snapshot.frame, snapshot.label]));
  const showFiles = persona === "engineer";
  const seen = new Set<string>();
  const rows = notes.map((id) => {
    const earlier = replaced?.get(id);
    if (earlier) {
      if (seen.has(id)) return null;
      seen.add(id);
      // scripts/test-ask.mjs matches this shape: the note link <a> directly followed by a <div> whose first child is the "replaced" chip.
      return (
        <li key={id} className={ITEM}>
          <span className={NA}>{num(earlier.payload.rank) ?? "n/a"}</span>
          <div className="flex min-w-0 flex-col gap-2">
            <NoteLink repo={repo} id={id} className={cn(TITLE, "text-muted-foreground")}>
              {str(earlier.payload.title, earlier.summary)}
            </NoteLink>
            <div className="flex flex-wrap items-center gap-2">
              <Chip tone="neutral">replaced</Chip>
            </div>
          </div>
        </li>
      );
    }
    const finding = byId.get(id);
    if (!finding || seen.has(finding.id)) return null;
    seen.add(finding.id);
    return <Row key={finding.id} repo={repo} finding={finding} showFiles={showFiles} snapshot={labelOf(frames, finding)} triaged={{ dismissal: dismissals[triageKey(finding)], issues: issues.byKey.get(triageKey(finding)) ?? [] }} />;
  });
  if (!rows.some(Boolean)) return <p className="px-5 py-4 text-sm text-muted-foreground">No finding in this list.</p>;
  return <ol className="m-0 flex list-none flex-col divide-y divide-border p-0">{rows}</ol>;
}

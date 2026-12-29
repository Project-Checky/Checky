import { ChevronRight } from "lucide-react";
import { Fragment, type ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { Chip } from "@/components/Chip";
import { CodeSpans } from "@/components/CodeSpans";
import { PenLine } from "@/components/Mark";
import { ModelTag } from "@/components/ModelText";
import { NoteLink } from "@/components/NoteLink";
import { LabelChip } from "@/components/ResultCard";
import { RankNumeral, ScoreCard } from "@/components/ScoreBadge";
import { surface } from "@/components/surface";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { detectorName } from "@/lib/detectors";
import { FACTORS, type Finding } from "@/lib/findings";
import { findingHref, moduleHref } from "@/lib/links";
import type { Persona } from "@/lib/persona";
import { triageKey, type Dismissal, type IssueRef } from "@/lib/triage";
import { cn } from "@/lib/utils";

import type { Places } from "./places";

/** A label for some findings of the list, for example the ones the briefing names as fix first. */
export interface FindingLabel {
  /** Ids of ranked notes or of candidates. */
  ids: ReadonlySet<string>;
  label: string;
  tip?: ReactNode;
}

/** What the team decided about findings: dismissals by finding key, and the open GitHub issues that name a key. */
export interface Triage {
  dismissals: Readonly<Record<string, Dismissal>>;
  issues: ReadonlyMap<string, IssueRef[]>;
}

const MAX_MODULES = 4;
const MAX_FILES = 3;

const baseName = (path: string): string => path.split("/").at(-1) ?? path;

/** Tokens shorter than this never need a break of their own. */
const LONG_TOKEN = 14;

/**
 * Text with optional line breaks inside long tokens such as "StreamsGroupHeartbeatRequestManager.java": after
 * a slash, underscore or hyphen, before a dot, and between the words of a camel-case name. A phone then breaks
 * "Manager" / ".java" instead of "Manager.ja" / "va". break-words stays as the last resort.
 */
function softBreaks(text: string): ReactNode {
  return text.split(/(\s+)/).map((token, index) =>
    token.length < LONG_TOKEN ? (
      token
    ) : (
      <Fragment key={index}>
        {token
          .split(/(?<=[/_-])|(?=\.[^.])|(?<=[a-z0-9])(?=[A-Z])/)
          .map((part, at) => (at === 0 ? part : [<wbr key={at} />, part]))}
      </Fragment>
    ),
  );
}

// Fixed widths for the factors and the score, so both line up from row to row. Below xl the factors move under the text.
const ROW = "grid grid-cols-[2.25rem_minmax(0,1fr)_max-content] items-start gap-x-3 px-4 py-4 sm:grid-cols-[3.25rem_minmax(0,1fr)_max-content] sm:gap-x-5 sm:px-5 xl:grid-cols-[3.25rem_minmax(0,1fr)_12.5rem_4.75rem] outline-chart-1 -outline-offset-2 transition-[outline-color] data-[linked=true]:outline-2 data-[linked=true]:outline-solid";
const TITLE = "text-base leading-snug font-semibold text-foreground break-words no-underline hover:text-primary hover:underline underline-offset-2";
const MODULE_LINK = "text-muted-foreground underline decoration-border-strong underline-offset-2 hover:text-primary hover:decoration-current";

/** The four factors of the score as small bars, in the order they are multiplied. */
function Factors({ finding }: { finding: Finding }) {
  return (
    <dl
      title="score = severity × reach × activity × confidence"
      className="col-span-2 col-start-2 mt-3 grid max-w-md grid-cols-[max-content_minmax(20px,1fr)_max-content_max-content_minmax(20px,1fr)_max-content] items-center gap-x-2 gap-y-1 text-xs text-muted-foreground tabular-nums xl:col-span-1 xl:col-start-3 xl:row-start-1 xl:mt-0.5 xl:max-w-none xl:grid-cols-[max-content_minmax(0,1fr)_max-content]"
    >
      {FACTORS.map((factor) => {
        const value = finding.factors[factor];
        const known = typeof value === "number";
        const note = finding.missing.includes(factor) ? "Default value, not measured" : undefined;
        return (
          <div key={factor} className="contents">
            <dt className="first-letter:uppercase">{factor}</dt>
            <dd className="contents">
              <span aria-hidden="true" className="h-1 rounded-full bg-chart-4/60">
                <span className={cn("block h-full rounded-full", note ? "bg-chart-5" : "bg-chart-1")} style={{ width: `${known ? Math.min(100, value * 100) : 0}%` }} />
              </span>
              <span title={note} className={cn("text-right", note && "text-faint")}>
                {known ? value.toFixed(2) : "n/a"}
              </span>
            </dd>
          </div>
        );
      })}
    </dl>
  );
}

/** The places of a finding in the code, folded under its row. The first one shows its first lines. */
function InPlace({ places, open, href }: { places: Places | undefined; open: boolean; href: string }) {
  const what = places?.excerpt ? "code" : "places";
  return (
    <div className="mt-1 flex flex-col gap-1.5">
      {places && places.places.length > 0 ? (
        <details open={open} className="group/code min-w-0">
          <summary className="inline-flex min-h-7 w-fit cursor-pointer list-none items-center gap-1 rounded-sm text-[13px] font-medium select-none hover:underline [&::-webkit-details-marker]:hidden">
            <ChevronRight className="size-3.5 shrink-0 transition-transform group-open/code:rotate-90" aria-hidden="true" />
            <span className="group-open/code:hidden">Show {what}</span>
            <span className="hidden group-open/code:inline">Hide {what}</span>
          </summary>
          <ul className="m-0 mt-1.5 list-none divide-y divide-border overflow-hidden rounded-md p-0 shadow-card">
            {places.places.map((place, index) => {
              const lines = place.start === null ? "" : `:${place.start}${place.end && place.end > place.start ? `-${place.end}` : ""}`;
              const label = `${place.path}${lines}`;
              return (
                <li key={`${label}|${place.role}`} className="min-w-0">
                  <div className="flex flex-wrap items-baseline justify-between gap-x-5 px-3 py-1.5 text-[13px]">
                    {place.url ? (
                      <a href={place.url} target="_blank" rel="noreferrer" className="link-line font-mono text-xs [overflow-wrap:anywhere]" title="Open on GitHub">
                        {label}
                      </a>
                    ) : (
                      <span className="font-mono text-xs [overflow-wrap:anywhere]">{label}</span>
                    )}
                    {place.role ? <span className="text-muted-foreground">{place.role}</span> : null}
                  </div>
                  {index === 0 && places.excerpt ? (
                    <pre className="m-0 overflow-x-auto border-t border-code-rule bg-code-bg px-3 py-2 font-mono text-xs leading-[1.6] text-code-fg [tab-size:4]">
                      <code className="text-[length:inherit]">
                        {places.excerpt.lines.map((line, at) => (
                          <span key={at} className="block">
                            <span aria-hidden="true" className="mr-4 inline-block w-[4ch] text-right text-code-faint select-none">
                              {places.excerpt!.start + at}
                            </span>
                            {line}
                          </span>
                        ))}
                      </code>
                    </pre>
                  ) : null}
                </li>
              );
            })}
            {places.more > 0 ? (
              <li className="px-3 py-1.5 text-[13px]">
                <AppLink href={href}>Show {places.more} more on the finding page</AppLink>
              </li>
            ) : null}
          </ul>
        </details>
      ) : null}
    </div>
  );
}

/** The title with Checky's pen under its lead: the words up to the first colon, or the first three words. */
function MarkedTitle({ title }: { title: string }) {
  const colon = title.indexOf(":");
  const lead = colon > 0 && colon <= 34 ? title.slice(0, colon + 1) : title.split(" ").slice(0, 3).join(" ");
  return (
    <>
      <PenLine>{lead}</PenLine>
      {softBreaks(title.slice(lead.length))}
    </>
  );
}

function labelled(label: FindingLabel | undefined, finding: Finding): boolean {
  if (!label) return false;
  return [finding.id, finding.ranked?.id, finding.candidate?.id, finding.detailOmitted?.id].some((id) => id !== undefined && label.ids.has(id));
}

/** "Hotspot in clients and server": the detector in plain words and the modules, each linked to its map view. */
function MetaLine({ repo, finding, snapshot, showFiles }: { repo: string; finding: Finding; snapshot?: string; showFiles: boolean }) {
  const modules = finding.modules.slice(0, MAX_MODULES);
  const more = finding.modules.length - modules.length;
  const detector = finding.detector ? detectorName(finding.detector, finding.names) : "";
  const files = showFiles ? finding.files.slice(0, MAX_FILES) : [];
  if (!detector && modules.length === 0 && files.length === 0) return null;
  return (
    <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
      {detector ? <span title="Detector: deterministic, no model involved">{detector}</span> : null}
      {modules.length > 0 ? (
        <>
          {detector ? " in " : "In "}
          {modules.map((name, index) => (
            <Fragment key={name}>
              {index > 0 ? (index === modules.length - 1 && more === 0 ? " and " : ", ") : null}
              <AppLink href={moduleHref(repo, name, snapshot)} className={MODULE_LINK}>
                {name}
              </AppLink>
            </Fragment>
          ))}
          {more > 0 ? <span className="text-faint"> +{more}</span> : null}
        </>
      ) : null}
      {files.length > 0 ? (
        <>
          {detector || modules.length > 0 ? (
            <span aria-hidden="true" className="px-1.5 text-faint">
              ·
            </span>
          ) : null}
          {files.map((file, index) => (
            <Fragment key={file}>
              {index > 0 ? ", " : null}
              <span className="font-mono text-[13px] text-foreground" title={file}>
                {baseName(file)}
              </span>
            </Fragment>
          ))}
          {finding.files.length > MAX_FILES ? <span className="text-faint"> +{finding.files.length - MAX_FILES}</span> : null}
        </>
      ) : null}
    </p>
  );
}

interface RowProps {
  repo: string;
  finding: Finding;
  snapshot?: string;
  showFiles: boolean;
  label?: FindingLabel;
  triage?: Triage;
  places?: Places;
  /** The first finding of the list: larger, marked with the pen, its code open. */
  first: boolean;
}

function Row({ repo, finding, snapshot, showFiles, label, triage, places, first }: RowProps) {
  const claim = finding.judgment ? (typeof finding.judgment.payload.claim === "string" ? finding.judgment.payload.claim : finding.judgment.summary) : "";
  const noteId = (finding.ranked ?? finding.candidate)?.id ?? finding.id;
  const href = findingHref(repo, finding.id);
  // One chip at most. "Not analysed" goes first: without it the entry could pass for a finding about the code.
  const chip = finding.notAnalysed ? (
    <Chip tone="warning">not analysed</Chip>
  ) : labelled(label, finding) && label ? (
    <LabelChip tip={label.tip}>{label.label}</LabelChip>
  ) : finding.newSince ? (
    <LabelChip tone="neutral" title={`No finding with this key existed at ${finding.newSince}.`}>
      new since {finding.newSince}
    </LabelChip>
  ) : null;
  // Issues and a dismissal are decisions of the team, not labels, so they come on top of the one label chip.
  const key = triageKey(finding);
  const dismissal = triage?.dismissals[key];
  const issues = triage?.issues.get(key) ?? [];
  const facts = [
    ...issues.map((issue) => (
      <a key={`issue-${issue.number}`} href={issue.url} target="_blank" rel="noreferrer" title={`Open issue: ${issue.title}`} className="no-underline">
        <Chip tone="info">issue #{issue.number}</Chip>
      </a>
    )),
    dismissal ? (
      <Chip key="dismissed" tone="neutral" title={dismissal.reason || "Dismissed"}>
        dismissed
      </Chip>
    ) : null,
  ].filter(Boolean);

  return (
    // The chart marks the row of the dot under the pointer through this attribute, and reads it back to mark the dot.
    <li className={cn(ROW, first && "sm:py-6", dismissal && "opacity-60")} data-finding-card={finding.id} data-checky-box="" data-checky-title={finding.title}>
      {finding.notAnalysed || finding.rank === null ? (
        <span className="pt-1 text-right font-mono text-xs text-faint" title={finding.notAnalysed ? "Not analysed, so it has no rank" : "This finding has no rank"}>
          n/a
        </span>
      ) : (
        <Tooltip>
          <TooltipTrigger asChild>
            <span tabIndex={0} className="flex cursor-help justify-self-start rounded-sm">
              <RankNumeral rank={finding.rank} size={first ? "lg" : "md"} />
            </span>
          </TooltipTrigger>
          <TooltipContent side="right" className="block max-w-72 text-left text-[13px] leading-snug font-normal whitespace-normal">
            Rank {finding.rank}: the place of this finding when all findings of the snapshot are sorted by Checky Score, highest first. The score says how serious a
            finding is on its own; the rank compares it with the others.
          </TooltipContent>
        </Tooltip>
      )}

      <div className="flex min-w-0 flex-col gap-1">
        <AppLink href={href} className={cn(TITLE, first && "sm:text-xl")} title={noteId}>
          {first ? <MarkedTitle title={finding.title} /> : softBreaks(finding.title)}
        </AppLink>
        {chip || facts.length > 0 ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <MetaLine repo={repo} finding={finding} snapshot={snapshot} showFiles={showFiles} />
            {chip}
            {facts}
          </div>
        ) : (
          <MetaLine repo={repo} finding={finding} snapshot={snapshot} showFiles={showFiles} />
        )}
        {finding.judgment && claim ? (
          // The tag is inline, so the tag and the claim read as one sentence.
          <p className="mt-1.5 max-w-[80ch] text-sm" title="Checky wrote this with a model, from measured facts. It is an interpretation, not a measurement">
            <ModelTag
              className="mr-1.5 align-[-5px]"
              model={typeof finding.judgment.payload.model === "string" ? finding.judgment.payload.model : undefined}
              title="Checky wrote this with a model, from measured facts. It is an interpretation, not a measurement"
            />
            <NoteLink repo={repo} id={finding.judgment.id} className="break-words no-underline hover:underline" title="Open the judgment note with its trace">
              <CodeSpans text={claim} />
            </NoteLink>
          </p>
        ) : null}
        <InPlace places={places} open={first} href={href} />
      </div>

      <div className="flex justify-end xl:col-start-4 xl:row-start-1">
        {finding.notAnalysed || finding.score === null ? <span className="text-sm text-faint">no score</span> : <ScoreCard score={finding.score} size={first ? "md" : "sm"} />}
      </div>
      {finding.notAnalysed || finding.score === null ? null : <Factors finding={finding} />}
    </li>
  );
}

interface ResultListProps {
  repo: string;
  /** The title Checky knows the list by. Its rows are boxes inside it, so his walk stops once at the list. */
  title: string;
  findings: readonly Finding[];
  persona: Persona;
  /** Label of the snapshot each finding belongs to, for the links into the map. */
  snapshotOf: (finding: Finding) => string | undefined;
  label?: FindingLabel;
  /** Dismissals and open issues, for their chips and the dimmed card of a dismissed finding. */
  triage?: Triage;
  /** Where each finding sits in the code, by finding id. */
  places?: ReadonlyMap<string, Places>;
  /** Draws the first row large, with the pen under its title. Only for the ranked list, whose first entry is the one to fix first. */
  markFirst?: boolean;
}

/** The findings as rows of one card. Everything else about a finding is on its own page. */
export function ResultList({ repo, title, findings, persona, snapshotOf, label, triage, places, markFirst = false }: ResultListProps) {
  // Engineers work in files, so their cards name them. The earlier roles developer and architect are engineer now (lib/persona.ts).
  const showFiles = persona === "engineer";
  return (
    <ol data-checky-box="" data-checky-title={title} className={cn(surface, "m-0 flex list-none flex-col divide-y divide-border p-0")}>
      {findings.map((finding, index) => (
        <Row key={finding.id} repo={repo} finding={finding} snapshot={snapshotOf(finding)} showFiles={showFiles} label={label} triage={triage} places={places?.get(finding.id)} first={markFirst && index === 0} />
      ))}
    </ol>
  );
}

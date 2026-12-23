import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { CodeExcerpt } from "@/components/CodeExcerpt";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { subTitle } from "@/components/type";
import type { Finding } from "@/lib/findings";
import { githubUrl, lineRange } from "@/lib/format";
import { fileUrl } from "@/lib/graph";
import { mapHref, moduleHref } from "@/lib/links";
import type { Note } from "@/lib/types";

import { type CodeEvidence, isHollow, placeKey, spanPath } from "./evidence";
import { fileLabel, plural, text } from "./words";

/** Excerpts shown open. The rest waits behind one fold, so the article does not turn into a code listing. */
const OPEN_SPANS = 2;
/** Files listed open in the line of files. */
const OPEN_FILES = 8;

interface InCodeProps {
  repo: string;
  finding: Finding;
  evidence: CodeEvidence;
  github?: string;
  commit: string;
  snapshotLabel?: string;
  /** True when part 1 draws no graph: the module line then takes the #graph anchor and the map link. */
  graphAnchor: boolean;
}

function Excerpt({ note, github }: { note: Note; github?: string }) {
  const payload = note.payload;
  const start = typeof payload.start === "number" ? payload.start : (note.locator?.start ?? 1);
  const fullEnd = typeof payload.full_end === "number" ? payload.full_end : null;
  return (
    <figure className="m-0 flex min-w-0 flex-col gap-1.5">
      {text(payload.role) ? <figcaption className="text-sm font-medium first-letter:uppercase">{text(payload.role)}</figcaption> : null}
      <CodeExcerpt
        path={spanPath(note)}
        start={start}
        end={typeof payload.end === "number" ? payload.end : note.locator?.end}
        text={text(payload.text)}
        language={text(payload.language) || null}
        commit={text(payload.commit) || note.locator?.commit}
        url={text(payload.url) || githubUrl(github, note.locator)}
        maxLines={40}
      />
      {payload.cut === true && fullEnd !== null ? (
        <p className="text-xs text-muted-foreground">The place goes on to line {fullEnd}. The board stores the first lines of a long place.</p>
      ) : null}
    </figure>
  );
}

function PlaceList({ title, items }: { title: string; items: { key: string; label: string; url: string | null; extra: ReactNode }[] }) {
  return (
    <div className="flex flex-col gap-1.5">
      <h3 className={subTitle}>{title}</h3>
      <ul className="m-0 flex list-none flex-col p-0">
        {items.map((item) => (
          <li key={item.key} className="flex flex-wrap items-baseline justify-between gap-x-3 border-b py-1.5 text-[13px] last:border-0">
            {item.url ? (
              <a href={item.url} target="_blank" rel="noreferrer" className="font-mono link-line [overflow-wrap:anywhere]">
                {item.label}
              </a>
            ) : (
              <span className="font-mono [overflow-wrap:anywhere]">{item.label}</span>
            )}
            {item.extra}
          </li>
        ))}
      </ul>
    </div>
  );
}

export function InCode({ repo, finding, evidence, github, commit, snapshotLabel, graphAnchor }: InCodeProps) {
  const { observations, bare } = evidence;
  // A file-level place is stored as line 1 of the file, which is the licence header: no code worth drawing.
  const spans = evidence.spans.filter((note) => !isHollow(note));
  const hollow = evidence.spans.filter(isHollow);
  const open = spans.slice(0, OPEN_SPANS);
  const folded = spans.slice(OPEN_SPANS);
  const foldedFiles = new Set(folded.map(spanPath)).size;
  // Files that already have a row or an excerpt above are not listed a second time.
  const shown = new Set([...evidence.spans.map(spanPath), ...bare.map((location) => location.path), ...observations.map((note) => note.locator?.path ?? "")]);
  const files = finding.files.filter((file) => !shown.has(file));
  const fileLink = (file: string, label: string) => {
    const url = fileUrl(github, commit, file);
    return url ? (
      <a key={file} href={url} target="_blank" rel="noreferrer" className="font-mono text-[13px] link-line" title={file}>
        {label}
      </a>
    ) : (
      <span key={file} className="font-mono text-[13px]" title={file}>
        {label}
      </span>
    );
  };

  return (
    <>
      {open.length > 0 ? (
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,360px),1fr))] items-start gap-4">
          {open.map((note) => (
            <Excerpt key={note.id} note={note} github={github} />
          ))}
        </div>
      ) : null}
      {folded.length > 0 ? (
        <Fold summary={`Show ${plural(folded.length, "more excerpt", "more excerpts")}${foldedFiles > 1 ? ` in ${plural(foldedFiles, "file", "files")}` : ""}`} contentClassName="gap-5">
          {folded.map((note) => (
            <Excerpt key={note.id} note={note} github={github} />
          ))}
        </Fold>
      ) : null}

      {hollow.length > 0 ? (
        <PlaceList
          title={hollow.length === 1 ? "The file as a whole" : "The files as a whole"}
          items={hollow.map((note) => {
            const path = spanPath(note);
            const url = fileUrl(github, text(note.payload.commit) || note.locator?.commit || commit, path);
            return {
              key: note.id,
              label: path,
              url,
              extra: (
                <span className="flex flex-wrap items-baseline gap-x-3 text-xs text-muted-foreground">
                  {text(note.payload.role) ? <span className="first-letter:uppercase">{text(note.payload.role)}</span> : null}
                  {url ? (
                    <a href={url} target="_blank" rel="noreferrer" className="text-[13px]">
                      Open on GitHub
                    </a>
                  ) : null}
                </span>
              ),
            };
          })}
        />
      ) : null}
      {observations.length > 0 ? (
        <PlaceList
          title="Reported places"
          items={observations.map((note) => ({
            key: note.id,
            label: note.locator?.path ? `${note.locator.path}${note.locator.start != null ? ` ${lineRange(note.locator.start, note.locator.end)}` : ""}` : "no place given",
            url: githubUrl(github, note.locator),
            extra: (
              <NoteLink repo={repo} id={note.id} className="text-[13px]">
                {note.summary || "the report"}
              </NoteLink>
            ),
          }))}
        />
      ) : null}
      {bare.length > 0 ? (
        <PlaceList
          title={spans.length > 0 ? "More places, without an excerpt" : "Places"}
          items={bare.map((location) => ({
            key: placeKey(location.path, location.start),
            label: `${location.path} ${lineRange(location.start, location.end)}`,
            url: github && commit ? githubUrl(github, { commit, path: location.path, start: location.start, end: location.end }) : null,
            extra: location.role ? <span className="text-xs text-muted-foreground">{location.role}</span> : null,
          }))}
        />
      ) : null}

      {files.length > 0 || finding.modules.length > 0 ? (
        <dl className="m-0 flex flex-col gap-2 text-[13px]">
          {files.length > 0 ? (
            <div className="grid grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-3">
              <dt className="text-muted-foreground">{shown.size > 0 ? (files.length === 1 ? "Other file" : "Other files") : files.length === 1 ? "File" : "Files"}</dt>
              <dd className="m-0 flex min-w-0 flex-wrap gap-x-3 gap-y-0.5">
                {files.slice(0, OPEN_FILES).map((file) => fileLink(file, fileLabel(file, finding.files)))}
                {files.length > OPEN_FILES ? (
                  <Fold summary={`${files.length - OPEN_FILES} more`} className="basis-full" contentClassName="mt-1 flex-row flex-wrap gap-x-3 gap-y-0.5">
                    {files.slice(OPEN_FILES).map((file) => fileLink(file, fileLabel(file, finding.files)))}
                  </Fold>
                ) : null}
              </dd>
            </div>
          ) : null}
          {finding.modules.length > 0 ? (
            <div id={graphAnchor ? "graph" : undefined} className="grid scroll-mt-24 grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-3">
              <dt className="text-muted-foreground">{finding.modules.length === 1 ? "Module" : "Modules"}</dt>
              <dd className="m-0 flex min-w-0 flex-wrap gap-x-3 gap-y-0.5">
                {finding.modules.map((name) => (
                  <AppLink key={name} href={moduleHref(repo, name, snapshotLabel)} className="font-mono text-[13px] link-line">
                    {name}
                  </AppLink>
                ))}
                {graphAnchor ? (
                  <AppLink href={mapHref(repo, { snapshot: snapshotLabel, highlight: finding.modules })} className="text-[13px]">
                    Show in the map
                  </AppLink>
                ) : null}
              </dd>
            </div>
          ) : null}
        </dl>
      ) : null}

      {spans.length === 0 && hollow.length === 0 && observations.length === 0 && bare.length === 0 && !finding.detailOmitted && !finding.notAnalysed ? (
        <p className="text-[13px] text-muted-foreground">This finding points at {finding.files.length > 0 ? "files" : "modules"} as a whole and names no single line.</p>
      ) : null}
    </>
  );
}

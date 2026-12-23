import type { RelationIndex } from "@/lib/board";
import type { Finding } from "@/lib/findings";
import type { Note, Relation } from "@/lib/types";

import { text } from "./words";

// What the finding page reads from the relations around a finding, kept apart from the views so it can be
// checked against an export without rendering.

export const placeKey = (path: string, start: unknown): string => `${path}:${String(start)}`;
export const spanPath = (note: Note): string => text(note.payload.path) || (note.locator?.path ?? "");

export interface CodeEvidence {
  /** Excerpts the candidate cites, in the order the detector weighs its places. */
  spans: Note[];
  /** Observations without an excerpt, for example what a scanner reported. */
  observations: Note[];
  /** Places the detector names that have no excerpt on the board. */
  bare: Finding["locations"];
}

/** What the candidate points to with an "evidence" relation, sorted for reading. */
export function codeEvidence(finding: Finding, index: ReadonlyMap<string, Note>, relations: RelationIndex): CodeEvidence {
  const spans: Note[] = [];
  const observations: Note[] = [];
  if (finding.candidate) {
    const seen = new Set<string>();
    for (const relation of relations.outgoing(finding.candidate.id)) {
      const target = index.get(relation.to);
      if (relation.type !== "evidence" || !target || seen.has(target.id)) continue;
      seen.add(target.id);
      if (target.kind === "code.span") spans.push(target);
      else if (target.level === 0) observations.push(target);
    }
  }
  const place = new Map(finding.locations.map((location, position) => [placeKey(location.path, location.start), position]));
  const placeOf = (note: Note): number => place.get(placeKey(text(note.payload.path), note.payload.start)) ?? Number.POSITIVE_INFINITY;
  spans.sort((a, b) => placeOf(a) - placeOf(b) || spanPath(a).localeCompare(spanPath(b)) || Number(a.payload.start ?? 0) - Number(b.payload.start ?? 0));
  observations.sort((a, b) => (a.locator?.path ?? "").localeCompare(b.locator?.path ?? "") || a.id.localeCompare(b.id));
  const covered = new Set(spans.map((note) => placeKey(text(note.payload.path), note.payload.start)));
  const bare = finding.locations.filter((location) => !covered.has(placeKey(location.path, location.start)));
  return { spans, observations, bare };
}

// Lines that carry no code: blank, or only a comment marker or comment text (licence headers, Javadoc).
const NO_CODE = /^\s*($|\/\*|\*|\/\/|#(\s|$)|<!--|-->)/;

/**
 * True for an excerpt with nothing to read: every line is blank or a comment. In the exports this is the
 * file-level place (hidden coupling, oversized module), stored as line 1 of the file, which is the
 * licence header. A real one-line excerpt such as an import line is not hollow.
 */
export function isHollow(note: Note): boolean {
  const body = text(note.payload.text);
  return !body.replace(/\n$/, "").split("\n").some(isCode);
}

/** True for a line that is more than a blank or a comment. */
export function isCode(line: string): boolean {
  return !NO_CODE.test(line);
}

export function hasPlaces(finding: Finding, evidence: CodeEvidence): boolean {
  return evidence.spans.length > 0 || evidence.observations.length > 0 || evidence.bare.length > 0 || finding.files.length > 0 || finding.modules.length > 0;
}

/** Kinds that count as "related": decisions, rules, drift and the notes that group findings. */
const RELATED_KINDS = new Set(["rule", "adr", "drift.item", "drift.verdict", "drift.changepoint", "topic", "change", "git.commit", "github.pull_request", "github.issue"]);

export interface RelatedNote {
  note: Note;
  /** How the note is tied to the finding, in words, for example "this finding breaks it". */
  ties: string[];
  /** The finding breaks the note (a rule or a decision). */
  broken: boolean;
}

function phrase(relation: Relation, direction: "out" | "in", via: string): string {
  if (direction === "out") {
    if (relation.type === "violates") return `${via} breaks it`;
    if (relation.type === "derived_from") return `${via} is built on it`;
    if (relation.type === "evidence") return `${via} cites it`;
    return `${via} relates to it`;
  }
  if (relation.type === "derived_from") return `built on ${via}`;
  if (relation.type === "evidence") return `cites ${via}`;
  return `relates to ${via}`;
}

/** Decisions, rules and drift notes one relation away from the finding, plus the verdicts on related drift items. */
export function relatedNotes(finding: Finding, index: ReadonlyMap<string, Note>, relations: RelationIndex): RelatedNote[] {
  const related = new Map<string, RelatedNote>();
  const own = new Set([finding.candidate?.id, finding.ranked?.id, finding.judgment?.id, finding.triage?.id].filter((value): value is string => Boolean(value)));
  const nameOf = (noteId: string): string => (noteId === finding.judgment?.id ? "Checky's review" : noteId === finding.triage?.id ? "the pre-sorting" : "this finding");
  const tie = (note: Note, words: string, broken: boolean) => {
    const entry = related.get(note.id) ?? { note, ties: [], broken: false };
    if (!entry.ties.includes(words)) entry.ties.push(words);
    entry.broken ||= broken;
    related.set(note.id, entry);
  };
  for (const noteId of own) {
    for (const relation of relations.outgoing(noteId)) {
      const other = index.get(relation.to);
      if (other && !own.has(other.id) && RELATED_KINDS.has(other.kind)) tie(other, phrase(relation, "out", nameOf(noteId)), relation.type === "violates");
    }
    for (const relation of relations.incoming(noteId)) {
      const other = index.get(relation.from);
      if (other && !own.has(other.id) && RELATED_KINDS.has(other.kind)) tie(other, phrase(relation, "in", nameOf(noteId)), false);
    }
  }
  for (const entry of [...related.values()]) {
    if (entry.note.kind !== "drift.item") continue;
    for (const relation of relations.incoming(entry.note.id)) {
      const other = index.get(relation.from);
      if (other?.kind === "drift.verdict") tie(other, "judges a related drift item", false);
    }
  }
  // "breaks" says the most and "relates to" the least, so the line keeps only the strongest ties.
  for (const entry of related.values()) {
    const strong = entry.broken ? entry.ties.filter((words) => words.includes("breaks")) : entry.ties.filter((words) => !words.includes("relates to"));
    if (strong.length > 0) entry.ties = strong;
  }
  return [...related.values()].sort(
    (a, b) => Number(b.broken) - Number(a.broken) || a.note.kind.localeCompare(b.note.kind) || a.note.id.localeCompare(b.note.id),
  );
}

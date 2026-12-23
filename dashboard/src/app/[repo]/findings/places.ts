import type { Finding } from "@/lib/findings";
import { githubUrl } from "@/lib/format";
import type { Note } from "@/lib/types";

import { isCode, isHollow, spanPath, type CodeEvidence } from "./[id]/evidence";
import { text } from "./[id]/words";

/** Places listed under a row. The finding page has all of them. */
const MAX_PLACES = 3;
/** Lines of the one excerpt under a row: enough to recognise the place. */
const EXCERPT_LINES = 8;

export interface Place {
  path: string;
  /** null: the finding is about the file as a whole. */
  start: number | null;
  end: number | null;
  /** What the place is, for example "function walk, complexity 28". */
  role: string;
  url: string | null;
}

export interface Places {
  places: Place[];
  /** Places beyond the listed ones. */
  more: number;
  /** The first lines of the first place that has code to read. */
  excerpt: { start: number; lines: string[] } | null;
}

/** Where a finding sits in the code, cut to what fits under its row in the list. */
export function placesOf(finding: Finding, evidence: CodeEvidence, github?: string, commit?: string): Places {
  // The first place that shows code goes first, because the excerpt stands right under it.
  const spans = [...evidence.spans].sort((a, b) => Number(isHollow(a)) - Number(isHollow(b)));
  const all: Place[] = [
    ...spans.map((note): Place => {
      const { payload, locator } = note;
      const url = text(payload.url) || githubUrl(github, locator);
      // A file-level place is stored as the first lines of the file, so its line numbers mean nothing.
      if (isHollow(note)) return { path: spanPath(note), start: null, end: null, role: text(payload.role), url };
      const end = [payload.full_end, payload.end, locator?.end].find((value) => typeof value === "number");
      return { path: spanPath(note), start: startOf(note), end: end ?? null, role: text(payload.role), url };
    }),
    ...evidence.bare.map((location): Place => {
      const start = location.start ?? null;
      const end = start === null ? null : (location.end ?? null);
      return { path: location.path, start, end, role: "", url: commit ? githubUrl(github, { commit, path: location.path, start, end }) : null };
    }),
  ];
  return { places: all.slice(0, MAX_PLACES), more: Math.max(0, all.length - MAX_PLACES), excerpt: spans[0] ? excerptOf(spans[0]) : null };
}

const startOf = (note: Note): number => (typeof note.payload.start === "number" ? note.payload.start : (note.locator?.start ?? 1));

/** The first lines of a place that hold code: a licence header or a doc comment in front of it is skipped. */
function excerptOf(note: Note): Places["excerpt"] {
  const lines = text(note.payload.text).replace(/\n$/, "").split("\n");
  const from = lines.findIndex(isCode);
  return from === -1 ? null : { start: startOf(note) + from, lines: lines.slice(from, from + EXCERPT_LINES) };
}

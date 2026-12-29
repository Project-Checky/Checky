// The sources of a box (docs/adr/0324): the notes behind what a box shows, named on the box with
// data-checky-sources, so the server can read them when Checky explains the box. A source is the id of a
// note, or the id with one part of it: "n_ab12#bug-reports" is the candidate "bug-reports" of a facts note,
// "n_ab12#pr:14808" every measured fact about that pull request, "n_cd34#structure" one tile of a briefing.
// The DOM is read inside `boxSources` only, and nothing is imported, so the tests run the rest in Node.

import { withoutBase } from "./demo";

/** The attribute a box names its sources with, separated by spaces. */
export const SOURCES_ATTR = "data-checky-sources";
/** The most sources one request may name. The server reads no more, whatever the page sends. */
export const MAX_REFS = 12;

const NOTE_ID = /^n_[0-9a-f]{8,40}$/;
const PART = /^[a-z0-9][a-z0-9:._-]{0,59}$/;

/** A source split into its note and its part. null for anything that is no source. */
export function parseRef(ref: string): { id: string; part: string } | null {
  const [id = "", part = "", ...rest] = ref.split("#");
  if (rest.length > 0 || !NOTE_ID.test(id) || (part !== "" && !PART.test(part))) return null;
  return { id, part };
}

/** The valid sources of a list or of the text of the attribute, each once, at most MAX_REFS. */
export function cleanRefs(value: unknown): string[] {
  const list = typeof value === "string" ? value.split(/\s+/) : Array.isArray(value) ? value : [];
  const refs: string[] = [];
  for (const entry of list) {
    if (refs.length >= MAX_REFS) break;
    if (typeof entry === "string" && entry.length <= 110 && parseRef(entry) && !refs.includes(entry)) refs.push(entry);
  }
  return refs;
}

/** The value of the attribute: the sources that are set, or undefined when there is none. */
export function sourcesAttr(...refs: readonly (string | null | undefined | false)[]): string | undefined {
  const list = cleanRefs(refs.filter((ref): ref is string => typeof ref === "string" && ref !== ""));
  return list.length > 0 ? list.join(" ") : undefined;
}

/** The candidates of the facts that a key figure counts (the ids of internal/kind/news.go). */
const FIGURE_PARTS: Record<string, readonly string[]> = {
  rule_breaks: ["rule-break"],
  modules_in_cycle: ["structure"],
  merged_changes: ["large-change", "hotspot-change"],
  bug_reports: ["bug-reports"],
  ai_marker_prs: ["ai-marker"],
  unapproved_merges: ["review"],
};

/** The sources of a key figure: the candidates of the same subject, then the facts note itself. */
export function figureSources(factsId: string, figureId: string): string | undefined {
  return sourcesAttr(...(FIGURE_PARTS[figureId] ?? []).map((part) => `${factsId}#${part}`), factsId);
}

// ---- the page ------------------------------------------------------------------------------------

/** How many inner boxes and links of a box are read for sources. */
const MAX_INNER = 8;
const MAX_LINKS = 60;
/** The page of a note, a finding or a decision: "/artemis/notes/n_ab12", "/artemis/findings/n_ab12", "/artemis/adrs/n_ab12". */
const NOTE_PAGE = /^\/[^/]+\/(?:notes|findings|adrs)\/(n_[0-9a-f]{8,40})(?:[/?#]|$)/;

/**
 * The sources of a box of this page: what the box names, what the boxes inside it name, the note of the
 * page when the page is about one note, and the notes its links lead to. The server checks each of them.
 */
export function boxSources(element: HTMLElement, pathname: string): string[] {
  const refs: string[] = [...(element.getAttribute(SOURCES_ATTR) ?? "").split(/\s+/)];
  for (const inner of Array.from(element.querySelectorAll(`[${SOURCES_ATTR}]`)).slice(0, MAX_INNER)) {
    // The first source of an inner box is its subject; the rest is the same for every box of the page.
    refs.push((inner.getAttribute(SOURCES_ATTR) ?? "").split(/\s+/)[0] ?? "");
  }
  const page = NOTE_PAGE.exec(pathname)?.[1];
  if (page) refs.push(page);
  for (const link of Array.from(element.querySelectorAll<HTMLAnchorElement>("a[href]")).slice(0, MAX_LINKS)) {
    const href = withoutBase(link.getAttribute("href") ?? "");
    const id = href.startsWith("/") ? NOTE_PAGE.exec(href)?.[1] : undefined;
    if (id) refs.push(id);
  }
  return cleanRefs(refs.filter(Boolean));
}

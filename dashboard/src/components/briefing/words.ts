import type { Topic } from "@/lib/briefingRows";
import { formatInt } from "@/lib/format";
import type { Candidate, Facts, Usual } from "@/lib/today";

// Words and numbers shared by the pieces of the briefing of the day.

/** The name of a candidate type on a tile and in the strip. The ids are fixed by the facts (internal/kind/news.go). */
const TYPE_NAME: Record<string, string> = {
  "rule-break": "Rule break",
  structure: "Structure",
  "large-change": "Large change",
  "ai-marker": "AI marker",
  "bug-reports": "Bug reports",
  review: "Review",
  team: "Team",
  decision: "Decision",
  findings: "Findings",
  endpoints: "Endpoints",
  "hotspot-change": "Hotspots",
};

export function typeName(type: string): string {
  return TYPE_NAME[type] ?? type.replace(/-/g, " ");
}

/** The id a tile carries, so the hero button and the companion can jump to it. */
export function tileAnchor(type: string): string {
  return `briefing-${type}`;
}

/** A whole number with separators, any other number with one decimal: a median can be 1.5. */
export function formatCount(value: number): string {
  return Number.isInteger(value) ? formatInt(value) : value.toFixed(1);
}

/** "usual 1 a day", "usual 20 of 301", "usual 131 in the 31 days before". Empty without a usual value. */
export function usualText(usual: Usual | null): string {
  if (!usual || usual.value === null) return "";
  if (usual.of !== null) return `usual ${formatCount(usual.value)} of ${formatCount(usual.of)}`;
  if (usual.basis.startsWith("median per day")) return `usual ${formatCount(usual.value)} a day`;
  return usual.basis ? `usual ${formatCount(usual.value)} in ${usual.basis}` : `usual ${formatCount(usual.value)}`;
}

/** The figure that counts what a topic is about, for the topics that have one. */
const FIGURE_OF: Record<string, string> = { "rule-break": "rule_breaks", "bug-reports": "bug_reports", review: "unapproved_merges" };

/**
 * The figure Checky circles with his pen, or none: new rule breaks first, then a figure the facts mark to
 * watch, then the figure of a topic the briefing puts under "What is wrong" or "Keep an eye on". The choice
 * uses only what the facts or the briefing already say.
 */
export function markedFigure(facts: Facts, topics: readonly Topic[]): string | null {
  const measured = facts.figures.filter((figure) => figure.value !== null && figure.value > 0);
  const pointed = new Set(topics.filter((topic) => topic.section !== "happened").map((topic) => FIGURE_OF[topic.candidate.type]));
  const marked =
    measured.find((figure) => figure.id === "rule_breaks") ?? measured.find((figure) => figure.state === "watch") ?? measured.find((figure) => pointed.has(figure.id));
  return marked?.id ?? null;
}

/** The candidates a role sees, in the order of the facts. */
export function forRole(candidates: readonly Candidate[], role: string): Candidate[] {
  return candidates.filter((candidate) => candidate.roles.includes(role));
}

const CTO_STANDING: ReadonlySet<string> = new Set(["review", "ai-marker", "team"]);
const NO_STANDING: ReadonlySet<string> = new Set();

/**
 * The candidate types that answer a standing question of a role, so they get a row inside the usual range too
 * (docs/adr/0333). The CTO asks every day whether the code that ships is still seen (approvals, AI markers) and
 * what to raise with the team. The candidates of the Engineer are single items, and those are always news.
 */
export function standingFor(role: string): ReadonlySet<string> {
  return role === "cto" ? CTO_STANDING : NO_STANDING;
}

/** A short, stable mark of a text, so the page can tell that a tile changed after a new export. */
export function signature(value: unknown): string {
  const text = JSON.stringify(value);
  let hash = 5381;
  for (let index = 0; index < text.length; index += 1) hash = ((hash * 33) ^ text.charCodeAt(index)) >>> 0;
  return hash.toString(36);
}

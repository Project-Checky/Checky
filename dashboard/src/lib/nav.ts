// The one place that defines the navigation of a repo.
// A link is shown only when the export holds data for its view, and only to the roles it is for.

import type { Persona } from "./persona";

export interface NavItem {
  id: string;
  label: string;
  icon: NavIconId;
  /** Path below "/<repo>". The empty string is the repo start page; "?desk=history" opens Checky's desk there. */
  path: string;
  /** Kinds of which at least one must exist. null: the link is always shown. */
  requires: readonly string[] | null;
  /** Label used while the required kinds are missing. Without it the link is hidden. */
  labelWithoutData?: string;
  /** Roles that get the link. Without it every role does. */
  personas?: readonly Persona[];
  /** No chip: one asks Checky himself, and his chip "History" opens his desk with the questions (docs/adr/0291, 0320). */
  search?: true;
}

/**
 * Serializable icon id. The component behind it lives in MainNav (a client
 * component), so this file stays importable from server and client code alike.
 */
export type NavIconId = "briefing" | "insights" | "findings" | "drift" | "map" | "adrs" | "ask" | "bonus" | "team" | "plugins" | "runs";

export const NAV: readonly NavItem[] = [
  { id: "briefing", icon: "briefing", label: "Briefing", path: "", requires: ["briefing"], labelWithoutData: "Overview" },
  // The analysis charts behind the briefing: where the changes landed, the trend, the files to be careful with (docs/adr/0325).
  { id: "insights", icon: "insights", label: "Insights", path: "/insights", requires: ["news.facts"] },
  { id: "findings", icon: "findings", label: "Findings", path: "/findings", requires: ["finding.ranked"] },
  { id: "drift", icon: "drift", label: "Drift", path: "/drift", requires: ["drift.item"] },
  { id: "map", icon: "map", label: "Map", path: "/map", requires: ["code.dependency_graph"] },
  { id: "adrs", icon: "adrs", label: "Decisions", path: "/adrs", requires: ["adr", "rule"] },
  // The questions and their answers are in Checky's desk: the link opens it with the history (docs/adr/0320).
  { id: "ask", icon: "ask", label: "Questions", path: "?desk=history", requires: ["answer", "finding.ranked"], search: true },
  { id: "bonus", icon: "bonus", label: "Before/after March 2025", path: "/bonus", requires: ["cohort.report"] },
  { id: "team", icon: "team", label: "Team", path: "/team", requires: ["team.harmony", "flow.facts"], personas: ["cto"] },
  // Only with a plugin that runs, see navKinds in lib/plugins.ts.
  { id: "plugins", icon: "plugins", label: "Plugins", path: "/plugins", requires: ["plugin"] },
  { id: "runs", icon: "runs", label: "Runs and cost", path: "/runs", requires: null },
];

export interface NavLink {
  id: string;
  label: string;
  icon: NavIconId;
  href: string;
  search: boolean;
  /** Roles that get the link; null: every role. */
  personas: readonly Persona[] | null;
}

export function shownTo(link: NavLink, persona: Persona): boolean {
  return link.personas === null || link.personas.includes(persona);
}

/**
 * Links for one repo, filtered by the kinds in its manifest and, when a role is given, by the role.
 * A server component in the layout does not see the search param of the role: it passes none and
 * filters on the client with shownTo.
 */
export function navFor(repo: string, kinds: Record<string, number>, persona?: Persona): NavLink[] {
  const links: NavLink[] = [];
  for (const item of NAV) {
    const href = `/${repo}${item.path}`;
    const base = { id: item.id, icon: item.icon, href, search: item.search === true, personas: item.personas ?? null };
    if (persona && item.personas && !item.personas.includes(persona)) continue;
    if (item.requires === null || item.requires.some((kind) => (kinds[kind] ?? 0) > 0)) {
      links.push({ ...base, label: item.label });
    } else if (item.labelWithoutData) {
      links.push({ ...base, label: item.labelWithoutData });
    }
  }
  return links;
}

/**
 * Whether a nav link is the current page. The repo start page matches only
 * itself; every other link also matches the pages below it.
 */
export function isNavActive(pathname: string, root: string, href: string): boolean {
  return href === root ? pathname === root : pathname === href || pathname.startsWith(`${href}/`);
}

// Where Checky is and where he can take someone: pure functions for the companion (docs/adr/0261, 0262, 0286).
// No server code and no DOM here, so the tests run them in Node.

/** A page of the dashboard as the companion tells them apart. */
export type CheckyView =
  | "start"
  | "briefing"
  | "insights"
  | "findings"
  | "finding"
  | "drift"
  | "map"
  | "module"
  | "adrs"
  | "ask"
  | "bonus"
  | "team"
  | "runs"
  | "note"
  | "other";

/** Segments below "/<repo>" that name a view. */
const SEGMENT_VIEW: Record<string, CheckyView> = {
  insights: "insights",
  findings: "findings",
  drift: "drift",
  map: "map",
  adrs: "adrs",
  ask: "ask",
  bonus: "bonus",
  team: "team",
  runs: "runs",
  notes: "note",
};

/** First path segments that are no repository. */
const NOT_A_REPO = new Set(["checky", "login", "logout", "api", "_next"]);

/** The repository and the view of a pathname. "/" is the start page; "/checky" and unknown paths are "other". */
export function viewOf(pathname: string): { repo: string | null; view: CheckyView } {
  const parts = pathname.split("/").filter(Boolean).map((part) => decodeURIComponent(part));
  const [first, second, third] = parts;
  if (!first) return { repo: null, view: "start" };
  if (NOT_A_REPO.has(first)) return { repo: null, view: "other" };
  if (!second) return { repo: first, view: "briefing" };
  const view = SEGMENT_VIEW[second];
  if (!view) return { repo: first, view: "other" };
  if (view === "findings" && third) return { repo: first, view: "finding" };
  if (view === "map" && third) return { repo: first, view: "module" };
  if (view === "note" && !third) return { repo: first, view: "other" };
  return { repo: first, view };
}

/** The one fixed line Checky says about a page when his bubble opens there. */
export const PAGE_LINES: Record<CheckyView, string> = {
  start: "Every repository I read. Pick one and I take you in.",
  briefing: "Today's briefing: what to fix first, and why.",
  insights: "The charts behind the briefing: where the changes landed and how the structure moved.",
  findings: "Every finding, ranked. The top one is the one to fix first.",
  finding: "One finding, from the statement down to the lines of code.",
  drift: "What changed in the structure between two snapshots.",
  map: "The modules and how they depend on each other.",
  module: "One module: its neighbours, its files and its findings.",
  adrs: "The decisions, and where the code breaks them.",
  ask: "Your questions and my answers. Every answer is built from notes on the board.",
  bonus: "Before and after March 2025: better or worse, drift, hotspots and AI markers.",
  team: "How the team reviews and talks, quarter by quarter. Signals, not a score.",
  runs: "Every run: which model it asked and what it cost.",
  note: "One note, and every note it was derived from.",
  other: "",
};

/** Other words people type for a view. The label and the id of a navigation item always match too. */
const VIEW_WORDS: Record<string, readonly string[]> = {
  briefing: ["briefing", "home", "overview", "start", "today"],
  insights: ["insights", "charts", "analysis"],
  findings: ["findings", "finding", "issues", "problems"],
  drift: ["drift", "changes", "diff"],
  map: ["map", "modules", "module map", "graph", "architecture"],
  adrs: ["decisions", "decision", "adrs", "adr", "rules"],
  ask: ["ask", "questions", "answers"],
  bonus: ["bonus", "before after", "before/after", "cohorts", "ai", "review", "reviews"],
  team: ["team", "harmony", "team harmony", "collaboration"],
  runs: ["runs", "cost", "costs", "runs and cost", "usage"],
};

/** Words in front of a view name that mean "take me there". */
const GO_PREFIX = /^(?:please\s+)?(?:(?:go|take me|bring me|jump|navigate|switch|show me|show|open)\s+)?(?:to\s+)?(?:the\s+)?/;

function normal(text: string): string {
  return text.toLowerCase().replace(/[?!.,;:]+$/g, "").replace(/\s+/g, " ").trim();
}

/**
 * The navigation item a typed text names, or null when the text is a question. Only a text that is a
 * view name (with an optional "go to", "show me the" in front, and "page" or "view" behind) matches:
 * "drift", "show me the map", "open decisions". "why did the drift grow?" is a question.
 */
export function matchView<Link extends { id: string; label: string }>(text: string, links: readonly Link[]): Link | null {
  const cleaned = normal(text).replace(GO_PREFIX, "").replace(/\s+(?:page|view|tab)$/, "");
  if (!cleaned || cleaned.split(" ").length > 3) return null;
  for (const link of links) {
    const names = new Set<string>([link.id, normal(link.label), ...(VIEW_WORDS[link.id] ?? [])]);
    if (names.has(cleaned)) return link;
  }
  return null;
}

/**
 * The navigation items of the tour "Show me around", in the order of the tab bar (lib/nav.ts without
 * "ask", which is the field of the top bar, and without "plugins"). Only the ones the repository has data for are stops.
 */
export const TOUR_ORDER = ["briefing", "insights", "findings", "drift", "map", "adrs", "bonus", "team", "runs"] as const;

export type TourNav = (typeof TOUR_ORDER)[number];

/** The counts behind the line of one stop. null: not counted, so he says the fixed line of the page. */
export interface TourFacts {
  count: number | null;
  /** briefing: "since Thursday" or "the last 30 days" (lib/today.ts, comparisonPhrase). */
  since?: string;
  /** briefing: the repository has no briefing, so the page is the overview and `count` its ranked findings. */
  overview?: boolean;
  /** bonus: the changes after the cutoff (count: before it) and the month of the cutoff, "March 2025". */
  after?: number | null;
  month?: string;
  /** adrs: how many decisions are written down and how many he derived. */
  documented?: number;
  derived?: number;
}

const INT = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const counted = (count: number, one: string, many: string) => `${INT.format(count)} ${count === 1 ? one : many}`;

/**
 * What Checky says at a stop of the tour, about the box he spotlights there. Every number comes from the
 * route, counted the way the page counts it. Without a count: the fixed line of the page.
 */
export function tourLine(nav: TourNav, facts: TourFacts): string {
  const { count } = facts;
  if (count === null || count <= 0) return PAGE_LINES[nav];
  switch (nav) {
    case "briefing": {
      if (facts.overview) return `The overview. ${counted(count, "ranked finding", "ranked findings")}, the top of the board below.`;
      const since = facts.since ? (facts.since.startsWith("since ") ? ` ${facts.since}` : ` in ${facts.since}`) : "";
      return `Start here. ${counted(count, "merged change", "merged changes")}${since}.`;
    }
    case "findings":
      return `${counted(count, "finding", "findings")}, one dot each. The further right, the sooner to fix.`;
    case "drift":
      return `${counted(count, "thing", "things")} changed between the two snapshots. Biggest first.`;
    case "map":
      return `${counted(count, "module", "modules")}. An arrow means one uses the other.`;
    case "adrs": {
      const line = `${counted(count, "decision", "decisions")}.`;
      const documented = facts.documented ?? 0;
      const derived = facts.derived ?? 0;
      // The sentence about both kinds is true only when the repository has both.
      if (documented > 0 && derived > 0) return `${line} Some are written down, some I derived from the history.`;
      if (documented === count) return `${line} Written down in the repository.`;
      if (derived === count) return `${line} Derived from the history, none written down.`;
      return line;
    }
    case "bonus": {
      const month = facts.month ? ` ${facts.month}` : " the cutoff";
      const after = facts.after !== null && facts.after !== undefined ? `, ${INT.format(facts.after)} after` : "";
      // The stop is the verdict box at the top of the page, so the line ends on its question.
      return `${counted(count, "change", "changes")} before${month}${after}. First: better or worse since then?`;
    }
    case "insights":
      return PAGE_LINES.insights;
    case "team":
      // A count of signals would invite reading them as a score, so the stop keeps the fixed line.
      return PAGE_LINES.team;
    case "runs":
      return `${counted(count, "run", "runs")} so far. Here is how much of the code went to a model.`;
  }
}

/**
 * The stops of the tour from the navigation items of the page, in their order (the tab bar), each with
 * the line the route gave for it. null: the route has none, so he describes the box on arrival.
 */
export function tourStops(navIds: readonly string[], lines: readonly { nav: string; line: string }[]): { nav: TourNav; line: string | null }[] {
  const stops: { nav: TourNav; line: string | null }[] = [];
  for (const id of navIds) {
    const nav = TOUR_ORDER.find((entry) => entry === id);
    if (!nav || stops.some((stop) => stop.nav === nav)) continue;
    stops.push({ nav, line: lines.find((entry) => entry.nav === nav)?.line ?? null });
  }
  return stops;
}

/** How near the top or bottom edge of the window a drag scrolls the page, and the fastest it does, in pixels per second. */
const EDGE_ZONE = 80;
const EDGE_SPEED = 1100;

/** How fast the page scrolls while he is held at `y` of a window `height` high: negative is up, 0 away from the edges. */
export function edgeScroll(y: number, height: number): number {
  // Keeps the two zones from meeting in a low window.
  const zone = Math.min(EDGE_ZONE, height / 4);
  const depth = y < zone ? y - zone : y > height - zone ? y - (height - zone) : 0;
  return EDGE_SPEED * Math.max(-1, Math.min(depth / zone, 1));
}

/** How much of a box should be visible after a drop, as a share of the window height, and the margins in pixels. */
const SHOW_SHARE = 0.6;
const SHOW_GAP = 24;
const SHOW_TOP = 80;

/**
 * How far to scroll down so that a box dropped on near the bottom of the window can be read. 0 when enough
 * of it is visible already, or when its top is above the window and the user is in the middle of it.
 */
export function scrollToShow(box: { top: number; bottom: number }, height: number): number {
  if (box.top < 0) return 0;
  const wanted = Math.min(box.bottom - box.top, height * SHOW_SHARE);
  const missing = box.top + wanted + SHOW_GAP - height;
  return Math.max(0, Math.min(Math.round(missing), Math.round(box.top - SHOW_TOP)));
}

export interface SnapPoint<T> {
  x: number;
  y: number;
  item: T;
}

/** The nearest of `points` to (x, y) within `within` pixels, or null. For the drop after a drag. */
export function nearestSnap<T>(x: number, y: number, points: readonly SnapPoint<T>[], within: number): SnapPoint<T> | null {
  let best: SnapPoint<T> | null = null;
  let bestDistance = within;
  for (const point of points) {
    const distance = Math.hypot(point.x - x, point.y - y);
    if (distance <= bestDistance) {
      best = point;
      bestDistance = distance;
    }
  }
  return best;
}

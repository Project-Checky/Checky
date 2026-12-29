import "server-only";

import { readFileSync, renameSync, writeFileSync } from "node:fs";
import path from "node:path";

import { DEMO } from "./demo";
import type { Finding } from "./findings";
import { lineRange } from "./format";
import { formatScore } from "./scoreBand";

// What a team decided about a finding: a GitHub issue to work on, or dismissed.
// Dismissals live in a file of their own, because every `checky run` replaces the export folder.
// Issues live on GitHub only; a hidden marker in the body ties an issue to the finding key.

export interface Dismissal {
  at: string;
  reason: string;
}

export interface IssueRef {
  number: number;
  url: string;
  title: string;
}

/** The key survives new snapshots: the same finding of the next run is still dismissed. */
export const triageKey = (finding: Finding): string => finding.key || finding.id;

// ---------------------------------------------------------------------------
// Dismissals: { repo: { key: Dismissal } } in CHECKY_TRIAGE_FILE
// ---------------------------------------------------------------------------

type Store = Record<string, Record<string, Dismissal>>;

function triageFile(): string {
  // The file lies outside the app, so the bundler must not trace this path.
  return path.resolve(/* turbopackIgnore: true */ process.cwd(), process.env.CHECKY_TRIAGE_FILE?.trim() || "triage.json");
}

/** Throws on a file that cannot be parsed, so a write never replaces it with an empty store. */
function readStore(): Store {
  let raw: string;
  try {
    raw = readFileSync(triageFile(), "utf8");
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return {};
    throw error;
  }
  return JSON.parse(raw) as Store;
}

export function getDismissals(repo: string): Record<string, Dismissal> {
  try {
    return readStore()[repo] ?? {};
  } catch {
    return {};
  }
}

/** Sets or, with null, removes the dismissal of a finding key. */
export function setDismissal(repo: string, key: string, dismissal: Dismissal | null): void {
  const store = readStore();
  const entries = { ...store[repo] };
  if (dismissal) entries[key] = dismissal;
  else delete entries[key];
  store[repo] = entries;
  const file = triageFile();
  const temp = `${file}.${process.pid}.tmp`;
  writeFileSync(temp, JSON.stringify(store, null, 2));
  renameSync(temp, file);
}

// ---------------------------------------------------------------------------
// GitHub issues
// ---------------------------------------------------------------------------

const MARKER = /<!-- checky-finding: (\S+) -->/g;

export const issueMarker = (key: string): string => `<!-- checky-finding: ${encodeURIComponent(key)} -->`;

/** The finding keys an issue body names. */
export function markedKeys(body: string): string[] {
  return [...body.matchAll(MARKER)].flatMap((match) => {
    try {
      return [decodeURIComponent(match[1] ?? "")];
    } catch {
      return [];
    }
  });
}

const MAX_LIST = 10;

/** GitHub's form for a new issue, filled with the finding. The developer submits it with their own account. */
export function newIssueUrl(github: string, finding: Finding, findingUrl: string): string {
  const facts = [
    finding.rank !== null ? `rank ${finding.rank}` : null,
    finding.score !== null ? `score ${formatScore(finding.score)} of 100` : null,
    finding.detector ? `detector \`${finding.detector}\`` : null,
    finding.category ? finding.category.replace(/_/g, " ") : null,
  ].filter(Boolean);
  const places = finding.locations.length > 0
    ? finding.locations.slice(0, MAX_LIST).map((place) => `- \`${place.path}\` ${lineRange(place.start, place.end)}${place.role ? ` (${place.role})` : ""}`)
    : finding.files.slice(0, MAX_LIST).map((file) => `- \`${file}\``);
  const body = [
    `Found by Checky: ${facts.join(" · ")}`,
    finding.modules.length > 0 ? `\nModules: ${finding.modules.slice(0, MAX_LIST).join(", ")}` : "",
    places.length > 0 ? `\nWhere:\n${places.join("\n")}` : "",
    `\nEvidence: ${findingUrl}`,
    `\n${issueMarker(triageKey(finding))}`,
  ].join("\n");
  const query = new URLSearchParams({ title: finding.title, body });
  return `https://github.com/${github}/issues/new?${query}`;
}

export interface OpenIssues {
  /** finding key -> open issues that name it */
  byKey: Map<string, IssueRef[]>;
  /** Why the issues could not be loaded. null when they were. */
  error: string | null;
}

const GITHUB_NAME = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
const TTL_MS = 5 * 60_000;
const MAX_PAGES = 5;
const cache = new Map<string, { at: number; value: Promise<OpenIssues>; refreshing: boolean }>();

// shortcut: reads the newest 500 open issues only; switch to the search API if a repository has more.
async function loadOpenIssues(github: string): Promise<OpenIssues> {
  const byKey = new Map<string, IssueRef[]>();
  const token = process.env.GITHUB_TOKEN?.trim();
  const headers: Record<string, string> = { accept: "application/vnd.github+json", "user-agent": "checky-dashboard" };
  if (token) headers.authorization = `Bearer ${token}`;
  try {
    for (let page = 1; page <= MAX_PAGES; page++) {
      const response = await fetch(`https://api.github.com/repos/${github}/issues?state=open&per_page=100&page=${page}`, {
        headers,
        cache: "no-store",
        signal: AbortSignal.timeout(3000),
      });
      if (!response.ok) return { byKey, error: `GitHub answered ${response.status}` };
      const items = (await response.json()) as Array<{ number: number; html_url: string; title: string; body?: string | null; pull_request?: unknown }>;
      for (const item of items) {
        if (item.pull_request) continue;
        for (const key of markedKeys(item.body ?? "")) {
          byKey.set(key, [...(byKey.get(key) ?? []), { number: item.number, url: item.html_url, title: item.title }]);
        }
      }
      if (items.length < 100) break;
    }
    return { byKey, error: null };
  } catch (error) {
    return { byKey, error: error instanceof Error ? error.message : "GitHub could not be reached" };
  }
}

/**
 * Open issues with a Checky marker per repository. The first call waits for GitHub. Later calls answer at once
 * with the last value; when it is older than TTL_MS, one load in the background replaces it. A failed load keeps
 * the last value and is tried again after another TTL_MS.
 */
export function getOpenIssues(github: string | undefined): Promise<OpenIssues> {
  if (DEMO || !github || !GITHUB_NAME.test(github)) return Promise.resolve({ byKey: new Map(), error: null });
  const hit = cache.get(github);
  if (!hit) {
    const value = loadOpenIssues(github);
    cache.set(github, { at: Date.now(), value, refreshing: false });
    return value;
  }
  if (Date.now() - hit.at >= TTL_MS && !hit.refreshing) {
    hit.refreshing = true;
    void loadOpenIssues(github).then((value) => {
      if (value.error === null) cache.set(github, { at: Date.now(), value: Promise.resolve(value), refreshing: false });
      else Object.assign(hit, { at: Date.now(), refreshing: false });
    });
  }
  return hit.value;
}

// What Checky says at a box, in the browser (docs/adr/0305). The line comes from a cheap model on the
// server (/api/[repo]/explain); this module keeps the lines of this tab, so a stop he visits again, or one
// that was prefetched, is there at once. A drop and a notice ask for the deeper answer with the sources of
// the box (docs/adr/0324). It imports nothing, so the tests can load it in Node.

import { BASE_PATH } from "./demo";

export interface ExplainBox {
  title: string;
  /** The visible text of the box: boxContext(title, lines) of lib/checkyBoxes.ts. */
  text: string;
  /** The page or view the box is on, for example "briefing". */
  page?: string;
}

/** A source of an answer that the reader can open: a note of the dashboard, or a page on GitHub. */
export interface AnswerSource {
  title: string;
  href: string;
  external: boolean;
}

/** What he says at a box: the line, its sources, and whether a model wrote it. */
export interface BoxAnswer {
  line: string;
  sources: AnswerSource[];
  written: boolean;
  /** On a drop or a notice: the questions the reader may ask next, written with the answer (docs/adr/0344). */
  questions: string[];
}

/** The deeper answer of a drop or a notice: the notes behind the box, and what he said already. */
export interface DeepAsk {
  /** "page": the longer answer that opens the page of a topic (docs/adr/0330). */
  mode: "drop" | "notice" | "page";
  /** The sources of the box, as boxSources of lib/checkySources.ts reads them. */
  sources: readonly string[];
  /** With "notice": the sentence of the notice, so the answer does not repeat it. */
  said?: string;
}

/** What he says while the line is on its way. */
export const THINKING_LINE = "Let me look…";

/** The server takes at most this much box text. */
const MAX_TEXT = 2000;
/** A line that takes longer is given up; the server keeps writing it, so the next visit has it. */
const TIMEOUT_MS = 12_000;
/** How long Checky waits for a line at a stop before he says the line of the box (boxLine) instead. */
export const WAIT_MS = 6000;
/** The deeper answer takes about 3 to 4 s; the server answers from the sources alone after 13 s. */
const DEEP_TIMEOUT_MS = 16_000;
/** How long he waits for the deeper answer after a drop before he says the line of the box instead. */
export const DEEP_WAIT_MS = 15_000;
const MAX_SAID = 300;
/** How many of the next stops one prefetch warms. */
const PREFETCH = 3;
const TAB_LIMIT = 300;

/** The answers of this tab: the request, and the answer once it came. */
const lines = new Map<string, { pending: Promise<BoxAnswer | null>; answer: BoxAnswer | null }>();

function keyOf(repo: string, box: ExplainBox, persona: string, ask?: DeepAsk): string {
  const deep = ask ? [ask.mode, ask.sources.join(" "), ask.said ?? ""] : [];
  return [repo, persona, box.title, box.page ?? "", box.text.slice(0, MAX_TEXT), ...deep].join("\u0000");
}

function sourcesOf(value: unknown): AnswerSource[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry: unknown) => {
    if (!entry || typeof entry !== "object") return [];
    const { title, href, external } = entry as Record<string, unknown>;
    // Only a page of this dashboard or an https page: a source is a link the reader clicks.
    if (typeof title !== "string" || typeof href !== "string" || !/^(\/(?!\/)|https:\/\/)/.test(href)) return [];
    return [{ title, href, external: external === true }];
  });
}

/** At most three questions, each a string that ends with "?". */
export function questionsOf(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((entry): entry is string => typeof entry === "string" && entry.trim().endsWith("?")).map((entry) => entry.trim().slice(0, 120)).slice(0, 3);
}

async function fetchAnswer(repo: string, box: ExplainBox, persona: string, ask: DeepAsk | undefined, fetcher: typeof fetch): Promise<BoxAnswer | null> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), ask ? DEEP_TIMEOUT_MS : TIMEOUT_MS);
  const deep = ask ? { mode: ask.mode, sources: ask.sources, ...(ask.said ? { said: ask.said.slice(0, MAX_SAID) } : {}) } : {};
  try {
    const response = await fetcher(`${BASE_PATH}/api/${encodeURIComponent(repo)}/explain`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ title: box.title, text: box.text.slice(0, MAX_TEXT), page: box.page ?? "", persona, ...deep }),
      signal: controller.signal,
    });
    if (!response.ok) return null;
    const data: unknown = await response.json();
    if (data && typeof data === "object" && (data as { ok?: unknown }).ok === true) {
      const { line, sources, written, questions } = data as { line?: unknown; sources?: unknown; written?: unknown; questions?: unknown };
      if (typeof line !== "string" || !line.trim()) return null;
      // The short line is always a model line; the deeper answer says whether a model wrote it.
      return { line: line.trim(), sources: sourcesOf(sources), written: written !== false, questions: questionsOf(questions) };
    }
    return null;
  } catch {
    return null; // offline, aborted after the time limit, or no JSON
  } finally {
    clearTimeout(timer);
  }
}

function request(repo: string, box: ExplainBox, persona: string, ask: DeepAsk | undefined, fetcher: typeof fetch): Promise<BoxAnswer | null> {
  if (!box.title.trim()) return Promise.resolve(null);
  const key = keyOf(repo, box, persona, ask);
  const known = lines.get(key);
  if (known) return known.pending;
  const entry: { pending: Promise<BoxAnswer | null>; answer: BoxAnswer | null } = { pending: fetchAnswer(repo, box, persona, ask, fetcher), answer: null };
  lines.set(key, entry);
  void entry.pending.then((answer) => {
    // No answer, or one without a model: the next visit asks again.
    if (answer === null || !answer.written) lines.delete(key);
    else entry.answer = answer;
  });
  while (lines.size > TAB_LIMIT) {
    const oldest = lines.keys().next().value;
    if (oldest === undefined) break;
    lines.delete(oldest);
  }
  return entry.pending;
}

/**
 * The line for a box, or null when there is none (no login, a limit, the model failed, over 12 s). Asks the
 * server once per box and tab; calls for the same box while it is on its way share the request. A null is
 * not kept, so the next visit asks again.
 */
export function explainLine(repo: string, box: ExplainBox, persona: string, fetcher: typeof fetch = fetch): Promise<string | null> {
  return request(repo, box, persona, undefined, fetcher).then((answer) => answer?.line ?? null);
}

/**
 * The deeper answer for a box he was dropped on or noticed: what it is about and what stands behind it,
 * from its sources, with the sources the reader can open. Without a model the server builds the answer
 * from the same sources (`written` is false). null when the server gave nothing.
 */
export function explainAnswer(repo: string, box: ExplainBox, persona: string, ask: DeepAsk, fetcher: typeof fetch = fetch): Promise<BoxAnswer | null> {
  return request(repo, box, persona, ask, fetcher);
}

/** The deeper answer when this tab has it already. null while it is on its way. */
export function knownAnswer(repo: string, box: ExplainBox, persona: string, ask: DeepAsk): BoxAnswer | null {
  return lines.get(keyOf(repo, box, persona, ask))?.answer ?? null;
}

/** The deeper answer, or null when none came within `waitMs`: then he says the line of the box instead. */
export function answerWithin(repo: string, box: ExplainBox, persona: string, ask: DeepAsk, waitMs: number = DEEP_WAIT_MS, fetcher: typeof fetch = fetch): Promise<BoxAnswer | null> {
  return new Promise((resolve) => {
    const timer = setTimeout(() => resolve(null), waitMs);
    void explainAnswer(repo, box, persona, ask, fetcher).then((answer) => {
      clearTimeout(timer);
      resolve(answer);
    });
  });
}

/** The line of a box when this tab has it already, so he can say it at once. null while it is on its way. */
export function knownLine(repo: string, box: ExplainBox, persona: string): string | null {
  return lines.get(keyOf(repo, box, persona))?.answer?.line ?? null;
}

/**
 * The line of a box, or null when none came within `waitMs`: then he says the line of the box instead.
 * The request goes on, so the line is there on the next visit.
 */
export function explainWithin(repo: string, box: ExplainBox, persona: string, waitMs: number = WAIT_MS, fetcher: typeof fetch = fetch): Promise<string | null> {
  return new Promise((resolve) => {
    const timer = setTimeout(() => resolve(null), waitMs);
    void explainLine(repo, box, persona, fetcher).then((line) => {
      clearTimeout(timer);
      resolve(line);
    });
  });
}

/** Starts the lines of the next stops, so they are ready when he gets there. Only the first three are warmed. */
export function prefetch(repo: string, boxes: readonly ExplainBox[], persona: string, fetcher: typeof fetch = fetch): void {
  for (const box of boxes.slice(0, PREFETCH)) void explainLine(repo, box, persona, fetcher);
}

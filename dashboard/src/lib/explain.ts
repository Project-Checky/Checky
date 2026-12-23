import "server-only";

import { createHash } from "node:crypto";
import { execFile } from "node:child_process";

import { askEnvironment, checkyProgram, checkyRoot, configured, parseOutput } from "./ask";
import { cleanQuestion } from "./askLimits";
import { authEnabled, type Viewer } from "./auth";
import { getNoteIndex, getRelations, listRepos } from "./board";
import { cleanRefs } from "./checkySources";
import { MAX_CONTEXT, buildSources, pickLinks, type BoxSources } from "./explainSources";
import { parsePersona, type Persona } from "./persona";
import { hit, over } from "./rateLimit";

// What Checky says at a box, written by a model (docs/adr/0305). The page sends the title and the
// visible text; "checky explain" makes one request and prints one line. On a drop and in a notice the page
// also names the notes behind the box: this server reads them from the export and hands them to the model
// as sources, so he can say what the box is about and what stands behind it (docs/adr/0324). A line depends
// only on that input, so it is kept here for every later visitor.

/** "line": the short line of a tour stop. "drop" and "notice": the deeper answer from the sources. */
export type ExplainMode = "line" | "drop" | "notice" | "page";

export interface ExplainInput {
  title: string;
  /** The visible text of the box, as boxContext builds it. */
  text: string;
  /** The page or view the box is on, for example "briefing". */
  page?: string;
  persona?: string;
  mode?: ExplainMode;
  /** The sources of the box (lib/checkySources.ts): ids of notes of this repository, with a part or not. */
  sources?: string[];
  /** With "notice": the sentence he said already, so the answer does not repeat it. */
  said?: string;
}

/** A source of an answer that the reader can open. */
export interface ExplainSource {
  title: string;
  href: string;
  external: boolean;
}

/**
 * `sources` and `written` come with a drop and a notice: up to three sources of the answer, and whether a
 * model wrote the line. When it did not (models off, a failure, a limit) the line is built from the sources.
 */
export type ExplainResult = { ok: true; line: string; sources?: ExplainSource[]; written?: boolean; questions?: string[] } | { ok: false };

/** What the model said about a box: the line, and on a drop or a notice the questions the reader may ask next (docs/adr/0344). */
interface Said {
  line: string;
  questions: string[];
}

export const MAX_TITLE = 200;
export const MAX_TEXT = 2000;
const MAX_PAGE = 60;
const MAX_SAID = 300;
/** Sources shown under an answer. */
const MAX_LINKS = 3;
/** Questions offered under an answer, and their length. */
const MAX_QUESTIONS = 3;
const MAX_QUESTION = 120;

/** One box line takes about 1.5 s on Haiku; a process that hangs must not hold a slot for long. */
const TIMEOUT_MS = 20_000;
/**
 * The deeper answer takes about 3 to 4 s. After this long the answer built from the sources goes out
 * instead, before the browser gives up (DEEP_TIMEOUT_MS of lib/checkyExplainClient.ts).
 */
const DEEP_TIMEOUT_MS = 13_000;
/** Processes at once. A tour stop with its prefetches is about three. */
const MAX_RUNNING = 4;
/** Requests that may wait for a slot. More than this means a flood: they fail at once. */
const MAX_WAITING = 24;
/** Cache misses per login and for all logins. Cache hits are free. A deeper answer reads up to 6,000 characters of sources and costs about 0.015 USD on Opus. */
const PER_LOGIN = { limit: 30, windowMs: 60_000 };
const ALL_LOGINS = { limit: 300, windowMs: 60_000 };
const CACHE_LIMIT = 500;

/**
 * Program and first arguments of a "checky" command beside "ask": "explain" here, "chat" for the quick
 * answer (lib/quickAnswer.ts). Where CHECKY_ASK_CMD names the command line ("... checky ask"), the same
 * program is used with the other command. Another CHECKY_ASK_CMD is a test script, such as
 * scripts/fake-ask.mjs: it gets the command as its first argument. Without one: bin/checky <command>.
 */
export function checkyCommand(command: "explain" | "chat"): string[] {
  const custom = configured();
  if (custom && custom.at(-1) === "ask") return [...custom.slice(0, -1), command];
  if (custom) return [...custom, command];
  return [checkyProgram(), command];
}

/** Program and first arguments of "checky explain". */
export function explainCommand(): string[] {
  return checkyCommand("explain");
}

/** The box text with its lines kept: control characters out, space inside a line folded, empty lines dropped. */
function cleanText(value: unknown): string {
  if (typeof value !== "string") return "";
  return value
    .replace(/[\u0000-\u0009\u000b-\u001f\u007f]+/g, " ")
    .split("\n")
    .map((line) => line.replace(/\s+/g, " ").trim())
    .filter(Boolean)
    .join("\n")
    .slice(0, MAX_TEXT);
}

interface Clean {
  title: string;
  text: string;
  page: string;
  persona: Persona;
  mode: ExplainMode;
  /** The sources as text for the model. "" in the mode "line" and for a box without sources. */
  context: string;
  said: string;
  /** A drop or a notice: the model also writes the questions the reader may ask next. Kept when the mode falls back to "line". */
  questions: boolean;
}

function cleanInput(input: unknown): Clean | null {
  if (!input || typeof input !== "object") return null;
  const raw = input as Record<string, unknown>;
  const title = cleanQuestion(raw.title).slice(0, MAX_TITLE);
  if (!title) return null;
  const mode: ExplainMode = raw.mode === "drop" || raw.mode === "notice" || raw.mode === "page" ? raw.mode : "line";
  return {
    title,
    text: cleanText(raw.text),
    page: cleanQuestion(raw.page).slice(0, MAX_PAGE),
    persona: parsePersona(typeof raw.persona === "string" ? raw.persona : null),
    mode,
    context: "",
    said: mode === "notice" ? cleanQuestion(raw.said).slice(0, MAX_SAID) : "",
    questions: mode === "drop" || mode === "notice",
  };
}

/**
 * The page is part of the prompt, so it is part of the key: the same box text on another page may mean
 * another thing. So are the mode, the sources as the model gets them, and what he said already: a new
 * export gives new sources and so a new answer.
 */
function cacheKey(repo: string, box: Clean): string {
  const hash = createHash("sha256").update(`${box.page}\n${box.text}\n${box.mode}\n${box.said}\n${box.context}\n${box.questions ? "questions" : ""}`).digest("hex").slice(0, 32);
  return `${repo}\u0000${box.persona}\u0000${box.title}\u0000${hash}`;
}

const NO_SOURCES: BoxSources = { context: "", links: [], fallback: null };

/**
 * The sources of a box, read from the export of this repository. The page only names notes: at most
 * MAX_REFS ids in the form of lib/checkySources.ts, looked up among the notes this login may see. What is
 * read of each note, and how much in all, is fixed in lib/explainSources.ts.
 */
async function sourcesOf(repo: string, raw: unknown): Promise<BoxSources> {
  const refs = cleanRefs(raw);
  if (refs.length === 0) return NO_SOURCES;
  try {
    const [notes, relations] = await Promise.all([getNoteIndex(repo), getRelations(repo)]);
    return buildSources(repo, refs, { note: (id) => notes.get(id), outgoing: relations.outgoing, incoming: relations.incoming });
  } catch (error) {
    console.error(`[explain] ${repo}: the sources could not be read: ${error instanceof Error ? error.message : String(error)}`);
    return NO_SOURCES;
  }
}

// ---- memory of this server process -------------------------------------------------------------

interface Memory {
  lines: Map<string, Said>;
  /** Lines being written now: a prefetch and the stop itself share one process. */
  pending: Map<string, Promise<Said | null>>;
  running: number;
  waiting: Array<() => void>;
}

const MEMORY_KEY = Symbol.for("checky.explain");

function memory(): Memory {
  const holder = globalThis as unknown as Record<symbol, Memory | undefined>;
  let found = holder[MEMORY_KEY];
  if (!found) {
    found = { lines: new Map(), pending: new Map(), running: 0, waiting: [] };
    holder[MEMORY_KEY] = found;
  }
  return found;
}

/** A known line, moved to the young end of the cache. */
function recall(key: string): Said | null {
  const { lines } = memory();
  const line = lines.get(key);
  if (line === undefined) return null;
  lines.delete(key);
  lines.set(key, line);
  return line;
}

function remember(key: string, line: Said): void {
  const { lines } = memory();
  lines.set(key, line);
  while (lines.size > CACHE_LIMIT) {
    const oldest = lines.keys().next().value;
    if (oldest === undefined) break;
    lines.delete(oldest);
  }
}

/** Runs `job` when a slot is free. null when too many are waiting already. */
async function inSlot<T>(job: () => Promise<T>): Promise<T | null> {
  const state = memory();
  if (state.running >= MAX_RUNNING) {
    if (state.waiting.length >= MAX_WAITING) return null;
    // The slot is handed over by the job that ends, so `running` stays as it is.
    await new Promise<void>((resolve) => state.waiting.push(resolve));
  } else {
    state.running += 1;
  }
  try {
    return await job();
  } finally {
    const next = state.waiting.shift();
    if (next) next();
    else state.running -= 1;
  }
}

/** The questions of the command: strings that end with "?", each once, at most MAX_QUESTIONS. */
function cleanQuestions(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  const out: string[] = [];
  for (const item of value) {
    const question = cleanQuestion(item).slice(0, MAX_QUESTION);
    if (question.endsWith("?") && !out.some((known) => known.toLowerCase() === question.toLowerCase())) out.push(question);
    if (out.length === MAX_QUESTIONS) break;
  }
  return out;
}

/** Runs the command for one box. The line, or null; the reason goes to the server log. Never throws. */
function runExplain(repo: string, box: Clean): Promise<Said | null> {
  const [program = checkyProgram(), ...first] = explainCommand();
  // "--name=value": box text often starts with a dash ("-12%"), which would read as an option.
  const args = [...first, repo, `--title=${box.title}`, `--text=${box.text}`, `--page=${box.page}`, `--persona=${box.persona}`];
  if (box.mode !== "line") args.push(`--mode=${box.mode}`, `--context=${box.context}`, ...(box.said ? [`--said=${box.said}`] : []));
  if (box.questions) args.push("--questions");
  args.push("--json");
  return new Promise((resolve) => {
    execFile(
      /* turbopackIgnore: true */ program,
      args,
      { cwd: checkyRoot(), env: askEnvironment(), timeout: box.mode === "line" ? TIMEOUT_MS : DEEP_TIMEOUT_MS, maxBuffer: 1024 * 1024, shell: false, windowsHide: true },
      (error, stdout, stderr) => {
        const data = parseOutput(String(stdout));
        const line = data && typeof data.line === "string" ? data.line.trim() : "";
        if (line) {
          resolve({ line, questions: cleanQuestions(data?.questions) });
          return;
        }
        const reason = (data && typeof data.error === "string" && data.error) || String(stderr).trim().slice(0, 300) || error?.message || "no line";
        console.error(`[explain] ${repo} "${box.title}": ${reason}`);
        resolve(null);
      },
    );
  });
}

/**
 * The line Checky says at a box. Every logged-in viewer may get one, read-only logins too: it is part of
 * the guided tour and costs about 0.0001 USD. A line that is known comes from memory; a new one counts
 * against the limits of the login and of all logins (none for admins and without login).
 *
 * A drop and a notice get the deeper answer from the sources of the box, with the sources the reader can
 * open. When no model line comes (models off, a failure, a limit, too slow) they get the answer built from
 * the same sources. A box without sources gets the short line, as before.
 */
export async function explainFor(viewer: Viewer | null, repo: string, input: unknown): Promise<ExplainResult> {
  if (!viewer) return { ok: false };
  const box = cleanInput(input);
  if (!box || typeof repo !== "string") return { ok: false };
  if (!(await listRepos()).some((entry) => entry.name === repo)) return { ok: false };

  let found = NO_SOURCES;
  if (box.mode !== "line") {
    found = await sourcesOf(repo, (input as Record<string, unknown>).sources);
    box.context = found.context.slice(0, MAX_CONTEXT);
    // Nothing stands behind this box in the export: the deeper answer would only read the box out.
    if (!box.context) {
      box.mode = "line";
      box.said = "";
    }
  }
  const deep = box.mode !== "line";
  const answer = (written: Said | null): ExplainResult => {
    const questions = written && written.questions.length > 0 ? { questions: written.questions } : {};
    if (!deep) return written ? { ok: true, line: written.line, ...questions } : { ok: false };
    const said = written?.line ?? found.fallback;
    if (!said) return { ok: false };
    const sources = pickLinks(found.links, said, MAX_LINKS).map(({ title, href, external }) => ({ title, href, external }));
    return { ok: true, line: said, sources, written: written !== null, ...questions };
  };

  const key = cacheKey(repo, box);
  const known = recall(key);
  if (known) return answer(known);
  const state = memory();
  let pending = state.pending.get(key);
  if (!pending) {
    if (authEnabled() && viewer.role !== "admin") {
      const checks: Array<[string, number, number]> = [
        [`explain:login:${viewer.sub}`, PER_LOGIN.limit, PER_LOGIN.windowMs],
        ["explain:all", ALL_LOGINS.limit, ALL_LOGINS.windowMs],
      ];
      // Check every limit first and count only when all of them admit the request.
      if (checks.some(([name, limit, windowMs]) => over(name, limit, windowMs))) return answer(null);
      for (const [name, limit, windowMs] of checks) hit(name, limit, windowMs);
    }
    pending = inSlot(() => runExplain(repo, box)).then((line) => line ?? null);
    state.pending.set(key, pending);
    void pending.then((line) => {
      state.pending.delete(key);
      if (line) remember(key, line);
    });
  }
  return answer(await pending);
}

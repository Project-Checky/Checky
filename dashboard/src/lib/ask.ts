import "server-only";

import { execFile } from "node:child_process";
import path from "node:path";

import { ASK_TIMEOUT_SECONDS } from "./askLimits";
import { getNotes, getRelations, resultsDir } from "./board";
import { noteFromJson } from "./noteJson";
import { isRecord, list, num, str } from "./payload";
import type { Persona } from "./persona";
import type { Note } from "./types";

// Runs "checky ask" for one question and reads earlier questions and answers from the export.
// The command is started without a shell: the question is one argument and is never interpreted.

export interface AskUsage {
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
}

export interface AskResult {
  /** Why there is no answer. null when the command gave one. */
  error: string | null;
  question: Note | null;
  answer: Note | null;
  /** Notes the answer shows, as the command printed them. Used when the export does not hold them. */
  notes: Note[];
  usage: AskUsage | null;
}

interface Command {
  program: string;
  args: string[];
  cwd: string;
}

/** Splits a command line into words. Quotes group words; nothing else is interpreted. */
function words(line: string): string[] {
  const result: string[] = [];
  const pattern = /"([^"]*)"|'([^']*)'|(\S+)/g;
  for (const match of line.matchAll(pattern)) result.push(match[1] ?? match[2] ?? match[3] ?? "");
  return result;
}

export function configured(): string[] | null {
  const value = process.env.CHECKY_ASK_CMD?.trim();
  if (!value) return null;
  if (value.startsWith("[")) {
    try {
      const parsed: unknown = JSON.parse(value);
      if (Array.isArray(parsed) && parsed.length > 0 && parsed.every((entry) => typeof entry === "string")) return parsed as string[];
    } catch {
      // Not JSON: read it as a plain command line.
    }
  }
  const parts = words(value);
  return parts.length > 0 ? parts : null;
}

/** The folder the Checky command line runs in. It lies outside the app, so the bundler must not trace this path. */
export function checkyRoot(): string {
  return process.env.CHECKY_ROOT?.trim() || path.resolve(/* turbopackIgnore: true */ process.cwd(), "..");
}

/**
 * The Checky command line of a checkout, built there with `just build-cli`. The path is absolute: the program is
 * started inside checkyRoot(), where a relative one would be looked up a second time.
 */
export function checkyProgram(): string {
  return path.resolve(/* turbopackIgnore: true */ checkyRoot(), "bin", "checky");
}

/**
 * Program and arguments for one question.
 * Default: bin/checky ask <repo> <text> --persona <p> --json, in the repository root.
 * CHECKY_ASK_CMD replaces "bin/checky ask": a command line, or a JSON list of strings. The words
 * {repo}, {text} and {persona} are filled in; without {text} the default arguments are appended.
 * `context` is what the user sees on the page (docs/adr/0300), passed as --context=<text>.
 */
export function askCommand(repo: string, text: string, persona: Persona, save = false, owner = "", context = ""): Command {
  const root = checkyRoot();
  const custom = configured();
  const [program = checkyProgram(), ...rest] = custom ?? [checkyProgram(), "ask"];
  const fill = (word: string) => word.replaceAll("{repo}", repo).replaceAll("{text}", text).replaceAll("{persona}", persona);
  const args = rest.some((word) => word.includes("{text}")) ? rest.map(fill) : [...rest, repo, text, "--persona", persona, "--json"];
  if (save) args.push("--save");
  // One word, so a login id that starts with a dash is not read as an option.
  if (owner) args.push(`--owner=${owner}`);
  // One word as well: a page whose text starts with a dash stays the value of the option.
  if (context) args.push(`--context=${context}`);
  return { program, args, cwd: root };
}

/** Variables that name a folder or file of the command line. A relative value is relative to the folder of the dashboard. */
const PATH_VARIABLES = ["CHECKY_DATA", "CHECKY_BOARDS", "CHECKY_REPOS", "CHECKY_CONFIG", "CHECKY_PLUGINS", "CHECKY_FEATURES"] as const;

/**
 * The environment of the command: the one of this server, with every folder as an absolute path.
 * The command runs in the repository root, so a relative path would name another folder there.
 * CHECKY_RESULTS_DIR is always set to the folder this server reads, because the command writes the
 * export again and the page then reads the answer from it. The model mode (CHECKY_LLM_MODE) and the
 * keys pass through unchanged: the page adds no --llm option.
 */
export function askEnvironment(): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = { ...process.env, CHECKY_RESULTS_DIR: resultsDir() };
  for (const name of PATH_VARIABLES) {
    const value = process.env[name]?.trim();
    if (value && !value.startsWith("~")) env[name] = path.resolve(/* turbopackIgnore: true */ process.cwd(), value);
  }
  return env;
}

function firstLines(text: string, limit = 400): string {
  const trimmed = text.trim();
  return trimmed.length > limit ? `${trimmed.slice(0, limit)} ...` : trimmed;
}

export function parseOutput(stdout: string): Record<string, unknown> | null {
  const candidates = [stdout.trim(), stdout.trim().split("\n").at(-1) ?? ""];
  for (const candidate of candidates) {
    if (!candidate.startsWith("{")) continue;
    try {
      const parsed: unknown = JSON.parse(candidate);
      if (isRecord(parsed)) return parsed;
    } catch {
      // Try the next candidate.
    }
  }
  return null;
}

function toResult(data: Record<string, unknown>): AskResult {
  const usage = isRecord(data.usage)
    ? { input_tokens: num(data.usage.input_tokens) ?? 0, output_tokens: num(data.usage.output_tokens) ?? 0, cost_usd: num(data.usage.cost_usd) ?? 0 }
    : null;
  const answer = noteFromJson(data.answer);
  const error = typeof data.error === "string" && data.error.length > 0 ? data.error : null;
  return {
    error: error ?? (answer ? null : "The command ran, but it returned no answer."),
    question: noteFromJson(data.question),
    answer,
    notes: list(data.notes)
      .map(noteFromJson)
      .filter((note): note is Note => note !== null),
    usage,
  };
}

const failure = (error: string): AskResult => ({ error, question: null, answer: null, notes: [], usage: null });

/**
 * Runs the command for one question. Never throws: a failure is a result with an error text.
 *
 * The command prints its answer as one JSON line and then writes the export. The answer resolves as soon as
 * that line is complete, so the asker does not wait for the export. The command keeps running until its
 * export is written: the time limit stops only a command that has not answered yet (docs/adr/0299).
 * `context` is what the user sees on the page (docs/adr/0300). `timeoutSeconds`: by default
 * ASK_TIMEOUT_SECONDS; Checky's chat waits less (docs/adr/0310).
 */
export function runAsk(repo: string, text: string, persona: Persona, save = false, owner = "", context = "", timeoutSeconds = ASK_TIMEOUT_SECONDS): Promise<AskResult> {
  const command = askCommand(repo, text, persona, save, owner, context);
  return new Promise((resolve) => {
    let answered = false;
    let timedOut = false;
    const stop = new AbortController();
    const limit = setTimeout(() => {
      timedOut = true;
      stop.abort();
    }, timeoutSeconds * 1000);
    // The program is named by the environment, so the bundler must not try to trace it.
    const child = execFile(
      /* turbopackIgnore: true */ command.program,
      command.args,
      { cwd: command.cwd, env: askEnvironment(), signal: stop.signal, maxBuffer: 32 * 1024 * 1024, shell: false, windowsHide: true },
      (error, stdout, stderr) => {
        clearTimeout(limit);
        if (answered) {
          // The asker has the answer already. A failed export after it still belongs in the server log.
          if (error) console.error(`[ask] "${command.program}" failed after its answer: ${firstLines(String(stderr)) || firstLines(error.message)}`);
          return;
        }
        const data = parseOutput(String(stdout));
        if (!error) {
          resolve(data ? toResult(data) : failure("The command finished, but it did not print a JSON object."));
          return;
        }
        const code = (error as NodeJS.ErrnoException).code;
        if (code === "ENOENT") {
          resolve(failure(`The command "${command.program}" was not found, or its folder ${command.cwd} does not exist. Asking needs the Checky command line on this machine.`));
        } else if (timedOut) {
          resolve(failure(`The command gave no answer within ${timeoutSeconds} seconds and was stopped.`));
        } else if (data && typeof data.error === "string" && data.error.length > 0) {
          resolve({ ...toResult(data), answer: null });
        } else {
          const detail = firstLines(String(stderr)) || firstLines(error.message);
          resolve(failure(`The command "${command.program}" failed${typeof code === "number" ? ` with exit code ${code}` : ""}. ${detail}`.trim()));
        }
      },
    );
    // An answer without an error resolves at once. Everything else waits for the end of the command, so an
    // error keeps the meaning its exit code gives it.
    let pending = "";
    child.stdout?.on("data", (chunk: string | Buffer) => {
      if (answered) return;
      pending += String(chunk);
      let end = pending.indexOf("\n");
      while (end >= 0) {
        const line = pending.slice(0, end).trim();
        pending = pending.slice(end + 1);
        const data = line.startsWith("{") ? parseOutput(line) : null;
        const result = data ? toResult(data) : null;
        if (result && result.error === null) {
          answered = true;
          clearTimeout(limit);
          resolve(result);
          return;
        }
        end = pending.indexOf("\n");
      }
    });
  });
}

// ---------------------------------------------------------------------------
// Results of this server process
// ---------------------------------------------------------------------------

// The command writes the answer to the export. Until that file is there (or when the command does
// not export), the page reads the answer from this small store. It is lost when the server stops.
const STORE_KEY = Symbol.for("checky.ask.results");
const STORE_LIMIT = 40;

function store(): Map<string, AskResult> {
  const holder = globalThis as unknown as Record<symbol, Map<string, AskResult> | undefined>;
  let map = holder[STORE_KEY];
  if (!map) {
    map = new Map();
    holder[STORE_KEY] = map;
  }
  return map;
}

export function rememberResult(repo: string, result: AskResult): void {
  if (!result.answer) return;
  const map = store();
  map.set(`${repo}:${result.answer.id}`, result);
  while (map.size > STORE_LIMIT) {
    const oldest = map.keys().next().value;
    if (oldest === undefined) break;
    map.delete(oldest);
  }
}

export function recallResult(repo: string, answerId: string): AskResult | null {
  return store().get(`${repo}:${answerId}`) ?? null;
}

/** The answers of one repository this server process knows, newest first. Its caller checks who may see them. */
export function recentResults(repo: string): AskResult[] {
  return Array.from(store())
    .filter(([key]) => key.startsWith(`${repo}:`))
    .map(([, result]) => result)
    .reverse();
}

// ---------------------------------------------------------------------------
// Earlier questions
// ---------------------------------------------------------------------------

export interface AskedQuestion {
  note: Note;
  /** null: the implicit question of the persona. */
  text: string | null;
  persona: string;
  saved: boolean;
  askedAt: string;
  /** The current answer: the newest answer note of this question. */
  answer: Note | null;
}

/** Questions of the export with their current answers, newest first. */
export async function askedQuestions(repo: string): Promise<AskedQuestion[]> {
  const [questions, answers, relations] = await Promise.all([getNotes(repo, "question"), getNotes(repo, "answer"), getRelations(repo)]);
  const byQuestion = new Map<string, Note>();
  const newest = (question: string, answer: Note) => {
    const known = byQuestion.get(question);
    if (!known || answer.valid_from > known.valid_from || (answer.valid_from === known.valid_from && answer.id > known.id)) {
      byQuestion.set(question, answer);
    }
  };
  for (const answer of answers) {
    const direct = str(answer.payload.question);
    if (direct) newest(direct, answer);
    for (const relation of relations.outgoing(answer.id)) {
      if (relation.type === "answers") newest(relation.to, answer);
    }
  }
  return questions
    .map((note) => ({
      note,
      text: typeof note.payload.text === "string" && note.payload.text.length > 0 ? note.payload.text : null,
      persona: str(note.payload.persona),
      saved: note.payload.saved === true,
      askedAt: str(note.payload.as_of) || note.valid_from,
      answer: byQuestion.get(note.id) ?? null,
    }))
    .sort((a, b) => b.askedAt.localeCompare(a.askedAt) || a.note.id.localeCompare(b.note.id));
}

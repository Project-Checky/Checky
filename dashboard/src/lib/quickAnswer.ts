import "server-only";

import { createHash } from "node:crypto";
import { execFile } from "node:child_process";

import { askEnvironment, checkyProgram, checkyRoot, parseOutput } from "./ask";
import { checkyCommand } from "./explain";
import type { Persona } from "./persona";

// The quick answer of Checky's chat (docs/adr/0310). When the full answer fails for a reason that is not
// the user's, "checky chat" answers from the page the user sees and a few facts of the export, without the
// board: a rebuilt board or a busy analysis does not silence him. The question has passed the checks and
// limits of the chat already (runQuestion), so this helper only bounds the processes and keeps the replies.

export const MAX_HISTORY = 2000;
const MAX_CONTEXT = 4000;

/** One reply takes about 2 s on Haiku; a process that hangs must not hold a slot for long. */
const TIMEOUT_MS = 20_000;
const MAX_RUNNING = 4;
const MAX_WAITING = 24;
const CACHE_LIMIT = 200;

export interface QuickInput {
  question: string;
  persona: Persona;
  /** What the user sees on the page (questionContext). */
  context: string;
  /** The last turns of the chat, oldest first. */
  history: string;
}

/** Text from the browser as lines: no control characters, no blank lines. The end of the history is kept. */
export function cleanHistory(value: unknown): string {
  if (typeof value !== "string") return "";
  const text = value
    .replace(/[\u0000-\u0009\u000b-\u001f\u007f]+/g, " ")
    .split("\n")
    .map((line) => line.replace(/\s+/g, " ").trim())
    .filter(Boolean)
    .join("\n");
  return text.length > MAX_HISTORY ? text.slice(text.length - MAX_HISTORY) : text;
}

function cacheKey(repo: string, input: QuickInput): string {
  const hash = createHash("sha256").update(`${input.context}\n\u0000${input.history}`).digest("hex").slice(0, 32);
  return `${repo}\u0000${input.persona}\u0000${input.question}\u0000${hash}`;
}

interface Memory {
  replies: Map<string, string>;
  pending: Map<string, Promise<string | null>>;
  running: number;
  waiting: Array<() => void>;
}

const MEMORY_KEY = Symbol.for("checky.quick");

function memory(): Memory {
  const holder = globalThis as unknown as Record<symbol, Memory | undefined>;
  let found = holder[MEMORY_KEY];
  if (!found) {
    found = { replies: new Map(), pending: new Map(), running: 0, waiting: [] };
    holder[MEMORY_KEY] = found;
  }
  return found;
}

function remember(key: string, reply: string): void {
  const { replies } = memory();
  replies.delete(key);
  replies.set(key, reply);
  while (replies.size > CACHE_LIMIT) {
    const oldest = replies.keys().next().value;
    if (oldest === undefined) break;
    replies.delete(oldest);
  }
}

/** Runs `job` when a slot is free. null when too many are waiting already. */
async function inSlot<T>(job: () => Promise<T>): Promise<T | null> {
  const state = memory();
  if (state.running >= MAX_RUNNING) {
    if (state.waiting.length >= MAX_WAITING) return null;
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

function runChat(repo: string, input: QuickInput): Promise<string | null> {
  const [program = checkyProgram(), ...first] = checkyCommand("chat");
  // "--name=value": a page or a question can start with a dash, which would read as an option.
  const args = [
    ...first,
    repo,
    input.question,
    `--context=${input.context.slice(0, MAX_CONTEXT)}`,
    `--history=${input.history}`,
    `--persona=${input.persona}`,
    "--json",
  ];
  return new Promise((resolve) => {
    execFile(
      /* turbopackIgnore: true */ program,
      args,
      { cwd: checkyRoot(), env: askEnvironment(), timeout: TIMEOUT_MS, maxBuffer: 1024 * 1024, shell: false, windowsHide: true },
      (error, stdout, stderr) => {
        const data = parseOutput(String(stdout));
        const reply = data && typeof data.reply === "string" ? data.reply.trim() : "";
        if (reply) {
          resolve(reply);
          return;
        }
        const reason = (data && typeof data.error === "string" && data.error) || String(stderr).trim().slice(0, 300) || error?.message || "no reply";
        console.error(`[chat] ${repo} quick answer failed: ${reason}`);
        resolve(null);
      },
    );
  });
}

/** The quick answer, or null when there is none (the reason is in the server log). Never throws. */
export async function quickAnswer(repo: string, input: QuickInput): Promise<string | null> {
  if (input.question.startsWith("-")) return null; // runQuestion refuses it before; an argument must not read as an option
  const key = cacheKey(repo, input);
  const state = memory();
  const known = state.replies.get(key);
  if (known) {
    remember(key, known);
    return known;
  }
  let pending = state.pending.get(key);
  if (!pending) {
    pending = inSlot(() => runChat(repo, input)).then((reply) => reply ?? null);
    state.pending.set(key, pending);
    void pending.then((reply) => {
      state.pending.delete(key);
      if (reply) remember(key, reply);
    });
  }
  return pending;
}

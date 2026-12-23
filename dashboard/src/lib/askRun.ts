import "server-only";

import { randomBytes } from "node:crypto";

import { headers } from "next/headers";

import { recallResult, rememberResult, runAsk, type AskResult, type AskUsage } from "./ask";
import { questionProblem } from "./askLimits";
import { isBusy, limitAsk, MAX_ASKS_PER_REPO } from "./askThrottle";
import { authEnabled, recordOwner, type Viewer } from "./auth";
import { getNote, getNotesById, listRepos } from "./board";
import { MAX_BOX_CONTEXT, MAX_PAGE_CONTEXT } from "./checkyPage";
import type { DecisionBounds } from "./decisions";
import { rec, recList, str, strList, type Dict } from "./payload";
import type { Persona } from "./persona";
import { clientIp, hit, over, wait } from "./rateLimit";
import type { Note } from "./types";
import { canAsk, currentViewer, questionVisible } from "./viewer";

// What a question needs before and after the ask command, for Checky's chat (checkyActions.ts,
// docs/adr/0284) and his desk (docs/adr/0320), so the role check and the limits exist once.

export type QuestionRun =
  | { ok: true; answer: Note; result: AskResult }
  | {
      ok: false;
      error: string;
      usage: AskUsage | null;
      /**
       * Set when the command ran and gave no answer: a reason that is not the user's (no completed analysis,
       * a time limit, a model or budget stop). The chat answers quickly instead (docs/adr/0310). Not set for
       * a refusal the user should read: login, role, the text, a busy repository, a limit.
       */
      failed?: { ref: string; detail: string };
    };

// Limits of the public dashboard (docs/adr/0228). A login is one browser; anyone can make several
// logins, so the limits for all logins together bound the cost, and the spending limit of the gateway
// stops all paid calls at 90 % of its budget.
const PER_LOGIN_MS = 15_000;
const PER_ADDRESS = { limit: 8, windowMs: 60_000 };
const ALL_LOGINS = { limit: 12, windowMs: 60_000 };
const ALL_LOGINS_HOUR = { limit: 200, windowMs: 60 * 60_000 };

function waitFor(key: string, limit: number, windowMs: number): number {
  return Math.max(0, wait(key, limit, windowMs));
}

function seconds(ms: number): number {
  return Math.max(1, Math.ceil(ms / 1000));
}

/**
 * Checks and runs one question: login, role, the text, the repository, a busy repository, the limits,
 * the command and the owner of its notes. `context` is what the user sees on the page (questionContext),
 * sent beside the question and not inside its 500 characters (docs/adr/0300).
 */
export async function runQuestion(
  repo: string,
  typed: string,
  persona: Persona,
  options: { save?: boolean; context?: string; timeoutSeconds?: number } = {},
): Promise<QuestionRun> {
  // The role is checked here, not only by hiding the form: an action can be called without the page.
  const viewer = await currentViewer();
  if (!viewer) return { ok: false, error: "Your login has expired. Log in again.", usage: null };
  if (!canAsk(viewer.role)) return { ok: false, error: "This login can read answers, but it cannot ask.", usage: null };
  const save = viewer.role === "admin" && options.save === true;

  const problem = questionProblem(typed);
  if (problem) return { ok: false, error: problem, usage: null };
  if (!(await listRepos()).some((entry) => entry.name === repo)) {
    return { ok: false, error: "This repository is not in the export.", usage: null };
  }

  // A busy repository refuses before any limit is counted, so a refused question costs no one a slot.
  if (isBusy(repo)) return { ok: false, error: `${MAX_ASKS_PER_REPO} questions are being answered for this repository. Try again in a minute.`, usage: null };

  if (authEnabled() && viewer.role !== "admin") {
    const ip = clientIp(await headers());
    const checks: Array<[string, number, number, string]> = [
      [`ask:login:${viewer.sub}`, 1, PER_LOGIN_MS, "You can ask one question every 15 seconds."],
      [`ask:ip:${ip}`, PER_ADDRESS.limit, PER_ADDRESS.windowMs, "Many questions came from your network just now."],
      ["ask:all", ALL_LOGINS.limit, ALL_LOGINS.windowMs, "Many people are asking right now."],
      ["ask:all:hour", ALL_LOGINS_HOUR.limit, ALL_LOGINS_HOUR.windowMs, "The question limit for this hour is reached."],
    ];
    // Check every limit first and count only when all of them admit the question.
    for (const [key, limit, windowMs, message] of checks) {
      if (over(key, limit, windowMs)) return { ok: false, error: `${message} Try again in ${seconds(waitFor(key, limit, windowMs))} seconds.`, usage: null };
    }
    for (const [key, limit, windowMs] of checks) hit(key, limit, windowMs);
  }

  const result = await limitAsk(repo, () => runAsk(repo, typed, persona, save, authEnabled() ? viewer.sub : "", options.context ?? "", options.timeoutSeconds));
  if (typeof result === "string") return { ok: false, error: result, usage: null };
  // The question belongs to this login even when it got no answer, so the login sees it in its list.
  const owned = [result.question?.id, result.answer?.id].filter((id): id is string => Boolean(id));
  if (authEnabled() && owned.length > 0) recordOwner(viewer.sub, owned);
  if (result.error !== null || !result.answer) {
    const detail = result.error ?? "The command returned no answer.";
    const ref = randomBytes(4).toString("hex");
    console.error(`[ask ${ref}] ${detail}`);
    return { ok: false, error: publicError(viewer.role, detail, ref), usage: result.usage, failed: { ref, detail } };
  }
  rememberResult(repo, result);
  return { ok: true, answer: result.answer, result };
}

/**
 * The text of a failed question for the browser. On the public dashboard only admins see the details:
 * they can name paths, commands or limits of the server. The details are in the server log under `ref`.
 */
function publicError(role: string, detail: string, ref: string): string {
  if (!authEnabled() || role === "admin") return detail;
  return `The question could not be answered right now (reference ${ref}). Try again in a minute.`;
}

// ---------------------------------------------------------------------------
// What the user sees on the page
// ---------------------------------------------------------------------------

export interface BoxContext {
  title: string;
  context: string;
  page: string;
  /** The notes the box was built from, as it names them (checkySources.ts, docs/adr/0324). */
  sources?: readonly string[];
}

/** Cuts a text at a word, with "..." when something was left out. */
function cut(text: string, room: number): string {
  if (text.length <= room) return text;
  const head = text.slice(0, Math.max(0, room - 3));
  const space = head.lastIndexOf(" ");
  return `${(space > room / 2 ? head.slice(0, space) : head).trimEnd()}...`;
}

/**
 * The first words of the box section. answer.agent searches with that section, up to its first blank
 * line, as it searched with the box text when it was part of the question. Same text as boxMark in
 * internal/thinkers/answer/route.go.
 */
const BOX_MARK = "The user asks about the box";

/** Text from the browser as lines: no control characters, no blank lines, at most `limit` characters. */
function contextLines(value: unknown, limit: number): string {
  if (typeof value !== "string") return "";
  const lines = value
    .replace(/[\u0000-\u0009\u000b-\u001f\u007f]+/g, " ")
    .split("\n")
    .map((line) => line.replace(/\s+/g, " ").trim())
    .filter(Boolean);
  return cut(lines.join("\n"), limit);
}

/**
 * The first words of the chat section. Same text as historyMark in internal/thinkers/answer/route.go,
 * and the prompt tells the model to resolve "it" or "the second one" from these turns.
 */
const HISTORY_MARK = "Earlier in this chat";
/**
 * The first words of the section that names the notes behind the box. answer.agent reads their ids from it and
 * takes these notes as candidates (docs/adr/0351). Same text as sourcesMark in internal/thinkers/answer/route.go.
 */
const SOURCES_MARK = "Notes behind the box";
const MAX_HISTORY_CONTEXT = 1500;

/**
 * The last turns of the chat (cleanHistory: one line per turn, no blank lines), newest last. The oldest
 * lines go first; the previous question and its reply stay, as a follow-up refers to them.
 */
function historySection(history: string): string {
  const lines = history.split("\n").filter(Boolean);
  while (lines.length > 2 && lines.join("\n").length > MAX_HISTORY_CONTEXT) lines.shift();
  const text = cut(lines.join("\n"), MAX_HISTORY_CONTEXT);
  return text ? `${HISTORY_MARK}, newest last:\n${text}` : "";
}

/**
 * The context of a question: the box it is about first, when there is one, then the last turns of the chat,
 * then the page. Sections end at a blank line; answer.agent reads the box from the head. At most
 * MAX_PAGE_CONTEXT characters; the page is cut, the box and the chat are not.
 */
export function questionContext(page: unknown, box: BoxContext | null, history = ""): string {
  const shown = box ? contextLines(box.context, MAX_BOX_CONTEXT) : "";
  const head = box ? `${BOX_MARK} "${box.title}"${box.page ? ` on the page ${box.page}` : ""}.${shown ? ` It shows:\n${shown}` : ""}` : "";
  const chat = historySection(history);
  const sources = box?.sources?.length ? `${SOURCES_MARK}: ${box.sources.join(" ")}` : "";
  const room = MAX_PAGE_CONTEXT - [head, sources, chat].reduce((used, part) => used + (part ? part.length + 2 : 0), 0);
  const rest = room >= 40 ? contextLines(page, room) : "";
  return [head, sources, chat, rest].filter(Boolean).join("\n\n");
}

/**
 * The typed question inside the text of an older question about a box, which carried the box in its text
 * ('About the box "..." Question: ...'), or null for any other text.
 */
export function typedOfBox(text: string): string | null {
  if (!text.startsWith('About the box "')) return null;
  const at = text.lastIndexOf(" Question: ");
  return at < 0 ? null : text.slice(at + " Question: ".length) || null;
}

// ---------------------------------------------------------------------------
// Reading an answer
// ---------------------------------------------------------------------------

/** IDs explicitly cited by an answer, including literal query filters. */
export function citedIds(blocks: unknown): string[] {
  return recList(blocks).flatMap((block) => {
    switch (block.component) {
      case "FindingList":
      case "AdrTimeline":
      case "Text":
        return strList(block.notes);
      case "CodeExcerpt":
      case "MascotCallout":
        return typeof block.note === "string" ? [block.note] : [];
      case "Table":
      case "Chart":
      case "Cards":
      case "Compare":
      case "Graph":
      case "Timeline": {
        const id = rec(rec(block.query).where).id;
        return typeof id === "string" ? [id] : [];
      }
      case "Stack":
      case "Columns":
      case "Section":
        return citedIds(block.blocks);
      case "Tabs":
        return recList(block.tabs).flatMap((tab) => citedIds(tab.blocks));
      default:
        return [];
    }
  });
}

export interface LoadedAnswer {
  answer: Note | null;
  /** The answer as the export holds it; null when only this server process knows it. */
  exported: Note | null;
  recalled: AskResult | null;
  questionText: string | null;
  decisionBounds: DecisionBounds | undefined;
  /** Notes the answer shows that were replaced since it was written. */
  replaced: Note[];
}

/**
 * An answer and what its view needs: from the export when the command has written it there, else from
 * this server's last results. A result of this server process is shown only to the login that asked
 * it (docs/adr/0228).
 */
export async function loadAnswer(repo: string, answerId: string, viewer: Viewer | null): Promise<LoadedAnswer> {
  const recalled = questionVisible(viewer, answerId, false) ? recallResult(repo, answerId) : null;
  const exported = await getNote(repo, answerId);
  const answer: Note | null = exported?.kind === "answer" ? exported : (recalled?.answer ?? null);
  const questionId = answer ? str(answer.payload.question) : "";
  const questionNote = questionId ? ((await getNote(repo, questionId)) ?? (recalled?.question?.id === questionId ? recalled.question : null)) : null;
  const questionText = questionNote && typeof questionNote.payload.text === "string" ? questionNote.payload.text : null;
  const rawScope = str(questionNote?.payload.scope);
  const separator = rawScope.indexOf(":");
  const scope = separator >= 0 && separator < rawScope.length - 1 && rawScope.slice(0, separator) !== "repo"
    ? rawScope
    : undefined;
  const asOf = str(questionNote?.payload.as_of) || undefined;
  const decisionBounds = scope || asOf ? { scope, asOf } : undefined;
  const cited = answer ? [...new Set(citedIds(answer.payload.blocks))] : [];
  const replaced = cited.length > 0 ? (await getNotesById(repo, cited)).filter((note) => !note.current) : [];
  return { answer, exported, recalled, questionText, decisionBounds, replaced };
}

/** The blocks of a view in reading order, with the blocks of a Stack or a tab in their place. */
function flatBlocks(blocks: unknown, depth = 0): Dict[] {
  if (depth > 5) return [];
  return recList(blocks).flatMap((block) => {
    if (block.component === "Stack" || block.component === "Columns" || block.component === "Section") return flatBlocks(block.blocks, depth + 1);
    if (block.component === "Tabs") return recList(block.tabs).flatMap((tab) => flatBlocks(tab.blocks, depth + 1));
    return [block];
  });
}

const REPLY_LENGTH = 320;

/** At most three sentences and REPLY_LENGTH characters of a text, cut only between sentences when it can. */
function firstSentences(text: string): string {
  // The chat shows plain words: the stars around the words that matter and the dash of a list line go.
  const clean = text
    .replace(/\*\*([^*\n]+)\*\*/g, "$1")
    .replace(/^\s*[-*•]\s+/gm, "")
    .replace(/\s+/g, " ")
    .trim();
  // A sentence ends at a mark followed by a space, so "score 0.83" stays one sentence.
  const sentences = clean.split(/(?<=[.!?])\s+/).filter(Boolean);
  let reply = "";
  for (const sentence of sentences.slice(0, 3)) {
    const next = reply ? `${reply} ${sentence}` : sentence;
    if (next.length > REPLY_LENGTH) break;
    reply = next;
  }
  return reply || cut(clean, REPLY_LENGTH);
}

/**
 * What Checky says about an answer in his chat, and the names it shows. The words are the answer's own:
 * the sentence of its callout, else its first text, else the summary of the note of its callout, else its
 * title. Nothing is made up here.
 */
export async function answerReply(repo: string, answer: Note, extra: readonly Note[] = []): Promise<{ title: string; reply: string; mentions: string[] }> {
  const title = str(answer.payload.title, answer.summary);
  const blocks = flatBlocks(answer.payload.blocks);
  const known = new Map(extra.map((note) => [note.id, note]));
  const resolve = async (id: string) => (await getNote(repo, id)) ?? known.get(id) ?? null;

  // What the model wrote for this question comes first: the sentence of its callout, else its first text.
  // The summary of the note a callout points at is the last choice: it may be about something beside the question.
  let reply = "";
  const callout = blocks.find((block) => block.component === "MascotCallout");
  if (callout) reply = firstSentences(str(callout.text).trim());
  if (!reply) {
    const first = blocks.find((block) => block.component === "Text" && str(block.text).trim());
    if (first) reply = firstSentences(str(first.text));
  }
  if (!reply && callout) reply = firstSentences((await resolve(str(callout.note)))?.summary ?? "");

  const names: string[] = [];
  for (const block of blocks) {
    if (block.component === "GraphFocus") names.push(str(block.module));
    if (block.component === "ModuleMap") names.push(...strList(block.highlight));
  }
  const cited = [...new Set(citedIds(answer.payload.blocks))].slice(0, 30);
  for (const note of await Promise.all(cited.map(resolve))) {
    if (!note) continue;
    // A finding, a decision or a topic is named by its title; every note by the modules it is about.
    if (note.kind === "finding.ranked" || note.kind === "adr" || note.kind === "topic") names.push(str(note.payload.title));
    for (const subject of note.subject) if (subject.type === "module") names.push(subject.ref);
  }
  const seen = new Set<string>();
  const mentions = names
    .map((name) => name.trim())
    .filter((name) => {
      const key = name.toLowerCase();
      if (!name || seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .slice(0, 12);
  return { title, reply: reply || title, mentions };
}

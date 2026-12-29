import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";

import { askChecky, openAnswer, type BoardReply, type CheckyReply } from "@/app/[repo]/ask/checkyActions";
import { LINES, MARK_MODEL, MARK_QUICK, THINK_STEP_MS } from "@/lib/checkyLines";
import type { AnswerTarget } from "@/lib/answerTargets";
import type { AnswerSource } from "@/lib/checkyExplainClient";
import { boxText, pageContext } from "@/lib/checkyPage";
import { boxSources } from "@/lib/checkySources";
import { currentPath } from "@/lib/demo";
import type { Persona } from "@/lib/persona";

/** One line of the chat in the bubble. Only text: the view of an answer stays in memory (see `replies`). */
export interface ChatMessage {
  id: number;
  from: "you" | "checky";
  text: string;
  /** The answer behind a reply: "Show the board" opens it again. */
  answerId?: string;
  /** The title of that answer, for the board. */
  title?: string;
  /** The question failed, and the text is why. */
  error?: boolean;
  /** The box a question was about, or the box Checky explained. */
  about?: string;
  /** How Checky knows what he says (MARK_BOARD, MARK_MODEL or MARK_QUICK). */
  mark?: string;
  /** The sources of what he said about a box, for the reader to open (docs/adr/0324). */
  sources?: AnswerSource[];
  /** A quick answer or the line that none came (docs/adr/0310): the question, for "Try the full answer". */
  retry?: string;
  /** With `retry`: no answer came at all, so the chip asks again rather than for the full answer. */
  sorry?: boolean;
  /** Pages the answer names: "Take me to" chips under the reply. */
  targets?: AnswerTarget[];
  /** What he said about a box: the questions the reader may ask next, written with it (docs/adr/0344). */
  questions?: string[];
}

/** The box the next question is about: Checky was dropped on it. */
export interface ChatAbout {
  title: string;
  context: string;
  page: string;
  element: HTMLElement;
}

/** A full answer with its view. A quick answer has no view and no board (docs/adr/0310). */
export type AnswerReply = Exclude<Extract<CheckyReply, { ok: true }>, { quick: true }>;

/**
 * His desk (docs/adr/0320): open or not, and the answer on its board. It keeps the answer when it closes,
 * so it opens again with it. `repo` is the repository of that answer.
 */
export interface ChatBoard {
  open: boolean;
  repo: string | null;
  answerId: string | null;
  title: string;
  /** An answer is on its way to the board. */
  loading: boolean;
  /** The desk shows the list of questions in its chat column, not the chat. */
  history: boolean;
}

const CLOSED: ChatBoard = { open: false, repo: null, answerId: null, title: "", loading: false, history: false };
/** The connection broke after the call left: the server may have the question, so he does not say "ask again". */
const LOST = "I lost the line to the server. Look at History before you ask again.";
/** The start of the text nginx answers a server action with when its limit stops it (deploy/nginx.conf). */
const LIMITED = "Many requests came from your network";

/** What he says when a call threw: the limit of nginx ran nothing, so its own text; anything else is LOST. */
function thrown(error: unknown): string {
  return error instanceof Error && error.message.startsWith(LIMITED) ? error.message : LOST;
}

/**
 * A deploy replaced the server while this tab was open: the server actions of the old page are gone
 * ("Server Action ... was not found on the server"). Only a reload helps; the question is asked again after it.
 */
const RESEND_KEY = "checky:resend";

function stale(error: unknown): boolean {
  return error instanceof Error && /was not found on the server|failed-to-find-server-action/i.test(error.message);
}

function reloadFor(repo: string, question: string | null): void {
  try {
    if (question) sessionStorage.setItem(RESEND_KEY, JSON.stringify({ repo, question }));
  } catch {
    // Without storage the reload still fixes the page; the question is typed again.
  }
  window.location.reload();
}

const storageKey = (repo: string) => `checky:chat:${repo}`;

/** Turns of the chat the full and the quick answer read (docs/adr/0335), and their length on the server (lib/quickAnswer.ts). */
const HISTORY_TURNS = 6;
const HISTORY_LENGTH = 2000;

/** The last turns of the chat as text, oldest first, for the quick answer. Errors are left out. */
export function chatHistory(messages: readonly ChatMessage[]): string {
  const text = messages
    .filter((message) => !message.error && message.text.trim())
    .slice(-HISTORY_TURNS)
    .map((message) => `${message.from === "you" ? "User" : "Checky"}: ${message.text.replace(/\s+/g, " ").trim()}`)
    .join("\n");
  return text.length > HISTORY_LENGTH ? text.slice(text.length - HISTORY_LENGTH) : text;
}

function load(repo: string): ChatMessage[] {
  try {
    const parsed: unknown = JSON.parse(window.sessionStorage.getItem(storageKey(repo)) ?? "[]");
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (entry): entry is ChatMessage =>
        typeof entry === "object" && entry !== null && typeof entry.id === "number" && (entry.from === "you" || entry.from === "checky") && typeof entry.text === "string",
    );
  } catch {
    return [];
  }
}

function store(repo: string, messages: readonly ChatMessage[]): void {
  try {
    if (messages.length === 0) window.sessionStorage.removeItem(storageKey(repo));
    else window.sessionStorage.setItem(storageKey(repo), JSON.stringify(messages));
  } catch {
    // no storage: the chat lives until the tab reloads
  }
}

/**
 * The chat with Checky for one repository: its history (sessionStorage of the tab, so it survives page
 * changes and reloads), the one question that runs, and the board with the view of an answer. While
 * `held()` is true (a stop of the tour) a full answer does not open the desk: it waits in the chat. A reply
 * that arrives during a drag is held back until `putDown()` resolves.
 */
export function useCheckyChat(repo: string | null, persona: Persona, held: () => boolean = () => false, putDown: () => Promise<void> = () => Promise.resolve()) {
  const [chats, setChats] = useState<Record<string, ChatMessage[]>>({});
  const [run, setRun] = useState<{ repo: string; startedAt: number } | null>(null);
  const [step, setStep] = useState(0);
  const [boardState, setBoard] = useState<ChatBoard>(CLOSED);
  // A ReactNode cannot go into storage, so the views of this tab's answers are kept here. After a reload
  // "Show the board" asks the server again (openAnswer, no model).
  const [replies, setReplies] = useState<Record<string, AnswerReply>>({});
  // The state above changes one render late; a second Enter in the same moment must not send twice.
  const running = useRef(false);
  const nextId = useRef(0);
  const current = useRef(repo);
  useEffect(() => {
    current.current = repo;
  }, [repo]);

  // The history of a repository is read once, when he first is on one of its pages.
  if (repo !== null && !(repo in chats)) setChats((all) => ({ ...all, [repo]: load(repo) }));
  const messages = repo !== null ? (chats[repo] ?? []) : [];

  const append = (to: string, added: Omit<ChatMessage, "id">[]) => {
    const stamped = added.map((message) => {
      // Ids only order the list and key its rows. Time plus a counter is unique in this tab.
      nextId.current += 1;
      return { ...message, id: Date.now() * 1000 + (nextId.current % 1000) };
    });
    setChats((all) => {
      const next = [...(all[to] ?? load(to)), ...stamped];
      store(to, next);
      return { ...all, [to]: next };
    });
  };

  const thinking = run !== null && run.repo === repo;
  const startedAt = run?.startedAt;
  useEffect(() => {
    if (startedAt === undefined) return;
    const timer = window.setInterval(() => setStep((at) => at + 1), THINK_STEP_MS);
    return () => window.clearInterval(timer);
  }, [startedAt]);

  const keep = (reply: AnswerReply) => setReplies((all) => ({ ...all, [reply.answerId]: reply }));
  const showOnBoard = (reply: AnswerReply, to: string) =>
    setBoard((now) => ({ ...now, open: true, repo: to, answerId: reply.answerId, title: reply.title, loading: false }));

  /** Runs one call that answers in the chat. One at a time: the field is off while it runs. */
  const answer = async (call: (to: string) => Promise<CheckyReply>, question: string, about?: string, resend = false): Promise<CheckyReply | null> => {
    if (repo === null || running.current) return null;
    running.current = true;
    const to = repo;
    append(to, [{ from: "you", text: question, about }]);
    setStep(0);
    setRun({ repo: to, startedAt: Date.now() });
    let reply: CheckyReply;
    try {
      reply = await call(to);
    } catch (error) {
      if (stale(error)) {
        // The question goes again after the reload, so it does not stay in the chat twice.
        setChats((all) => {
          const kept = (all[to] ?? []).slice(0, -1);
          store(to, kept);
          return { ...all, [to]: kept };
        });
        reloadFor(to, resend ? question : null);
        return null;
      }
      reply = { ok: false, error: thrown(error) };
    }
    await putDown();
    running.current = false;
    setRun(null);
    if (!reply.ok) {
      append(to, [{ from: "checky", text: reply.error, error: true }]);
    } else if (reply.quick) {
      // No board and no "Show the board": the reply is all there is. A chip asks the full way again.
      append(to, [{ from: "checky", text: reply.reply, mark: reply.sorry ? undefined : MARK_QUICK, retry: question, sorry: reply.sorry || undefined }]);
    } else {
      keep(reply);
      append(to, [{ from: "checky", text: reply.reply, answerId: reply.answerId, title: reply.title, mark: MARK_MODEL, targets: reply.targets.length > 0 ? reply.targets : undefined }]);
      // The board belongs to the repository on screen. A late answer of another one waits in its chat, and
      // so does one that comes during the tour: the desk would take him from the stop and cover its box.
      if (current.current === to && !held()) showOnBoard(reply, to);
    }
    return reply;
  };

  /**
   * Sends a typed question to the answer agent, with what he sees on the page (docs/adr/0300). `about` is
   * the box he was dropped on: read again now, as the page may have changed since, and sent first.
   */
  const send = (question: string, about: ChatAbout | null) => {
    const element = about?.element.isConnected ? about.element : null;
    // The notes the box was built from go along, so the answer starts from them and not from a search by words.
    const sources = element ? boxSources(element, currentPath()) : [];
    const box = about ? { title: about.title, context: element ? boxText(element) : about.context, page: about.page, sources } : undefined;
    const page = pageContext(element);
    const history = chatHistory(messages);
    return answer((to) => askChecky(to, { question, persona, box, page, history }), question, about?.title, true);
  };

  // A question cut off by a deploy (reloadFor) is asked again once the page has loaded.
  const resendOnce = useEffectEvent((question: string) => void send(question, null));
  useEffect(() => {
    if (repo === null) return;
    let pending: { repo?: string; question?: string } | null = null;
    try {
      pending = JSON.parse(sessionStorage.getItem(RESEND_KEY) ?? "null");
      if (pending?.repo === repo) sessionStorage.removeItem(RESEND_KEY);
    } catch {
      pending = null;
    }
    const question = pending?.repo === repo ? pending.question : undefined;
    if (typeof question !== "string") return;
    // After this render: the chat of the repository is loaded by then.
    const timer = window.setTimeout(() => resendOnce(question), 0);
    return () => window.clearTimeout(timer);
  }, [repo]);

  /** A saved question: its stored answer, without the model. */
  const openSaved = (saved: { text: string; answerId: string }) => {
    const known = replies[saved.answerId];
    return answer((to) => (known ? Promise.resolve(known) : openAnswer(to, saved.answerId, persona)), saved.text);
  };

  /**
   * Opens the desk with an earlier answer on its board: from this tab's memory, else from the server
   * (openAnswer, no model). A failure says why in the chat, and the board is empty.
   */
  const reopen = async (answerId: string, title: string) => {
    if (repo === null) return;
    const to = repo;
    const known = replies[answerId];
    if (known) {
      showOnBoard(known, to);
      return;
    }
    setBoard((now) => ({ ...now, open: true, repo: to, answerId, title, loading: true }));
    let reply: BoardReply;
    try {
      reply = await openAnswer(to, answerId, persona);
    } catch (error) {
      if (stale(error)) return reloadFor(to, null);
      reply = { ok: false, error: thrown(error) };
    }
    if (reply.ok) {
      keep(reply);
      setBoard((now) => (now.answerId === answerId ? { ...now, repo: to, title: reply.title, loading: false } : now));
      return;
    }
    setBoard((now) => (now.answerId === answerId ? { ...now, answerId: null, title: "", loading: false, history: false } : now));
    append(to, [{ from: "checky", text: reply.error, error: true }]);
  };

  /** Opens the desk as it was: with its answer, or with the list of questions. */
  const openDesk = (history = false) => {
    if (repo === null) return;
    setBoard((now) => (now.repo === repo ? { ...now, open: true, history: history || now.history } : { ...CLOSED, open: true, repo, history }));
  };

  /** Switches the chat column of the desk between the chat and the list of questions. */
  const showHistory = (history: boolean) => setBoard((now) => ({ ...now, history }));

  /** He says something in the chat that is no answer, for example what a box shows. */
  const say = (text: string, extra: Omit<ChatMessage, "id" | "from" | "text"> = {}) => {
    if (repo !== null) append(repo, [{ from: "checky", text, ...extra }]);
  };

  const clear = () => {
    if (repo === null) return;
    store(repo, []);
    setChats((all) => ({ ...all, [repo]: [] }));
  };

  // Stable, so the key handler of the companion can hold it. The answer stays for the next opening.
  const closeBoard = useCallback(() => setBoard((now) => ({ ...now, open: false, loading: false, history: false })), []);

  // The board of another repository is not this one's.
  const board: ChatBoard = repo !== null && boardState.repo === repo ? boardState : { ...CLOSED, repo };
  /** The newest reply with an answer in this chat: a click on Checky opens the desk with it. */
  const lastAnswer = [...messages].reverse().find((message) => message.answerId !== undefined) ?? null;

  return {
    messages,
    /** A question of this repository runs. */
    thinking,
    /** A question runs, of any repository: no other can be sent until it is done. */
    busy: run !== null,
    /** The repository whose question runs while another one is on screen, else null. */
    elsewhere: run !== null && run.repo !== repo ? run.repo : null,
    /** The line of the typing row, changing every THINK_STEP_MS. null when he does not think. */
    thinkingLine: thinking ? (LINES.thinking[step % LINES.thinking.length] ?? "") : null,
    /** When the question that runs started, of any repository, for the seconds on his badge. */
    startedAt: run?.startedAt ?? null,
    send,
    openSaved,
    reopen,
    say,
    clear,
    board,
    boardView: board.answerId ? (replies[board.answerId]?.view ?? null) : null,
    lastAnswer,
    closeBoard,
    openDesk,
    showHistory,
  };
}

export type CheckyChat = ReturnType<typeof useCheckyChat>;

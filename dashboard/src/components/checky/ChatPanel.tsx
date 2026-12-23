"use client";

import { ArrowUpIcon, CheckIcon, CornerDownRightIcon, ExternalLinkIcon, MapPinIcon, Maximize2Icon, PanelRightOpenIcon, RotateCcwIcon, RotateCwIcon, XIcon } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, type FormEvent, type RefObject } from "react";

import { AppLink } from "@/components/AppLink";
import { Button } from "@/components/ui/button";
import type { AnswerTarget } from "@/lib/answerTargets";
import { MAX_QUESTION_LENGTH } from "@/lib/askLimits";
import { ON_BOARD, SHOW_BOARD, TRY_AGAIN, TRY_FULL, takeMeLabel } from "@/lib/checkyLines";
import { DEFAULT_MASCOT_VARIANT, mascotSrc } from "@/lib/mascot";

import "./chat.css";
import type { BubbleChip } from "./types";
import type { ChatMessage } from "./useCheckyChat";

const FACE = mascotSrc(DEFAULT_MASCOT_VARIANT, "calm", "small");

export interface BubbleField {
  value: string;
  placeholder: string;
  /** Name of the field for screen readers. */
  label: string;
  onChange: (value: string) => void;
  onSubmit: () => void;
  /** He thinks: the field and the send button wait (one question at a time). */
  disabled: boolean;
  /** The box the next question is about, shown as a chip above the field. */
  about: { title: string; onRemove: () => void } | null;
}

export interface ChatPanelProps {
  /**
   * "bubble": the chat in his bubble, each of his lines with his small face. "desk": the chat column of his
   * desk (docs/adr/0320), where he sits large above it, so his lines need no face.
   */
  variant: "bubble" | "desk";
  /** His line on top of an empty chat (the line of the page). */
  intro: string;
  introMark?: string;
  messages: readonly ChatMessage[];
  /** The changing line while he thinks, or null. */
  thinkingLine: string | null;
  seconds: number | null;
  /** The questions about a box, under his last message (written with his answer, docs/adr/0344). */
  suggestions: readonly BubbleChip[];
  /** His short question above them ("Questions about this?"). */
  suggestionsLabel?: string;
  /** Chips above the field while the chat is empty (saved questions, the tour, the history). */
  chips: readonly BubbleChip[];
  onShowBoard: (message: ChatMessage) => void;
  /** Asks the question of a quick answer once more, the full way (docs/adr/0310). */
  onRetry: (message: ChatMessage) => void;
  /** Empties the chat, so the chips are back. null: nothing to clear, or the desk has its own button. */
  onClear: (() => void) | null;
  /** Opens his desk, the large chat beside the page, with this chat (docs/adr/0344). null: none here. */
  onExpand?: (() => void) | null;
  /** null: no question field (no right to ask, the start page). */
  field: BubbleField | null;
  /** Moves the focus into the chat when it mounts: to the field, else to the first chip. */
  focus: boolean;
  /** The answer on the board of the desk: its reply says so instead of offering it. */
  boardAnswer?: string | null;
  /** "Take me to" under a reply: Checky leads the reader to a page the answer names. Without it, no chips. */
  onGo?: (target: AnswerTarget) => void;
}

function Face() {
  // A plain img, as in Mascot: the drawings are static files.
  // eslint-disable-next-line @next/next/no-img-element
  return <img className="checky-chat-face" src={FACE} alt="" width={28} height={28} draggable={false} />;
}

export function Chips({ chips }: { chips: readonly BubbleChip[] }) {
  if (chips.length === 0) return null;
  return (
    <div className="flex flex-wrap gap-1.5">
      {chips.map((chip) => (
        // A long question wraps to a second line instead of being cut off: one must be able to read what one asks.
        <Button key={chip.id} type="button" variant="secondary" size="sm" className="h-auto min-h-8 max-w-full py-1 text-left whitespace-normal" title={chip.title} onClick={chip.run}>
          <span className="[overflow-wrap:anywhere]">{chip.label}</span>
        </Button>
      ))}
    </div>
  );
}

interface MessageProps {
  message: ChatMessage;
  face: boolean;
  onShowBoard: (message: ChatMessage) => void;
  /** Set for the last message while he does not think: its "Try the full answer" chip. */
  onRetry?: (message: ChatMessage) => void;
  /** Its answer is on the board of the desk now. */
  onBoard: boolean;
  onGo?: (target: AnswerTarget) => void;
}

/** Sources under an answer about a box: at most this many. */
const MAX_SOURCES = 3;

/**
 * The sources of what he said about a box (docs/adr/0324): a note of the dashboard, or the item on GitHub.
 * Plain links under the answer, without a heading.
 */
function Sources({ message }: { message: ChatMessage }) {
  // A message from the storage of the tab is checked again: a source is a link.
  const sources = (Array.isArray(message.sources) ? message.sources : [])
    .filter((source) => typeof source?.title === "string" && typeof source?.href === "string" && /^(\/(?!\/)|https:\/\/)/.test(source.href))
    .slice(0, MAX_SOURCES);
  if (sources.length === 0) return null;
  return (
    <ul className="checky-chat-sources" aria-label="Sources">
      {sources.map((source) => (
        <li key={source.href}>
          {source.external ? (
            <a href={source.href} target="_blank" rel="noreferrer noopener">
              {source.title}
              <ExternalLinkIcon aria-hidden="true" />
              <span className="sr-only"> (opens GitHub in a new tab)</span>
            </a>
          ) : (
            <AppLink href={source.href}>{source.title}</AppLink>
          )}
        </li>
      ))}
    </ul>
  );
}

/** "Take me to" chips under a reply: at most this many. */
const MAX_TARGETS = 3;

/** The pages an answer names, as chips: a click and Checky leads the reader there. */
function Targets({ message, onGo }: { message: ChatMessage; onGo: (target: AnswerTarget) => void }) {
  // A message from the storage of the tab is checked again: a target is a page of this dashboard.
  const targets = (Array.isArray(message.targets) ? message.targets : [])
    .filter((target) => typeof target?.label === "string" && target.label !== "" && typeof target.href === "string" && /^\/(?!\/)/.test(target.href))
    .slice(0, MAX_TARGETS);
  if (targets.length === 0) return null;
  return (
    <div className="flex flex-wrap gap-1.5">
      {targets.map((target) => (
        <Button key={target.href} type="button" variant="secondary" size="xs" className="h-auto min-h-7 max-w-full py-1 text-left whitespace-normal" title={target.label} onClick={() => onGo(target)}>
          <MapPinIcon aria-hidden="true" />
          <span className="[overflow-wrap:anywhere]">{takeMeLabel(target.label)}</span>
        </Button>
      ))}
    </div>
  );
}

function Message({ message, face, onShowBoard, onRetry, onBoard, onGo }: MessageProps) {
  if (message.from === "you") {
    return (
      <li className="checky-chat-you">
        {message.about ? <span className="checky-chat-tag">About: {message.about}</span> : null}
        <p className="checky-chat-text">{message.text}</p>
      </li>
    );
  }
  return (
    <li className="checky-chat-checky">
      {face ? <Face /> : null}
      <div className="flex min-w-0 flex-col items-start gap-1.5">
        <p className={message.error ? "checky-chat-text checky-chat-error" : "checky-chat-text"}>{message.text}</p>
        <Sources message={message} />
        {message.answerId ? (
          onBoard ? (
            <Button type="button" variant="ghost" size="xs" className="checky-chat-onboard" onClick={() => onShowBoard(message)} title={message.title} aria-current="true">
              <CheckIcon aria-hidden="true" />
              {ON_BOARD}
            </Button>
          ) : (
            <Button type="button" variant="secondary" size="xs" onClick={() => onShowBoard(message)} title={message.title}>
              <PanelRightOpenIcon aria-hidden="true" />
              {SHOW_BOARD}
            </Button>
          )
        ) : null}
        {message.retry && onRetry ? (
          <Button type="button" variant="secondary" size="xs" onClick={() => onRetry(message)} title={message.retry}>
            <RotateCwIcon aria-hidden="true" />
            {message.sorry ? TRY_AGAIN : TRY_FULL}
          </Button>
        ) : null}
        {onGo ? <Targets message={message} onGo={onGo} /> : null}
      </div>
    </li>
  );
}

/** The questions about a box: one per row, so a long one reads whole, under his short question. */
function Suggestions({ label, chips }: { label?: string; chips: readonly BubbleChip[] }) {
  return (
    <div className="checky-chat-suggest" role="group" aria-label={label ?? "Questions to ask"}>
      {label ? (
        <p className="checky-chat-suggest-label" aria-hidden="true">
          {label}
        </p>
      ) : null}
      {chips.map((chip) => (
        <Button key={chip.id} type="button" variant="secondary" size="sm" className="h-auto min-h-8 w-full justify-start py-1 text-left whitespace-normal" title={chip.title} onClick={chip.run}>
          <CornerDownRightIcon className="text-muted-foreground" aria-hidden="true" />
          <span className="[overflow-wrap:anywhere]">{chip.label}</span>
        </Button>
      ))}
    </div>
  );
}

/**
 * The top row of his bubble: the box the next question is about, then "Start over" and the button that
 * opens his desk. One slim row, so the chat has the room (docs/adr/0344).
 */
function BubbleHead({ about, disabled, onClear, onExpand }: { about: BubbleField["about"]; disabled: boolean; onClear: (() => void) | null; onExpand: (() => void) | null }) {
  if (!about && !onClear && !onExpand) return null;
  return (
    <div className="checky-chat-head">
      {about ? <AboutChip about={about} disabled={disabled} /> : <span />}
      <div className="checky-chat-tools">
        {onClear ? (
          <button type="button" className="checky-chat-tool" onClick={onClear} disabled={disabled} title="Start over: empty this chat">
            <RotateCcwIcon aria-hidden="true" />
            Start over
          </button>
        ) : null}
        {onExpand ? (
          <button type="button" className="checky-chat-tool" onClick={onExpand} aria-label="Open the big chat" title="Open the big chat">
            <Maximize2Icon aria-hidden="true" />
          </button>
        ) : null}
      </div>
    </div>
  );
}

/** "About: <box>": what the next question carries, with a button to drop it. */
function AboutChip({ about, disabled }: { about: NonNullable<BubbleField["about"]>; disabled: boolean }) {
  return (
    <span className="checky-chat-about" title={about.title}>
      <span className="truncate">About: {about.title}</span>
      <button type="button" aria-label={`Not about ${about.title}`} onClick={about.onRemove} disabled={disabled}>
        <XIcon aria-hidden="true" className="size-3.5" />
      </button>
    </span>
  );
}

/** The chat with Checky: his lines and yours, the row while he thinks, the chips and the field at the bottom. */
export function ChatPanel(props: ChatPanelProps) {
  const { variant, intro, introMark, messages, thinkingLine, seconds, suggestions, suggestionsLabel, chips, onShowBoard, onRetry, onClear, onExpand = null, field, focus, boardAnswer = null, onGo } = props;
  const rootRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const face = variant === "bubble";

  // The companion mounts a new chat for every opening, so this runs once per opening.
  useEffect(() => {
    if (!focus) return;
    const first = inputRef.current ?? rootRef.current?.querySelector<HTMLElement>("button");
    // The chat is placed already; a scroll to the focus would move the page under it.
    first?.focus({ preventScroll: true });
  }, [focus]);

  // Keep the newest message in view. For a reply from Checky that means its first line: in a low window,
  // scrolling to the end would show only the sources and questions below it.
  const last = messages.at(-1)?.id;
  const heSpoke = messages.at(-1)?.from === "checky" && thinkingLine === null;
  useLayoutEffect(() => {
    const scroll = scrollRef.current;
    if (!scroll) return;
    const line = heSpoke ? scroll.querySelector(".checky-chat-log > li:last-child") : null;
    scroll.scrollTop = line ? scroll.scrollTop + line.getBoundingClientRect().top - scroll.getBoundingClientRect().top : scroll.scrollHeight;
  }, [last, heSpoke, thinkingLine, suggestions.length]);

  // A disabled field loses the focus to the page. When he is done, the user types on where he was.
  const disabled = field?.disabled === true;
  const wasDisabled = useRef(disabled);
  useEffect(() => {
    const was = wasDisabled.current;
    wasDisabled.current = disabled;
    if (disabled || !was) return;
    const active = document.activeElement;
    if (active === null || active === document.body) inputRef.current?.focus({ preventScroll: true });
  }, [disabled]);

  const empty = messages.length === 0;

  return (
    <div ref={rootRef} className="checky-chat" data-variant={variant}>
      {face ? <BubbleHead about={field?.about ?? null} disabled={disabled} onClear={onClear && !empty ? onClear : null} onExpand={onExpand} /> : null}
      <div ref={scrollRef} className="checky-chat-scroll">
        <ol className="checky-chat-log" role="log" aria-label="Conversation with Checky">
          {empty && intro ? <Message message={{ id: 0, from: "checky", text: intro, mark: introMark }} face={face} onShowBoard={onShowBoard} onBoard={false} /> : null}
          {messages.map((message) => (
            <Message
              key={message.id}
              message={message}
              face={face}
              onShowBoard={onShowBoard}
              onBoard={message.answerId !== undefined && message.answerId === boardAnswer}
              onGo={onGo}
              onRetry={message.id === last && thinkingLine === null && field !== null && !field.disabled ? onRetry : undefined}
            />
          ))}
        </ol>
        {thinkingLine !== null ? (
          <div className="checky-chat-checky checky-chat-thinking">
            {face ? <Face /> : null}
            <p className="checky-chat-text text-muted-foreground" aria-hidden="true">
              <span className="checky-chat-dots">
                <span />
                <span />
                <span />
              </span>
              {thinkingLine}
              {seconds !== null ? <span className="ml-1.5 tabular-nums">{seconds} s</span> : null}
            </p>
            <span className="sr-only" role="status">
              Checky is thinking.
            </span>
          </div>
        ) : null}
        {suggestions.length > 0 && thinkingLine === null ? (
          <div className={face ? "pl-9" : undefined}>
            <Suggestions label={suggestionsLabel} chips={suggestions} />
          </div>
        ) : null}
      </div>
      {empty ? <Chips chips={chips} /> : null}

      {/* In the bubble the box is named in its top row. */}
      {field ? <ChatField field={field} inputRef={inputRef} about={!face} /> : null}
    </div>
  );
}

/** The question field: the "About" chip of a box above it (unless `about` is false), the box with the ink edge, the send button. */
export function ChatField({ field, inputRef, about = true }: { field: BubbleField; inputRef: RefObject<HTMLInputElement | null>; about?: boolean }) {
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!field.disabled) field.onSubmit();
  };
  return (
    <div className="checky-chat-foot flex flex-col gap-1.5">
      {about && field.about ? <AboutChip about={field.about} disabled={field.disabled} /> : null}
      {/* The ink edge is always on, so focus shows as the standard ring around it; the input itself draws none. */}
      <form
        onSubmit={submit}
        aria-busy={field.disabled}
        className="checky-chat-field flex items-center gap-1.5 rounded-lg border-2 border-foreground bg-card py-0.5 pr-1 pl-4 focus-within:ring-3 focus-within:ring-ring/40"
      >
        <input
          ref={inputRef}
          type="text"
          name="question"
          className="h-9 min-w-0 flex-1 bg-transparent text-base text-foreground outline-none placeholder:text-muted-foreground disabled:opacity-60"
          value={field.value}
          onChange={(event) => field.onChange(event.target.value)}
          placeholder={field.placeholder}
          aria-label={field.label}
          maxLength={MAX_QUESTION_LENGTH}
          autoComplete="off"
          enterKeyHint="send"
          disabled={field.disabled}
        />
        <Button type="submit" size="icon-sm" aria-label="Ask" disabled={field.disabled || field.value.trim().length === 0}>
          <ArrowUpIcon aria-hidden="true" />
        </Button>
      </form>
    </div>
  );
}

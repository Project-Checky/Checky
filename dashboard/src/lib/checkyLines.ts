// What Checky says as the companion (docs/adr/0263). Two kinds of lines, never mixed in one sentence:
// character lines (this file: a few words in first person, no fact about the code) and fact lines
// (built from the export, shown with a mark that says where they come from).
// No server code here: the companion in the browser and the tests both import this file.

import { DEMO } from "./demo";

/** A moment in which Checky says a character line. */
export type LineMoment =
  | "greetMorning"
  | "greetDay"
  | "greetLate"
  | "hover"
  | "open"
  | "asking"
  | "askingLong"
  | "busy"
  | "lead"
  | "press"
  | "arrive"
  | "unknown"
  | "failed"
  | "answerReady"
  | "noRight"
  | "dragMe"
  | "pickedUp"
  | "putDown"
  | "petted"
  | "wake"
  | "start"
  | "tourStart"
  | "tourNext"
  | "tourEnd"
  | "missing"
  | "empty"
  | "thinking"
  | "checking"
  | "found";

/** `{repo}` is replaced by the display name of the repository. An empty string means: he says nothing. */
export const LINES: Record<LineMoment, readonly string[]> = {
  greetMorning: ["Good morning. I read everything.", "Morning! I was up all night reading.", "You're up. I've got one thing for you."],
  greetDay: ["Hi again.", "Back so soon?", "Hey. Nothing got past me."],
  greetLate: ["Still here? Me too.", "Late one. I'll keep it short."],
  hover: ["Hm?", "Yes?"],
  open: ["Ask me about {repo}.", "Go on, ask.", "What do you want to know?", "I'm listening."],
  asking: ["Reading the board…", "Give me a second…", "Looking it up…", "On it…"],
  askingLong: ["Still reading. It's a big repo.", "Almost there…"],
  busy: ["One at a time.", "Still on the last one."],
  lead: ["Come along.", "This way.", "Follow me.", "I'll show you."],
  press: ["Boop.", ""],
  arrive: ["Here.", "This one.", "Right here.", "Look."],
  unknown: ["Hm? I don't have that.", "Not sure what you mean."],
  failed: ["That did not work.", "Hm. That didn't land.", "No luck. Try again?"],
  answerReady: ["Got your answer.", "Your answer is ready."],
  noRight: [DEMO ? "I only have saved answers in this demo." : "This login can read, not ask.", "Read-only here. I can still show you around."],
  // Replaces the hover line until the first drop in this browser, because nothing else hints at dragging.
  dragMe: ["Drop me on a box and I'll explain it.", "Curious about a box? Drag me onto it."],
  pickedUp: ["Whee.", "Whoa!", "Up we go.", "Careful!"],
  putDown: ["Fine here.", "Good spot.", "Comfy.", "I'll watch from here."],
  petted: ["Hehe.", "That tickles.", "Okay, okay.", "Again?"],
  wake: ["I'm up.", "I wasn't sleeping.", "Just resting my eyes.", "Huh? Yes. Here."],
  start: ["Pick a project. I know all three.", "Three repos. I read them all. Which one?", "Where to?"],
  tourStart: ["Let me show you around.", "Four stops. Stay close."],
  tourNext: ["Next stop.", "One more."],
  tourEnd: ["That's the lot. Ask me anything.", "Tour's over. You know your way now."],
  missing: ["Hm? Nothing here.", "Wrong turn."],
  empty: ["Nothing here yet.", "No data. I'll nap."],
  // While a question runs the bubble shows these one after the other (THINK_STEP_MS), not at random.
  thinking: ["Reading the board…", "Checking the notes…", "Putting your view together…", "Lining up the numbers…"],
  checking: ["Let me check this one.", "Hm, what's this?", "Checking…"],
  // He led the reader from an answer to its place ("Take me to"), and lights it.
  found: ["Here it is.", "Found it.", "There you go.", "Right here."],
};

/** How long each line of `thinking` stays while a question runs. */
export const THINK_STEP_MS = 2500;

/** What he asks after he explained a box he was dropped on. Fixed, so it reads the same every time. */
export const ABOUT_ASK = "Questions about this?";

/** The suggestion chips after a drop on a box. Each is sent as it is, with the box as context. */
export const ABOUT_QUESTIONS = ["Why does this matter?", "What changed here?", "What should I do about it?"] as const;

/** A chip under a reply: he leads the reader to a place the answer names. Long names are cut, the title keeps them. */
export function takeMeLabel(label: string): string {
  const name = label.length > 40 ? `${label.slice(0, 39).trimEnd()}…` : label;
  return `Take me to ${name}`;
}

/** The chip that opens the board of an answer again. */
export const SHOW_BOARD = "Show the board";
/** In his desk, under the reply whose answer is on the board now (docs/adr/0320). */
export const ON_BOARD = "On the board";

/** A few words before a fact line. The mood is computed from the board, so these may hint at it. */
export const MOOD_LEADS: Record<"calm" | "attentive" | "alarmed" | "happy", readonly string[]> = {
  calm: ["All quiet.", "Nothing for you today."],
  attentive: ["One thing.", "Have a look at this."],
  alarmed: ["Uh-oh.", "You should see this."],
  happy: ["You'll like this.", "Good one today."],
};

/**
 * The words before what he noticed on a page by himself (checkyNotice.ts, docs/adr/0302), by the tone of
 * the mark. One per tone, so the same page reads the same on every visit.
 */
export const NOTICE_LEADS: Record<"worse" | "alert" | "new" | "warning", string> = {
  worse: "Heads up:",
  alert: "Heads up:",
  new: "Something new:",
  warning: "Worth a look:",
};

/** The marks under a reply. They say how Checky knows what he says. */
export const MARK_BOARD = "from the board, no model";
export const MARK_MODEL = "blocks chosen with a model, facts from the board";
/** Under a line a model wrote about a box (docs/adr/0305). Checky says it, so he wrote it with a model (0109). */
export const MARK_WRITTEN = "written with a model";
/** A quick answer (docs/adr/0310): a model wrote it from the page and the export, without the board. */
export const MARK_QUICK = "quick answer from this page, written with a model";

/** The chip under a quick answer: the same question once more, the full way. */
export const TRY_FULL = "Try the full answer";
/** The chip under the line that no answer came: the same question once more. */
export const TRY_AGAIN = "Ask again";

/**
 * What he says when neither the full nor the quick answer came (docs/adr/0310). Honest about the reason
 * when it is known (the board is being rebuilt), and never the red error text: the failure is the server's.
 */
export const SORRY_LINES = {
  rebuild: "My notes are being rebuilt right now. Ask me again in a few minutes, or look around with me meanwhile.",
  other: "I couldn't answer that one right now. Ask me again in a minute, or look around with me meanwhile.",
} as const;

/** The line for a failed answer, from the reason the server logged. "No completed analysis" is a rebuild. */
export function sorryLine(detail: string): string {
  return /no completed analysis/i.test(detail) ? SORRY_LINES.rebuild : SORRY_LINES.other;
}

/** Lines that count things. They are true only for the number of repositories they name. */
const COUNTED_START = new Set(["Pick a project. I know all three.", "Three repos. I read them all. Which one?"]);
const COUNTED_TOUR = "Four stops. Stay close.";
const COUNTED_NEXT = "One more.";

/**
 * One of `options`, never the one said last when there is another. `random` returns a number in [0, 1).
 */
export function pickOf(options: readonly string[], last: string | null = null, random: () => number = Math.random): string {
  if (options.length === 0) return "";
  const pool = options.length > 1 ? options.filter((line) => line !== last) : options;
  return pool[Math.min(pool.length - 1, Math.floor(random() * pool.length))] ?? "";
}

export interface LineFacts {
  /** Display name of the repository, for "{repo}". */
  repo?: string;
  /** Number of repositories on the start page. The lines that say "three" are used only when it is 3. */
  repos?: number;
  /** Number of stops of the tour. The line that says "four" is used only when it is 4. */
  stops?: number;
  /** Number of stops of the tour that are still to come. The line that says "one more" is used only when it is 1. */
  left?: number;
}

/** The character line for a moment. Lines that name a count are left out when the count is another one. */
export function pickLine(moment: LineMoment, last: string | null = null, facts: LineFacts = {}, random: () => number = Math.random): string {
  let options = LINES[moment];
  if (moment === "start" && facts.repos !== 3) options = options.filter((line) => !COUNTED_START.has(line));
  if (moment === "tourStart" && facts.stops !== 4) options = options.filter((line) => line !== COUNTED_TOUR);
  if (moment === "tourNext" && facts.left !== 1) options = options.filter((line) => line !== COUNTED_NEXT);
  if (moment === "open" && !facts.repo) options = options.filter((line) => !line.includes("{repo}"));
  // The name is filled in before the choice: `last` is the line as it was said, with the name in it.
  return pickOf(options.map((line) => line.replaceAll("{repo}", facts.repo ?? "")), last, random);
}

/** Which greeting fits the hour of the day (0 to 23, local time of the browser). */
export function greetingMoment(hour: number): "greetMorning" | "greetDay" | "greetLate" {
  if (hour >= 5 && hour < 11) return "greetMorning";
  if (hour >= 11 && hour < 21) return "greetDay";
  return "greetLate";
}

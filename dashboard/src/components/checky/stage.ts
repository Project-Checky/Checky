/** The stage of Checky: where he stands, how he walks, talks and presses. No React in here. */

import { boxTitle } from "@/lib/checkyBoxes";
import { MARK_BOARD, greetingMoment, pickLine, type LineFacts, type LineMoment } from "@/lib/checkyLines";
import type { CheckyInfo } from "@/lib/checkyTypes";
import { DEFAULT_MASCOT_VARIANT, MASCOT_MOODS, mascotSrc, restingMood, type MascotMood } from "@/lib/mascot";
import { MASCOT_BOX } from "@/lib/mascotBox";
import type { BubbleScene, CheckyApi, CheckyPage, CheckySpot, SayOptions, SpotOptions } from "./types";

/** Below this window width he does not walk, and the corner seat is smaller. */
export const PHONE_WIDTH = 640;
/** The corner seat: the top left corner of the window, while the bar with his seat is scrolled away. */
export const CORNER_GAP = 8;
/** A bubble keeps this distance to every edge of the window. */
export const EDGE = 8;
/** What counts as a box of the page: a drop on it, the tour and the spotlight use these. */
export const BOX_SELECTOR = "[data-checky-box], [data-checky-target]";
/**
 * One cycle of a drawing. After it a strong drawing gives way to the drawing he rests in (restingMood),
 * which loops. Only without motion does he show a still copy (docs/adr/0306).
 */
export const CYCLE_MS = 2400;
/** The farthest he strolls right of his seat in the bar, and the least room for a stroll. */
export const STROLL_MAX = 120;
export const STROLL_MIN = 40;
/** A stroll is slow: he walks about, he does not go anywhere. Pixels per second. */
const STROLL_SPEED = 55;
/** Room he keeps to the icon items of the bar. */
const STROLL_GAP = 16;
/** After something real (a walk, a line, a reaction) he waits this long before a small action of his own. */
const QUIET_MS = 1500;
/**
 * The waving drawing is one loop of 6 s: he waves for 1.6 s, then points down at the search button of the
 * start page. As a greeting on any page only the wave plays; in his place on the start page the whole loop.
 */
export const WAVE_MS = 1600;
export const WAVE_AND_POINT_MS = 6000;
export const SAY_MS = 3500;
/** His seat or box must be out of the window this long before he goes to the corner seat. */
export const AWAY_MS = 300;
/** A move between his seat and the corner seat: short, it follows a scroll of the user. */
export const GLIDE_MS = 420;
/** His glide into the seat of his desk and back: about as long as the desk slides. */
export const DESK_MS = 520;
/** Duration of the glide after a drop. */
export const LAND_MS = 280;
/** Polling interval for the end of a drag. */
const HELD_MS = 80;
/** Maximum size while dragged. In the hero he is up to 200 px wide and would hide the target. */
const HAND_SIZE = 72;
/** Frames without a change before he stops following the element he stands at. */
const STABLE_FRAMES = 6;
/** How long the control he presses stays marked, and how long he waits before its click. */
export const PRESS_MS = 400;
export const GREETED_KEY = "checky:greeted";

/** Top left corner and edge length of Checky, in window coordinates. */
export interface Box {
  x: number;
  y: number;
  size: number;
}

/**
 * Where he stands or goes. "fill": he takes the box like a place. "corner": inside the top right corner.
 * "on": on top of a control he presses. "after": behind the last line of its text (a headline).
 */
export type Anchor =
  | { kind: "home" }
  /** His seat in the header of his desk (docs/adr/0320): fixed in the window, as large as the seat. */
  | { kind: "desk" }
  | { kind: "point"; x: number; y: number }
  | { kind: "element"; element: HTMLElement; how: "fill" | "corner" | "on" | "after" };

/** Whether two anchors name the same spot, so a second walk there is no new walk. */
export function sameAnchor(a: Anchor, b: Anchor): boolean {
  if (a.kind === "element" && b.kind === "element") return a.element === b.element && a.how === b.how;
  if (a.kind === "point" && b.kind === "point") return a.x === b.x && a.y === b.y;
  return a.kind === b.kind;
}

/** What he does when the page he led to has arrived. */
export interface Arrival {
  mark: string;
}

export interface StageParts {
  figure: HTMLElement;
  button: HTMLButtonElement;
  body: HTMLElement;
  face: HTMLElement;
  images: [HTMLImageElement, HTMLImageElement];
}

/** What the component hands the stage on every render. */
export interface StageLink {
  page: CheckyPage;
  info: CheckyInfo | null;
  /** A question runs. */
  asking: boolean;
  /** He looks at a box he was dropped on, and its answer is on its way. */
  checking: boolean;
  /** His desk is open: he sits in its header, and nothing of the page moves him (docs/adr/0320). */
  desk: boolean;
  facts: LineFacts;
  showLine: (text: string, mark: string | undefined, count: number) => void;
  hideLine: () => void;
  openFull: (scene: BubbleScene | undefined, focus: boolean) => void;
  closeFull: () => void;
  /** Changes the line of the open scene. */
  sceneLine: (text: string, mark: string | undefined) => void;
  /** He pressed a control that leads to another page. */
  markLed: () => void;
}

export const START_PAGE: CheckyPage = { pathname: "/", repo: null, view: "start", visit: 0, first: false, led: false };

export function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(value, Math.max(min, max)));
}

export function ease(t: number): number {
  return t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2;
}

export function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

/** Whether an element takes room in the page (not inside a closed tab or fold). */
export function shown(element: Element): boolean {
  return element.isConnected && element.getClientRects().length > 0;
}

/** The text of an element as a range, to ask for its boxes. A heading is as wide as its column; its text is not. */
export function textOf(element: Element): Range {
  const range = document.createRange();
  range.selectNodeContents(element);
  return range;
}

/** The part of an element that is visible inside its scroll containers, such as the side panel of the map. Ignores the window. */
export function visiblePart(element: HTMLElement): { left: number; top: number; right: number; bottom: number } {
  const box = element.getBoundingClientRect();
  const part = { left: box.left, top: box.top, right: box.right, bottom: box.bottom };
  for (let at = element.parentElement; at && at !== document.body; at = at.parentElement) {
    if (!/auto|scroll/.test(getComputedStyle(at).overflowY)) continue;
    const clip = at.getBoundingClientRect();
    part.left = Math.max(part.left, clip.left);
    part.top = Math.max(part.top, clip.top);
    part.right = Math.min(part.right, clip.right);
    part.bottom = Math.min(part.bottom, clip.bottom);
  }
  return part;
}

export function overlap(a: { x: number; y: number; w: number; h: number }, b: DOMRect | null): number {
  if (!b) return 0;
  const w = Math.min(a.x + a.w, b.right) - Math.max(a.x, b.left);
  const h = Math.min(a.y + a.h, b.bottom) - Math.max(a.y, b.top);
  return w > 0 && h > 0 ? w * h : 0;
}

/**
 * How much of a box is over content of the page, from 0 to 1: nine points of it are looked up, and a
 * point counts when a control, a drawing or a line of text is under it. A heading is as wide as its
 * column, so the lines of its text are asked, not its box. Checky's own layer does not count.
 */
export function covered(box: { x: number; y: number; w: number; h: number }): number {
  const range = document.createRange();
  let hits = 0;
  for (const fx of [1 / 6, 3 / 6, 5 / 6]) {
    for (const fy of [1 / 6, 3 / 6, 5 / 6]) {
      const x = box.x + box.w * fx;
      const y = box.y + box.h * fy;
      const under = document.elementsFromPoint(x, y).find((element) => !element.closest(".checky-layer"));
      if (!under) continue;
      if (under.closest("a, button, input, textarea, select, label, img, svg, canvas")) {
        hits += 1;
        continue;
      }
      range.selectNodeContents(under);
      if (Array.from(range.getClientRects()).some((line) => x >= line.left && x <= line.right && y >= line.top && y <= line.bottom)) hits += 1;
    }
  }
  return hits / 9;
}

/** Whether the address of the window is `href` (path and answer; the persona does not count). */
export function isHere(href: string): boolean {
  const url = new URL(href, window.location.origin);
  return url.pathname === window.location.pathname && url.searchParams.get("answer") === new URLSearchParams(window.location.search).get("answer");
}

/** Whether a click on this control opens another page of the dashboard. */
export function leadsAway(control: HTMLElement): boolean {
  const link = control.closest("a");
  return link !== null && link.href !== "" && link.origin === window.location.origin && !isHere(link.href);
}

export function firstOfSession(): boolean {
  try {
    return window.sessionStorage.getItem(GREETED_KEY) === null;
  } catch {
    return false;
  }
}

/**
 * Checky's body: where he stands, how he walks, which drawing he shows. One object outside of React,
 * because none of this may cause a render: a walk writes styles on every frame, and nothing runs
 * while he stands still. The component hands it the page on every render (`sync`) and gets the lines
 * and the full bubble back through `StageLink`.
 */
export function createStage() {
  let parts: StageParts | null = null;
  let link: StageLink = {
    page: START_PAGE,
    info: null,
    asking: false,
    checking: false,
    desk: false,
    facts: {},
    showLine: () => {},
    hideLine: () => {},
    openFull: () => {},
    closeFull: () => {},
    sceneLine: () => {},
    markLed: () => {},
  };
  let bubble: HTMLElement | null = null;
  /** Where the bubble was placed, from his top left corner. */
  let bubbleAt: { dx: number; dy: number } | null = null;
  let observer: ResizeObserver | null = null;

  let anchor: Anchor = { kind: "home" };
  /** His seat next to the logo (data-checky-home): his home on a page without a place of its own (docs/adr/0303). */
  let seat: HTMLElement | null = null;
  /** The place of this page (data-checky-perch), like the hero of the briefing: his home there, and the mood of the page. */
  let place: HTMLElement | null = null;
  /** His seat or box is scrolled out of the window, so he sits in the corner seat for now. */
  let away = false;
  let outSince = 0;
  let viewTimer = 0;
  let size = 64;
  /** His first drawing has loaded: he is visible and the drawings in the places are hidden. */
  let ready = false;

  let walking = false;
  let pressing = false;
  /** The current walk is the glide after a drop, so keep his drawing. */
  let landing = false;
  let held = false;
  /** Where he was picked up, to go back to on Escape. */
  let origin: Anchor = { kind: "home" };
  let frame = 0;
  let endWalk: (() => void) | null = null;
  /** The running walk, so a second walk to the same spot gets it instead of a new one. */
  let walkDone: Promise<void> | null = null;
  /** Where stand() put him last, to see whether the element he stands at has moved. */
  let stood = "";
  let followFrame = 0;
  let stableFrames = 0;
  /** The ring with the dimmed page around it, and the element it shows. */
  let spot: HTMLElement | null = null;
  let spotTarget: HTMLElement | null = null;
  let spotAt = "";
  /** The dashed ring around the drop target. */
  let ring: HTMLElement | null = null;
  let ringTarget: HTMLElement | null = null;
  let ringAt = "";
  const dropListeners = new Set<(box: HTMLElement | null) => void>();
  let pressCount = 0;
  let returnTimer = 0;
  /** The control whose click he sends himself, so the lead does not catch it again. */
  let passing: HTMLElement | null = null;
  let waiters: Array<() => void> = [];

  let override: { mood: MascotMood; once: boolean; over: boolean } | null = null;
  /** The mood of the place whose cycle has run on this page. */
  let played: MascotMood | null = null;
  let url = "";
  let front: 0 | 1 = 0;
  let loads = 0;
  let cycleTimer = 0;
  let cycleOf = "";

  /**
   * His small actions of his own (docs/adr/0306). They never move the anchor: a stroll only shifts him
   * right of his seat, a look only changes the drawing and the side he faces.
   */
  let strollX = 0;
  let strolling = false;
  let strollFrame = 0;
  let endStroll: (() => void) | null = null;
  let glance: MascotMood | null = null;
  let glanceTimer = 0;
  /** A look or a stroll turned his face, not a walk. */
  let turned = false;
  let touring = false;
  let quietUntil = 0;
  /** He was dropped on a box while a question ran. Its answer stays in the chat, so the desk does not cover the box. */
  let deskWaits = false;

  let fullOpen = false;
  let sayTimer = 0;
  let sayCount = 0;
  let saidAt = 0;
  const lastLine: Partial<Record<LineMoment, string>> = {};
  let greeting = false;
  let greeted = false;
  let arrival: Arrival | null = null;

  const root = () => document.documentElement;
  const phone = () => window.innerWidth < PHONE_WIDTH;
  const reduced = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const still = () => phone() || reduced();
  const thinking = () => link.asking || link.checking;

  // ---- lines -------------------------------------------------------------------------------------

  function pick(moment: LineMoment): string {
    const text = pickLine(moment, lastLine[moment] ?? null, link.facts);
    lastLine[moment] = text;
    return text;
  }

  function say(text: string, options: SayOptions = {}): void {
    if (!text) return;
    // He speaks: no stroll with a bubble on him.
    calmDown();
    saidAt = performance.now();
    window.clearTimeout(sayTimer);
    sayCount += 1;
    link.showLine(text, options.mark, sayCount);
    const ms = options.ms ?? SAY_MS;
    if (ms > 0) sayTimer = window.setTimeout(() => link.hideLine(), ms);
  }

  function sayMoment(moment: LineMoment, options?: SayOptions): string {
    const text = pick(moment);
    say(text, options);
    return text;
  }

  // ---- places ------------------------------------------------------------------------------------

  /**
   * Finds his seat and the place of this page. A place counts when the box around it takes room. A place
   * in an answer on his desk is none: the callout there shows its sentence without him.
   */
  function findHome(): void {
    seat = Array.from(document.querySelectorAll<HTMLElement>("[data-checky-home]")).find(shown) ?? null;
    const open = Array.from(document.querySelectorAll<HTMLElement>("[data-checky-perch]")).filter((element) => {
      if (element.closest("[data-checky-board]")) return false;
      // The frame of an empty state is collapsed with its place; the empty state around it is not.
      const holder = element.closest('[data-slot="empty-icon"]')?.parentElement ?? element.parentElement;
      return holder !== null && shown(holder);
    });
    place = open[0] ?? null;
  }

  function placeMood(): MascotMood | null {
    const value = place?.dataset.checkyMood;
    return MASCOT_MOODS.find((mood) => mood === value) ?? null;
  }

  /** The corner seat: fixed in the top left corner of the window. */
  function cornerBox(): Box {
    return { x: CORNER_GAP, y: CORNER_GAP, size: phone() ? 40 : 48 };
  }

  /** The largest left edge for a bubble of width `w`: inside the window. */
  function maxLeft(w: number): number {
    return root().clientWidth - w - EDGE;
  }

  /**
   * His seat in the open desk: the first shown element with data-checky-desk-seat (the header of the chat,
   * or the bar of the desk on a phone while it shows the answer). Its box while the desk slides in.
   */
  function deskBox(): Box | null {
    const seats = document.querySelectorAll<HTMLElement>(".checky-desk[data-open] [data-checky-desk-seat]");
    const element = Array.from(seats).find(shown);
    if (!element) return null;
    const box = element.getBoundingClientRect();
    const edge = Math.min(box.width, box.height);
    if (edge === 0) return null;
    return { x: box.left + (box.width - edge) / 2, y: box.top + (box.height - edge) / 2, size: edge };
  }

  /**
   * His seat next to the logo. His body is 20 % taller than the letters and centred on them, so it reaches
   * 10 % above and below. MASCOT_BOX says where the figure stands in its square.
   */
  function seatBox(): Box | null {
    if (!seat || !shown(seat)) return null;
    const box = seat.getBoundingClientRect();
    const logo = seat.previousElementSibling?.querySelector('[role="img"], svg, img')?.getBoundingClientRect();
    if (!logo || logo.height === 0) {
      if (box.width === 0) return null;
      return { x: box.left, y: box.top + box.height / 2 - box.width / 2, size: box.width };
    }
    const edge = Math.round((logo.height * 1.2) / MASCOT_BOX.height);
    return { x: box.left - edge * MASCOT_BOX.left, y: logo.top + logo.height / 2 - edge * MASCOT_BOX.middle, size: edge };
  }

  /** His home on this page: the place of the page when it has one, else his seat next to the logo. */
  function homeBox(): Box | null {
    return (place ? elementBox(place, "fill") : null) ?? seatBox();
  }

  function elementBox(element: HTMLElement, how: "fill" | "corner" | "on" | "after"): Box | null {
    if (!shown(element)) return null;
    const box = element.getBoundingClientRect();
    if (box.width === 0 || box.height === 0) return null;
    if (how === "after") {
      const line = Array.from(textOf(element).getClientRects()).at(-1);
      const edge = 44;
      // No room behind the text: no place. Beyond the window he would make the page scroll sideways.
      if (!line || line.right + 10 + edge > root().clientWidth - 12) return null;
      return { x: line.right + 10, y: line.top + line.height / 2 - edge / 2, size: edge };
    }
    if (how === "corner") {
      const edge = clamp(size, 40, 72);
      // A box wider than the window: he stands at the part of it that shows.
      const part = visiblePart(element);
      if (part.right <= part.left || part.bottom <= part.top) return null;
      const right = Math.max(Math.min(part.right, root().clientWidth), box.left + edge + 12);
      // If the top of a tall box is scrolled out, stand at the top of the visible part.
      return { x: right - edge - 6, y: Math.max(box.top + 6, Math.min(Math.max(EDGE, part.top + 6), part.bottom - edge - 6)), size: edge };
    }
    if (how === "on") {
      // His feet overlap the upper edge of the control, so he stands on it and its label stays readable.
      const edge = 44;
      return { x: clamp(box.left + box.width / 2 - edge / 2, 4, root().clientWidth - edge - 4), y: Math.max(4, box.top - edge * 0.68), size: edge };
    }
    const edge = clamp(Math.min(box.width, box.height), 40, 200);
    return { x: box.left + (box.width - edge) / 2, y: box.top + (box.height - edge) / 2, size: edge };
  }

  /**
   * The box of an anchor now. `fixed`: it does not scroll with the page (the corner seat, a free point).
   * `stuck`: fixed only while the top of his box is scrolled out, so checkView still has to look at him.
   */
  function target(of: Anchor, ignoreAway = false): { box: Box; fixed: boolean; stuck?: boolean } {
    if (of.kind === "point") return { box: { x: of.x, y: of.y, size }, fixed: true };
    // The desk is fixed in the window. Before its seat is laid out he waits where he is.
    if (of.kind === "desk") return { box: deskBox() ?? here(), fixed: true };
    if (ignoreAway || !away) {
      const box = of.kind === "home" ? homeBox() : elementBox(of.element, of.how);
      const stuck = box !== null && of.kind === "element" && of.how === "corner" && box.y === EDGE && visiblePart(of.element).top + 6 < EDGE;
      if (box) return { box, fixed: stuck, stuck };
    }
    return { box: cornerBox(), fixed: true };
  }

  /** Where he is on the screen now. */
  function here(): Box {
    const now = parts?.figure.getBoundingClientRect();
    return now ? { x: now.left, y: now.top, size: now.width } : { x: EDGE, y: EDGE, size };
  }

  /** More than half of him is outside the window. */
  function outOfView(box: Box): boolean {
    const x = box.x + box.size / 2;
    const y = box.y + box.size / 2;
    return x < 0 || y < 0 || x > root().clientWidth || y > root().clientHeight;
  }

  /**
   * Puts his figure at his anchor and says whether it moved. His seat and a box hold him in document
   * coordinates, so he scrolls with the page without script.
   */
  function put(): boolean {
    if (!parts) return false;
    const { box, fixed } = target(anchor);
    size = box.size;
    const dx = !fixed && inSeat() ? strollX : 0;
    const left = Math.round((box.x + dx + (fixed ? 0 : window.scrollX)) * 2) / 2;
    const top = Math.round((box.y + (fixed ? 0 : window.scrollY)) * 2) / 2;
    const key = `${fixed ? "f" : "a"} ${left} ${top} ${box.size}`;
    if (key === stood && parts.figure.style.transform === "") return false;
    stood = key;
    const style = parts.figure.style;
    style.position = fixed ? "fixed" : "absolute";
    style.transform = "";
    style.left = `${left}px`;
    style.top = `${top}px`;
    style.width = `${box.size}px`;
    style.height = `${box.size}px`;
    return true;
  }

  /** Puts him at his anchor and places the open bubble again. */
  function stand(): void {
    put();
    placeBubble();
  }

  /**
   * Keeps him and the spotlight on their elements while those move: a scroll inside a box, a layout
   * change, a resize. One frame loop that runs only after such an event and stops when nothing moves.
   */
  function follow(): void {
    stableFrames = 0;
    if (followFrame !== 0) return;
    const tick = () => {
      followFrame = 0;
      if (!parts) return;
      const ringMoved = placeRing();
      let moved = placeSpot() || ringMoved;
      if (!walking && !held && put()) {
        moved = true;
        keepBubble();
      }
      stableFrames = moved ? 0 : stableFrames + 1;
      if (stableFrames < STABLE_FRAMES) followFrame = requestAnimationFrame(tick);
    };
    followFrame = requestAnimationFrame(tick);
  }

  // ---- drawings ----------------------------------------------------------------------------------

  /** Shows a drawing. The new one loads in the hidden layer and takes over only when it is there. */
  function show(next: string): void {
    if (!parts || next === url) return;
    url = next;
    loads += 1;
    const mine = loads;
    const back = parts.images[front === 0 ? 1 : 0];
    back.onload = () => {
      if (!parts || mine !== loads) return;
      const old = parts.images[front];
      front = front === 0 ? 1 : 0;
      // The very first drawing: no fade, he appears in his seat at once.
      if (!ready) back.style.transition = "none";
      back.removeAttribute("data-under");
      back.setAttribute("data-on", "");
      old.removeAttribute("data-on");
      // A layer without a drawing yet would show the browser's frame of an empty image.
      if (old.hasAttribute("src")) old.setAttribute("data-under", "");
      window.setTimeout(() => {
        back.style.transition = "";
        if (!parts || parts.images[front] === old) return;
        old.removeAttribute("data-under");
        // A hidden drawing keeps looping, so drop it, unless the next one is already loading in this layer.
        if (mine === loads) old.removeAttribute("src");
      }, 180);
      if (ready) return;
      ready = true;
      parts.figure.setAttribute("data-ready", "");
      if (greeting) say(pick(greetingMoment(new Date().getHours())));
    };
    back.src = next;
  }

  /** The drawing he rests in after a cycle of `mood`. Without motion the still copy of the mood itself stays, as before. */
  function rest(mood: MascotMood, ofPlace = false): MascotMood {
    return reduced() ? mood : restingMood(mood, ofPlace);
  }

  /**
   * Picks the drawing for what he does now: walk, thinking, a reaction, a look of his own, a mood
   * someone set, or the mood of his place. It always moves, except without motion.
   */
  function draw(): void {
    if (!parts) return;
    let mood: MascotMood;
    /** One cycle runs, and its end picks the next drawing. Else the drawing loops while he shows it. */
    let cycle = false;
    if ((walking && !landing) || strolling) mood = "walk";
    else if (thinking()) mood = "thinking";
    else if (override && !override.over) {
      mood = override.mood;
      cycle = true;
    } else if (glance) mood = glance;
    else if (override) mood = rest(override.mood);
    else {
      const own = placeMood() ?? "calm";
      // A strong drawing of his place plays one cycle on arrival, then he rests in a looping one.
      cycle = played !== own && rest(own, true) !== own;
      mood = cycle ? own : rest(own, true);
    }
    show(mascotSrc(DEFAULT_MASCOT_VARIANT, mood, reduced() ? "still" : "moving"));
    if (!cycle) {
      window.clearTimeout(cycleTimer);
      cycleOf = "";
      return;
    }
    // This cycle runs already: another call must not make it longer.
    if (cycleOf === mood) return;
    window.clearTimeout(cycleTimer);
    cycleOf = mood;
    cycleTimer = window.setTimeout(() => {
      cycleOf = "";
      if (!override) played = mood;
      else if (override.mood !== mood) return;
      else if (override.once) override = null;
      else override.over = true;
      draw();
    }, mood !== "waving" ? CYCLE_MS : override ? WAVE_MS : WAVE_AND_POINT_MS);
  }

  function setMood(mood: MascotMood | null, options: { once?: boolean } = {}): void {
    calmDown(false);
    override = mood ? { mood, once: options.once === true, over: false } : null;
    cycleOf = "";
    draw();
  }

  function effect(name: "wiggle" | "squash" | "hop" | "pop" | "sway" | null): void {
    if (!parts) return;
    const body = parts.body;
    if (name === null) {
      if (body.dataset.effect === "wiggle") delete body.dataset.effect;
      return;
    }
    if (still()) return;
    delete body.dataset.effect;
    // Reading the box lets the browser see the attribute go, so the same motion starts again.
    void body.offsetWidth;
    body.dataset.effect = name;
  }

  function onEffectEnd(): void {
    if (parts && parts.body.dataset.effect !== "wiggle") delete parts.body.dataset.effect;
  }

  // ---- his own small actions (docs/adr/0306) -----------------------------------------------------

  /** He stands in his seat in the bar: the only spot where he strolls. */
  function inSeat(): boolean {
    return anchor.kind === "home" && !place && !away;
  }

  /**
   * How far he may stroll right of his seat: to the icon items of the bar, never over the logo. The empty
   * spacer after the seat ends where they start. 0 when he is not in his seat, on a phone and without motion.
   */
  function seatRoom(): number {
    if (!seat || !inSeat() || phone() || reduced()) return 0;
    const box = seatBox();
    if (!box) return 0;
    const end = seat.nextElementSibling?.getBoundingClientRect().right ?? box.x + box.size;
    return clamp(Math.floor(end - STROLL_GAP - box.x - box.size), 0, STROLL_MAX);
  }

  /**
   * Something real happens (a walk, a press, a drag, a line, a bubble, a question, the tour, the
   * spotlight): his small actions end at once, where he is. The anchor never moved, so nothing else has to.
   */
  function calmDown(redraw = true): void {
    quietUntil = performance.now() + QUIET_MS;
    const changed = strolling || glance !== null || turned;
    endStroll?.();
    window.clearTimeout(glanceTimer);
    glance = null;
    if (turned) {
      parts?.face.removeAttribute("data-flip");
      turned = false;
    }
    if (changed && redraw) draw();
  }

  /**
   * Whether he is free for a small action of his own, and which: "seat" (he may stroll in the bar), "spot"
   * (he stays on his spot: a place, a box, the corner seat), "small" (a phone: looks only). null while
   * anything real happens, shortly after it, and without motion.
   */
  function idle(): "seat" | "spot" | "small" | null {
    if (!parts || !ready || reduced() || document.hidden) return null;
    if (walking || pressing || held || strolling || bubble !== null || fullOpen || thinking() || spotTarget !== null || touring) return null;
    // A reaction or the arrival drawing of his place plays its cycle.
    if ((override && !override.over) || cycleOf !== "" || performance.now() < quietUntil) return null;
    if (phone()) return "small";
    return seatRoom() >= STROLL_MIN ? "seat" : "spot";
  }

  /** A look of his own: another drawing for `ms`, and with `flip` the other side ("other": turn round). */
  function look(mood: MascotMood | null, options: { flip?: boolean | "other"; ms?: number } = {}): void {
    if (!parts) return;
    window.clearTimeout(glanceTimer);
    glance = mood;
    if (options.flip !== undefined) {
      turned = options.flip === "other" ? !parts.face.hasAttribute("data-flip") : options.flip;
      parts.face.toggleAttribute("data-flip", turned);
    }
    draw();
    if (mood && options.ms) {
      glanceTimer = window.setTimeout(() => {
        glance = null;
        draw();
      }, options.ms);
    }
  }

  /**
   * A stroll of his own in the bar: slowly to `dx` pixels right of his seat (0: back), with the walking
   * drawing, facing where he goes. Resolves on arrival, or where something real stopped him.
   */
  function stroll(dx: number): Promise<void> {
    endStroll?.();
    const from = strollX;
    const goal = clamp(Math.round(dx), 0, seatRoom());
    const distance = Math.abs(goal - from);
    if (!parts || distance < 4) return Promise.resolve();
    const ms = (distance / STROLL_SPEED) * 1000;
    strolling = true;
    turned = goal < from;
    parts.face.toggleAttribute("data-flip", turned);
    draw();
    return new Promise<void>((resolve) => {
      const started = performance.now();
      const stop = () => {
        cancelAnimationFrame(strollFrame);
        strolling = false;
        endStroll = null;
        resolve();
      };
      endStroll = stop;
      const step = (time: number) => {
        const t = clamp((time - started) / ms, 0, 1);
        // The room is read on every frame: a resize may take it.
        strollX = clamp(from + (goal - from) * ease(t), 0, seatRoom());
        if (put()) keepBubble();
        if (t < 1) {
          strollFrame = requestAnimationFrame(step);
          return;
        }
        stop();
        draw();
      };
      strollFrame = requestAnimationFrame(step);
    });
  }

  // ---- motion ------------------------------------------------------------------------------------

  function settle(): void {
    if (walking || pressing) return;
    const list = waiters;
    waiters = [];
    for (const done of list) done();
  }

  function settled(): Promise<void> {
    if (!walking && !pressing) return Promise.resolve();
    return new Promise((resolve) => waiters.push(resolve));
  }

  function stopWalk(): void {
    endWalk?.();
  }

  /**
   * Walks from where he is on the screen to an anchor. The target is read again on every frame, so a
   * scroll or a layout change during the walk is harmless. Resolves on arrival, or when another
   * motion takes over.
   */
  function walk(to: Anchor, options: { maxMs?: number; hop?: boolean; landing?: boolean } = {}): Promise<void> {
    // He is on his way there already: a new walk would start again from slow, and he would jitter.
    if (walking && walkDone && sameAnchor(to, anchor)) return walkDone;
    stopWalk();
    // Before the distance check: a walk home from a few pixels out must not leave him strolled out.
    calmDown(false);
    strollX = 0;
    anchor = to;
    const figure = parts?.figure;
    if (!figure || !ready || still()) {
      stand();
      draw();
      settle();
      return Promise.resolve();
    }
    const now = figure.getBoundingClientRect();
    const from: Box = { x: now.left, y: now.top, size: now.width };
    const first = target(to).box;
    const distance = Math.hypot(first.x - from.x, first.y - from.y);
    if (distance < 8 && Math.abs(first.size - from.size) < 4) {
      stand();
      if (options.landing) effect("squash");
      draw();
      settle();
      return Promise.resolve();
    }
    const ms = Math.min(options.maxMs ?? 1100, clamp(350 + distance * 0.7, 350, 1100));
    walking = true;
    landing = options.landing === true;
    if (!landing) parts?.face.toggleAttribute("data-flip", first.x < from.x - 8);
    draw();
    const done = new Promise<void>((resolve) => {
      const started = performance.now();
      const stop = () => {
        cancelAnimationFrame(frame);
        walking = false;
        landing = false;
        endWalk = null;
        walkDone = null;
        quietUntil = performance.now() + QUIET_MS;
        parts?.face.removeAttribute("data-flip");
        resolve();
      };
      endWalk = stop;
      const step = (time: number) => {
        const t = clamp((time - started) / ms, 0, 1);
        const e = ease(t);
        const goal = target(anchor).box;
        size = from.size + (goal.size - from.size) * e;
        const style = figure.style;
        style.position = "fixed";
        style.left = "0";
        style.top = "0";
        const x = from.x + (goal.x - from.x) * e;
        const y = from.y + (goal.y - from.y) * e;
        style.transform = `translate3d(${x}px, ${y}px, 0)`;
        style.width = `${size}px`;
        style.height = `${size}px`;
        carryBubble(x, y);
        if (t < 1) {
          frame = requestAnimationFrame(step);
          return;
        }
        stop();
        stand();
        if (options.landing) effect("squash");
        else if (options.hop !== false) effect("hop");
        draw();
        settle();
        watchView();
      };
      // The first frame now, so he never shows at the window corner between two paints.
      step(started);
    });
    // A walk that ended in its first frame has resolved already: nothing runs to return.
    if (walking) walkDone = done;
    return done;
  }

  function toAnchor(spot: CheckySpot, options: SpotOptions = {}): Anchor {
    if (spot === "home") return { kind: "home" };
    if (spot instanceof HTMLElement) return { kind: "element", element: spot, how: options.corner ? "corner" : "fill" };
    return { kind: "point", x: spot.x, y: spot.y };
  }

  function walkTo(spot: CheckySpot, options?: SpotOptions): Promise<void> {
    // At his desk nothing of the page calls him away; closing it brings him back (deskChanged).
    if (link.desk) return Promise.resolve();
    const to = toAnchor(spot, options);
    // He stands there already: no walk, no hop, no new line.
    if (sameAnchor(to, anchor) && !walking && !pressing && !held && !away && strollX === 0) return Promise.resolve();
    // His seat is scrolled away: straight to the corner seat, not out of sight first. A box may be on its
    // way into view (the caller scrolls to it), so the walk follows it on every frame instead.
    away = to.kind === "home" && outOfView(target(to, true).box);
    return walk(to);
  }

  function park(spot: CheckySpot, options?: SpotOptions): void {
    if (link.desk) return;
    stopWalk();
    calmDown(false);
    strollX = 0;
    anchor = toAnchor(spot, options);
    // If his seat is scrolled out, use the corner seat right away. Otherwise he disappears and glides back in.
    away = anchor.kind === "home" && outOfView(target(anchor, true).box);
    stand();
    draw();
    settle();
    watchView();
  }

  /** Glides to a spot after a drag. */
  function landAt(to: Anchor): Promise<void> {
    if (link.desk) return Promise.resolve();
    away = to.kind === "home" && outOfView(target(to, true).box);
    return walk(to, { maxMs: LAND_MS, landing: true });
  }

  /** Goes back to where he was picked up, or home if that is gone. */
  function putBack(): Promise<void> {
    return landAt(origin.kind === "element" && !shown(origin.element) ? { kind: "home" } : origin);
  }

  function letGo(): void {
    held = false;
    delete root().dataset.checkyHeld;
    aim(null);
  }

  /** In the hand only the walk ends: the bubble, the tour and the spotlight stay. */
  function hold(point: { x: number; y: number } | null): void {
    if (point && link.desk) return;
    if (!point) {
      letGo();
      quietUntil = performance.now() + QUIET_MS;
      settle();
      return;
    }
    // A walk that something started while he is in the hand ends too.
    stopWalk();
    if (!held) calmDown();
    strollX = 0;
    if (!held) {
      window.clearTimeout(returnTimer);
      origin = anchor;
      root().dataset.checkyHeld = "";
    }
    held = true;
    const small = Math.min(size, HAND_SIZE);
    size = still() || size - small < 1 ? small : size + (small - size) * 0.3;
    away = false;
    anchor = { kind: "point", x: point.x, y: point.y };
    // The bubble goes along as it hangs; placing it anew on every frame would be slow.
    if (put()) keepBubble();
  }

  /**
   * Walks to a control, hops on it, the control flashes, then `act` runs or its real click() is sent.
   * `maxMs` bounds the walk of a lead, where the click of the user waits for him.
   */
  async function press(control: HTMLElement, options: { maxMs?: number; act?: () => void } = {}): Promise<void> {
    if (link.desk) return;
    pressCount += 1;
    const mine = pressCount;
    calmDown();
    pressing = true;
    window.clearTimeout(returnTimer);
    // Where he stood before: he goes back there when the control opens no new page.
    const back: Anchor = anchor.kind === "element" && anchor.how === "on" ? { kind: "home" } : anchor;
    if (parts && ready && !still()) {
      control.scrollIntoView({ block: "nearest", inline: "nearest" });
      const goal = elementBox(control, "on");
      const now = parts.figure.getBoundingClientRect();
      // A line someone just said (the tour's "Next stop.") keeps the word, also over his "Boop.".
      const spoken = performance.now() - saidAt <= 800;
      if (!spoken && goal && Math.hypot(goal.x - now.left, goal.y - now.top) > 40) sayMoment("lead");
      away = false;
      await walk({ kind: "element", element: control, how: "on" }, { maxMs: options.maxMs, hop: false });
      if (mine !== pressCount) return;
      effect("hop");
      if (!spoken) say(pick("press"), { ms: 1200 });
    }
    control.setAttribute("data-checky-pressed", "");
    await sleep(still() ? 200 : PRESS_MS);
    control.removeAttribute("data-checky-pressed");
    if (mine !== pressCount) return;
    pressing = false;
    const leaves = options.act !== undefined || leadsAway(control);
    if (leaves) link.markLed();
    if (options.act) options.act();
    else {
      passing = control;
      try {
        // A Radix tab opens on mouse down, not on click, so a tab gets both.
        if (control.getAttribute("role") === "tab") control.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true, button: 0 }));
        control.click();
      } finally {
        passing = null;
      }
    }
    // A tab or a button opens nothing new: he goes back to where he stood. A page that never comes: the same, later.
    returnTimer = window.setTimeout(
      () => {
        if (anchor.kind !== "element" || anchor.element !== control || walking || pressing || held) return;
        // That place is out of the window (the page scrolled to the control): the corner seat, not a walk out of sight.
        away = outOfView(target(back, true).box);
        void walk(back);
      },
      leaves ? 5000 : 700,
    );
    settle();
  }

  /**
   * Leads a click on a control with data-checky-go. With a named target on this page he walks into its
   * corner and points; else he presses the control, and says where he is when its page has arrived.
   */
  function lead(control: HTMLElement): void {
    if (link.desk) return;
    const name = control.getAttribute("data-checky-go");
    const spot = name ? document.querySelector<HTMLElement>(`[data-checky-target="${CSS.escape(name)}"]`) : null;
    if (spot && shown(spot)) {
      const to: Anchor = { kind: "element", element: spot, how: "corner" };
      // A second click while he is there or on his way: no new walk and no new line.
      if (sameAnchor(to, anchor) && !away && !pressing && !held) return;
      closeBubble();
      spot.scrollIntoView({ block: "nearest", behavior: still() ? "auto" : "smooth" });
      if (!still()) sayMoment("lead");
      away = false;
      void walk(to).then(() => {
        if (anchor.kind === "element" && anchor.element === spot) say(spot.dataset.checkySay || pick("arrive"), { mark: MARK_BOARD });
      });
      return;
    }
    if (leadsAway(control)) arrival = { mark: MARK_BOARD };
    void press(control, { maxMs: PRESS_MS });
  }

  /** Whether he leads a click on this control now. Without motion a plain link just opens. */
  function leads(control: HTMLElement): boolean {
    // A link in the answer on his desk opens as it is.
    if (!ready || passing === control || link.desk) return false;
    if (!still()) return true;
    const name = control.getAttribute("data-checky-go");
    return name !== null && name !== "" && document.querySelector(`[data-checky-target="${CSS.escape(name)}"]`) !== null;
  }

  // ---- his place in the window -------------------------------------------------------------------

  /**
   * The user types in his bubble on a phone: he does not move under the field, because the keyboard
   * scrolls the page. On a desktop a scroll is the user's own, so he goes along with the chat.
   */
  function typing(): boolean {
    const active = document.activeElement;
    return phone() && parts !== null && active !== null && parts.figure.contains(active) && active.matches("input, textarea");
  }

  /**
   * His seat or his box left the window: after a moment he glides to the corner seat, with the bubble.
   * It is back: he glides back to it.
   */
  function checkView(): void {
    viewTimer = 0;
    if (!parts || !ready || walking || pressing || held || typing()) return;
    const place = target(anchor, true);
    if (place.fixed && !place.stuck) return;
    if (!outOfView(place.box)) {
      outSince = 0;
      if (!away) return;
      away = false;
      void walk(anchor, { maxMs: GLIDE_MS });
      return;
    }
    if (away) return;
    if (outSince === 0) outSince = performance.now();
    const waited = performance.now() - outSince;
    if (waited < AWAY_MS) {
      viewTimer = window.setTimeout(checkView, AWAY_MS - waited + 10);
      return;
    }
    outSince = 0;
    away = true;
    void walk(anchor, { maxMs: GLIDE_MS });
  }

  /** One timer for a burst of scroll events: the handler itself only arms it. */
  function watchView(): void {
    if (viewTimer === 0) viewTimer = window.setTimeout(checkView, 100);
  }

  /** A scroll of the page or of any box in it (capture phase): he and the spotlight stay on their elements. */
  function onScroll(): void {
    watchView();
    follow();
  }

  /** The layout changed: his seat or the box he stands at may have moved, closed or opened. */
  function relayout(): void {
    if (!parts) return;
    const before = seat;
    const placeBefore = place;
    findHome();
    root().style.setProperty("--checky-vw", `${root().clientWidth}px`);
    follow();
    if (walking || held) return;
    // A narrower bar leaves less room for his stroll.
    strollX = Math.min(strollX, seatRoom());
    // The box he was put on is gone or hidden: back to his seat.
    if (anchor.kind === "element" && !shown(anchor.element)) anchor = { kind: "home" };
    if (ready && !pressing && anchor.kind === "home" && (seat !== before || place !== placeBefore)) void walk({ kind: "home" });
    else stand();
    draw();
    watchView();
  }

  /**
   * Watches the body and the main part of this page. In a window higher than the page the body keeps
   * its height when a tab or a fold moves the content; the main part does not.
   */
  function observe(): void {
    if (!observer) return;
    observer.disconnect();
    observer.observe(document.body);
    const main = document.querySelector("main");
    if (main) observer.observe(main);
  }

  /** The spot behind the headline of the page, or his home when nothing is free there. */
  function headline(): Anchor {
    const title = document.querySelector<HTMLElement>("main h1");
    const box = title ? elementBox(title, "after") : null;
    if (!title || !box || outOfView(box)) return { kind: "home" };
    return covered({ x: box.x, y: box.y, w: box.size, h: box.size }) > 0 ? { kind: "home" } : { kind: "element", element: title, how: "after" };
  }

  /** A page arrived. The first one of this mount: he is in his seat. Later: he walks there from where he is. */
  function routeChanged(): void {
    if (!parts) return;
    observe();
    // The box it showed belongs to the last page.
    spotlight(null);
    window.clearTimeout(returnTimer);
    // The user went somewhere else while Checky was on his way to a control: that press is off, and
    // so is the line for its arrival.
    const cancelled = pressing;
    pressCount += 1;
    pressing = false;
    const here = cancelled ? null : arrival;
    arrival = null;
    calmDown(false);
    strollX = 0;
    away = false;
    outSince = 0;
    played = null;
    findHome();
    if (held) {
      // The drag goes on, but his bubble and origin belong to the previous page.
      override = null;
      cycleOf = "";
      fullOpen = false;
      origin = { kind: "home" };
      return;
    }
    if (link.desk) {
      anchor = { kind: "desk" };
      stand();
      return;
    }
    if (link.page.visit === 0) {
      anchor = { kind: "home" };
      if (link.page.first && !greeted) {
        greeted = true;
        greeting = true;
        override = { mood: "waving", once: true, over: false };
        if (ready) say(pick(greetingMoment(new Date().getHours())));
      }
      stand();
      draw();
      watchView();
      return;
    }
    override = null;
    cycleOf = "";
    fullOpen = false;
    // He led here: he stands behind the headline of the page, so his line points at something.
    const to: Anchor = here ? headline() : { kind: "home" };
    // No look at the scroll here: Next may not have reset it yet, and a seat that only seems away made
    // him jump (to the dock, then back). The walk reads its goal on every frame; the view check after it decides.
    const visit = link.page.visit;
    void walk(to).then(() => {
      if (link.page.visit !== visit) return;
      if (here) say(pick("arrive"), { mark: here.mark });
    });
  }

  // ---- bubbles -----------------------------------------------------------------------------------

  /** The thing he points at: the box he stands in or on. A bubble keeps clear of it. */
  function pointsAt(): DOMRect | null {
    if (away) return null;
    let element: Element | null = null;
    if (anchor.kind === "element") element = anchor.how === "fill" ? anchor.element.parentElement : anchor.element;
    if (!element || !shown(element)) return null;
    // Behind a headline he points at its text: the box of the heading reaches under him.
    const box = anchor.kind === "element" && anchor.how === "after" ? textOf(element).getBoundingClientRect() : element.getBoundingClientRect();
    return box.width * box.height > 0.5 * root().clientWidth * root().clientHeight ? null : box;
  }

  /**
   * Places the open bubble next to him: toward the side of the window that is free, clear of him, of
   * the thing he points at and of his open board, and always inside the window, EDGE pixels from each side.
   */
  function placeBubble(): void {
    if (!parts || !bubble) return;
    const figure = parts.figure.getBoundingClientRect();
    const w = bubble.offsetWidth;
    const h = bubble.offsetHeight;
    const vh = root().clientHeight;
    const pad = EDGE;
    const gap = 12;
    const atHome = anchor.kind === "home" && !place && !held && !walking;
    // A line he says unasked must not hide the navigation chips right below his seat: it goes beside him,
    // into the free part of the logo row, when that part is wide enough (not on a phone).
    if (atHome && bubble.classList.contains("checky-say")) {
      const beside = { x: figure.right + gap, y: figure.top + figure.height / 2 - h / 2, w, h };
      if (beside.y >= pad && beside.x <= maxLeft(w) && covered(beside) === 0) {
        setSide("right", beside.x, beside.y, figure);
        return;
      }
    }
    // The chat in his seat (top left) opens below him and to the right, over the start of the page.
    if (atHome && figure.bottom + gap + h + pad <= vh) {
      setSide("bottom", clamp(figure.left - 6, pad, maxLeft(w)), figure.bottom + gap, figure);
      return;
    }
    const cx = figure.left + figure.width / 2;
    const cy = figure.top + figure.height / 2;
    const avoid = pointsAt();
    // The bar holds the navigation and the theme switch: a bubble over it hides what the user reaches for.
    const bar = document.querySelector("header")?.getBoundingClientRect() ?? null;
    // He stands inside the thing he points at (a callout): the bubble goes beyond its edge, not only his.
    const inside = avoid !== null && cx >= avoid.left && cx <= avoid.right && cy >= avoid.top && cy <= avoid.bottom;
    const block = inside && avoid ? avoid : figure;
    const alongX = clamp(figure.left - 6, pad, maxLeft(w));
    const alongY = clamp(cy - h / 2, pad, vh - h - pad);
    const options = [
      { side: "top", x: alongX, y: block.top - gap - h },
      { side: "bottom", x: alongX, y: block.bottom + gap },
      { side: "top", x: alongX, y: figure.top - gap - h },
      { side: "bottom", x: alongX, y: figure.bottom + gap },
      { side: "left", x: figure.left - gap - w, y: alongY },
      { side: "right", x: figure.right + gap, y: alongY },
      { side: "left", x: block.left - gap - w, y: alongY },
      { side: "right", x: block.right + gap, y: alongY },
    ];
    let best = options[0];
    let bestCost = Number.POSITIVE_INFINITY;
    options.forEach((option, order) => {
      option.x = clamp(option.x, pad, maxLeft(w));
      option.y = clamp(option.y, pad, vh - h - pad);
      const rect = { x: option.x, y: option.y, w, h };
      const reach = Math.hypot(Math.max(rect.x - cx, 0, cx - rect.x - w), Math.max(rect.y - cy, 0, cy - rect.y - h));
      // The bubble is his: it hangs at him, one gap away. Beyond a tall box, or pushed by the window into a
      // corner, it is far from him (docs/adr/0344). Each pixel beyond the gap weighs twice a row of the
      // bubble, so being at him beats keeping the box he stands in clear.
      const away = Math.max(0, Math.max(rect.x - figure.right, figure.left - rect.x - w, rect.y - figure.bottom, figure.top - rect.y - h) - gap);
      // In square pixels: over him counts most, then the thing he points at and the bar, then page content.
      // His weight beats a whole bubble of content: a wide bubble (phone) must never lie on him.
      const cost = overlap(rect, figure) * 400 + away * w * 2 + overlap(rect, avoid) + overlap(rect, bar) + covered(rect) * w * h * 0.5 + reach * 40 + order;
      if (cost < bestCost) {
        best = option;
        bestCost = cost;
      }
    });
    if (!best) return;
    setSide(best.side, best.x, best.y, figure);
  }

  /** Puts the bubble at a point of the window (inside it) on one side of him, with its tail toward him. */
  function setSide(side: string, left: number, top: number, figure: DOMRect): void {
    if (!bubble) return;
    const w = bubble.offsetWidth;
    const h = bubble.offsetHeight;
    const x = Math.round(clamp(left, EDGE, maxLeft(w)));
    const y = Math.round(clamp(top, EDGE, root().clientHeight - h - EDGE));
    bubble.style.left = `${x - figure.left}px`;
    bubble.style.top = `${y - figure.top}px`;
    bubbleAt = { dx: x - figure.left, dy: y - figure.top };
    const cx = figure.left + figure.width / 2;
    const cy = figure.top + figure.height / 2;
    const tail = side === "top" || side === "bottom" ? clamp(cx - x - 6, 14, w - 26) : clamp(cy - y - 6, 14, h - 26);
    bubble.style.setProperty("--checky-tail", `${tail}px`);
    bubble.dataset.side = side;
  }

  /** The bubble goes with him while he walks or is held (his corner is at x, y), and stays inside the window. */
  function carryBubble(x: number, y: number): void {
    if (!bubble || !bubbleAt) return;
    bubble.style.left = `${clamp(x + bubbleAt.dx, EDGE, maxLeft(bubble.offsetWidth)) - x}px`;
    bubble.style.top = `${clamp(y + bubbleAt.dy, EDGE, root().clientHeight - bubble.offsetHeight - EDGE) - y}px`;
  }

  /** He moved without a walk (a box he stands at moved, or the hand): the bubble goes along, inside the window. */
  function keepBubble(): void {
    if (!parts || !bubble) return;
    const figure = parts.figure.getBoundingClientRect();
    carryBubble(figure.left, figure.top);
    // Clamped at a window edge, the bubble can end up on top of him. Move it to another side.
    if (held && bubble.classList.contains("checky-full")) return;
    const now = bubble.getBoundingClientRect();
    if (overlap({ x: now.left, y: now.top, w: now.width, h: now.height }, figure) > 0) placeBubble();
  }

  /** A bubble that grows or shrinks (a chat with a new message) is placed again, so it never leaves the window. */
  let bubbleObserver: ResizeObserver | null = null;

  function setBubble(element: HTMLElement | null): void {
    if (element === bubble) return;
    bubbleObserver?.disconnect();
    bubble = element;
    if (element) {
      calmDown();
      bubbleObserver ??= new ResizeObserver(() => {
        if (held || walking) keepBubble();
        else placeBubble();
      });
      bubbleObserver.observe(element);
    }
    placeBubble();
  }

  // ---- spotlight ---------------------------------------------------------------------------------

  /**
   * A ring around a box and the rest of the page dimmed: one frame in document coordinates under his
   * layer, with a large shadow. It takes no pointer events, so the page stays usable.
   */
  function spotlight(next: HTMLElement | null): void {
    const element = next && shown(next) ? next : null;
    if (element === spotTarget) return;
    const wasOn = spotTarget !== null;
    spotTarget = element;
    if (element) calmDown();
    if (!element) {
      spot?.removeAttribute("data-on");
      return;
    }
    if (!spot) {
      spot = document.createElement("div");
      spot.className = "checky-spot";
      spot.setAttribute("aria-hidden", "true");
      document.body.appendChild(spot);
    }
    // From dark: the frame appears at the box and fades in. From another box: it glides over.
    if (!wasOn) spot.style.transition = "none";
    spotAt = "";
    placeSpot();
    if (!wasOn) {
      void spot.offsetWidth;
      spot.style.transition = "";
    }
    spot.setAttribute("data-on", "");
    follow();
  }

  /** Puts the frame on its box. Says whether it moved. */
  function placeSpot(): boolean {
    if (!spot || !spotTarget) return false;
    if (!shown(spotTarget)) {
      spotlight(null);
      return false;
    }
    const key = frameKey(spotTarget);
    if (key === spotAt) return false;
    spotAt = key;
    frameAround(spot, spotTarget);
    return true;
  }

  /** The room between a box and the ring around it. */
  const RING = 6;

  /** Where the ring around a box is, in document coordinates. */
  function frameBox(element: HTMLElement): { left: number; top: number; width: number; height: number } {
    const box = visiblePart(element);
    const high = Math.max(box.bottom - box.top, 0);
    // A box as wide as the window (the hero): the ring stays inside it, or the page would scroll sideways.
    const from = Math.max(box.left - RING, 0);
    const to = Math.min(box.right + RING, root().clientWidth);
    return { left: Math.round(from + window.scrollX), top: Math.round(box.top + window.scrollY - RING), width: Math.round(Math.max(to - from, 0)), height: Math.round(high) + RING * 2 };
  }

  function frameKey(element: HTMLElement): string {
    const { left, top, width, height } = frameBox(element);
    return `${left} ${top} ${width} ${height}`;
  }

  function frameAround(frameElement: HTMLElement, around: HTMLElement): void {
    const { left, top, width, height } = frameBox(around);
    const style = frameElement.style;
    style.left = `${left}px`;
    style.top = `${top}px`;
    style.width = `${width}px`;
    style.height = `${height}px`;
    style.borderRadius = `${(parseFloat(getComputedStyle(around).borderTopLeftRadius) || 0) + RING}px`;
  }

  /**
   * Marks the drop target with a dashed ring and its name. The page is not dimmed, so the other boxes stay
   * readable. No ring during a tour or outside a repository, where a drop does nothing.
   */
  function aim(next: HTMLElement | null): void {
    const element = next && shown(next) && !touring && link.page.repo !== null ? next : null;
    if (element === ringTarget) {
      placeRing();
      return;
    }
    const wasOn = ringTarget !== null;
    ringTarget = element;
    if (!element) {
      ring?.removeAttribute("data-on");
      return;
    }
    if (!ring) {
      ring = document.createElement("div");
      ring.className = "checky-aim";
      ring.setAttribute("aria-hidden", "true");
      ring.appendChild(document.createElement("span"));
      document.body.appendChild(ring);
    }
    const title = boxTitle(element);
    if (ring.firstElementChild) ring.firstElementChild.textContent = title ? `Explain "${title}"` : "Explain this";
    if (!wasOn) ring.style.transition = "none";
    ringAt = "";
    placeRing();
    if (!wasOn) {
      void ring.offsetWidth;
      ring.style.transition = "";
    }
    ring.setAttribute("data-on", "");
    follow();
  }

  /** Moves the ring to its box. The label stays inside the window when the top edge is scrolled out. */
  function placeRing(): boolean {
    if (!ring || !ringTarget) return false;
    if (!shown(ringTarget)) {
      aim(null);
      return false;
    }
    const label = Math.round(Math.max(-RING * 2, EDGE + RING - visiblePart(ringTarget).top));
    const key = `${frameKey(ringTarget)} ${label}`;
    if (key === ringAt) return false;
    ringAt = key;
    frameAround(ring, ringTarget);
    ring.style.setProperty("--checky-aim-label", `${label}px`);
    return true;
  }

  function openBubble(scene?: BubbleScene, options: { focus?: boolean } = {}): void {
    // The chat is in the desk while it is open.
    if (!parts || link.desk) return;
    calmDown();
    // Called while his seat or box is out of the window: he comes to the corner seat first.
    if (!walking && !held && !away) {
      const place = target(anchor, true);
      if (!place.fixed && outOfView(place.box)) {
        away = true;
        stand();
        effect("pop");
      }
    }
    fullOpen = true;
    link.openFull(scene, options.focus === true);
  }

  function closeBubble(): void {
    fullOpen = false;
    link.closeFull();
    watchView();
  }

  // ---- React side --------------------------------------------------------------------------------

  function mount(figure: HTMLElement | null): void {
    if (!figure) {
      unmount();
      return;
    }
    const button = figure.querySelector<HTMLButtonElement>(".checky-btn");
    const body = figure.querySelector<HTMLElement>(".checky-body");
    const face = figure.querySelector<HTMLElement>(".checky-face");
    const images = figure.querySelectorAll<HTMLImageElement>(".checky-img");
    const [one, two] = images;
    if (!button || !body || !face || !one || !two) return;
    parts = { figure, button, body, face, images: [one, two] };
    body.addEventListener("animationend", onEffectEnd);
    window.addEventListener("resize", relayout);
    // Capture: a scroll inside a box (the row of tabs, a table) does not bubble, and he may stand there.
    window.addEventListener("scroll", onScroll, { passive: true, capture: true });
    observer = new ResizeObserver(relayout);
    observe();
    // The drawings of the places hide at once, not when his drawing has loaded: never two Checkys.
    root().dataset.checky = "on";
    root().style.setProperty("--checky-vw", `${root().clientWidth}px`);
  }

  function unmount(): void {
    stopWalk();
    endStroll?.();
    for (const timer of [sayTimer, cycleTimer, viewTimer, returnTimer, glanceTimer]) window.clearTimeout(timer);
    viewTimer = 0;
    cycleOf = "";
    cancelAnimationFrame(followFrame);
    followFrame = 0;
    observer?.disconnect();
    observer = null;
    bubbleObserver?.disconnect();
    window.removeEventListener("resize", relayout);
    window.removeEventListener("scroll", onScroll, { capture: true });
    parts?.body.removeEventListener("animationend", onEffectEnd);
    spot?.remove();
    spot = null;
    spotTarget = null;
    ring?.remove();
    ring = null;
    ringTarget = null;
    delete root().dataset.checkyHeld;
    // Without him the places show their own drawings again.
    delete root().dataset.checky;
    parts = null;
  }

  /**
   * His desk opened or closed (docs/adr/0320). Open: whatever he did ends, and he glides into its seat and
   * grows to its size while the desk slides in. Closed: he glides back home. Without motion he is put
   * there, and follow() keeps him on the seat until the desk has stopped moving.
   */
  function deskChanged(open: boolean): void {
    if (!parts) return;
    window.clearTimeout(returnTimer);
    // A press on its way is off.
    pressCount += 1;
    pressing = false;
    letGo();
    effect(null);
    outSince = 0;
    if (open) {
      away = false;
      void walk({ kind: "desk" }, { maxMs: DESK_MS, hop: false }).then(() => follow());
    } else {
      away = outOfView(target({ kind: "home" }, true).box);
      void walk({ kind: "home" }, { maxMs: DESK_MS }).then(() => follow());
    }
    follow();
  }

  function sync(next: StageLink): void {
    const changed = next.asking !== link.asking || next.checking !== link.checking;
    const desk = next.desk !== link.desk;
    link = next;
    if (desk) deskChanged(next.desk);
    if (!changed) return;
    calmDown(false);
    // A question has the drawing from its start: what a reaction showed before is over.
    if (next.asking || next.checking) override = null;
    draw();
  }

  const api: CheckyApi = {
    element: () => parts?.button ?? null,
    page: () => link.page,
    info: () => link.info,
    placeMood,
    busy: () => walking || pressing || held,
    held: () => held,
    asking: thinking,
    bubbleOpen: () => fullOpen,
    touring: () => touring,
    atDesk: () => link.desk,
    still,
    say,
    sayMoment,
    openBubble,
    closeBubble,
    sceneLine: (text, mark) => {
      if (fullOpen) link.sceneLine(text, mark);
    },
    setMood,
    walkTo,
    press: (control) => press(control),
    settled,
    hold,
    park,
    land: (spot, options) => landAt(toAnchor(spot, options)),
    putBack,
    aim,
    effect,
    spotlight,
    onDrop: (listener) => {
      dropListeners.add(listener);
      return () => {
        dropListeners.delete(listener);
      };
    },
    dropped: (box) => {
      for (const listener of Array.from(dropListeners)) listener(box);
      return dropListeners.size > 0;
    },
    pressing: () => pressing,
    idle,
    look,
    stroll,
    strollRoom: seatRoom,
    strolled: () => strollX,
  };

  return {
    api,
    mount,
    sync,
    routeChanged,
    setBubble,
    placeBubble,
    pick,
    press,
    lead,
    leads,
    /** His seat in the desk changed (the phone switched between chat and answer): he goes there. */
    deskMoved: () => {
      if (!parts || !link.desk || walking) return;
      void walk({ kind: "desk" }, { maxMs: GLIDE_MS, hop: false }).then(() => follow());
      follow();
    },
    ready: () => ready,
    /** The tour shows a stop or walks between them: no small actions of his own meanwhile. */
    touring: (active: boolean) => {
      if (active === touring) return;
      touring = active;
      if (active) calmDown();
    },
    /** The tour shows a stop now, for a reply that comes late. Never called while React renders. */
    toursNow: () => touring,
    /** Whether a full answer should stay in the chat instead of opening the desk. */
    deskWaits: () => deskWaits,
    /** Resolves once he is no longer dragged. */
    putDown: async () => {
      while (held) await sleep(HELD_MS);
    },
    letDeskWait: (wait: boolean) => {
      deskWaits = wait;
    },
    /** The time of an event. Never called while React renders. */
    now: () => Date.now(),
    count: () => {
      sayCount += 1;
      return sayCount;
    },
  };
}

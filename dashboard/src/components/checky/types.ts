// The seam between the companion and its parts (life, drag, tour). The companion implements CheckyApi;
// the parts only call it. Types only.

import type { CheckyView } from "@/lib/checkyGuide";
import type { LineMoment } from "@/lib/checkyLines";
import type { CheckyInfo } from "@/lib/checkyTypes";
import type { MascotMood } from "@/lib/mascot";

export interface SayOptions {
  /** How Checky knows it: MARK_BOARD or MARK_MODEL. Character lines carry none. */
  mark?: string;
  /** Milliseconds until the small bubble hides. Default 3500. 0: it stays until the next line. */
  ms?: number;
}

export interface BubbleChip {
  id: string;
  label: string;
  /** Full text when the label is cut. */
  title?: string;
  run: () => void;
}

/** What the full bubble shows instead of its usual content, for example a stop of the tour. */
export interface BubbleScene {
  text: string;
  mark?: string;
  chips: BubbleChip[];
  /** false hides the question field for this scene. */
  field?: boolean;
}

/**
 * Where Checky can stand: an element, his home seat (next to the logo, or the top left corner of the
 * window when the bar is scrolled away), or a free point (top left corner of Checky in window coordinates).
 */
export type CheckySpot = HTMLElement | "home" | { x: number; y: number };

export interface SpotOptions {
  /** Stand inside the top right corner of the element instead of filling it like a perch. */
  corner?: boolean;
}

/** The page Checky is on. A new object on every route change, so effects can depend on `visit`. */
export interface CheckyPage {
  pathname: string;
  repo: string | null;
  view: CheckyView;
  /** Counts up on every route change. */
  visit: number;
  /** The first page of this browser session: the greeting has the word, and there is no walk. */
  first: boolean;
  /** Checky pressed the control that led here (a lead or the tour), so he speaks for himself on arrival. */
  led: boolean;
}

export interface CheckyApi {
  /** Checky's own element (the button), or null before the first paint. */
  element(): HTMLElement | null;
  page(): CheckyPage;
  /** The answer of GET /api/<repo>/checky for this page, or null (start page, not loaded yet). */
  info(): CheckyInfo | null;
  /** The mood the page gives him (data-checky-mood of its place), or null without a place. */
  placeMood(): MascotMood | null;
  /** He walks, presses or is held. */
  busy(): boolean;
  /** A drag holds him. */
  held(): boolean;
  /** A question is running, or he looks at a box he was dropped on. */
  asking(): boolean;
  bubbleOpen(): boolean;
  /** The tour is running. A drop then only moves him. */
  touring(): boolean;
  /** His desk is open (docs/adr/0320): he sits in its header, and the chat is there. */
  atDesk(): boolean;
  /** No motion: phone width or prefers-reduced-motion. */
  still(): boolean;

  /** Says a line in the small bubble. Does nothing for an empty text. */
  say(text: string, options?: SayOptions): void;
  /** Says the character line of a moment, never the same twice in a row. Returns what he said. */
  sayMoment(moment: LineMoment, options?: SayOptions): string;
  /** Opens the full bubble, with a scene or with its usual content. `focus` moves the focus into it. */
  openBubble(scene?: BubbleScene, options?: { focus?: boolean }): void;
  closeBubble(): void;
  /**
   * Changes the line of the scene that is open (a stop of the tour), in place: the focus stays where it is.
   * Does nothing when no scene is open.
   */
  sceneLine(text: string, mark?: string): void;

  /**
   * Shows a drawing. null: back to the mood of his place. `once`: the drawing plays one cycle
   * (2.4 s) and then he is back in the mood of his place.
   */
  setMood(mood: MascotMood | null, options?: { once?: boolean }): void;
  /**
   * Walks to a spot and stands there. Resolves on arrival, or when another motion takes over. The spot he
   * stands at already: nothing happens. The spot he walks to already: the running walk's promise.
   */
  walkTo(spot: CheckySpot, options?: SpotOptions): Promise<void>;
  /** Walks to a control, hops on it, the control flashes, then its real click() is called. */
  press(control: HTMLElement): Promise<void>;
  /** Resolves when he stands: no walk and no press is running. After a route change: when he arrived. */
  settled(): Promise<void>;
  /** While dragged: puts him at a point (top left corner, window coordinates). null lets go. */
  hold(point: { x: number; y: number } | null): void;
  /** Puts him at a spot without a walk. He stays there until the next page. */
  park(spot: CheckySpot, options?: SpotOptions): void;
  /** Ends a drag with a short glide to a spot (no glide with reduced motion). He stays there until the next page. */
  land(spot: CheckySpot, options?: SpotOptions): Promise<void>;
  /** Cancels a drag: he glides back to where he was picked up. */
  putBack(): Promise<void>;
  /** Shows the dashed ring with the name of the drop target. null hides it. No ring where a drop does nothing. */
  aim(target: HTMLElement | null): void;
  /** A short motion of his body ("sway": he shifts his weight). null stops "wiggle". No effect when still() is true. */
  effect(name: "wiggle" | "squash" | "hop" | "pop" | "sway" | null): void;
  /**
   * A ring around the element and the rest of the page dimmed. It follows scroll and resize. null clears it;
   * a route change clears it too.
   */
  spotlight(target: HTMLElement | null): void;
  /**
   * Called after a drag ends, with the box under his centre (BOX_SELECTOR) or null. He stands at that box
   * already. Returns the unsubscribe.
   */
  onDrop(listener: (box: HTMLElement | null) => void): () => void;
  /** The drag tells the onDrop listeners. Only useCheckyDrag calls it. Returns whether anyone listens. */
  dropped(box: HTMLElement | null): boolean;
  /** He walks to a control to press it, or presses it. A drag waits for that; it may interrupt a plain walk. */
  pressing(): boolean;

  /**
   * Whether he is free for a small action of his own (docs/adr/0306), and which: "seat" (he may stroll in
   * the bar), "spot" (he stays on his spot), "small" (a phone: looks only). null while anything real
   * happens (a walk, a press, a drag, a bubble, a question, the tour, the spotlight) and without motion.
   */
  idle(): "seat" | "spot" | "small" | null;
  /**
   * A look of his own: another drawing for `ms` (null: his usual one), and with `flip` the other side
   * ("other": he turns round). He stays where he is; anything real ends it.
   */
  look(mood: MascotMood | null, options?: { flip?: boolean | "other"; ms?: number }): void;
  /**
   * Strolls slowly to `dx` pixels right of his seat in the bar (0: back), as far as the bar is free. His
   * anchor stays the seat. Resolves on arrival, or where something real stopped him.
   */
  stroll(dx: number): Promise<void>;
  /** How far he may stroll right of his seat now, in pixels. 0 when he is not in his seat. */
  strollRoom(): number;
  /** How far right of his seat he stands now, in pixels. */
  strolled(): number;
}

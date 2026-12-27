import { useEffect, useEffectEvent, useState } from "react";

import { boxTitle, findBoxes } from "@/lib/checkyBoxes";
import { homeOf, pickNotable, seeBox } from "@/lib/checkyNotice";

import { askDeep } from "./explainBox";
import { SAY_MS } from "./stage";
import type { CheckyApi, CheckyPage } from "./types";

/** He looks around this long after he arrived before he walks to what he noticed. */
const LOOK_MS = 1200;
/** He waits with his "!" this long for a click; then it goes and he walks home. */
const HINT_MS = 45_000;
/** How often he checks, while he waits there, whether someone else took him over. */
const WATCH_MS = 250;
/** Room below the top edge of a box he walks to unasked: his figure in its corner must be in the window. */
const ROOM_BELOW = 80;
/** The longest a smooth scroll to the box is waited for (a browser without "scrollend"). */
const SCROLL_MS = 900;
/** Pixels a pointer moves before a press on him is a drag (useCheckyDrag). */
const DRAG_AFTER = 6;
/** Room above a box he scrolls to: the top bar and his line. */
const ROOM_ABOVE = 160;
const KEY = "checky:noticed:";

/** The pages noticed in this tab, for a browser that keeps no session storage. */
const noticedHere = new Set<string>();

function wasNoticed(path: string): boolean {
  if (noticedHere.has(path)) return true;
  try {
    return window.sessionStorage.getItem(KEY + path) !== null;
  } catch {
    return false;
  }
}

/** Marks a page as noticed: also when Checky led the reader to a box there, so he does not walk off to another. */
export function remember(path: string): void {
  noticedHere.add(path);
  try {
    window.sessionStorage.setItem(KEY + path, "1");
  } catch {
    // no storage: the set above keeps it until the tab reloads
  }
}

const boardOpen = () => document.querySelector("[data-checky-board][data-open]") !== null;

/** The top edge of a box is out of the window, or too low for him to stand in its corner. */
const outOfWindow = (top: number) => top < 0 || top + ROOM_BELOW > window.innerHeight;

/** Resolves when a smooth scroll of the page ends, at the latest after SCROLL_MS. */
function scrollEnd(): Promise<void> {
  return new Promise((resolve) => {
    const done = () => {
      window.removeEventListener("scrollend", done);
      window.clearTimeout(timer);
      resolve();
    };
    const timer = window.setTimeout(done, SCROLL_MS);
    window.addEventListener("scrollend", done);
  });
}

/**
 * Checky reacts to a page by himself (docs/adr/0302): once per page of a tab session, after he arrived, he
 * walks to the most notable box and waits there with a "!" (the hint), quietly: no spotlight, no line, no
 * focus change. He stands at the card or row that carries the mark. A click on him then shows it as a drop
 * on the box does: the spotlight, the sentence read from the box, why it stands out and what is behind it
 * from the sources of the box (docs/adr/0324, asked when he picks the box), and "Questions about this?". Never on the greeting, and never while a tour, a walk, a drag, his bubble, his
 * board or a question has him. Returns whether the "!" shows.
 */
export function useCheckyNotice(api: CheckyApi, page: CheckyPage, touring: boolean): boolean {
  const taken = useEffectEvent(() => touring || api.busy() || api.asking() || api.bubbleOpen() || boardOpen());
  // While he waits with the "!" a plain walk is no reason to end it: he glides to the corner seat and
  // back when the user scrolls his box away and back.
  const takenWhileHint = useEffectEvent(() => touring || api.pressing() || api.asking() || api.bubbleOpen() || boardOpen());
  const { visit, first, led, pathname, repo } = page;
  /** The visit the "!" belongs to: a route change hides it in the same render. */
  const [hintOn, setHintOn] = useState<number | null>(null);

  useEffect(() => {
    if (first || repo === null || wasNoticed(pathname)) return;
    let state: "wait" | "walk" | "hint" | "done" = "wait";
    let timer = 0;
    let watch = 0;
    let gone = false;
    let box: HTMLElement | null = null;
    let line = "";
    let down: { x: number; y: number } | null = null;

    const finish = () => {
      if (state === "hint") setHintOn(null);
      state = "done";
      window.clearTimeout(timer);
      window.clearInterval(watch);
    };

    /** He waits where he stands with the "!" until a click, someone else takes him, or HINT_MS. */
    const hint = (target: HTMLElement, walked: boolean) => {
      remember(pathname);
      state = "hint";
      setHintOn(visit);
      const until = performance.now() + HINT_MS;
      watch = window.setInterval(() => {
        // Wait for the drag to end: a drop clears the "!" (onDrop below), Escape keeps it.
        if (state !== "hint" || api.held()) return;
        // A press, a tour, a question, his bubble or his board has him now: the "!" goes, he stays.
        if (takenWhileHint()) {
          finish();
          return;
        }
        // The pointer on him: he does not walk away from under it.
        if (target.isConnected && (performance.now() < until || api.element()?.matches(":hover"))) return;
        finish();
        if (walked) void api.walkTo("home");
      }, WATCH_MS);
    };

    const look = (waited = 0) => {
      if (state !== "wait") return;
      if (document.hidden || taken()) {
        finish();
        return;
      }
      // A line of his own is still in his small bubble (the mood lead of the briefing): it is read to its
      // end first, so no bubble goes along to the box.
      if (document.querySelector(".checky-figure .checky-say") && waited < SAY_MS) {
        timer = window.setTimeout(() => look(waited + WATCH_MS), WATCH_MS);
        return;
      }
      const boxes = findBoxes();
      const notable = pickNotable(boxes.map((element) => seeBox(element, boxTitle(element), boxTitle)));
      // The card or row that carries the mark, not the row of cards around it (docs/adr/0324).
      const target = notable ? (homeOf(notable.mark) ?? boxes[notable.index]) : undefined;
      // Nothing calls for attention: he stays quiet, no filler line.
      if (!notable || !target) {
        finish();
        return;
      }
      box = target;
      line = notable.line;
      // What stands behind the mark, asked now from the sources of the box, so a click on him has it at
      // once (the drop flow asks again and shares this request).
      askDeep(target, "notice", line);
      // Unasked he does not scroll the page. A box out of the window: he waits with the "!" where he is,
      // and the click scrolls to it.
      if (outOfWindow(target.getBoundingClientRect().top)) {
        hint(target, false);
        return;
      }
      state = "walk";
      void api.walkTo(target, { corner: true }).then(() => {
        if (state !== "walk") return;
        // Someone took him on the way: what he noticed waits for the next visit.
        if (taken() || !target.isConnected) {
          finish();
          return;
        }
        hint(target, true);
      });
    };

    // Input while he looks around: the user reads or acts, so he does not pull the page away.
    const onInput = () => {
      if (state === "wait") finish();
    };
    const onDown = (event: PointerEvent) => {
      const me = api.element();
      down = me && event.target instanceof Node && me.contains(event.target) ? { x: event.clientX, y: event.clientY } : null;
      onInput();
    };
    // A click on him (or Enter or Space on his button) while the "!" shows asks about the box: the
    // spotlight comes at once, and the drop flow of the companion says what he noticed, what the box means,
    // and offers "Questions about this?" with the box as the About chip. In the capture phase of the
    // window, before his own click opens the usual bubble.
    const onClick = (event: MouseEvent) => {
      if (state !== "hint" || !box || event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      const me = api.element();
      if (!me || !(event.target instanceof Node) || !me.contains(event.target)) return;
      // The click that ends a drag is no click (a key gives detail 0 and no position).
      if (event.detail > 0 && down && Math.hypot(event.clientX - down.x, event.clientY - down.y) > DRAG_AFTER) return;
      event.preventDefault();
      event.stopPropagation();
      const target = box;
      finish();
      if (!target.isConnected) return;
      // Asked now: a box out of the window comes into view. The bubble opens once the page stands, as it
      // is placed where he stands then.
      const top = target.getBoundingClientRect().top;
      let scrolled: Promise<void> = Promise.resolve();
      if (outOfWindow(top)) {
        const smooth = !api.still();
        window.scrollTo({ top: Math.max(0, window.scrollY + top - ROOM_ABOVE), behavior: smooth ? "smooth" : "auto" });
        if (smooth) scrolled = scrollEnd();
      }
      api.spotlight(target);
      // He stands at the box already, or walks there now.
      void Promise.all([api.walkTo(target, { corner: true }), scrolled]).then(() => {
        if (gone || !target.isConnected || api.busy()) {
          if (!gone) api.spotlight(null);
          return;
        }
        // The drop flow reads it at once: the chat repeats what he noticed, then what the box means.
        target.dataset.checkyNoticed = line;
        api.dropped(target);
        delete target.dataset.checkyNoticed;
      });
    };

    // A quick drag can start and end between two ticks of the interval above. The "!" would then stay, and a
    // click on him would jump back to this box.
    const offDrop = api.onDrop(() => {
      if (state === "hint") finish();
    });

    const passive = { passive: true, capture: true } as const;
    window.addEventListener("pointerdown", onDown, passive);
    window.addEventListener("keydown", onInput, passive);
    window.addEventListener("wheel", onInput, passive);
    window.addEventListener("touchmove", onInput, passive);
    window.addEventListener("click", onClick, true);

    // One microtask later, so his walk of this route change has started; then he looks once he stands.
    void Promise.resolve()
      .then(() => api.settled())
      .then(() => {
        // He led here and says where he is (stage.routeChanged): that line is read to its end first.
        if (state === "wait") timer = window.setTimeout(() => look(), led ? SAY_MS : LOOK_MS);
      });

    return () => {
      gone = true;
      finish();
      offDrop();
      window.removeEventListener("pointerdown", onDown, passive);
      window.removeEventListener("keydown", onInput, passive);
      window.removeEventListener("wheel", onInput, passive);
      window.removeEventListener("touchmove", onInput, passive);
      window.removeEventListener("click", onClick, true);
    };
  }, [api, visit, first, led, pathname, repo]);

  return hintOn === visit;
}

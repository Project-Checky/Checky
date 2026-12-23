import { useCallback, useEffect, useRef } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";

import { edgeScroll, nearestSnap, type SnapPoint } from "@/lib/checkyGuide";

import { BOX_SELECTOR } from "./stage";
import type { CheckyApi } from "./types";

export interface CheckyDrag {
  /** Pointer down on Checky: the start of a click or of a drag. */
  onPointerDown: (event: ReactPointerEvent<HTMLElement>) => void;
  /** Whether the pointer gesture that just ended was a drag, so the click after it is ignored. */
  wasDrag: () => boolean;
}

/** Pixels between pointer down and a move that turn a click into a drag. */
const DRAG_AFTER = 6;
/** Short, because the line covers the name of the box under him. */
const PICKED_UP_MS = 900;
/** How near a drop must be to his seat to land in it. */
const SNAP_WITHIN = 140;
/** The corner seat of the stage, while the bar with his seat is scrolled away. */
const CORNER = { x: 8, y: 8, size: 48 };

function clamp(value: number, max: number): number {
  return Math.max(0, Math.min(value, max));
}

function prevent(event: Event): void {
  event.preventDefault();
}

/**
 * The box at a point: the topmost element there that is not Checky himself (his figure and his bubble),
 * and the nearest box around it. The rings take no pointer events, so they are not found.
 */
function boxAt(x: number, y: number): HTMLElement | null {
  const under = document.elementsFromPoint(x, y).find((element) => !element.closest(".checky-figure"));
  const box = under?.closest<HTMLElement>(BOX_SELECTOR);
  // Only boxes of the page, as in findBoxes: the panels of an answer on his board lie over the spotlight.
  return box?.closest("main") ? box : null;
}

/** His place on this page (docs/adr/0303) as a snap point, if it is visible. */
function placePoints(): SnapPoint<null>[] {
  return Array.from(document.querySelectorAll<HTMLElement>("main [data-checky-perch]"))
    .map((place) => place.getBoundingClientRect())
    .filter((box) => box.width > 0 && box.bottom > 0 && box.top < window.innerHeight)
    .map((box) => ({ x: box.left + box.width / 2, y: box.top + box.height / 2, item: null }));
}

/** His seat as a point to snap to: its centre, or the corner seat while the bar is out of view. */
function seatPoint(): SnapPoint<null> {
  const seat = Array.from(document.querySelectorAll<HTMLElement>("[data-checky-home]")).find((element) => element.getClientRects().length > 0);
  const box = seat?.getBoundingClientRect();
  if (box && box.bottom > 0 && box.top + box.height / 2 > 0) return { x: box.left + box.width / 2, y: box.top + box.height / 2, item: null };
  return { x: CORNER.x + CORNER.size / 2, y: CORNER.y + CORNER.size / 2, item: null };
}

/**
 * Where a drop would land: a box, "home", or null for free space. The box under the pointer wins; his
 * centre is the fallback for the gaps between boxes. Used for both the preview and the drop.
 */
function landingAt(x: number, y: number, centerX: number, centerY: number): HTMLElement | "home" | null {
  // The box that holds his place on this page (the hero of the briefing) puts him home: the user
  // puts him back, and wants no explanation of it (docs/adr/0303).
  const resolve = (box: HTMLElement) => (box.querySelector("[data-checky-perch]") ? "home" : box);
  const under = boxAt(x, y);
  if (under) return resolve(under);
  if (nearestSnap(centerX, centerY, [seatPoint(), ...placePoints()], SNAP_WITHIN)) return "home";
  const beside = boxAt(centerX, centerY);
  return beside ? resolve(beside) : null;
}

/**
 * Dragging Checky with a mouse, pen or finger (docs/adr/0358). The drag starts after 6 px. A ring marks the
 * box under the pointer, and the page scrolls near the window edges. Dropped on a box, he stands in its
 * corner and the onDrop listeners are called; otherwise he snaps home when close, or stays where he is.
 * Escape cancels. Also works with reduced motion, just without the glide and the wiggle.
 */
export function useCheckyDrag(api: CheckyApi): CheckyDrag {
  const dragged = useRef(false);
  // The gesture between pointer down and pointer up: `stop` only removes its listeners, `drop` also lands him.
  const running = useRef<{ stop: () => void; drop: () => void } | null>(null);
  // Ends the wait for the click that follows a drag.
  const forget = useRef<(() => void) | null>(null);

  useEffect(
    () => () => {
      running.current?.stop();
      forget.current?.();
    },
    [],
  );

  const onPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      // Ignore a second finger.
      if (event.button !== 0 || !event.isPrimary) return;
      // A press holds the click of the user (a lead); a plain walk may be interrupted.
      if (api.pressing()) return;
      const checky = api.element() ?? event.currentTarget;
      const start = checky.getBoundingClientRect();
      if (start.width === 0 || start.height === 0) return;
      // A gesture whose pointer up never came.
      running.current?.drop();

      const pointerId = event.pointerId;
      const startX = event.clientX;
      const startY = event.clientY;
      // The grabbed point as a share of his box, so it stays under the pointer when his size changes in the hand.
      const grabX = (startX - start.left) / start.width;
      const grabY = (startY - start.top) / start.height;
      let x = startX;
      let y = startY;
      let dragging = false;
      let frame = 0;
      let lastTime = 0;
      let scrollRest = 0;
      // His seat is at the top edge, so grabbing him there would scroll at once. Wait until the pointer has left the edge.
      let leftTop = false;
      let leftBottom = false;
      const listeners = new AbortController();
      const { signal } = listeners;

      // His top left corner for the pointer at (x, y), kept inside the window. The size without the wiggle.
      const corner = () => {
        const width = checky.offsetWidth;
        const height = checky.offsetHeight;
        const root = document.documentElement;
        return {
          x: clamp(x - grabX * width, root.clientWidth - width),
          y: clamp(y - grabY * height, root.clientHeight - height),
          width,
          height,
        };
      };

      const landing = (at: ReturnType<typeof corner>) => landingAt(x, y, at.x + at.width / 2, at.y + at.height / 2);

      const scrollAtEdge = (seconds: number) => {
        const speed = edgeScroll(y, window.innerHeight);
        if (speed >= 0) leftTop = true;
        if (speed <= 0) leftBottom = true;
        if (speed === 0 || (speed < 0 ? !leftTop : !leftBottom)) {
          scrollRest = 0;
          return;
        }
        // Some browsers round scroll offsets, so slow scrolling would never move. Collect whole pixels instead.
        scrollRest += speed * seconds;
        const by = Math.trunc(scrollRest);
        scrollRest -= by;
        if (by !== 0) window.scrollBy({ top: by, behavior: "instant" });
      };

      // Runs every frame, because the page keeps scrolling while the pointer rests at an edge.
      const tick = (time: number) => {
        // The desk opened and moved him there.
        if (api.atDesk()) {
          drop();
          return;
        }
        frame = requestAnimationFrame(tick);
        scrollAtEdge(lastTime === 0 ? 0 : Math.min((time - lastTime) / 1000, 0.05));
        lastTime = time;
        const at = corner();
        api.hold({ x: at.x, y: at.y });
        const goal = landing(at);
        api.aim(goal instanceof HTMLElement ? goal : null);
      };

      const stop = () => {
        listeners.abort();
        cancelAnimationFrame(frame);
        frame = 0;
        if (running.current === gesture) running.current = null;
      };

      // wasDrag() must still be true for the click that follows the pointer up, so it ends one task
      // after that click, or shortly after the drop when no click follows (a cancelled pointer).
      const waitForClick = () => {
        let after = 0;
        const passed = () => {
          after = window.setTimeout(done, 0);
        };
        const late = window.setTimeout(() => done(), 100);
        const done = () => {
          window.removeEventListener("click", passed, true);
          window.clearTimeout(late);
          window.clearTimeout(after);
          dragged.current = false;
          forget.current = null;
        };
        window.addEventListener("click", passed, true);
        forget.current = done;
      };

      /** Ends the drag without placing him. */
      const release = () => {
        stop();
        try {
          if (checky.hasPointerCapture(pointerId)) checky.releasePointerCapture(pointerId);
        } catch {
          // the pointer is gone already
        }
        api.effect(null);
        api.hold(null);
      };

      const drop = () => {
        if (!dragging) {
          stop();
          return;
        }
        const at = corner();
        const goal = landing(at);
        release();
        waitForClick();
        if (api.atDesk()) return;
        const box = goal instanceof HTMLElement ? goal : null;
        if (box) void api.land(box, { corner: true });
        else if (goal === "home") void api.land("home");
        else {
          api.park({ x: at.x, y: at.y });
          api.effect("squash");
        }
        // On a box the listener explains it, so his "put down" line would only be overwritten. In an
        // open bubble (a chat, a tour stop) the line would replace what the user reads there.
        const quiet = api.bubbleOpen();
        if (!box && !quiet) api.sayMoment("putDown");
        const heard = api.dropped(box);
        if (box && !heard && !quiet) api.sayMoment("putDown");
      };

      /** Escape. The button is still down, so the click to ignore comes later than after a drop. */
      const cancel = () => {
        release();
        void api.putBack();
        const up = new AbortController();
        const ended = (last: PointerEvent) => {
          if (last.pointerId !== pointerId) return;
          up.abort();
          waitForClick();
        };
        window.addEventListener("pointerup", ended, { signal: up.signal });
        window.addEventListener("pointercancel", ended, { signal: up.signal });
        forget.current = () => {
          up.abort();
          dragged.current = false;
          forget.current = null;
        };
      };

      const gesture = { stop, drop };

      const onMove = (move: PointerEvent) => {
        if (move.pointerId !== pointerId) return;
        // The pointerup got lost. Without this he would stick to the mouse.
        if ((move.buttons & 1) === 0) {
          drop();
          return;
        }
        x = move.clientX;
        y = move.clientY;
        if (dragging || Math.hypot(x - startX, y - startY) <= DRAG_AFTER) return;
        dragging = true;
        forget.current?.();
        dragged.current = true;
        try {
          // Keeps the moves coming over a frame of another page and outside the window.
          checky.setPointerCapture(pointerId);
        } catch {
          // the window listeners still follow the pointer
        }
        api.effect("wiggle");
        // Keep the "checking" line, he may be put back with Escape.
        if (!api.bubbleOpen() && !api.asking()) api.sayMoment("pickedUp", { ms: PICKED_UP_MS });
        frame = requestAnimationFrame(tick);
      };

      const onUp = (up: PointerEvent) => {
        if (up.pointerId !== pointerId) return;
        x = up.clientX;
        y = up.clientY;
        drop();
      };

      // A cancelled pointer and a lost capture carry no position: he lands where he was last held.
      const onLost = (lost: PointerEvent) => {
        if (lost.pointerId === pointerId) drop();
      };

      const onKey = (key: KeyboardEvent) => {
        if (key.key !== "Escape" || !dragging) return;
        // The bubble, the tour and the desk listen for Escape too.
        key.preventDefault();
        key.stopImmediatePropagation();
        cancel();
      };

      // After a context menu (ctrl click on a Mac) the pointer up never arrives. A long press on a
      // touch screen also asks for a menu; suppress it there and keep dragging.
      const onMenu = (menu: Event) => {
        if (event.pointerType === "touch") menu.preventDefault();
        else drop();
      };

      window.addEventListener("pointermove", onMove, { signal });
      window.addEventListener("pointerup", onUp, { signal });
      window.addEventListener("pointercancel", onLost, { signal });
      checky.addEventListener(
        "lostpointercapture",
        (lost) => {
          // On touch, the child element under the finger has the capture first. Its loss bubbles up here.
          if (lost.target === checky) onLost(lost);
        },
        { signal },
      );
      window.addEventListener("keydown", onKey, { signal, capture: true });
      window.addEventListener("contextmenu", onMenu, { signal });
      // No text selection and no image drag by the browser while he is held.
      window.addEventListener("selectstart", prevent, { signal });
      window.addEventListener("dragstart", prevent, { signal });
      running.current = gesture;
    },
    [api],
  );

  const wasDrag = useCallback(() => dragged.current, []);

  return { onPointerDown, wasDrag };
}

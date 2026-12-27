import { useRef } from "react";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";

import { boxTitle } from "@/lib/checkyBoxes";

import { BOX_SELECTOR, shown } from "./stage";
import type { CheckyApi } from "./types";

export interface CheckyPick {
  onKeyDown: (event: ReactKeyboardEvent<HTMLElement>) => void;
  onKeyUp: (event: ReactKeyboardEvent<HTMLElement>) => void;
  /** Leaves the selection, on blur or when a pointer grabs him. */
  stop: () => void;
  /** A box is selected but not confirmed yet. Opening the chat now would steal the focus. */
  picking: () => boolean;
}

const STEP: Record<string, 1 | -1> = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 };

/** All drop targets in page order, including nested rows, but not the box that sends him home (docs/adr/0303). */
function reachable(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>(`main :is(${BOX_SELECTOR})`)).filter((box) => shown(box) && !box.querySelector("[data-checky-perch]"));
}

/**
 * Keyboard version of the drag (docs/adr/0358): with Checky focused, the arrow keys move the ring between
 * boxes, Enter or Space drops him, Escape cancels. `announce` passes the box name to screen readers.
 */
export function useCheckyPick(api: CheckyApi, announce: (text: string) => void): CheckyPick {
  const picked = useRef<HTMLElement | null>(null);
  /** Browsers click a button when Space is released. After a drop, that click would open his chat. */
  const swallow = useRef(false);

  const stop = () => {
    if (!picked.current) return;
    picked.current = null;
    api.aim(null);
  };

  const step = (by: 1 | -1) => {
    const boxes = reachable();
    if (boxes.length === 0) return false;
    const at = picked.current ? boxes.indexOf(picked.current) : -1;
    // Start with the first visible box instead of the top of the page.
    const inWindow = boxes.findIndex((box) => box.getBoundingClientRect().bottom > 0);
    const next = at < 0 ? Math.max(inWindow, 0) : (at + by + boxes.length) % boxes.length;
    const box = boxes[next]!;
    picked.current = box;
    box.scrollIntoView({ block: "nearest", behavior: api.still() ? "auto" : "smooth" });
    api.aim(box);
    announce(`${boxTitle(box) || "A box without a name"}, ${next + 1} of ${boxes.length}. Enter to explain, Escape to cancel.`);
    return true;
  };

  const onKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    // The keyup is lost when the chat takes the focus first, so reset on every new press.
    if (!event.repeat) swallow.current = false;
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const by = STEP[event.key];
    if (by) {
      // A drop does nothing outside a repository or during a tour.
      if (api.page().repo === null || api.touring() || api.held() || api.pressing()) return;
      if (step(by)) event.preventDefault();
      return;
    }
    const box = picked.current;
    if (!box) return;
    // The box is gone (page change, filter), so let the key click him as usual.
    if (!shown(box)) {
      stop();
      return;
    }
    if (event.key === "Escape") {
      event.preventDefault();
      event.nativeEvent.stopImmediatePropagation();
      stop();
      return;
    }
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    swallow.current = event.key === " ";
    stop();
    void api.land(box, { corner: true });
    api.dropped(box);
  };

  const onKeyUp = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key !== " " || !swallow.current) return;
    swallow.current = false;
    event.preventDefault();
  };

  const picking = () => picked.current !== null && shown(picked.current);

  return { onKeyDown, onKeyUp, stop, picking };
}

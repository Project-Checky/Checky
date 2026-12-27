import { useCallback, useEffect, useRef } from "react";

import { findBoxes } from "@/lib/checkyBoxes";
import { MOOD_LEADS, pickOf } from "@/lib/checkyLines";
import { isBriefingMood, restingMood } from "@/lib/mascot";
import type { MascotMood } from "@/lib/mascot";

import type { CheckyApi, CheckyPage } from "./types";

export interface CheckyLife {
  /** The pointer came over Checky. */
  onPointerEnter: () => void;
  /** A double click on Checky. */
  onDoubleClick: () => void;
}

/** Without pointer, key or scroll input for this long he falls asleep. */
const IDLE_MS = 120_000;
/** The pointer wakes him from this distance to his box. */
const WAKE_PX = 120;
/** He reacts to the pointer over him at most once in this time. */
const HOVER_GAP_MS = 20_000;
/** How long a line stays in the small bubble (the default of SayOptions.ms). */
const LINE_MS = 3_500;
/** One cycle of a drawing, plus a margin so the companion has ended its own `once` before. */
const CYCLE_MS = 2_400 + 100;
/** A small action of his own comes every 3 to 7 s while nothing real happens (docs/adr/0306). */
const ACT_MIN_MS = 3_000;
const ACT_MAX_MS = 7_000;
/** A stroll goes 60 to 120 px right of his seat, as far as the bar is free. */
const STROLL_FROM_PX = 60;
const STROLL_TO_PX = 120;

/** The pen of components/Mark.tsx: something on this page is marked. */
const hasMark = () => document.querySelector(".mark-line, .mark-ring") !== null;

const between = (min: number, max: number) => min + Math.random() * (max - min);

const DROPPED_KEY = "checky:dropped";

/** Stops the hint about dragging: the user has done it once in this browser. */
export function rememberDrop(): void {
  try {
    window.localStorage.setItem(DROPPED_KEY, "1");
  } catch {
    // no storage: the hint keeps coming
  }
}

function knowsDrop(): boolean {
  try {
    return window.localStorage.getItem(DROPPED_KEY) !== null;
  } catch {
    return true;
  }
}

interface LifeState {
  asleep: boolean;
  /** performance.now() of the last pointer or key input. */
  lastInput: number;
  /** No reaction to the pointer over him before this time. */
  hoverFrom: number;
  /** The drawing he rests in on this page: null is the mood of his place, attentive after a fright. */
  rest: MascotMood | null;
  restTimer: number | undefined;
  lastLead: string | null;
}

/** Sleep and wake, his small actions of his own, hover, petting, the reaction on arrival. It draws nothing itself. */
export function useCheckyLife(api: CheckyApi, page: CheckyPage): CheckyLife {
  // Refs, not state: nothing here is drawn by this hook, so nothing here may cause a render.
  const state = useRef<LifeState>({ asleep: false, lastInput: 0, hoverFrom: 0, rest: null, restTimer: undefined, lastLead: null });

  /** He just spoke: the pointer over him must not replace that line with "Hm?". */
  const hush = useCallback(() => {
    const s = state.current;
    s.hoverFrom = Math.max(s.hoverFrom, performance.now() + LINE_MS);
  }, []);

  /** One cycle of a drawing. `once` ends in the mood of his place, so after a fright this puts him back to attentive. */
  const flash = useCallback(
    (mood: MascotMood) => {
      const s = state.current;
      api.setMood(mood, { once: true });
      window.clearTimeout(s.restTimer);
      if (!s.rest) return;
      s.restTimer = window.setTimeout(() => {
        if (s.rest && !s.asleep && !api.busy() && !api.asking()) api.setMood(s.rest);
      }, CYCLE_MS);
    },
    [api],
  );

  // Sleep after 2 min without input. Any input wakes him with a little start; he speaks when the pointer
  // comes near or on a key.
  useEffect(() => {
    const s = state.current;
    s.lastInput = performance.now();

    const near = (event: PointerEvent) => {
      const box = api.element()?.getBoundingClientRect();
      if (!box) return false;
      const dx = Math.max(box.left - event.clientX, 0, event.clientX - box.right);
      const dy = Math.max(box.top - event.clientY, 0, event.clientY - box.bottom);
      return Math.hypot(dx, dy) <= WAKE_PX;
    };
    const wake = (aloud: boolean) => {
      // A walk, a drag or a question has the drawing now. He stays asleep for the next input.
      if (api.busy() || api.asking()) return;
      s.asleep = false;
      // The little start: a hop and wide eyes for one cycle, then the drawing he rests in.
      flash("attentive");
      api.effect("hop");
      // With the full bubble open the user reads or types there: no line on top of it.
      if (!aloud || api.bubbleOpen()) return;
      api.sayMoment("wake");
      hush();
    };

    const onMove = (event: PointerEvent) => {
      s.lastInput = performance.now();
      if (s.asleep) wake(near(event));
    };
    // A press far from him wakes him without a word, so he is awake before a click makes him lead.
    const onDown = (event: PointerEvent) => {
      s.lastInput = performance.now();
      if (s.asleep) wake(near(event));
    };
    const onKey = () => {
      s.lastInput = performance.now();
      if (s.asleep) wake(true);
    };
    // Who scrolls reads, and is not idle: it wakes him without a word.
    const onScroll = () => {
      s.lastInput = performance.now();
      if (s.asleep) wake(false);
    };

    // One timer, armed again only when it fires: an input only notes its time.
    let timer = 0;
    const check = () => {
      const idle = performance.now() - s.lastInput;
      timer = window.setTimeout(check, idle < IDLE_MS ? IDLE_MS - idle : IDLE_MS);
      if (idle < IDLE_MS || s.asleep || api.busy() || api.asking() || api.bubbleOpen()) return;
      s.asleep = true;
      // Out in the bar he strolls back to his seat first, and sleeps there.
      void api.stroll(0).then(() => {
        if (s.asleep && !api.busy() && !api.asking()) api.setMood("sleepy");
      });
    };
    timer = window.setTimeout(check, IDLE_MS);

    const passive = { passive: true } as const;
    window.addEventListener("pointermove", onMove, passive);
    window.addEventListener("pointerdown", onDown, passive);
    window.addEventListener("keydown", onKey, passive);
    window.addEventListener("wheel", onScroll, passive);
    // Capture: a scroll inside a box does not bubble. A scroll by key or finger has no wheel.
    window.addEventListener("scroll", onScroll, { passive: true, capture: true });
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerdown", onDown);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("wheel", onScroll);
      window.removeEventListener("scroll", onScroll, { capture: true });
    };
  }, [api, flash, hush]);

  // His small actions of his own, so he never stands frozen: every 3 to 7 s he looks around, turns,
  // shifts his weight or hops; in his seat in the bar he also strolls a little and back. Calm, not
  // busy: one action at a time, and none while anything real happens (api.idle).
  useEffect(() => {
    const s = state.current;
    let timer = 0;
    const act = () => {
      timer = window.setTimeout(act, between(ACT_MIN_MS, ACT_MAX_MS));
      if (s.asleep) return;
      const where = api.idle();
      if (!where) return;
      const roll = Math.random();
      if (where === "seat") {
        const out = api.strolled();
        const room = api.strollRoom();
        // In the bar the stroll is his main action. Out there he goes back more often than on, so he
        // stays near his seat; else he strolls on a bit, either way.
        if (out === 0 && roll < 0.6) {
          void api.stroll(Math.min(room, between(STROLL_FROM_PX, STROLL_TO_PX)));
          return;
        }
        if (out > 0 && roll < 0.45) {
          void api.stroll(0);
          return;
        }
        if (out > 0 && roll < 0.65) {
          void api.stroll(out > room / 2 ? between(room * 0.2, out - 30) : between(out + 30, room));
          return;
        }
      }
      // A look is another drawing than the one he rests in, or nobody would see it. A happy place has him
      // look happy more often; the jump of "happy" is a treat, not the rule.
      const place = api.placeMood();
      const resting = restingMood(place ?? "calm", true);
      const happy = Math.random() < (place === "happy" ? 0.4 : 0.2);
      const marking = !happy && hasMark() && Math.random() < 0.3;
      const glance = happy ? "happy" : marking ? "marking" : resting === "attentive" ? "calm" : "attentive";
      // A phone gets the looks only: no hop or sway in the narrow bar (api.effect does nothing there).
      // A short motion of the body comes with a look or a turn, so each action lasts a moment.
      const pick = where === "small" ? Math.random() * 0.6 : Math.random();
      if (pick < 0.42) api.look(glance, { flip: Math.random() < 0.5, ms: marking ? CYCLE_MS : between(2_200, 3_600) });
      else if (pick < 0.6) {
        api.look(null, { flip: "other" });
        api.effect("sway");
      } else if (pick < 0.82) {
        api.effect("sway");
        api.look(glance, { ms: marking ? CYCLE_MS : 1_800 });
      } else {
        api.effect(Math.random() < 0.6 ? "hop" : "squash");
        api.look(null, { flip: "other" });
      }
    };
    timer = window.setTimeout(act, between(ACT_MIN_MS, ACT_MAX_MS));
    return () => window.clearTimeout(timer);
  }, [api]);

  // The reaction on arrival. The fields, not the page object: it must run once per route change.
  const { visit, first, led, view, repo } = page;
  useEffect(() => {
    const s = state.current;
    // A page change is input, and the sleep and the resting drawing belonged to the last page.
    s.lastInput = performance.now();
    const stale = s.asleep || s.rest !== null;
    s.asleep = false;
    s.rest = null;

    let live = true;
    // One microtask later, so every effect of this route change has run and his walk has started.
    void Promise.resolve()
      .then(() => api.settled())
      .then(() => {
        // A question, a new walk or a drag has him now: never interrupt it.
        if (!live || api.busy() || api.asking()) return;
        if (stale) api.setMood(null);
        // The greeting, or the line of his own lead, has the word here.
        if (first || led) {
          hush();
          // He led to this page, so he marks what he led to.
          if (led && api.placeMood() === null && hasMark()) flash("marking");
          return;
        }

        const mood = api.placeMood();
        if (mood === "happy") {
          // The companion plays the drawing of his place for one cycle itself: a flash would play it twice.
          api.effect("hop");
        } else if (mood === "alarmed") {
          s.rest = "attentive";
          flash("alarmed");
        } else if (mood !== "waving" && hasMark()) {
          // The mark on the page is drawn at the same moment, so it looks like he draws it.
          flash("marking");
        }
        // The only line he says unasked on a page: a few words before the fact line at his place.
        if (view !== "briefing" || !isBriefingMood(mood) || api.bubbleOpen()) return;
        s.lastLead = pickOf(MOOD_LEADS[mood], s.lastLead);
        api.say(s.lastLead);
        hush();
      });

    return () => {
      live = false;
      window.clearTimeout(s.restTimer);
    };
  }, [api, flash, hush, visit, first, led, view]);

  const onPointerEnter = useCallback(() => {
    const s = state.current;
    const now = performance.now();
    // Asleep: the pointer coming near has woken him, or the press of a finger does it next.
    if (s.asleep || now < s.hoverFrom) return;
    if (api.bubbleOpen() || api.busy() || api.asking()) return;
    // A finger does not hover: its tap opens the bubble.
    if (!window.matchMedia("(hover: hover)").matches) return;
    s.hoverFrom = now + HOVER_GAP_MS;
    flash("attentive");
    api.sayMoment(repo !== null && !knowsDrop() && findBoxes().length > 0 ? "dragMe" : "hover");
  }, [api, flash, repo]);

  const onDoubleClick = useCallback(() => {
    if (api.busy() || api.asking()) return;
    flash("happy");
    api.sayMoment("petted");
    hush();
  }, [api, flash, hush]);

  return { onPointerEnter, onDoubleClick };
}

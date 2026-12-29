"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";

import type { CheckyReply } from "@/app/[repo]/ask/checkyActions";
import type { AnswerTarget } from "@/lib/answerTargets";
import { describeBox, mainBox, matchBox } from "@/lib/checkyBoxes";
import { PAGE_LINES, matchView, scrollToShow, viewOf } from "@/lib/checkyGuide";
import { DEEP_WAIT_MS, THINKING_LINE, questionsOf, type BoxAnswer } from "@/lib/checkyExplainClient";
import { ABOUT_ASK, ABOUT_QUESTIONS, MARK_BOARD, MARK_WRITTEN } from "@/lib/checkyLines";
import type { CheckyInfo } from "@/lib/checkyTypes";
import { BASE_PATH, currentPath } from "@/lib/demo";
import { PERSONA_PARAM, parsePersona, withPersona } from "@/lib/persona";

import { ChatPanel } from "./ChatPanel";
import { BUBBLE_ID, CheckyBubble } from "./CheckyBubble";
import { CheckyDesk } from "./CheckyDesk";
import "./companion.css";
import { askDeep } from "./explainBox";
import type { BubbleChip, BubbleScene, CheckyApi, CheckyPage } from "./types";
import { useCheckyChat, type ChatAbout, type ChatMessage } from "./useCheckyChat";
import { useCheckyDrag } from "./useCheckyDrag";
import { rememberDrop, useCheckyLife } from "./useCheckyLife";
import { remember as markNoticed, useCheckyNotice } from "./useCheckyNotice";
import { useCheckyPick } from "./useCheckyPick";
import { useCheckyTour } from "./useCheckyTour";

import { GREETED_KEY, shown, firstOfSession, createStage } from "./stage";

interface SmallLine {
  text: string;
  mark?: string;
  count: number;
}

interface FullBubble {
  count: number;
  scene?: BubbleScene;
  focus: boolean;
  line: string;
  mark?: string;
  placeholder: string;
  /** "Graph" and "Code" as far as the page has them, as tabs or as sections. */
  tabs: string[];
  /** The page shows the navigation, so the tour can start from it (a missing page has none). */
  nav: boolean;
}

const TAB_CHIPS = ["Graph", "Code"] as const;
/** The chip of the tour through all tabs. The walk through one page is "Walk me through this page". */
const TOUR_LABEL = "Tour all tabs";
/** Set in localStorage once he offered the tour by himself: he offers it once per browser. */
const TOUR_OFFERED_KEY = "checky:tour-offered";
/** He offers the tour this long after the page and his facts arrived: the greeting has the word first. */
const TOUR_OFFER_MS = 3500;
/** A mouse click on him waits this long for a second one: a double click pets him and opens nothing. */
const PET_WAIT_MS = 200;
/** After a drop on a box he looks at it this long before he says what it shows. */
const CHECK_MS = 1000;
/** Polling interval for the end of a keyboard selection. */
const PICK_MS = 80;
/** A press that moves further than this is a scroll, not a click. */
const CLICK_PX = 6;
/** The name of his button while his "!" shows: he noticed a box and waits for a click. */
const HINT_LABEL = "Checky wants to show you something";

/** The tab of the page whose name starts with `name` (a count may follow the name). */
function findTab(name: string): HTMLElement | null {
  const wanted = name.toLowerCase();
  return (
    Array.from(document.querySelectorAll<HTMLElement>('[role="tab"]')).find(
      (tab) => shown(tab) && (tab.textContent ?? "").trim().toLowerCase().startsWith(wanted),
    ) ?? null
  );
}

/** The finding page shows the graph and the code as sections of one page (#overview and #code), no longer as tabs. */
const SECTION_OF: Record<(typeof TAB_CHIPS)[number], string> = { Graph: "overview", Code: "code" };

/** The section of the finding page for a chip, or null. A missing graph or code is a short note with the same id, not a section. */
function findSection(name: (typeof TAB_CHIPS)[number]): HTMLElement | null {
  const element = document.getElementById(SECTION_OF[name]);
  return element instanceof HTMLElement && element.tagName === "SECTION" && shown(element) ? element : null;
}

function shortLabel(text: string): string {
  return text.length > 48 ? `${text.slice(0, 47).trimEnd()}…` : text;
}

const never = () => () => {};

/** The search params of his desk (docs/adr/0320): ?answer=<id> opens it with that answer, ?desk=history with the history. */
const ANSWER_PARAM = "answer";
const DESK_PARAM = "desk";

/**
 * Takes the params of the desk out of the address, without a navigation: a reload then shows the page
 * alone, and a link with ?desk=history opens the desk again. The state is null on purpose: with the state
 * of Next.js in it, the router takes the call for its own and useSearchParams keeps the old params.
 */
function dropDeskParams(): void {
  const url = new URL(window.location.href);
  if (!url.searchParams.has(ANSWER_PARAM) && !url.searchParams.has(DESK_PARAM)) return;
  url.searchParams.delete(ANSWER_PARAM);
  url.searchParams.delete(DESK_PARAM);
  window.history.replaceState(null, "", `${url.pathname}${url.search}${url.hash}`);
}

/** Room above and below a box he leads to on arrival: the top bar and his line, and his figure in its corner. */
const GO_ROOM_ABOVE = 160;
const GO_ROOM_BELOW = 80;
/** A page can stream its boxes in after it arrived: he looks again this often, and this many times. */
const GO_LOOK_MS = 150;
const GO_LOOKS = 8;

/** Whether two paths name the same page: a module name may come encoded (%2F) or not. */
function samePath(a: string, b: string): boolean {
  const plain = (path: string) => {
    try {
      return decodeURIComponent(path);
    } catch {
      return path;
    }
  };
  return plain(a) === plain(b);
}

/**
 * The box "Take me to" leads to on its page: the box the target names, else the main box of the page, else
 * its first section, else its headline. Only a box title is
 * matched, not the label: a module "checky.metrics" would light the "Metrics" panel of its own page.
 */
function goBox(box: string | undefined): HTMLElement | null {
  const main = document.querySelector("main");
  if (!main) return null;
  return (box ? matchBox(box) : null) ?? mainBox() ?? Array.from(main.querySelectorAll<HTMLElement>("section")).find(shown) ?? main.querySelector<HTMLElement>("h1");
}

type SpotOwner = "about" | "go";

/**
 * Who put the spotlight where it is: a drop on a box ("about"), "Take me to" ("go"), or nobody (the tour lights its own boxes).
 * An owner clears only its own light, so closing the desk leaves a light of the tour.
 */
function createSpot(api: CheckyApi) {
  let owner: SpotOwner | null = null;
  return {
    /** Marks the spotlight as coming, so an older owner no longer clears it. */
    claim(by: SpotOwner) {
      owner = by;
    },
    /** Lights the box, unless another owner took over meanwhile. `force` takes it over. */
    show(by: SpotOwner, box: HTMLElement, force = false) {
      if (!force && owner !== by) return;
      owner = by;
      api.spotlight(box);
    },
    /** Clears the spotlight when it is this owner's. Returns whether it was. */
    clear(by: SpotOwner): boolean {
      if (owner !== by) return false;
      owner = null;
      api.spotlight(null);
      return true;
    },
    /** The tour lights its own boxes: what is lit then is no owner's, so closing the desk leaves it. */
    release() {
      owner = null;
    },
  };
}

/**
 * The box he was dropped on while its answer is loading. Each check has a number, so a late answer to a
 * cancelled or older check can be ignored.
 */
function createCheck() {
  let look = 0;
  let box: HTMLElement | null = null;
  return {
    start(next: HTMLElement): number {
      look += 1;
      box = next;
      return look;
    },
    /** Ends the check. Returns whether one was running. */
    end(): boolean {
      const ran = box !== null;
      look += 1;
      box = null;
      return ran;
    },
    box: () => box,
    runs: (mine: number) => box !== null && look === mine,
  };
}

interface CompanionProps {
  /** The repositories of the export, for the chips of the start page. */
  repos: readonly { name: string; displayName: string }[];
}

/**
 * Checky, the companion: one Checky for the whole dashboard, drawn over the page. He sits next to the
 * logo, walks to what he shows, and answers questions in a chat with the answer on his board.
 */
export function Companion({ repos }: CompanionProps) {
  const pathname = usePathname();
  // He needs the window, so the server and the first render of the browser draw nothing.
  const inBrowser = useSyncExternalStore(
    never,
    () => true,
    () => false,
  );
  // The login page has its own Checky, walking on the letters.
  if (!inBrowser || pathname === "/login") return null;
  return <CheckyOnStage repos={repos} />;
}

function CheckyOnStage({ repos }: CompanionProps) {
  const pathname = usePathname();
  const router = useRouter();
  const search = useSearchParams();
  const persona = parsePersona(search.get(PERSONA_PARAM));
  const answerParam = search.get(ANSWER_PARAM);
  const deskParam = search.get(DESK_PARAM);
  // ?answer= opens his desk on this page; it is no new page (docs/adr/0320).
  const routeKey = pathname;

  const [stage] = useState(createStage);
  const [sessionFirst] = useState(firstOfSession);
  const [route, setRoute] = useState({ key: routeKey, visit: 0, led: false });
  const [ledNext, setLedNext] = useState(false);
  const [small, setSmall] = useState<SmallLine | null>(null);
  const [full, setFull] = useState<FullBubble | null>(null);
  const [live, setLive] = useState("");
  const [loaded, setLoaded] = useState<CheckyInfo | null>(null);
  const [text, setText] = useState("");
  const [seconds, setSeconds] = useState(0);
  /** The box he was dropped on: the next question is about it, and it is in the spotlight. */
  const [about, setAbout] = useState<ChatAbout | null>(null);
  const figureRef = useRef<HTMLDivElement>(null);
  const openTimer = useRef(0);
  /** The box he is checking. `explaining` is the same as state, for rendering. */
  const [check] = useState(createCheck);
  /** He is checking a box: thinking drawing, and "Let me look…" in an open chat. */
  const [explaining, setExplaining] = useState(false);
  /** The box the chat explained last. Dropping him there again continues that chat. */
  const explained = useRef<ChatAbout | null>(null);
  // The small and the full bubble are never shown together, so one ref holds the open one.
  const bubbleRef = useRef<HTMLDivElement>(null);
  // The field of the top bar when it opened the bubble: Escape gives the focus back to it, not to Checky.
  const openerRef = useRef<HTMLElement | null>(null);
  /** The bubble closes because the chat moves into the desk: the box the chat is about stays. */
  const handoff = useRef(false);
  /** Counts the requests to show the answer of the desk, so a phone switches to it. */
  const [reveal, setReveal] = useState(0);
  /** "Take me to" sent him to another page: what he lights there once it arrived. `visit` is the page he left. */
  const pendingGo = useRef<{ path: string; box: string | undefined; visit: number } | null>(null);
  /** Ends the light of "Take me to" and its listeners, or null when none is on. */
  const goLight = useRef<(() => void) | null>(null);

  const { repo, view } = useMemo(() => viewOf(pathname), [pathname]);
  const chat = useCheckyChat(repo, persona, () => stage.toursNow() || stage.deskWaits(), stage.putDown);
  const running = chat.thinking;
  /** His desk is open: the chat and the answer board over the dimmed page (docs/adr/0320). */
  const deskOpen = chat.board.open;

  // A page arrived: count it, and close what he said on the last one. The chat stays; its board and
  // the box of the last page do not.
  if (route.key !== routeKey) {
    setRoute({ key: routeKey, visit: route.visit + 1, led: ledNext });
    setLedNext(false);
    setSmall(null);
    setFull(null);
    setAbout(null);
    setExplaining(false);
    chat.closeBoard();
  }

  // At his desk his small line has no place; it does not come back when the desk closes.
  if (deskOpen && small) setSmall(null);

  const page = useMemo<CheckyPage>(
    () => ({ pathname, repo, view, visit: route.visit, first: sessionFirst && route.visit === 0, led: route.led }),
    [pathname, repo, view, route.visit, route.led, sessionFirst],
  );
  const info = repo !== null && loaded?.repo === repo ? loaded : null;
  const name = info?.displayName ?? repos.find((entry) => entry.name === repo)?.displayName ?? repo ?? "";
  const open = full !== null;
  const { api } = stage;

  const [spot] = useState(() => createSpot(stage.api));

  const openFull = (scene: BubbleScene | undefined, focus: boolean) => {
    let line = scene?.text ?? "";
    if (!scene) {
      if (info && !info.canAsk) line = stage.pick("noRight");
      else if (view === "start") line = stage.pick("start");
      else if (api.placeMood() === "confused") line = stage.pick("missing");
      // A repository without a briefing shows its overview there: the line about the briefing would be wrong.
      else if (view === "briefing" && info?.briefing === false) line = stage.pick("open");
      else line = PAGE_LINES[view] || stage.pick("open");
    }
    setSmall(null);
    setFull({
      count: stage.count(),
      scene,
      focus,
      line,
      mark: scene?.mark,
      placeholder: stage.pick("open"),
      tabs: view === "finding" ? TAB_CHIPS.filter((tab) => findTab(tab) !== null || findSection(tab) !== null) : [],
      nav: Array.from(document.querySelectorAll("[data-checky-nav]")).some(shown),
    });
    setLive(line);
  };

  /** Cancels a running check. Its answer is ignored. */
  const cancelCheck = () => {
    if (!check.end()) return;
    setExplaining(false);
    setSmall(null);
  };

  /** Drops the current box: running check, "About" chip and spotlight. */
  const forgetBox = () => {
    cancelCheck();
    setAbout(null);
    spot.clear("about");
  };

  const closeFull = () => {
    setFull(null);
    if (handoff.current) {
      handoff.current = false;
      openerRef.current = null;
      return;
    }
    // The spotlight on a box lasts as long as the bubble is about it.
    forgetBox();
    // The next bubble may open by itself (a tour stop): Escape there gives the focus to Checky.
    openerRef.current = null;
  };

  /** A stop of the tour gets its line late (the model line): its bubble stays, so the focus stays on Next. */
  const sceneLine = (line: string, mark: string | undefined) => {
    if (!full?.scene) return;
    setFull((current) => (current?.scene ? { ...current, line, mark, scene: { ...current.scene, text: line, mark } } : current));
    setLive(line);
  };

  const showLine = (line: string, mark: string | undefined, count: number) => {
    setLive(line);
    // At his desk there is no bubble: the chat is the place for words.
    if (deskOpen) return;
    // With the full bubble open the line is said there. A scene (a stop of the tour) keeps its own text.
    if (api.bubbleOpen()) setFull((current) => (current && !current.scene ? { ...current, line, mark } : current));
    else setSmall({ text: line, mark, count });
  };

  useLayoutEffect(() => {
    stage.mount(figureRef.current);
    return () => stage.mount(null);
  }, [stage]);

  // Every render hands the stage what it needs, before the effect below tells it about a new page.
  useLayoutEffect(() => {
    stage.setBubble(bubbleRef.current);
    stage.sync({
      page,
      info,
      asking: running,
      checking: explaining,
      desk: deskOpen,
      facts: { repo: name || undefined, repos: repos.length, stops: info?.tour.length },
      showLine,
      hideLine: () => setSmall(null),
      openFull,
      closeFull,
      sceneLine,
      markLed: () => setLedNext(true),
    });
  });

  // A layout effect, so his walk has started before the effects of the parts ask whether he has settled.
  useLayoutEffect(() => {
    stage.routeChanged();
  }, [stage, page]);

  const endGoLight = () => {
    const end = goLight.current;
    goLight.current = null;
    end?.();
  };

  /**
   * "Take me to" arrived: once he stands, he lights the box of the target, walks into its corner and says
   * so. The light lasts until the reader clicks or types.
   */
  const arrive = async (find: string | undefined, visit: number) => {
    await api.settled();
    let box: HTMLElement | null = null;
    for (let looks = 0; looks < GO_LOOKS && !box && api.page().visit === visit; looks += 1) {
      box = goBox(find);
      if (!box) await new Promise((resolve) => window.setTimeout(resolve, GO_LOOK_MS));
    }
    if (!box || api.page().visit !== visit) return;
    const top = box.getBoundingClientRect().top;
    if (top < 0 || top + GO_ROOM_BELOW > window.innerHeight) {
      window.scrollTo({ top: Math.max(0, window.scrollY + top - GO_ROOM_ABOVE), behavior: api.still() ? "auto" : "smooth" });
    }
    endGoLight();
    spot.show("go", box, true);
    const off = () => endGoLight();
    window.addEventListener("pointerdown", off, true);
    window.addEventListener("keydown", off, true);
    goLight.current = () => {
      window.removeEventListener("pointerdown", off, true);
      window.removeEventListener("keydown", off, true);
      spot.clear("go");
    };
    await api.walkTo(box, { corner: true });
    if (api.page().visit !== visit || api.busy() || !box.isConnected) return;
    api.sayMoment("found");
  };

  // A new page: the light of "Take me to" was the last page's. When "Take me to" led here, he walks to its
  // box; what he would notice here by himself waits, so he does not walk off from the box he was asked for.
  // A layout effect, after the stage's: the notice reads that mark in its own effect of this commit.
  const goArrived = useEffectEvent(() => {
    // These belong to the previous page.
    check.end();
    explained.current = null;
    endGoLight();
    const pending = pendingGo.current;
    if (!pending || page.visit === pending.visit) return;
    pendingGo.current = null;
    if (!samePath(page.pathname, pending.path)) return;
    markNoticed(page.pathname);
    void arrive(pending.box, page.visit);
  });
  useLayoutEffect(() => {
    goArrived();
  }, [page]);

  const life = useCheckyLife(api, page);
  const drag = useCheckyDrag(api);
  const pick = useCheckyPick(api, setLive);
  const tour = useCheckyTour(api, page);
  // The tour takes over the bubble.
  if (tour.active && (about || explaining)) {
    setAbout(null);
    setExplaining(false);
  }

  // The tour takes the page: its boxes are under the desk, and its light is no owner's. The desk closes
  // as closeDesk does; the box of a drop is no owner's now either.
  const tourTakesOver = useEffectEvent(() => {
    spot.release();
    // A late answer would replace the tour stop and its Next button.
    check.end();
    if (!chat.board.open) return;
    chat.closeBoard();
    dropDeskParams();
  });
  // While the tour shows its stops he does nothing of his own.
  useEffect(() => {
    stage.touring(tour.active);
    if (tour.active) tourTakesOver();
  }, [stage, tour.active]);
  // He noticed a box by himself and waits there with a "!" for a click (docs/adr/0302).
  const hint = useCheckyNotice(api, page, tour.active);

  // The greeting is said on the first page of a browser session only.
  useEffect(() => {
    try {
      window.sessionStorage.setItem(GREETED_KEY, "1");
    } catch {
      // no storage: he greets on every load
    }
  }, []);

  // The facts for his chips.
  useEffect(() => {
    if (repo === null) return;
    let wanted = true;
    fetch(`${BASE_PATH}/api/${encodeURIComponent(repo)}/checky?${PERSONA_PARAM}=${persona}`)
      .then((response) => (response.ok ? (response.json() as Promise<CheckyInfo>) : null))
      .then((data) => {
        if (wanted) setLoaded(data);
      })
      // A failed fetch is "no info": he still stands, walks and leads.
      .catch(() => {
        if (wanted) setLoaded(null);
      });
    return () => {
      wanted = false;
    };
  }, [repo, persona]);

  const startedAt = chat.startedAt;
  useEffect(() => {
    if (startedAt === null) return;
    const timer = window.setInterval(() => setSeconds(Math.round((Date.now() - startedAt) / 1000)), 1000);
    return () => window.clearInterval(timer);
  }, [startedAt]);

  useEffect(
    () => () => {
      check.end();
    },
    [check],
  );

  // He leads a click on a control with data-checky-go. In the capture phase of the window, so it runs before the link.
  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      const control = event.target instanceof Element ? event.target.closest<HTMLElement>("[data-checky-go]") : null;
      if (!control || !stage.ready()) return;
      if (!stage.leads(control)) return;
      // The click is held: he presses the control, then its real click goes through once.
      event.preventDefault();
      event.stopPropagation();
      stage.lead(control);
    };
    window.addEventListener("click", onClick, true);
    return () => window.removeEventListener("click", onClick, true);
  }, [stage]);

  const { closeBoard } = chat;

  /** Closes the desk: he glides back home, the page is active again, and the address names no answer. */
  const closeDesk = () => {
    closeBoard();
    forgetBox();
    dropDeskParams();
  };

  /** A chip that acts on the page: the desk closes first, and the chip runs once he is back on the page. */
  const afterDesk = (run: () => void) => {
    if (!deskOpen) {
      run();
      return;
    }
    closeDesk();
    window.setTimeout(run, 0);
  };

  // Escape closes the bubble. The desk has its own: the bubble is never open with it.
  const onEscape = useEffectEvent(() => {
    const inside = document.activeElement?.closest(".checky-figure") != null;
    const opener = openerRef.current;
    api.closeBubble();
    if (inside) (opener?.isConnected ? opener : api.element())?.focus({ preventScroll: true });
  });

  // Escape and a click outside also cancel a check while the bubble is closed.
  const dismiss = useEffectEvent((key: boolean) => {
    if (open && key) onEscape();
    else if (open) api.closeBubble();
    else forgetBox();
  });

  // A click outside closes the bubble. During a check without a bubble, wait for the pointerup: on touch,
  // scrolling the page starts with a pointerdown too and must not cancel the check.
  const dismissable = open || (explaining && !deskOpen);
  useEffect(() => {
    if (!dismissable) return;
    let pressed: { id: number; x: number; y: number } | null = null;
    const onDown = (event: PointerEvent) => {
      pressed = null;
      const target = event.target;
      // A click on the field of the top bar opens the bubble again at once: closing first would only flicker.
      if (target instanceof Element && target.closest(".checky-figure, [data-checky-board]")) return;
      if (open) dismiss(false);
      else if (event.clientX < document.documentElement.clientWidth) pressed = { id: event.pointerId, x: event.clientX, y: event.clientY };
    };
    const onUp = (event: PointerEvent) => {
      const from = pressed;
      if (!from || from.id !== event.pointerId) return;
      pressed = null;
      if (Math.hypot(event.clientX - from.x, event.clientY - from.y) <= CLICK_PX) dismiss(false);
    };
    const onCancel = () => {
      pressed = null;
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") dismiss(true);
    };
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("pointerup", onUp, true);
    document.addEventListener("pointercancel", onCancel, true);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("pointerup", onUp, true);
      document.removeEventListener("pointercancel", onCancel, true);
      document.removeEventListener("keydown", onKey);
    };
  }, [dismissable, open]);

  // The bubble is placed again when it opens and whenever its size changes: the chat grows with every
  // message, and a bubble placed for its old size would reach out of the window.
  const bubbleKey = full ? `full-${full.count}` : small ? `small-${small.count}` : "";
  useLayoutEffect(() => {
    stage.placeBubble();
    const element = bubbleRef.current;
    if (!element) return;
    const observer = new ResizeObserver(() => stage.placeBubble());
    observer.observe(element);
    return () => observer.disconnect();
  }, [stage, bubbleKey, info]);

  // The desk opens: the chat moves into it, so the bubble closes, keeping the box it is about; his small
  // line goes, and the spotlight too, as the scrim dims the page. The stage walks him there (sync).
  useLayoutEffect(() => {
    if (!deskOpen) return;
    if (api.bubbleOpen()) {
      handoff.current = true;
      api.closeBubble();
      handoff.current = false;
    }
    api.spotlight(null);
  }, [deskOpen, api]);

  // An address with ?answer=<id> opens the desk with that answer, from the server and without a model;
  // ?desk=history opens it with the history (where /<repo>/ask leads). After the effect of the new page.
  const openFromAddress = useEffectEvent(() => {
    if (repo === null) return;
    if (answerParam && answerParam !== chat.board.answerId) void chat.reopen(answerParam, "");
    else if (deskParam === "history" && !chat.board.open) chat.openDesk(true);
  });
  useEffect(() => {
    // A task later: the new page has rendered, and its route change has put him home first.
    const timer = window.setTimeout(openFromAddress, 0);
    return () => window.clearTimeout(timer);
  }, [repo, answerParam, deskParam]);

  // The line of a tour stop can change while its bubble stays.
  const sceneText = full?.scene?.text;
  useLayoutEffect(() => {
    stage.placeBubble();
  }, [stage, sceneText]);

  /** What follows an answer in the chat, typed or saved. `asked` is the repository of the question. */
  const afterReply = (reply: CheckyReply | null, question: string, typed: boolean, asked: string) => {
    if (!reply) {
      // Not sent: a question runs already. The field keeps what was typed.
      if (typed) setText(question);
      return;
    }
    // Another repository is on screen now: the reply waits in the chat of its own, and this page has none of its boxes.
    if (api.page().repo !== asked) return;
    if (!reply.ok && typed) setText(question);
    if (!reply.ok) api.setMood("oops", { once: true });
    // A full answer opens his desk (useCheckyChat puts it on the board), and the chat moves there. At the
    // desk the chat shows every reply, and its log announces it. During a stop of the tour the desk stays
    // closed: the answer waits in the chat with "Show the board", and he stays at the stop.
    // The reply comes after an await: the stage knows whether the desk is open now.
    const atDesk = api.atDesk();
    if (atDesk || (reply.ok && !reply.quick)) {
      if (!atDesk) setLive(reply.ok ? reply.reply : reply.error);
      return;
    }
    // A reply that came while the bubble was closed (another page, a click outside) opens it again. In an
    // open bubble the log of the chat announces it; a new bubble does not announce what it opens with.
    // A quick answer stays in the bubble. It opens no desk, so nothing would end the light of a box it names:
    // he lights none and stays where he is (docs/adr/0310).
    const closed = !api.bubbleOpen();
    if (closed) {
      api.openBubble();
      setLive(reply.ok ? reply.reply : reply.error);
    }
  };

  const sendQuestion = (question: string) => {
    if (repo === null) return;
    const asked = repo;
    // Otherwise the explanation of the box would end up below the answer to this question.
    cancelCheck();
    stage.letDeskWait(false);
    // A scene with a field (the end of the tour) gives way to the chat.
    setFull((current) => (current?.scene ? { ...current, scene: undefined, mark: undefined } : current));
    setText("");
    setSeconds(0);
    void chat.send(question, about).then((reply) => afterReply(reply, question, true, asked));
  };

  const submit = () => {
    const typed = text.trim();
    if (!typed) return;
    const items = Array.from(document.querySelectorAll<HTMLElement>("[data-checky-nav]"))
      .filter(shown)
      .map((element) => ({ id: element.dataset.checkyNav ?? "", label: element.textContent ?? "", element }));
    const item = matchView(typed, items);
    if (!item) {
      sendQuestion(typed);
      return;
    }
    // A view name: he says a lead line on the way and presses its navigation item. From the desk he
    // goes back to the page first.
    setText("");
    api.closeBubble();
    afterDesk(() => void api.press(item.element));
  };

  /** "Try the full answer" under a quick answer: the same question once more (docs/adr/0310). */
  const retry = (message: ChatMessage) => {
    if (message.retry) sendQuestion(message.retry);
  };

  /** "Show the board" under a reply: the desk opens with its answer, or shows it on its board. */
  const showBoard = (message: ChatMessage) => {
    if (!message.answerId) return;
    setReveal((count) => count + 1);
    if (message.answerId === chat.board.answerId && !chat.board.loading) {
      chat.openDesk();
      return;
    }
    void chat.reopen(message.answerId, message.title ?? "");
  };

  /**
   * "Take me to" under a reply: the desk or the bubble closes, he leads the reader to the page, persona kept,
   * and lights its box there. On the page it names already he only walks to the box.
   */
  const go = (target: AnswerTarget) => {
    endGoLight();
    api.closeBubble();
    if (deskOpen) closeDesk();
    const url = new URL(withPersona(target.href, persona), window.location.origin);
    if (samePath(url.pathname, currentPath())) {
      pendingGo.current = null;
      const visit = route.visit;
      // After the render that closes the desk, so he is back on the page.
      window.setTimeout(() => void arrive(target.box, visit), 0);
      return;
    }
    pendingGo.current = { path: url.pathname, box: target.box, visit: route.visit };
    setLedNext(true);
    router.push(`${url.pathname}${url.search}${url.hash}`);
  };

  /** A click on Checky with an answer in the chat: his desk opens with the last one on its board. */
  const openDeskFromChat = (): boolean => {
    if (repo === null) return false;
    // Not board.answerId: it can still hold an answer from before the chat was cleared (docs/adr/0320).
    const last = chat.lastAnswer;
    if (!last?.answerId) return false;
    void chat.reopen(last.answerId, last.title ?? "");
    return true;
  };

  /** Sets the "About" chip and the spotlight to a box. */
  const showAbout = (box: ChatAbout) => {
    setAbout(box);
    // Under the open desk the spotlight would only show up once the desk closes.
    if (!api.atDesk()) spot.show("about", box.element, true);
  };

  /** Opens the chat, but leaves the focus alone if the user is in another field. */
  const openChat = () => {
    const active = document.activeElement;
    const free = active === null || active === document.body || active.closest(".checky-figure") !== null;
    // On touch screens, focusing the field opens the keyboard on top of the answer.
    api.openBubble(undefined, { focus: free && !window.matchMedia("(pointer: coarse)").matches });
  };

  // Dropped on a box: he checks it for a moment and says what it is about, why it matters here and what
  // stands behind it, from the sources of the box (a model answer, docs/adr/0324). The next question is
  // about it. During the tour the bubble belongs to its stop, so a drop there changes nothing.
  const onDrop = useEffectEvent((box: HTMLElement | null) => {
    if (!box || tour.active || repo === null) {
      // Dragged off a box he was still checking.
      if (check.box()) {
        if (api.bubbleOpen()) api.closeBubble();
        else forgetBox();
      }
      return;
    }
    rememberDrop();
    // Same box, its answer is already loading.
    if (box === check.box()) return;
    const described = describeBox(box);
    // A click on him while he showed what he noticed (useCheckyNotice): that sentence comes first.
    const noticed = box.dataset.checkyNoticed;
    const subject: ChatAbout = { title: described.title, context: described.context, page: pathname, element: box };
    if (noticed === undefined) {
      const by = scrollToShow(box.getBoundingClientRect(), window.innerHeight);
      if (by > 0) window.scrollBy({ top: by, behavior: api.still() ? "auto" : "smooth" });
    }
    cancelCheck();
    // Same box with unchanged content: continue its chat.
    const known = explained.current;
    if (chat.thinking) stage.letDeskWait(true);
    if (noticed === undefined && known?.element === box && known.context === described.context && chat.messages.length > 0) {
      showAbout(subject);
      if (!api.bubbleOpen()) openChat();
      // Replace a leftover tour bubble with the chat.
      else setFull((current) => (current?.scene ? { ...current, scene: undefined, mark: undefined } : current));
      setLive(`Back to ${described.title || "this box"}`);
      return;
    }
    explained.current = null;
    // A new subject, so the chat starts fresh (product owner): dragged onto a box, and also at a box he
    // walked to by himself. The earlier chat above what he noticed read as if it belonged to it. Not while a
    // question runs, or its answer would show up without the question.
    if (!chat.thinking) chat.clear();
    const ask = askDeep(box, noticed === undefined ? "drop" : "notice", noticed);
    const at = route.visit;
    // A read login is refused every question: he does not invite one.
    const asks = info?.canAsk === true;
    /** The answer in the chat with its sources, or the line he says without one. Returns what he said. */
    const sayAnswer = (answer: BoxAnswer | null, without: string | null): string => {
      const line = answer?.line ?? without;
      // A line of the box can quote model text of the box (a headline), so only a model answer gets the mark.
      // The questions he offers next were written with the answer (docs/adr/0344); "Questions about this?"
      // stands above them, so it is no message of its own.
      if (line) {
        chat.say(line, {
          about: described.title,
          mark: answer?.written ? MARK_WRITTEN : undefined,
          sources: answer && answer.sources.length > 0 ? answer.sources : undefined,
          questions: answer && answer.questions.length > 0 ? answer.questions : undefined,
        });
      }
      return [line, asks ? ABOUT_ASK : ""].filter(Boolean).join(" ");
    };

    // Set right away, so a question typed before the answer is about this box and not the previous one.
    const mine = check.start(box);
    setExplaining(true);
    showAbout(subject);
    if (api.bubbleOpen()) {
      // Replace the tour offer with the chat.
      setFull((current) => (current?.scene ? { ...current, scene: undefined, mark: undefined } : current));
      setLive(`Looking at ${described.title || "this box"}`);
    }

    // What he noticed shows at once; why it stands out follows as soon as it is there.
    if (noticed !== undefined) {
      chat.say(noticed, { about: described.title });
      if (!api.bubbleOpen()) openChat();
      // After openChat, which announces the line of the page.
      setLive(noticed);
    } else if (!api.bubbleOpen()) {
      // Runs after the line of the drop, so that one does not replace it.
      window.setTimeout(() => {
        if (check.runs(mine) && !api.bubbleOpen()) api.sayMoment("checking", { ms: CHECK_MS + DEEP_WAIT_MS });
      }, 0);
    }
    const finish = async () => {
      // No minimum wait for something he noticed himself.
      const looked = noticed === undefined ? new Promise((resolve) => window.setTimeout(resolve, CHECK_MS)) : null;
      const [answer] = await Promise.all([ask ? ask.answer : null, looked]);
      // Do not open the chat in the middle of a drag or a keyboard selection.
      await stage.putDown();
      while (pick.picking()) await new Promise((resolve) => window.setTimeout(resolve, PICK_MS));
      if (!check.runs(mine)) return;
      if (api.page().visit !== at || !shown(box)) {
        forgetBox();
        return;
      }
      check.end();
      setExplaining(false);
      setSmall(null);
      // Without an answer (none within DEEP_WAIT_MS, or the request failed): the line of the box.
      const said = sayAnswer(answer, noticed === undefined ? described.line : null);
      explained.current = subject;
      if (!api.bubbleOpen()) openChat();
      setLive(said);
    };
    void finish();
  });
  useEffect(() => api.onDrop((box) => onDrop(box)), [api]);

  /** A chip of the usual bubble: the bubble (or the desk) closes, then he acts. */
  const chip = (id: string, label: string, run: () => void, title?: string): BubbleChip => ({
    id,
    label,
    title,
    run: () => {
      api.closeBubble();
      afterDesk(run);
    },
  });

  // On the first visit of a browser he offers the tour by himself, once: a new reader does not know that a click
  // on him leads through the tabs. After the greeting, and never while something else has him.
  const offerTour = useEffectEvent(() => {
    if (repo === null || !info || info.tour.length === 0) return;
    if (tour.active || deskOpen || api.bubbleOpen() || api.busy() || api.asking()) return;
    if (!Array.from(document.querySelectorAll("[data-checky-nav]")).some(shown)) return;
    try {
      if (window.localStorage.getItem(TOUR_OFFERED_KEY) !== null) return;
      window.localStorage.setItem(TOUR_OFFERED_KEY, "1");
    } catch {
      // no storage: he would offer it on every page, so he does not offer it
      return;
    }
    api.openBubble({
      text: "First time here? I can show you around: one stop per tab.",
      chips: [chip("tour", TOUR_LABEL, tour.start), chip("tour-later", "Not now", () => undefined)],
      field: false,
    });
  });
  const tourStops = info?.tour.length ?? 0;
  useEffect(() => {
    if (repo === null || tourStops === 0) return;
    const timer = window.setTimeout(offerTour, TOUR_OFFER_MS);
    return () => window.clearTimeout(timer);
  }, [repo, tourStops]);

  const usualChips = (): BubbleChip[] => {
    const chips: BubbleChip[] = [];
    if (view === "start") {
      for (const entry of repos) {
        chips.push(
          chip(`repo-${entry.name}`, entry.displayName, () => {
            const links = Array.from(document.querySelectorAll<HTMLElement>(`main a[href="${BASE_PATH}/${CSS.escape(entry.name)}"], main a[href^="${BASE_PATH}/${CSS.escape(entry.name)}?"]`)).filter(shown);
            // Other links of the start page lead to the repository too; its card is the one with a heading.
            const card = links.find((link) => link.querySelector("h3") !== null) ?? links[0];
            if (card) void api.press(card);
          }),
        );
      }
      return chips;
    }
    if (repo === null || !info) return chips;
    // The guided walk through the boxes of the briefing, as the button of its hero. Its name says "this page",
    // so it is not taken for the tour through all tabs.
    if (view === "briefing" && info.briefing) chips.push(chip("show", "Walk me through this page", () => tour.walk()));
    for (const tab of deskOpen ? [] : (full?.tabs ?? [])) {
      chips.push(
        chip(`tab-${tab}`, tab, () => {
          const element = findTab(tab);
          if (element) {
            void api.press(element);
            return;
          }
          // A section: he walks into its top right corner while the page scrolls to it, and points.
          const section = findSection(tab as (typeof TAB_CHIPS)[number]);
          if (!section) return;
          section.scrollIntoView({ block: "start", behavior: api.still() ? "auto" : "smooth" });
          void api.walkTo(section, { corner: true }).then(() => api.sayMoment("arrive", { mark: MARK_BOARD }));
        }),
      );
    }
    // While a question runs (here or for another repository) a saved one would not be sent.
    for (const saved of chat.busy ? [] : info.saved.slice(0, 3)) {
      // A saved question answers in the chat and on the board, from its stored answer: the bubble stays.
      chips.push({
        id: `saved-${saved.answerId}`,
        label: shortLabel(saved.text),
        title: saved.text,
        run: () => {
          setSeconds(0);
          stage.letDeskWait(false);
          void chat.openSaved(saved).then((reply) => afterReply(reply, saved.text, false, repo));
        },
      });
    }
    if (info.tour.length > 0 && (deskOpen || full?.nav)) chips.push(chip("tour", TOUR_LABEL, tour.start));
    // Every question asked and saved: the history of his desk (docs/adr/0320).
    if (!deskOpen) {
      chips.push({
        id: "history",
        label: "History",
        title: "Your questions and the saved ones, with their answers",
        run: () => {
          api.closeBubble();
          chat.openDesk(true);
        },
      });
    }
    return chips;
  };

  // The questions about the box he explained, under his last message while the chat is about it: the ones
  // written with his answer (docs/adr/0344), the fixed ones only when no model wrote it. A question asked
  // already in this chat is not offered again.
  const lastMessage = chat.messages.at(-1);
  const written = chat.messages.findLast((message) => message.from === "checky" && message.questions !== undefined)?.questions;
  const asked = new Set(chat.messages.filter((message) => message.from === "you").map((message) => message.text.trim().toLowerCase()));
  const offered = (written ? questionsOf(written) : [...ABOUT_QUESTIONS]).filter((question) => !asked.has(question.toLowerCase()));
  const suggestions: BubbleChip[] =
    about && info?.canAsk === true && lastMessage?.from === "checky" && !chat.busy && !explaining
      ? offered.map((question) => ({ id: `about-${question}`, label: question, run: () => sendQuestion(question) }))
      : [];

  /** Hides the intro and the chips of the page, which would look like the answer about the box. */
  const looking = explaining && chat.messages.length === 0;
  const startOver = () => {
    cancelCheck();
    explained.current = null;
    chat.clear();
  };

  const withField = full !== null && full.scene?.field !== false && repo !== null && info?.canAsk === true;
  // A question of another repository runs: one at a time, so the field waits and says for what.
  const elsewhere = chat.elsewhere !== null ? (repos.find((entry) => entry.name === chat.elsewhere)?.displayName ?? chat.elsewhere) : null;
  const field = (placeholder: string) =>
    repo !== null && info?.canAsk === true
      ? {
          value: text,
          // The box is named in the About chip already.
          placeholder: elsewhere ? `Still answering about ${elsewhere}` : about ? "Ask a follow-up question" : placeholder,
          label: `Ask Checky about ${about?.title ?? name}`,
          onChange: setText,
          onSubmit: submit,
          disabled: chat.busy,
          about: about
            ? {
                title: about.title,
                onRemove: forgetBox,
              }
            : null,
        }
      : null;

  return (
    <>
      <div className="checky-layer">
        <div ref={figureRef} className="checky-figure">
          <button
            type="button"
            className="checky-btn"
            aria-label={hint && !open && !deskOpen ? HINT_LABEL : name ? `Checky. Ask me about ${name}` : "Checky"}
            aria-expanded={open || deskOpen}
            aria-controls={open ? BUBBLE_ID : undefined}
            // At his desk he is outside the dialog, and the focus stays inside it.
            tabIndex={deskOpen ? -1 : undefined}
            onClick={(event) => {
              if (drag.wasDrag()) return;
              openerRef.current = null;
              window.clearTimeout(openTimer.current);
              // At his desk a click on him is a click on his chat: the field takes the focus.
              if (deskOpen) {
                api.effect("hop");
                document.querySelector<HTMLElement>('.checky-desk[data-open] input[name="question"]')?.focus({ preventScroll: true });
                return;
              }
              // With an answer in the chat, his chat is his desk.
              const show = () => {
                if (check.box() === null && openDeskFromChat()) return;
                api.openBubble(undefined, { focus: true });
                // Reopened on the same page: restore the box the chat was about.
                const last = explained.current;
                if (check.box() === null && last && chat.messages.length > 0 && shown(last.element)) showAbout(last);
              };
              if (open) api.closeBubble();
              // A key (detail 0) and a finger open at once. A mouse click waits for a second one, so
              // petting him does not flash the bubble; the second click of a double click opens nothing.
              else if (event.detail === 0 || (event.nativeEvent as PointerEvent).pointerType === "touch") show();
              else if (event.detail === 1) openTimer.current = window.setTimeout(show, PET_WAIT_MS);
            }}
            // A line he just said (after a drop, on arrival) keeps the word: no "Hm?" over it.
            aria-description={repo !== null && !deskOpen ? "Use the arrow keys to pick a box on this page and Enter to have it explained." : undefined}
            onKeyDown={deskOpen ? undefined : pick.onKeyDown}
            onKeyUp={pick.onKeyUp}
            onBlur={pick.stop}
            onPointerEnter={small ? undefined : life.onPointerEnter}
            onDoubleClick={life.onDoubleClick}
            onPointerDown={(event) => {
              // The second press of a double click: the bubble of the first click must not open under it.
              window.clearTimeout(openTimer.current);
              pick.stop();
              // At his desk he stays in its header: no drag.
              if (!deskOpen) drag.onPointerDown(event);
            }}
          >
            <span className="checky-body">
              <span className="checky-face">
                {/* Two layers of the drawing; the stage sets their src. A plain img, as in Mascot. */}
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img className="checky-img" alt="" draggable={false} />
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img className="checky-img" alt="" draggable={false} />
              </span>
            </span>
            {chat.busy && !open && !deskOpen ? <span className="checky-badge">{seconds} s</span> : null}
            {hint && !open && !chat.busy && !deskOpen ? (
              <span className="checky-hint" aria-hidden="true">
                !
              </span>
            ) : null}
          </button>
          {small && !open && !deskOpen ? (
            <div key={small.count} ref={bubbleRef} className="checky-bubble checky-say">
              {small.text}
            </div>
          ) : null}
          {full ? (
            <CheckyBubble
              key={full.count}
              bubbleRef={bubbleRef}
              scene={full.scene ? { text: full.line, mark: full.mark, chips: full.scene.chips } : null}
              intro={looking ? "" : full.line}
              introMark={full.mark}
              messages={chat.messages}
              thinkingLine={chat.thinkingLine ?? (explaining ? THINKING_LINE : null)}
              seconds={running ? seconds : null}
              suggestions={suggestions}
              suggestionsLabel={ABOUT_ASK}
              chips={looking ? [] : usualChips()}
              onShowBoard={showBoard}
              onRetry={retry}
              onGo={go}
              onClear={repo !== null ? startOver : null}
              onExpand={repo !== null ? () => chat.openDesk() : null}
              field={withField ? field(full.placeholder) : null}
              focus={full.focus}
            />
          ) : null}
        </div>
        <div className="sr-only" aria-live="polite">
          {live}
        </div>
      </div>
      {/* Outside his layer: the desk is a sheet over the page; he sits in its header from his own layer. */}
      <CheckyDesk
        open={deskOpen}
        repo={repo}
        name={name}
        title={chat.board.title}
        answerId={chat.board.answerId}
        busy={chat.board.loading || running}
        asking={running ? (chat.messages.findLast((message) => message.from === "you")?.text ?? null) : null}
        reveal={reveal}
        history={chat.board.history}
        onHistory={chat.showHistory}
        onOpenAnswer={(answerId, title) => void chat.reopen(answerId, title)}
        onClear={chat.messages.length > 0 && repo !== null ? startOver : null}
        thinking={running}
        onClose={closeDesk}
        fallbackFocus={api.element}
        onSeatMoved={stage.deskMoved}
        chat={
          repo !== null ? (
            <ChatPanel
              variant="desk"
              intro={name ? `What do you want to know about ${name}?` : "What do you want to know?"}
              messages={chat.messages}
              thinkingLine={chat.thinkingLine ?? (explaining ? THINKING_LINE : null)}
              seconds={running ? seconds : null}
              suggestions={suggestions}
              suggestionsLabel={ABOUT_ASK}
              chips={looking ? [] : usualChips()}
              onShowBoard={showBoard}
              onRetry={retry}
              onGo={go}
              onClear={null}
              field={field(chat.messages.length > 0 ? "Ask a follow-up question" : `Ask me about ${name || "this repository"}`)}
              focus={false}
              boardAnswer={chat.board.loading ? null : chat.board.answerId}
            />
          ) : null
        }
      >
        {/* The view streams from the server and can suspend. Without its own boundary the one around the
            companion in the root layout would hide him, and his stage would mount again at the seat. */}
        <Suspense fallback={<p className="text-sm text-muted-foreground">Drawing your answer…</p>}>{chat.boardView}</Suspense>
      </CheckyDesk>
    </>
  );
}

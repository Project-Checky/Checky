import { readFileSync } from "node:fs";
import path from "node:path";

// The login page. The proxy lets nothing but /login through before a login (docs/adr/0228), so the page
// carries everything it shows: fonts, the brand assets and mascot drawings are data URIs, style and script
// are inline. The files are read once when the module loads. A missing file costs the font or the
// drawing, never the login itself.

/** What the last post did. Checky shows it: oops, a nap, a confused look. */
export type LoginState = "" | "wrong" | "limit" | "bad";

const MOODS = ["walk", "calm", "shy", "thinking", "oops", "sleepy", "confused"] as const;
type Mood = (typeof MOODS)[number];

function dataUri(file: string, type: string): string {
  try {
    const bytes = readFileSync(path.resolve(/* turbopackIgnore: true */ process.cwd(), file));
    return `data:${type};base64,${bytes.toString("base64")}`;
  } catch {
    return "";
  }
}

const SVG = "image/svg+xml";
const MOOD_SRC = Object.fromEntries(MOODS.map((mood) => [mood, dataUri(`public/checky/a/${mood}.svg`, SVG)])) as Record<Mood, string>;
const LOGO = dataUri("public/checky/logo-white.svg", SVG);
const ICON = dataUri("public/checky/logo-icon.svg", SVG);
// The app's font (src/app/layout.tsx). One variable file covers every weight.
const FONT = dataUri("src/fonts/instrument-sans-latin-variable.woff2", "font/woff2");
const fontFaces = FONT ? `@font-face{font-family:"Instrument Sans";src:url(${FONT}) format("woff2");font-weight:400 700;font-display:swap}` : "";

/** What Checky says in its bubble, per mood. Decoration: the form says the same for screen readers. */
const SAYS: Record<Mood, string> = {
  walk: "Psst. Password?",
  calm: "Psst. Password?",
  shy: "I'm not looking!",
  thinking: "Checking…",
  oops: "Nope, not that one.",
  sleepy: "Too many tries. Nap time.",
  confused: "Hm? Try again.",
};

// Copied from src/app/globals.css.
const LIGHT = `--brand:#d9ebf4;--card:#fff;--fg:#17222c;--on-fg:#fff;--fg-hover:#2f3f4c;--muted:#55626d;--border:#d8e0e6;--hover:#f4f7f9;
--dot:rgba(23,34,44,.14);--ring:#2f6f93;--bad:#b3121d;--bad-bg:#fbe0df`;
const DARK = `--brand:#243b49;--card:#1c262f;--fg:#edf3f6;--on-fg:#17222c;--fg-hover:#cfdbe2;--muted:#a6b4be;--border:#35434f;--hover:#232f39;
--dot:rgba(237,243,246,.12);--ring:#7bbfe2;--bad:#ff7a5c;--bad-bg:#43211c`;

// The dashboard keeps the theme choice in localStorage under "theme" (next-themes). The page is on the
// same origin, so it reads that choice before the first paint. Without the script it follows the system.
const THEME_SCRIPT = `try{var t=localStorage.getItem("theme");if(t==="light"||t==="dark")document.documentElement.classList.add(t)}catch(e){}`;

const TOKENS = `
:root{color-scheme:light;${LIGHT}}
html.dark{color-scheme:dark;${DARK}}
@media (prefers-color-scheme:dark){html:not(.light){color-scheme:dark;${DARK}}}`;

const BASE = `
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%}
body{margin:0;min-height:100vh;min-height:100dvh;background:var(--brand);color:var(--fg);font:16px/1.5 "Instrument Sans",system-ui,-apple-system,"Segoe UI",sans-serif;overflow-x:hidden}
::selection{background:var(--fg);color:var(--on-fg)}
.form{display:grid;gap:12px;width:100%;max-width:640px}
.bar{display:flex;flex-direction:column;border:2px solid var(--fg);border-radius:10px;background:var(--card)}
.field{position:relative;display:flex;align-items:center;gap:12px;height:68px;padding:0 4px 0 16px;border-radius:7px;cursor:text;transition:background-color .15s}
.field:hover,.field:focus-within{background:var(--hover)}
.field:focus-within{box-shadow:inset 0 0 0 2px var(--ring)}
.field .key{width:20px;height:20px;flex:none;color:var(--muted)}
.field input{flex:1;width:100%;min-width:0;height:44px;padding:0;border:0;background:none;color:var(--fg);font:inherit;font-size:16px;line-height:normal;caret-color:var(--fg);outline:none}
.field input::placeholder{color:var(--muted);opacity:1;line-height:normal}
.sr{position:absolute;width:1px;height:1px;margin:-1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.peek{flex:none;width:44px;height:44px;display:grid;place-items:center;border:0;border-radius:7px;background:none;color:var(--muted);cursor:pointer}
.peek:hover{color:var(--fg);background:var(--card)}
.peek:focus-visible,.go:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.peek svg{width:20px;height:20px}.peek .off{display:none}.peek[aria-pressed=true] .on{display:none}.peek[aria-pressed=true] .off{display:block}
.go{margin:4px 12px 12px;height:50px;padding:0 28px;border:0;border-radius:7px;background:var(--fg);color:var(--on-fg);font:inherit;font-size:17px;font-weight:500;cursor:pointer;transition:background-color .15s}
.go:hover{background:var(--fg-hover)}
.go[aria-busy=true]{cursor:progress;opacity:.7}
.error{justify-self:start;margin:0;padding:6px 12px;border-radius:7px;background:var(--bad-bg);color:var(--bad);font-size:14px;font-weight:600}
@media (min-width:768px){
.bar{flex-direction:row;align-items:center;gap:8px;height:72px;padding:8px}
.field{flex:1;gap:14px;height:100%;padding:0 8px 0 16px}
.field input{font-size:17px}
.go{margin:0;height:100%;min-width:160px}}
.walker{position:absolute;left:0;bottom:100%;width:var(--ck);height:var(--ck);margin-bottom:calc(var(--ck) * -.06);pointer-events:none;will-change:transform;z-index:2}
.walker img{display:block;width:100%;height:100%;transition:transform .2s}
.walker.left img{transform:scaleX(-1)}
.bubble{position:absolute;letter-spacing:0;line-height:1.4;left:calc(100% - var(--ck) * .1);bottom:calc(var(--ck) * .62);white-space:nowrap;padding:6px 12px;border:1px solid var(--border);border-radius:14px 14px 14px 4px;background:var(--card);color:var(--fg);font-size:13px;font-weight:600;transition:opacity .2s}
.walker.bl .bubble{left:auto;right:calc(100% - var(--ck) * .1);border-radius:14px 14px 4px 14px}
.bubble:empty{opacity:0}
@media (prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important}}`;

// The logo is as wide as the screen allows, up to 620px, and Checky walks on top of its letters. The background has the
// tint of the start page band.
const PAGE_CSS = `
.page{--ck:clamp(72px,11vw,140px);min-height:100vh;min-height:100dvh;display:grid;grid-template-columns:minmax(0,1fr);align-content:center;justify-items:center;gap:40px;padding:120px 16px 64px;position:relative;isolation:isolate;overflow:hidden}
.page::before{content:"";position:absolute;inset:0;z-index:-1;background-image:radial-gradient(var(--dot) 1.2px,transparent 1.2px);background-size:28px 28px;-webkit-mask:radial-gradient(70% 60% at 50% 45%,#000,transparent);mask:radial-gradient(70% 60% at 50% 45%,#000,transparent)}
.word{position:relative;width:min(620px,100%);margin:0;text-align:center}
.word .logo{display:block;width:100%;aspect-ratio:123/35;background:currentColor;-webkit-mask:url("${LOGO}") center/contain no-repeat;mask:url("${LOGO}") center/contain no-repeat}
/* The track is the top edge of the letters: right of the face, whose curl stands higher. */
.word .track{position:absolute;left:32%;right:0;top:25%;height:0}
.sub{margin:-12px 0 0;color:var(--fg);font-size:18px;text-align:center;text-wrap:balance}`;

function pageBody(form: string): string {
  const wordmark = LOGO ? `<span class="logo" role="img" aria-label="Checky"></span>` : "Checky";
  return `<div class="page"><main style="display:contents">
<h1 class="word">${wordmark}<span class="track" data-track>${WALKER}</span></h1>
<p class="sub">Notes about a codebase, each one traced to a line of code.</p>
<section style="display:contents" aria-label="Log in">${form}</section></main></div>`;
}

const WALKER = `<div class="walker" id="checky" aria-hidden="true"><div class="bubble" id="says"></div><img alt="" src="__MOOD__" draggable="false"></div>`;

const EYE = `<svg class="on" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/></svg>`;
const EYE_OFF = `<svg class="off" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10.6 5.1A10.4 10.4 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-2.2 3.1M6.6 6.6A17.6 17.6 0 0 0 2 12s3.5 7 10 7a9.7 9.7 0 0 0 5.4-1.6"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2M2 2l20 20"/></svg>`;

const KEY = `<svg class="key" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z"/><circle cx="16.5" cy="7.5" r=".5" fill="currentColor"/></svg>`;

// Looks like the picker of the start page. The label is hidden because the placeholder says the
// same thing, but screen readers still need it.
function form(message: string): string {
  const invalid = message ? ` aria-invalid="true" aria-describedby="error"` : "";
  return `<form class="form" method="post" action="/login" id="login">
<div class="bar"><div class="field">${KEY}<label class="sr" for="password">Password from your invite link</label>
<input id="password" name="password" type="password" placeholder="Password from your invite link" autocomplete="current-password" autocorrect="off" autocapitalize="none" spellcheck="false" required autofocus maxlength="200"${invalid}>
<button class="peek" type="button" aria-label="Show password" aria-pressed="false" aria-controls="password">${EYE}${EYE_OFF}</button></div>
<button class="go" type="submit">Let me in</button></div>
${message ? `<p class="error" id="error" role="alert">${message}</p>` : ""}</form>`;
}

/** Walks Checky along its track, and changes its mood with what happens in the form. */
const SCRIPT = (start: Mood, hold: number) => `(() => {
const SRC = ${JSON.stringify(MOOD_SRC)}, SAYS = ${JSON.stringify(SAYS)};
const ck = document.getElementById("checky"), img = ck && ck.querySelector("img"), says = document.getElementById("says");
const track = document.querySelector("[data-track]"), pw = document.getElementById("password");
const peek = document.querySelector(".peek"), form = document.getElementById("login"), go = form && form.querySelector(".go");
if (!ck || !track || !pw) return;
const still = matchMedia("(prefers-reduced-motion: reduce)");
let mood = "", x = -1, dir = 1, until = 0, last = 0, idleUntil = 0, typedAt = 0, busy = false;
const SPEED = 42;
function show(m) {
  if (m === mood) return;
  mood = m;
  if (SRC[m]) img.src = SRC[m];
  says.textContent = m === "walk" ? "" : SAYS[m];
}
// A mood that holds for a while after a failed post. Typing ends it early.
function hold(m, ms) { show(m); until = performance.now() + ms; }
function free() { until = 0; }
function want(now) {
  if (busy) return "thinking";
  if (now < until) return mood;
  if (peek && peek.getAttribute("aria-pressed") === "true" && pw.value) return "shy";
  if (pw.value && now - typedAt < 2600) return "shy";
  if (now < idleUntil) return "calm";
  return "walk";
}
function frame(now) {
  const dt = Math.min(64, now - (last || now)) / 1000;
  last = now;
  const room = Math.max(0, track.clientWidth - ck.offsetWidth);
  if (x < 0) x = room * (${start === "walk" ? "0.15" : "0.5"});
  const m = want(now);
  show(m);
  if (m === "walk" && !still.matches) {
    x += dir * SPEED * dt;
    if (x >= room || x <= 0) {
      x = Math.max(0, Math.min(room, x));
      dir = -dir;
      idleUntil = now + 1400;
    } else if (Math.random() < dt * 0.06) {
      idleUntil = now + 1800;
    }
  } else if (still.matches && mood === "walk") {
    show("calm");
  }
  x = Math.min(x, room);
  ck.style.transform = "translateX(" + x.toFixed(1) + "px)";
  ck.classList.toggle("left", dir < 0);
  ck.classList.toggle("bl", x > room / 2);
  requestAnimationFrame(frame);
}
pw.addEventListener("input", () => { typedAt = performance.now(); free(); });
// Clicks anywhere in the box should land in the input, not just on the text.
const field = pw.closest(".field");
if (field) field.addEventListener("click", (e) => { if (!e.target.closest(".peek")) pw.focus(); });
if (peek) peek.addEventListener("click", () => {
  const on = peek.getAttribute("aria-pressed") !== "true";
  peek.setAttribute("aria-pressed", String(on));
  pw.type = on ? "text" : "password";
  free();
});
if (form) form.addEventListener("submit", () => {
  busy = true;
  if (go) { go.setAttribute("aria-busy", "true"); go.textContent = "Checking…"; }
});
// Back from another page with the browser's back button: the form is fresh again.
addEventListener("pageshow", (e) => { if (e.persisted) { busy = false; if (go) { go.removeAttribute("aria-busy"); go.textContent = "Let me in"; } } });
${hold ? `hold(${JSON.stringify(start)}, ${hold});` : ""}
requestAnimationFrame(frame);
})();`;

const START: Record<LoginState, [Mood, number]> = {
  "": ["walk", 0],
  wrong: ["oops", 3600],
  limit: ["sleepy", 600_000],
  bad: ["confused", 3600],
};

export function loginHtml(message: string, state: LoginState): string {
  const [start, holdMs] = START[state];
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><script>${THEME_SCRIPT}</script><title>checky · login</title>${ICON ? `<link rel="icon" href="${ICON}">` : ""}
<style>${fontFaces}${TOKENS}${BASE}${PAGE_CSS}</style></head><body>
${pageBody(form(message)).replace("__MOOD__", MOOD_SRC[start] || MOOD_SRC.walk)}
<script>${SCRIPT(start, holdMs)}</script>
</body></html>`;
}

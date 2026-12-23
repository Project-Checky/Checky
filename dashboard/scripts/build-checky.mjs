// Writes everything that shows Checky (docs/adr/0357):
//   public/checky/a/<mood>.svg        the drawing with its motion
//   public/checky/a/still/<mood>.svg  the same drawing without the motion
//   public/checky/a/small/<mood>.svg  the head alone, for 32px and below
//   public/checky/logo-*.svg          the logo, with the same head
//   src/lib/mascotBox.ts              where the figure stands in its square
// Run: pnpm build:checky. Edit this file, not the files above: scripts/mascot.test.mjs fails when they differ.
//
// Each animated file carries its own <style>. Browsers run CSS animations inside an SVG that a page shows
// with <img>, and the media query for reduced motion switches them off.

import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");

/** His colours. No gradients: they blur at the sizes the lists show him in. */
export const COLORS = {
  ink: "#17222c",
  /** The thin line around his ink outline on a dark page. */
  edge: "#e4f1f8",
  /** The outline of the small heads on a dark page, where two lines do not fit. */
  smallOutlineOnDark: "#b7d3e8",
  body: "#9ad8f7",
  shade: "#74bde8",
  limb: "#8accf2",
  foot: "#5aa9dc",
  white: "#ffffff",
  blush: "#f58fae",
  coral: "#fb7185",
  yellow: "#fbbf24",
  sky: "#38bdf8",
  plaster: "#f9d0bf",
  /** The pen of DESIGN.md (`marker` in the light theme). */
  pen: "#f03a6a",
};
const C = COLORS;
const O = C.ink;
/** A line of the face, or of anything else drawn on his body. */
const S = (w, c) => `stroke="${c || O}" stroke-width="${w}"`;
/** An outline: a line with the page behind it. On a dark page it gets the light edge. */
const SO = (w) => `class="ol" ${S(w)}`;

// Parts of the figure.
const shadow = `<ellipse class="shd" cx="60" cy="109" rx="36" ry="5" fill="${O}" opacity=".13"/>`;
const FOOT = { cy: 103, ry: 5 };
const foot = (x, c) => `<g class="${c || ""}"><ellipse cx="${x}" cy="${FOOT.cy}" rx="9" ry="${FOOT.ry}" fill="${C.foot}" ${SO(3)}/></g>`;
const feet = foot(44) + foot(76);
/** `line` is S for a limb that lies on the body. */
const limb = (x, y, r, ry = 9, line = SO) =>
  `<ellipse cx="${x}" cy="${y}" rx="6" ry="${ry}" transform="rotate(${r} ${x} ${y})" fill="${C.limb}" ${line(3)}/>`;
// An arm turns around the point where it meets the body (px, py).
const arm = (c, [x, y, r, px, py], m) =>
  `<g class="${m || ""}"><g class="${c}" style="transform-origin:${px}px ${py}px">${limb(x, y, r)}</g></g>`;
// Two flat tones: the shade is what the lighter shape leaves free at the right and the bottom.
const body =
  `<rect x="22" y="38" width="76" height="64" rx="26" fill="${C.shade}"/><rect x="22" y="38" width="70" height="57" rx="25" fill="${C.body}"/>` +
  `<rect x="22" y="38" width="76" height="64" rx="26" ${SO(3)}/><ellipse cx="38.5" cy="50" rx="7" ry="3.2" transform="rotate(-38 38.5 50)" fill="#fff" opacity=".75"/>`;
const CURL = "M58 41C55 31 60 23 68 24C74 25.5 73 33.5 67 33C63 32.6 63.5 28 66.5 28.5";
const hair = `<g class="hair"><path d="${CURL}" ${SO(9)}/><path d="${CURL}" stroke="${C.shade}" stroke-width="4.6"/></g>`;
const eye = (x, y, r) =>
  `<circle cx="${x}" cy="${y}" r="${r}" fill="${O}"/><circle cx="${x + r * 0.34}" cy="${y - r * 0.34}" r="${r * 0.36}" fill="#fff"/><circle cx="${x - r * 0.32}" cy="${y + r * 0.36}" r="${r * 0.16}" fill="#fff" opacity=".85"/>`;
const blush = (y, a, b, s) =>
  [a, b].map((x) => `<ellipse cx="${x}" cy="${y}" rx="${5 * s}" ry="${3 * s}" fill="${C.blush}" opacity=".75"/>`).join("");
const wideEye = (x, y) =>
  `<g class="wide fb"><circle cx="${x}" cy="${y}" r="8.5" fill="${C.white}" ${S(2.6)}/><circle cx="${x}" cy="${y}" r="3.6" fill="${O}"/><circle cx="${x + 1.3}" cy="${y - 1.3}" r="1.3" fill="#fff"/></g>` +
  `<g class="lid fb" style="transform-box:fill-box;opacity:0"><path d="M36.5 ${y}a9.5 9.5 0 0 1 19 0z" transform="translate(${x - 46} 0)" fill="${C.body}" ${S(2.6)}/></g>`;
const star = (x, y, s, c) =>
  `<g class="st fb ${c || ""}"><path transform="translate(${x} ${y}) scale(${s})" d="M0-9q1.5 7.5 9 9q-7.5 1.5-9 9q-1.5-7.5-9-9q7.5-1.5 9-9z" fill="${C.yellow}" ${SO(2.3 / s)}/></g>`;
const question = (x, y, c, hidden) => {
  const d = "M-4.5-4q0-6 5-6t5 5q0 3-4.5 5q-1 .6-1 3.5";
  const t = `transform="translate(${x} ${y})"`;
  return `<g class="${c}"${hidden ? ' style="opacity:0"' : ""}><path ${t} d="${d}" ${SO(6.5)}/><path ${t} d="${d}" stroke="${C.coral}" stroke-width="3.2"/><path ${t} d="M-.5 9.5v.01" ${SO(6.5)}/><path ${t} d="M-.5 9.5v.01" stroke="${C.coral}" stroke-width="3.2"/></g>`;
};
const zed = (x, y, s, c) => {
  const t = `transform="translate(${x} ${y}) scale(${s})"`;
  return `<g class="z fb ${c}"><path ${t} d="M-3-3.5h6l-6 7h6" ${SO(4.2 / s)}/><path ${t} d="M-3-3.5h6l-6 7h6" stroke="${C.sky}" stroke-width="${2 / s}"/></g>`;
};

// A hand held flat over an eye, fingers up. side -1 is the left hand, 1 the right.
const mitt = (x, y, side) =>
  `<g transform="rotate(${side * 14} ${x} ${y})"><rect x="${x - 9}" y="${y - 11}" width="18" height="20" rx="8" fill="${C.limb}" ${S(3)}/>` +
  `<path d="M${x - 3} ${y - 10.5}v6M${x + 3} ${y - 10.5}v6" ${S(2.2)}/><ellipse cx="${x - side * 4}" cy="${y + 2}" rx="2" ry="4" fill="#fff" opacity=".5"/></g>`;

// His pen, with the tip at (x, y).
const pen = (x, y) =>
  `<g transform="translate(${x} ${y}) rotate(14)"><path d="M-2.6-7L0 0L2.6-7z" fill="${C.pen}" ${SO(2.2)}/>` +
  `<rect x="-4.6" y="-31" width="9.2" height="24" rx="2.4" fill="${C.pen}" ${SO(2.6)}/><path d="M-4.6-24.5h9.2" ${SO(2.2)}/></g>`;

export const DRAWINGS = {
  calm:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [99, 78, -12, 95, 70]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="bk fb">${eye(46, 79, 6.5)}</g><g class="bk fb">${eye(74, 79, 6.5)}</g>` +
    `<path d="M55 88q2.5 3 5 0q2.5 3 5 0" ${S(3)}/>${blush(88, 35, 85, 1)}</g></g>`,
  attentive:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [102, 66, 58, 95, 72]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="brw"><path d="M68 66q7-4.5 13-1.5" ${S(3)}/></g>` +
    `<g class="bk fb">${eye(48, 79, 6.5)}</g><g class="bk fb">${eye(76, 79, 6.5)}</g>` +
    `<ellipse cx="61" cy="91.5" rx="2.8" ry="3.2" fill="${O}"/>${blush(89, 35, 86, 0.9)}</g></g>` +
    `<g class="ping"><path d="M108 46l6-5M110 56h7M108 66l6 4" ${S(3.5, C.sky)}/></g>`,
  alarmed:
    shadow + feet + arm("aL", [17, 60, -28, 24, 66]) + arm("aR", [103, 60, 28, 96, 66]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="brw"><path d="M38.5 67q5-5 11-2M81.5 67q-5-5-11-2" ${S(3)}/></g>` +
    `${wideEye(46, 80)}${wideEye(74, 80)}` +
    `<g class="mO"><ellipse cx="60" cy="93.5" rx="4.2" ry="5.2" fill="${O}"/><ellipse cx="60" cy="96" rx="2.4" ry="1.6" fill="${C.coral}"/></g>` +
    `<g class="mS" style="opacity:0"><ellipse cx="63" cy="94" rx="2.6" ry="2.2" fill="${O}"/></g>${blush(90, 34, 86, 0.7)}</g></g>` +
    `<g class="puff fb" style="opacity:0"><circle cx="70" cy="97" r="3.5" fill="${C.white}" ${SO(2)}/><circle cx="75.5" cy="99" r="4.5" fill="${C.white}" ${SO(2)}/><circle cx="81" cy="96.5" r="3" fill="${C.white}" ${SO(2)}/></g>` +
    `<g class="pop fb"><path d="M90 30l-3 7l8-3z" fill="${C.coral}" ${SO(2.5)}/><circle cx="100" cy="20" r="12" fill="${C.coral}" ${SO(2.6)}/>` +
    `<ellipse cx="96" cy="14.5" rx="4" ry="2.4" transform="rotate(-30 96 14.5)" fill="#fff" opacity=".55"/><path d="M100 13.5v8M100 26.5v.01" stroke="#fff" stroke-width="4"/></g>`,
  happy:
    shadow +
    `<g class="jump">${foot(44, "fL")}${foot(76, "fR")}${arm("aL", [17, 54, -40, 24, 61], "mL")}${arm("aR", [103, 54, 40, 96, 61], "mR")}` +
    `<g class="tor">${hair}${body}</g><g class="fc"><path d="M40 81q6-8 12 0M68 81q6-8 12 0" ${S(3.5)}/>` +
    `<path d="M53 86q7 10 14 0z" fill="${O}" ${S(3)}/><path d="M56.5 90.5q3.5-2.5 7 0q-3.5 3-7 0z" fill="${C.coral}"/>${blush(88, 34, 86, 1.1)}</g></g>` +
    star(17, 24, 1) + star(106, 30, 0.7, "s2") + star(98, 9, 0.45, "s3"),
  thinking:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) +
    `<g class="hd">${hair}${body}<path d="M66 66q6-4 12-2" ${S(3)}/><path d="M40 68.5q5-2 10-1" ${S(3)}/>` +
    `<g class="bk fb"><g class="look">${eye(46, 78, 6.5)}</g></g><g class="bk fb"><g class="look">${eye(74, 78, 6.5)}</g></g>` +
    `<path d="M49 92q5-2 10 0" ${S(3)}/>${blush(89, 34, 86, 0.9)}<g class="chin" style="transform-origin:95px 80px">${limb(79, 92, 60, 10, S)}</g></g>` +
    `<g class="trail"><circle cx="90" cy="32" r="1.8" fill="#fff" ${SO(1.8)}/><circle cx="95" cy="24" r="2.8" fill="#fff" ${SO(2)}/></g>` +
    `<rect x="91" y="3.5" width="26" height="15" rx="7.5" fill="${C.white}" ${SO(2.4)}/>` +
    `<circle class="dot" cx="98" cy="11" r="2" fill="${O}"/><circle class="dot d2" cx="104" cy="11" r="2" fill="${O}"/><circle class="dot d3" cx="110" cy="11" r="2" fill="${O}"/>`,
  confused:
    shadow + feet + arm("aL", [18, 66, -38, 24, 70]) + arm("aR", [102, 66, 38, 96, 70]) +
    `<g class="hd">${hair}${body}<path d="M38.5 66q5-5 11-2" ${S(3)}/><path d="M69 71l10 1" ${S(3)}/>` +
    `<g class="bk fb"><g class="look">${eye(46, 79, 6.8)}</g></g><g class="look">${eye(74, 80, 4.8)}</g>` +
    `<path d="M54 93.5l11-3" ${S(3)}/>${blush(89, 34, 86, 0.85)}</g>` +
    question(100, 26, "q1", true) + question(18, 30, "q2"),
  sleepy:
    shadow + feet + arm("aL", [22, 82, 8, 25, 72]) + arm("aR", [98, 82, -8, 95, 72]) +
    `<g class="hd"><g style="transform:rotate(30deg);transform-origin:60px 41px">${hair}</g>${body}<path d="M39 79q7 5 14 0M67 79q7 5 14 0" ${S(3.5)}/>` +
    `<ellipse class="mo fb" cx="60" cy="92" rx="2.6" ry="3.2" fill="${O}"/>${blush(88, 34, 86, 0.9)}</g>` +
    zed(89, 35, 0.9, "z1") + zed(96, 26, 1.1, "z2") + zed(104, 17, 1.3, "z3"),
  oops:
    shadow + feet +
    `<g class="hd"><g class="scr" style="transform-origin:28px 66px">${limb(24, 46, 18, 11)}</g>${hair}${body}` +
    `<g transform="translate(80 48) rotate(40)"><rect x="-9" y="-3.5" width="18" height="7" rx="3.5" fill="${C.plaster}" ${S(2)}/><rect x="-3" y="-3.5" width="6" height="7" fill="#f2b39c"/><circle cx="-6" cy="0" r=".7" fill="#d98e75"/><circle cx="6" cy="0" r=".7" fill="#d98e75"/></g>` +
    `<path d="M40 70l9-2.5M80 70l-9-2.5" ${S(3)}/><g class="bk fb">${eye(45, 81, 6)}</g><g class="bk fb">${eye(73, 81, 6)}</g>` +
    `<path d="M54 92q3 2.5 6 0q3-2.5 6 0" ${S(3)}/>${blush(89, 34, 86, 1)}</g>` +
    arm("aR", [99, 78, -12, 95, 70]) +
    `<g class="drp"><path d="M100 44q5 7.5 0 10.5q-5-3 0-10.5z" fill="#dbeafe" ${SO(2.3)}/></g>`,
  walk:
    shadow + foot(44, "fL") + foot(76, "fR") + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [99, 78, -12, 95, 70]) +
    `<g class="hd">${hair}${body}<g class="fc" style="transform:translateX(2.5px)"><g class="bk fb">${eye(47, 79, 6.5)}</g><g class="bk fb">${eye(75, 79, 6.5)}</g>` +
    `<path d="M55 87q6 7 12 0z" fill="${O}" ${S(3)}/>${blush(88, 36, 86, 1)}</g></g>`,
  shy:
    shadow + feet +
    `<g class="hd">${hair}${body}<g class="fc">${eye(46, 79, 6.5)}${eye(74, 79, 6.5)}` +
    `<path d="M54 93q3-2.5 6 0q3 2.5 6 0" ${S(3)}/><g class="bls">${blush(89, 34, 86, 1.25)}</g>` +
    `<g class="hL">${mitt(45, 78, -1)}</g><g class="hR"><g class="pk">${mitt(75, 78, 1)}</g></g></g></g>`,
  waving:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [103, 53, 32, 96, 61]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="bk fb">${eye(46, 78, 6.5)}</g><g class="bk fb">${eye(74, 78, 6.5)}</g>` +
    `<path d="M53 87q7 9 14 0z" fill="${O}" ${S(3)}/><path d="M56.5 91q3.5-2.2 7 0q-3.5 2.6-7 0z" fill="${C.coral}"/>${blush(88, 34, 86, 1)}</g></g>` +
    `<g class="dash"><path d="M100 36l-3-4M107.5 33v-6M115 36l2.5-4" ${S(3.5, C.sky)}/></g>`,
  marking:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) +
    `<path class="ink" pathLength="100" d="M87.5 113q8-2.5 16.5-2" stroke="${C.pen}" stroke-width="3.6"/>` +
    `<g class="hd">${hair}${body}<g class="fc"><path d="M69 66q6-4 12-1" ${S(3)}/><g class="bk fb">${eye(49, 80, 6.5)}</g><g class="bk fb">${eye(77, 80, 6.5)}</g>` +
    `<path d="M57 90q6 5.5 12 0" ${S(3)}/>${blush(89, 37, 88, 0.9)}</g></g>` +
    `<g class="pen">${pen(104, 110)}${limb(100.5, 88, -48)}</g>`,
};

/*
  The head of the logo, in a box of 24 x 27. Below 33px the figure has no room for arms, light and props, so the
  lists show this head with the eyes and the mouth of the mood, filled with his blue. It is also his logo.
*/
const HEAD = { x: 2.1, y: 9.6, width: 19.8, height: 15.8, rx: 6 };
const HEAD_CURL = "M11.2 9.4C9.5 5 11 1.6 14 1.6c2.9 0 3.2 4.2.4 4.3";
const headShape = (w, fill, line) => {
  const box = Object.entries(HEAD).map(([key, value]) => `${key}="${value}"`).join(" ");
  return `<g fill="none" ${line(w)} stroke-linecap="round"><path d="${HEAD_CURL}"/><rect ${box}${fill ? ` fill="${fill}"` : ""}/></g>`;
};
const dot = (x, r, c = O, y = 18.8) => `<circle cx="${x}" cy="${y}" r="${r}" fill="${c}"/>`;
const dots = (r = 1.9, dx = 0, y = 17.4) => dot(8.3 + dx, r, O, y) + dot(15.7 + dx, r, O, y);
const mark = (d, w = 1.7) => `<path d="${d}" ${S(w)}/>`;

/** The faces of the small set: at most two eyes and a mouth. */
export const SMALL_FACES = {
  calm: dots(1.9, 0, 18.3),
  attentive: dots(1.9, 0.5) + `<circle cx="12.5" cy="21.9" r="1.2" fill="${O}"/>`,
  alarmed: dot(8, 2.7, C.white, 16.8) + dot(16, 2.7, C.white, 16.8) + dot(8, 1.4, O, 16.8) + dot(16, 1.4, O, 16.8) + `<ellipse cx="12" cy="21.9" rx="1.5" ry="1.7" fill="${O}"/>`,
  happy: mark("M6.3 17.9q2-2.6 4 0M13.7 17.9q2-2.6 4 0") + `<path d="M9.6 20.4q2.4 3.6 4.8 0z" fill="${O}" ${S(1)}/>`,
  thinking: dots(1.9, 0.9, 16.4) + mark("M10 21.8h4"),
  confused: dot(8.3, 2.1, O, 17.2) + dot(15.7, 1.4, O, 17.2) + mark("M10 22.3l4.2-1.2"),
  sleepy: mark("M6.2 17.6q2 2.2 4 0M13.8 17.6q2 2.2 4 0"),
  oops: dots() + mark("M9.8 22.4q2.2-2 4.4 0"),
  walk: dots() + mark("M9.8 21.2q2.2 2 4.4 0"),
  shy: mark("M6.6 15.9l3 1.7l-3 1.7M17.4 15.9l-3 1.7l3 1.7") + mark("M10.6 22.2h2.8"),
  waving: dots() + mark("M9.8 21.2q2.2 2 4.4 0"),
  marking: dots(1.9, 0.6) + mark("M10.4 21.2q2.2 2 4.4 0"),
};

// Motion. Parts move on their own: arms turn at the shoulder, eyes blink, the head breathes or tilts.
const BASE = `svg g,svg ellipse{transform-box:view-box}.fb{transform-box:fill-box!important;transform-origin:center}
.hd{transform-origin:60px 102px}.shd{transform-origin:60px 108px}.fc{transform-origin:60px 70px}.hair{transform-origin:60px 41px}
.bk{animation:blink 4.8s ease-in-out infinite}
@media (prefers-reduced-motion:reduce){*{animation:none!important}}`;

const RULES = {
  calm: `.calm .aL{animation:swL 4s ease-in-out infinite alternate}.calm .aR{animation:swR 4s ease-in-out infinite alternate}
.calm .hd{animation:breathe 2s ease-in-out infinite alternate}.calm .fc{animation:par 4s ease-in-out infinite alternate}
.calm .shd{animation:shB 2s ease-in-out infinite alternate}.calm .hair{animation:hsw 2s ease-in-out infinite alternate}`,
  attentive: `.attentive .aL{animation:swL 4s ease-in-out infinite alternate}.attentive .aR{animation:point 1.1s ease-in-out infinite alternate}
.attentive .hd{animation:tilt 2.6s ease-in-out infinite alternate}.attentive .fc{animation:turn 2.6s ease-in-out infinite alternate}
.attentive .brw{animation:brw 2.6s ease-in-out infinite alternate}.attentive .hair{animation:hat 2.6s ease-in-out infinite alternate}
.ping{animation:fade 1.1s ease-in-out infinite alternate}`,
  alarmed: `.alarmed *{animation-duration:5s!important;animation-iteration-count:infinite;animation-timing-function:ease-in-out}
.alarmed .bk{animation:none}
.alarmed .hd{animation-name:aHd}.alarmed .fc{animation-name:aFc}.alarmed .shd{animation-name:aSh}
.alarmed .aL{animation-name:aL}.alarmed .aR{animation-name:aR}.alarmed .brw{animation-name:aBrw}.alarmed .wide{animation-name:aWide}
.alarmed .lid{transform-origin:50% 0;animation-name:aLid}.alarmed .mO{animation-name:aMO}.alarmed .mS{animation-name:aMS}
.alarmed .puff{animation-name:aPuff}.alarmed .pop{transform-origin:20% 100%;animation-name:aPop}.alarmed .hair{animation-name:aHair}`,
  happy: `.happy *{animation-duration:3.6s!important;animation-iteration-count:infinite;animation-timing-function:ease-in-out}
.happy .jump{transform-origin:60px 108px;animation-name:hJump}.happy .shd{animation-name:hSh}
.happy .tor{transform-origin:60px 70px;animation-name:hTor}.happy .fc{animation-name:hFc}
.happy .mL{animation-name:hML}.happy .mR{animation-name:hMR}.happy .fL{animation-name:hFL}.happy .fR{animation-name:hFR}
.happy .tor,.happy .fc,.happy .mL,.happy .mR,.happy .fL,.happy .fR{animation-timing-function:linear!important}
.happy .aL{animation-name:hL}.happy .aR{animation-name:hR}.happy .hair{animation-name:hHair}
.happy .st{animation-name:hStar}.happy .st.s2{animation-delay:.08s}.happy .st.s3{animation-delay:.16s}`,
  thinking: `.thinking .hd{animation:tTilt 2.4s ease-in-out infinite alternate}.thinking .look{animation:tLook 1.6s ease-in-out infinite alternate}
.thinking .chin{animation:tTap .6s ease-in-out infinite alternate}.thinking .aL{animation:swL 4s ease-in-out infinite alternate}
.thinking .hair{animation:hsw 2.4s ease-in-out infinite alternate}
.dot{animation:dot 1.2s ease-in-out infinite}.d2{animation-delay:.2s}.d3{animation-delay:.4s}
.trail{animation:fade 1.2s ease-in-out infinite alternate}`,
  confused: `.confused .hd{animation:cTilt 3s ease-in-out infinite}.confused .look{animation:cLook 3s ease-in-out infinite}
.confused .aL{animation:cShL 3s ease-in-out infinite}.confused .aR{animation:cShR 3s ease-in-out infinite}
.confused .hair{animation:cHair 3s ease-in-out infinite}
.q1{transform-origin:100px 28px;animation:q1 3s ease-in-out infinite}.q2{transform-origin:18px 32px;animation:q2 3s ease-in-out infinite}`,
  sleepy: `.sleepy .hd{animation:sBr 3.2s ease-in-out infinite alternate}.sleepy .shd{animation:shB 3.2s ease-in-out infinite alternate}
.sleepy .mo{animation:sMo 3.2s ease-in-out infinite alternate}.sleepy .hair{animation:sHair 3.2s ease-in-out infinite alternate}
.sleepy .aL{animation:swL 6.4s ease-in-out infinite alternate}.sleepy .aR{animation:swR 6.4s ease-in-out infinite alternate}
.z{animation:z 3.6s ease-out infinite}.z2{animation-delay:1.2s}.z3{animation-delay:2.4s}`,
  oops: `.oops .hd{animation:oBow 2.8s ease-in-out infinite}.oops .scr{animation:oScr .28s ease-in-out infinite alternate}
.oops .aR{animation:swR 4s ease-in-out infinite alternate}.oops .hair{animation:oHair .56s ease-in-out infinite alternate}
.oops .drp{animation:dr 2.8s ease-in infinite}`,
  walk: `.walk .fL,.walk .fR{animation:wFt .56s linear infinite}.walk .fR{animation-delay:-.28s}
.walk .hd{animation:wBob .28s ease-in-out infinite alternate}.walk .shd{animation:wSh .28s ease-in-out infinite alternate}
.walk .aL,.walk .aR{animation:wArL .56s ease-in-out infinite}.walk .aR{animation-name:wArR}
.walk .hair{animation:wHair .28s ease-in-out infinite alternate}`,
  shy: `.shy .hd{animation:yTilt 1.8s ease-in-out infinite alternate}.shy .hair{animation:hsw 1.8s ease-in-out infinite alternate}
.shy .hL,.shy .hR{animation:yHand .9s ease-in-out infinite alternate}.shy .hR{animation-delay:-.45s}
.shy .pk{animation:yPeek 3.6s ease-in-out infinite}.shy .bls{animation:fade 1.8s ease-in-out infinite alternate}`,
  // One 6s loop: the right arm waves and drops to its side, then the left arm jabs down at the search button below while the body bounces.
  waving: `.waving .aR{animation:wave 6s ease-in-out infinite}.waving .hd{animation:wHd 6s ease-in-out infinite}
.waving .fc{animation:wLook 6s ease-in-out infinite}
.waving .aL{animation:wPt 6s ease-in-out infinite}.waving .hair{animation:hsw 1.2s ease-in-out infinite alternate}
.waving .dash{animation:wDash 6s ease-in-out infinite}`,
  // One cycle of 2.4s, as long as the companion plays it (CYCLE_MS): he sets the pen down, draws the line and looks at it.
  marking: `.marking .pen{animation:mPen 2.4s ease-in-out infinite}.marking .ink{stroke-dasharray:100 300;animation:mInk 2.4s ease-in-out infinite}
.marking .hd{animation:mHd 2.4s ease-in-out infinite}.marking .fc{animation:mFc 2.4s ease-in-out infinite}
.marking .hair{animation:hsw 1.2s ease-in-out infinite alternate}.marking .aL{animation:swL 2.4s ease-in-out infinite alternate}`,
};

const KEYFRAMES = {
  blink: "0%,91%,100%{transform:scaleY(1)}94%{transform:scaleY(.08)}97%{transform:scaleY(1)}",
  swL: "from{transform:rotate(-3deg)}to{transform:rotate(5deg)}",
  swR: "from{transform:rotate(3deg)}to{transform:rotate(-5deg)}",
  breathe: "from{transform:none}to{transform:translateY(-.8px) scale(1.012,1.022)}",
  shB: "from{transform:none}to{transform:scale(.97)}",
  par: "from{transform:translateX(-1px)}to{transform:translateX(1px)}",
  hsw: "from{transform:rotate(-5deg)}to{transform:rotate(5deg)}",
  hat: "from{transform:rotate(-2deg)}to{transform:rotate(9deg)}",
  point: "from{transform:rotate(-4deg)}to{transform:rotate(7deg)}",
  tilt: "from{transform:rotate(-1deg)}to{transform:rotate(3deg)}",
  turn: "from{transform:translateX(-.5px)}to{transform:translateX(3.5px) scaleX(.96)}",
  brw: "from{transform:none}to{transform:translateY(-1.6px)}",
  fade: "from{opacity:.3}to{opacity:1}",
  aHd: "0%{transform:none}4%{transform:translateY(-5px) scale(.97,1.05)}9%{transform:scale(1.03,.97)}13%{transform:none}15%{transform:translateX(-1px)}17%{transform:translateX(1px)}19%{transform:translateX(-1px)}21%{transform:translateX(1px)}23%,38%{transform:none}50%,57%{transform:translateY(-2px) scale(1.04,1.06)}70%,82%{transform:translateY(2px) scale(1.04,.93)}94%,100%{transform:none}",
  aHair: "0%{transform:none}4%{transform:scaleY(1.4) rotate(-6deg)}9%{transform:scaleY(1.15) rotate(4deg)}13%{transform:scaleY(1.2) rotate(-3deg)}15%,19%{transform:scaleY(1.15) rotate(-6deg)}17%,21%{transform:scaleY(1.15) rotate(6deg)}38%{transform:scaleY(1.05)}57%{transform:scaleY(1.1)}70%,82%{transform:scaleY(.8) rotate(28deg)}94%,100%{transform:none}",
  aFc: "0%{transform:none}4%{transform:translateY(-3px)}13%,38%{transform:translateY(-1px)}57%{transform:translateY(-2px)}70%,82%{transform:translateY(3px)}100%{transform:none}",
  aSh: "0%{transform:none}4%{transform:scale(.8)}9%{transform:scale(1.05)}13%,100%{transform:none}",
  aL: "0%{transform:none}4%{transform:rotate(-32deg)}12%{transform:rotate(-20deg)}15%,19%{transform:rotate(-23deg)}17%,21%{transform:rotate(-17deg)}35%{transform:rotate(-10deg)}50%,57%{transform:rotate(-20deg)}70%,82%{transform:rotate(42deg)}100%{transform:none}",
  aR: "0%{transform:none}4%{transform:rotate(32deg)}12%{transform:rotate(20deg)}15%,19%{transform:rotate(23deg)}17%,21%{transform:rotate(17deg)}35%{transform:rotate(10deg)}50%,57%{transform:rotate(20deg)}70%,82%{transform:rotate(-42deg)}100%{transform:none}",
  aBrw: "0%{transform:none}4%{transform:translateY(-3.5px)}38%{transform:translateY(-1px)}57%{transform:translateY(-2px)}70%,82%{transform:translateY(2.5px)}100%{transform:none}",
  aWide: "0%{transform:none}4%{transform:scale(1.16)}13%{transform:scale(1.05)}38%,100%{transform:none}",
  aLid: "0%,48%{transform:scaleY(0);opacity:0}50%{transform:scaleY(.15);opacity:1}57%{transform:scaleY(.35)}70%,82%{transform:scaleY(.62);opacity:1}92%{transform:scaleY(0);opacity:1}93%,100%{transform:scaleY(0);opacity:0}",
  aMO: "0%,54%{opacity:1}57%,84%{opacity:0}88%,100%{opacity:1}",
  aMS: "0%,54%{opacity:0}57%,84%{opacity:1}88%,100%{opacity:0}",
  aPuff: "0%,60%{opacity:0;transform:scale(.3)}66%{opacity:1;transform:translate(4px,2px) scale(.8)}86%{opacity:0;transform:translate(18px,8px) scale(1.2)}100%{opacity:0}",
  aPop: "0%{transform:scale(0);opacity:0}4%{transform:scale(1.1);opacity:1}9%{transform:scale(1)}15%,19%{transform:rotate(-6deg)}17%,21%{transform:rotate(6deg)}26%,44%{transform:none;opacity:1}54%,100%{transform:scale(.5);opacity:0}",
  hJump: "0%{transform:none}10%{transform:scale(1.07,.9)}18%{transform:translateY(-12px) scale(.96,1.06)}34%{transform:translateY(-14px)}50%{transform:translateY(0) scale(1.08,.9)}58%{transform:scale(.97,1.04)}64%,100%{transform:none}",
  hHair: "0%{transform:none}10%{transform:scaleY(.8)}18%{transform:scaleY(.75) rotate(10deg)}30%{transform:scaleY(1.1) rotate(-6deg)}50%{transform:scaleY(1.25) rotate(4deg)}56%{transform:scaleY(.8) rotate(-8deg)}64%{transform:scaleY(1.08) rotate(5deg)}72%{transform:rotate(-3deg)}80%,100%{transform:none}",
  hSh: "0%{transform:none}10%{transform:scale(1.08)}18%{transform:scale(.7);opacity:.55}34%{transform:scale(.6);opacity:.45}50%{transform:scale(1.1);opacity:1}64%,100%{transform:none}",
  hTor: "0%,16%{transform:none}20.25%{transform:scaleX(1.04)}24.5%{transform:scaleX(.84)}28.75%{transform:scaleX(1.04)}33%{transform:none}37.25%{transform:scaleX(1.04)}41.5%{transform:scaleX(.84)}45.75%{transform:scaleX(1.04)}50%,100%{transform:none}",
  hFc: "0%,16%{transform:none;opacity:1}20.25%{transform:translateX(21px) scaleX(.71);opacity:1}24.5%{transform:translateX(30px) scaleX(.05);opacity:0}28.75%{transform:translateX(21px) scaleX(-.71);opacity:0}33%{transform:scaleX(-1);opacity:0}37.25%{transform:translateX(-21px) scaleX(-.71);opacity:0}41.5%{transform:translateX(-30px) scaleX(.05);opacity:0}45.75%{transform:translateX(-21px) scaleX(.71);opacity:1}50%,100%{transform:none;opacity:1}",
  hML: "0%,16%{transform:none}20.25%{transform:translateX(12.6px)}24.5%{transform:translateX(43px)}28.75%{transform:translateX(73.4px)}33%{transform:translateX(86px)}37.25%{transform:translateX(73.4px)}41.5%{transform:translateX(43px)}45.75%{transform:translateX(12.6px)}50%,100%{transform:none}",
  hMR: "0%,16%{transform:none}20.25%{transform:translateX(-12.6px)}24.5%{transform:translateX(-43px)}28.75%{transform:translateX(-73.4px)}33%{transform:translateX(-86px)}37.25%{transform:translateX(-73.4px)}41.5%{transform:translateX(-43px)}45.75%{transform:translateX(-12.6px)}50%,100%{transform:none}",
  hFL: "0%,16%{transform:none}20.25%{transform:translateX(4.7px)}24.5%{transform:translateX(16px)}28.75%{transform:translateX(27.3px)}33%{transform:translateX(32px)}37.25%{transform:translateX(27.3px)}41.5%{transform:translateX(16px)}45.75%{transform:translateX(4.7px)}50%,100%{transform:none}",
  hFR: "0%,16%{transform:none}20.25%{transform:translateX(-4.7px)}24.5%{transform:translateX(-16px)}28.75%{transform:translateX(-27.3px)}33%{transform:translateX(-32px)}37.25%{transform:translateX(-27.3px)}41.5%{transform:translateX(-16px)}45.75%{transform:translateX(-4.7px)}50%,100%{transform:none}",
  hL: "0%{transform:none}10%{transform:rotate(25deg)}18%,44%{transform:rotate(-30deg)}52%{transform:rotate(10deg)}64%{transform:rotate(-18deg)}72%{transform:rotate(10deg)}80%{transform:rotate(-18deg)}88%{transform:rotate(10deg)}100%{transform:none}",
  hR: "0%{transform:none}10%{transform:rotate(-25deg)}18%,44%{transform:rotate(30deg)}52%{transform:rotate(-10deg)}64%{transform:rotate(18deg)}72%{transform:rotate(-10deg)}80%{transform:rotate(18deg)}88%{transform:rotate(-10deg)}100%{transform:none}",
  hStar: "0%,50%{transform:scale(0) rotate(0);opacity:0}58%{transform:scale(1.25) rotate(40deg);opacity:1}66%{transform:scale(1) rotate(60deg)}78%{transform:scale(.8) rotate(80deg)}88%{transform:scale(1) rotate(100deg);opacity:1}100%{transform:scale(.4) rotate(130deg);opacity:0}",
  tTilt: "from{transform:rotate(-1deg)}to{transform:rotate(3.5deg)}",
  tLook: "from{transform:translate(0,-.5px)}to{transform:translate(2px,-2px)}",
  tTap: "from{transform:rotate(-4deg)}to{transform:rotate(5deg)}",
  dot: "0%,60%,100%{transform:translateY(0);opacity:.35}30%{transform:translateY(-2px);opacity:1}",
  cTilt: "0%,100%{transform:rotate(-6deg)}45%,55%{transform:rotate(6deg)}",
  cLook: "0%,100%{transform:translateX(-1.8px)}45%,55%{transform:translateX(1.8px)}",
  cShL: "0%,20%,45%,70%,100%{transform:none}10%,60%{transform:rotate(-22deg)}",
  cShR: "0%,20%,45%,70%,100%{transform:none}10%,60%{transform:rotate(22deg)}",
  cHair: "0%,100%{transform:rotate(-12deg)}45%,55%{transform:rotate(12deg)}",
  q1: "0%,30%{opacity:0;transform:scale(.4) rotate(-20deg)}42%{opacity:1;transform:scale(1.15) rotate(8deg)}50%,62%{opacity:1;transform:scale(1) rotate(0)}75%,100%{opacity:0;transform:scale(.6)}",
  q2: "0%{opacity:1;transform:scale(1)}12%,80%{opacity:0;transform:scale(.6)}88%{opacity:1;transform:scale(1.15) rotate(-8deg)}94%,100%{opacity:1;transform:scale(1)}",
  sBr: "from{transform:rotate(-1.5deg)}to{transform:translateY(-1px) scale(1.025,1.035) rotate(1.5deg)}",
  sMo: "from{transform:scale(.7)}to{transform:scale(1.15)}",
  sHair: "from{transform:rotate(-2deg)}to{transform:rotate(6deg)}",
  z: "0%{opacity:0;transform:translate(0,4px) scale(.6)}20%{opacity:1}100%{opacity:0;transform:translate(4px,-8px) scale(1.15)}",
  oBow: "0%,30%,70%,100%{transform:none}45%,55%{transform:translateY(1.5px) rotate(4deg)}",
  oScr: "from{transform:rotate(-7deg)}to{transform:rotate(7deg)}",
  oHair: "from{transform:rotate(-8deg) scaleY(.95)}to{transform:rotate(8deg) scaleY(1.05)}",
  dr: "0%{transform:translateY(-2px);opacity:0}20%{opacity:1}100%{transform:translateY(9px);opacity:0}",
  wFt: "0%{transform:translate(-3px,0)}25%{transform:translate(0,-5px)}50%{transform:translate(3px,0)}100%{transform:translate(-3px,0)}",
  wBob: "from{transform:none}to{transform:translateY(-2.5px)}",
  wSh: "from{transform:none}to{transform:scale(.93)}",
  wArL: "0%,100%{transform:rotate(16deg)}50%{transform:rotate(-6deg)}",
  wArR: "0%,100%{transform:rotate(6deg)}50%{transform:rotate(-16deg)}",
  wHair: "from{transform:rotate(-5deg) scaleY(1.05)}to{transform:rotate(5deg) scaleY(.92)}",
  yTilt: "from{transform:rotate(-2deg)}to{transform:rotate(2.5deg) translateY(.6px)}",
  yHand: "from{transform:translateY(-.6px)}to{transform:translateY(.6px)}",
  yPeek: "0%,50%,100%{transform:none}60%,84%{transform:translate(1.5px,9px) rotate(8deg)}",
  wave: "0%,100%{transform:none}4%,12%,20%{transform:rotate(-18deg)}8%,16%{transform:rotate(12deg)}26%,90%{transform:rotate(130deg)}",
  wPt: "0%,28%,90%,100%{transform:none}36%,48%,60%,72%{transform:rotate(55deg)}42%,54%,66%{transform:translateY(4px) rotate(22deg)}80%{transform:rotate(30deg)}",
  wHd: "0%,28%,36%,48%,60%,72%,100%{transform:none}5%,20%{transform:rotate(2.5deg)}42%,54%,66%{transform:scale(1.03,.95)}",
  wLook: "0%,28%,88%,100%{transform:none}36%,80%{transform:translate(-1.5px,2.5px)}",
  mPen: "0%,100%{transform:translate(-9px,-3px)}12%{transform:translate(-15px,2px)}46%{transform:none}56%,90%{transform:translate(1px,-5px)}",
  mInk: "0%,12%{stroke-dashoffset:100;opacity:0}13%{opacity:1}46%,92%{stroke-dashoffset:0;opacity:1}100%{stroke-dashoffset:0;opacity:0}",
  mHd: "0%,100%{transform:none}12%{transform:rotate(-1deg)}46%{transform:rotate(3deg)}60%,90%{transform:rotate(1deg)}",
  mFc: "0%,100%{transform:none}12%{transform:translate(-1px,2px)}46%,80%{transform:translate(2.5px,2px)}",
  wDash: "0%,26%,100%{opacity:0}4%,20%{opacity:1}",
};

/*
  He rests in these for minutes, and a smooth loop repaints him on every frame of the screen. Twelve poses per
  cycle cost about a third of that, and motion this small and slow looks the same.
*/
const RESTING = new Set(["calm", "attentive", "sleepy"]);
const inPoses = (rules) => rules.replace(/ease-in-out infinite/g, "steps(12) infinite");

function style(mood) {
  const smooth = BASE + "\n" + RULES[mood];
  const rules = RESTING.has(mood) ? inPoses(smooth) : smooth;
  const used = new Set();
  for (const m of rules.matchAll(/animation(?:-name)?:\s*([A-Za-z0-9]+)/g)) if (KEYFRAMES[m[1]]) used.add(m[1]);
  const frames = [...used].map((name) => `@keyframes ${name}{${KEYFRAMES[name]}}`).join("\n");
  return `<style>\n${rules}\n${frames}\n</style>`;
}

/*
  His outline is dark ink and would vanish on a dark page, so there it gets a thin light edge. An SVG in an <img>
  resolves prefers-color-scheme from the color-scheme of the element that shows it, and the .dark class sets that
  one, so the file follows the theme of the dashboard without a second set of drawings.
*/
const DARK_EDGE = "<style>.edge{display:none}@media (prefers-color-scheme:dark){.edge{display:inline}}</style>";
const DARK_OUTLINE = `<style>@media (prefers-color-scheme:dark){.ol{stroke:${C.smallOutlineOnDark}}}</style>`;
const EDGE_WIDTH = 1.6;

/**
 * The outlines of a drawing once more, wider and light, to stand behind it. The groups keep their classes, so
 * the edge moves with the part it belongs to. On a light page it is not displayed and costs nothing.
 */
export function edgeOf(drawing) {
  let out = drawing.replace(/<(?!\/?g\b)[^>]*>/g, (tag) => {
    if (!tag.includes('class="ol"')) return "";
    const scale = Number(tag.match(/scale\(([\d.]+)\)/)?.[1] ?? 1);
    return tag
      .replace('class="ol" ', "")
      .replace(/ (?:fill|stroke)="[^"]*"/g, "")
      .replace(/stroke-width="([\d.]+)"/, (_, width) => `stroke-width="${Number((Number(width) + (2 * EDGE_WIDTH) / scale).toFixed(2))}"`);
  });
  for (let before = ""; before !== out; ) {
    before = out;
    out = out.replace(/<g[^>]*><\/g>/g, "");
  }
  return `<g class="edge" stroke="${C.edge}">${out}</g>`;
}

const open = (viewBox, mood, dark) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}" class="${mood}" fill="none" stroke-linecap="round" stroke-linejoin="round" role="img" aria-labelledby="title">\n` +
  `<title id="title">Checky, ${mood}</title>\n${dark}\n`;

// Every drawing starts with the shadow, which stays under the edge.
const figureSvg = (mood, animated) =>
  open("0 0 120 120", mood, DARK_EDGE) +
  (animated ? style(mood) + "\n" : "") +
  DRAWINGS[mood].replace(shadow, shadow + edgeOf(DRAWINGS[mood])).replaceAll('class="ol" ', "") +
  "\n</svg>\n";
const smallSvg = (mood) => open("-1.5 0 27 27", mood, DARK_OUTLINE) + headShape(2.2, C.body, SO) + "\n" + SMALL_FACES[mood] + "\n</svg>\n";

/** "Checky" in Instrument Sans SemiBold, as outlines, so the logo needs no font. */
const WORDMARK =
  "M49.38 26.44Q47.53 26.44 45.96 25.78Q44.39 25.12 43.23 23.92Q42.08 22.72 41.44 21.08Q40.8 19.44 40.8 17.5Q40.8 15.56 41.43 13.95Q42.06 12.34 43.21 11.15Q44.36 9.96 45.93 9.32Q47.5 8.68 49.38 8.68Q51.48 8.68 53.17 9.5Q54.86 10.32 55.94 11.81Q57.01 13.3 57.25 15.3H53.92Q53.62 13.41 52.38 12.41Q51.15 11.42 49.4 11.42Q47.88 11.42 46.71 12.15Q45.55 12.88 44.9 14.23Q44.26 15.59 44.26 17.48Q44.26 19.39 44.91 20.79Q45.57 22.18 46.74 22.94Q47.92 23.7 49.44 23.7Q51.11 23.7 52.35 22.72Q53.59 21.73 53.93 19.84H57.3Q57 21.84 55.91 23.33Q54.83 24.82 53.15 25.63Q51.47 26.44 49.38 26.44ZM58.87 26.2V8.92H62.19V26.2ZM67.43 26.2V18.54Q67.43 17.47 66.89 16.94Q66.34 16.4 65.29 16.4Q64.39 16.4 63.69 16.81Q62.98 17.22 62.59 17.93Q62.19 18.65 62.19 19.62L61.88 16.67Q62.48 15.32 63.67 14.52Q64.85 13.72 66.54 13.72Q68.56 13.72 69.66 14.85Q70.75 15.98 70.75 17.88V26.2ZM78.69 26.44Q76.7 26.44 75.22 25.63Q73.73 24.82 72.91 23.38Q72.1 21.94 72.1 20.07Q72.1 18.18 72.91 16.75Q73.73 15.32 75.2 14.52Q76.66 13.72 78.6 13.72Q80.46 13.72 81.83 14.48Q83.2 15.25 83.96 16.61Q84.71 17.98 84.71 19.82Q84.71 20.18 84.69 20.49Q84.67 20.79 84.62 21.08H74.1V18.83H82L81.38 19.34Q81.38 17.73 80.63 16.94Q79.88 16.15 78.56 16.15Q77.08 16.15 76.24 17.16Q75.4 18.17 75.4 20.13Q75.4 22.05 76.24 23.03Q77.08 24.01 78.69 24.01Q79.6 24.01 80.27 23.68Q80.94 23.36 81.27 22.66H84.39Q83.79 24.42 82.35 25.43Q80.9 26.44 78.69 26.44ZM91.61 26.44Q89.73 26.44 88.29 25.62Q86.86 24.8 86.04 23.36Q85.22 21.92 85.22 20.07Q85.22 18.22 86.04 16.79Q86.86 15.35 88.29 14.54Q89.73 13.72 91.61 13.72Q93.18 13.72 94.43 14.3Q95.68 14.88 96.49 15.9Q97.3 16.92 97.53 18.3H94.33Q94.07 17.36 93.36 16.86Q92.64 16.35 91.66 16.35Q90.74 16.35 90.07 16.81Q89.39 17.26 89.03 18.1Q88.67 18.94 88.67 20.07Q88.67 21.21 89.03 22.05Q89.39 22.89 90.07 23.35Q90.74 23.81 91.66 23.81Q92.64 23.81 93.36 23.31Q94.08 22.8 94.34 21.87H97.53Q97.3 23.24 96.48 24.26Q95.67 25.28 94.42 25.86Q93.17 26.44 91.61 26.44ZM98.95 26.2V8.84H102.27V26.2ZM106.82 26.2 101.5 19.84 106.68 13.96H110.58L104.55 20.39L104.71 19.26L110.82 26.2ZM112.56 31.12 115.84 23.82 116.43 22.85 119.74 13.96H123.26L115.9 31.12ZM115.21 26.02 110.38 13.96H113.97L117.98 24.92Z";

const logoSvg = (color) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 123 35">\n` +
  `  <g transform="scale(1.2917)">${headShape(2.2, "", (w) => S(w, color))}${dot(8.3, 1.7, color)}${dot(15.7, 1.7, color)}</g>\n` +
  `  <path fill="${color}" d="${WORDMARK}"/>\n</svg>\n`;
const iconSvg = () =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">\n  <rect width="64" height="64" rx="14" fill="#d9ebf4"/>\n` +
  `  <g transform="translate(9.4 6.2) scale(1.88)">${headShape(2.4, C.white, S)}${dot(8.3, 1.9)}${dot(15.7, 1.9)}</g>\n</svg>\n`;

/** The top of the curl: the highest point of its curves, less half its outline. */
function curlTop() {
  const [x0, y0, ...rest] = CURL.match(/-?[\d.]+/g).map(Number);
  let from = [x0, y0];
  let top = y0;
  for (let i = 0; i < rest.length; i += 6) {
    const [, y1, , y2, x3, y3] = rest.slice(i, i + 6);
    for (let t = 0; t <= 1; t += 0.01) top = Math.min(top, (1 - t) ** 3 * from[1] + 3 * (1 - t) ** 2 * t * y1 + 3 * (1 - t) * t * t * y2 + t ** 3 * y3);
    from = [x3, y3];
  }
  return top - 4.5;
}

/** Where the calm figure stands in its square, without the shadow, as shares of the edge. */
function boxTs() {
  const top = curlTop();
  const bottom = FOOT.cy + FOOT.ry + 1.5;
  // The arms hang at x 21 and 99, 6 wide to each side, plus half an outline.
  const left = 21 - 6 - 1.5;
  const share = (value) => Number((value / 120).toFixed(3));
  return (
    "// Written by scripts/build-checky.mjs. Do not edit.\n\n" +
    "/** Where Checky stands in the square of his drawing, without his shadow, as shares of its edge. */\n" +
    `export const MASCOT_BOX = { left: ${share(left)}, width: ${share(120 - 2 * left)}, height: ${share(bottom - top)}, middle: ${share((top + bottom) / 2)} } as const;\n`
  );
}

/** Every generated file: path from the dashboard folder to its content. */
export function files() {
  const out = {};
  for (const mood of Object.keys(DRAWINGS)) {
    out[`public/checky/a/${mood}.svg`] = figureSvg(mood, true);
    out[`public/checky/a/still/${mood}.svg`] = figureSvg(mood, false);
    out[`public/checky/a/small/${mood}.svg`] = smallSvg(mood);
  }
  out["public/checky/logo-ink.svg"] = logoSvg(C.ink);
  out["public/checky/logo-white.svg"] = logoSvg("#fff");
  out["public/checky/logo-icon.svg"] = iconSvg();
  out["src/lib/mascotBox.ts"] = boxTs();
  return out;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const all = Object.entries(files());
  for (const [path, content] of all) {
    mkdirSync(dirname(join(ROOT, path)), { recursive: true });
    writeFileSync(join(ROOT, path), content);
  }
  console.log(`wrote ${all.length} files`);
}

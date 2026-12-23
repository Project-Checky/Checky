// Writes the drawings of Checky: public/checky/a/<mood>.svg (animated) and public/checky/a/still/<mood>.svg.
// Run: node scripts/build-checky.mjs. Edit this file, not the SVG files: they are generated.
//
// Each animated file carries its own <style>. Browsers run CSS animations inside an SVG that a page shows
// with <img>, and the media query for reduced motion switches them off. A still file is the same drawing
// without the motion, for small sizes and for the `still` prop of <Mascot>.

import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const OUT = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "checky", "a");
const O = "#22325a";
const S = (w, c) => `stroke="${c || O}" stroke-width="${w}"`;
const u = (n) => `url(#k${n})`;

const defs = `<defs>
<radialGradient id="kb" cx="34%" cy="26%" r="85%"><stop offset="0" stop-color="#e6f6ff"/><stop offset=".42" stop-color="#9ad8f7"/><stop offset="1" stop-color="#549fd6"/></radialGradient>
<linearGradient id="kao" x1="0" y1="0" x2="0" y2="1"><stop offset=".5" stop-color="${O}" stop-opacity="0"/><stop offset="1" stop-color="${O}" stop-opacity=".25"/></linearGradient>
<radialGradient id="kl" cx="35%" cy="30%" r="80%"><stop offset="0" stop-color="#d6f1ff"/><stop offset=".5" stop-color="#8fd0f3"/><stop offset="1" stop-color="#4b98d0"/></radialGradient>
<radialGradient id="kf" cx="40%" cy="30%" r="80%"><stop offset="0" stop-color="#a6dbf8"/><stop offset=".55" stop-color="#5aa9dc"/><stop offset="1" stop-color="#3478b3"/></radialGradient>
<linearGradient id="khr" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#b6e3fc"/><stop offset=".5" stop-color="#5fb0ea"/><stop offset="1" stop-color="#3a86c8"/></linearGradient>
<radialGradient id="ks"><stop offset="0" stop-color="${O}" stop-opacity=".38"/><stop offset="1" stop-color="${O}" stop-opacity="0"/></radialGradient>
<radialGradient id="ksp"><stop offset="0" stop-color="#fff" stop-opacity=".95"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>
<radialGradient id="ke" cx="38%" cy="32%" r="75%"><stop offset="0" stop-color="#5576b8"/><stop offset=".55" stop-color="${O}"/><stop offset="1" stop-color="#121c36"/></radialGradient>
<radialGradient id="kw" cx="40%" cy="35%" r="75%"><stop offset="0" stop-color="#fff"/><stop offset=".7" stop-color="#f4f8fc"/><stop offset="1" stop-color="#d3e0ee"/></radialGradient>
<radialGradient id="kbl"><stop offset="0" stop-color="#ff7fa0" stop-opacity=".85"/><stop offset="1" stop-color="#ff7fa0" stop-opacity="0"/></radialGradient>
<radialGradient id="kr" cx="38%" cy="30%" r="80%"><stop offset="0" stop-color="#ffb3c2"/><stop offset=".6" stop-color="#fb7185"/><stop offset="1" stop-color="#e14d68"/></radialGradient>
<radialGradient id="ky" cx="38%" cy="30%" r="80%"><stop offset="0" stop-color="#fff0b3"/><stop offset=".6" stop-color="#fbbf24"/><stop offset="1" stop-color="#e09a0b"/></radialGradient>
<linearGradient id="kpl" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffe7dc"/><stop offset="1" stop-color="#f7c2ad"/></linearGradient>
</defs>`;

// Parts of the figure.
const shadow = `<ellipse class="shd" cx="60" cy="109" rx="38" ry="6" fill="${u("s")}"/>`;
const foot = (x, c) =>
  `<g class="${c || ""}"><ellipse cx="${x}" cy="103" rx="9" ry="5" fill="${u("f")}" ${S(3)}/><ellipse cx="${x - 2.5}" cy="101.3" rx="3.5" ry="1.3" fill="#fff" opacity=".45"/></g>`;
const feet = foot(44) + foot(76);
const limb = (x, y, r, ry = 9) =>
  `<ellipse cx="${x}" cy="${y}" rx="6" ry="${ry}" transform="rotate(${r} ${x} ${y})" fill="${u("l")}" ${S(3)}/><ellipse cx="${x - 1.5}" cy="${y - 3}" rx="2" ry="3" transform="rotate(${r} ${x} ${y})" fill="#fff" opacity=".5"/>`;
// An arm turns around the point where it meets the body (px, py).
const arm = (c, [x, y, r, px, py], m) =>
  `<g class="${m || ""}"><g class="${c}" style="transform-origin:${px}px ${py}px">${limb(x, y, r)}</g></g>`;
const body =
  `<rect x="22" y="38" width="76" height="64" rx="26" fill="${u("b")}"/><rect x="22" y="38" width="76" height="64" rx="26" fill="${u("ao")}"/>` +
  `<rect x="22" y="38" width="76" height="64" rx="26" ${S(3)}/><ellipse cx="40" cy="50" rx="12" ry="6" transform="rotate(-24 40 50)" fill="${u("sp")}"/>` +
  `<path d="M93 58q3 14-2 30" stroke="#fff" stroke-width="2" opacity=".35"/>`;
const CURL = "M58 41C55 31 60 23 68 24C74 25.5 73 33.5 67 33C63 32.6 63.5 28 66.5 28.5";
const hair = `<g class="hair"><path d="${CURL}" ${S(9)}/><path d="${CURL}" stroke="${u("hr")}" stroke-width="5"/><path d="M60 31C60 27 63 25 66 25.5" stroke="#fff" stroke-width="1.4" opacity=".7"/></g>`;
const eye = (x, y, r) =>
  `<circle cx="${x}" cy="${y}" r="${r}" fill="${u("e")}"/><circle cx="${x + r * 0.34}" cy="${y - r * 0.34}" r="${r * 0.36}" fill="#fff"/><circle cx="${x - r * 0.32}" cy="${y + r * 0.36}" r="${r * 0.16}" fill="#fff" opacity=".85"/>`;
const blush = (y, a, b, s) =>
  `<ellipse cx="${a}" cy="${y}" rx="${7 * s}" ry="${4.5 * s}" fill="${u("bl")}"/><ellipse cx="${b}" cy="${y}" rx="${7 * s}" ry="${4.5 * s}" fill="${u("bl")}"/>`;
const wideEye = (x, y) =>
  `<g class="wide fb"><circle cx="${x}" cy="${y}" r="8.5" fill="${u("w")}" ${S(2.6)}/><circle cx="${x}" cy="${y}" r="3.6" fill="${u("e")}"/><circle cx="${x + 1.3}" cy="${y - 1.3}" r="1.3" fill="#fff"/></g>` +
  `<g class="lid fb" style="transform-box:fill-box;opacity:0"><path d="M36.5 ${y}a9.5 9.5 0 0 1 19 0z" transform="translate(${x - 46} 0)" fill="${u("b")}" ${S(2.6)}/></g>`;
const star = (x, y, s, c) =>
  `<g class="st fb ${c || ""}"><path transform="translate(${x} ${y}) scale(${s})" d="M0-9q1.5 7.5 9 9q-7.5 1.5-9 9q-1.5-7.5-9-9q7.5-1.5 9-9z" fill="${u("y")}" stroke="${O}" stroke-width="${2.3 / s}"/></g>`;
const question = (x, y, c, hidden) => {
  const d = "M-4.5-4q0-6 5-6t5 5q0 3-4.5 5q-1 .6-1 3.5";
  const t = `transform="translate(${x} ${y})"`;
  return `<g class="${c}"${hidden ? ' style="opacity:0"' : ""}><path ${t} d="${d}" ${S(6.5)}/><path ${t} d="${d}" stroke="#fb7185" stroke-width="3.2"/><path ${t} d="M-.5 9.5v.01" ${S(6.5)}/><path ${t} d="M-.5 9.5v.01" stroke="#fb7185" stroke-width="3.2"/></g>`;
};
const zed = (x, y, s, c) => {
  const t = `transform="translate(${x} ${y}) scale(${s})"`;
  return `<g class="z ${c}"><path ${t} d="M-3-3.5h6l-6 7h6" ${S(4.2 / s)}/><path ${t} d="M-3-3.5h6l-6 7h6" stroke="#38bdf8" stroke-width="${2 / s}"/></g>`;
};

// A hand held flat over an eye, fingers up. side -1 is the left hand, 1 the right.
const mitt = (x, y, side) =>
  `<g transform="rotate(${side * 14} ${x} ${y})"><rect x="${x - 9}" y="${y - 11}" width="18" height="20" rx="8" fill="${u("l")}" ${S(3)}/>` +
  `<path d="M${x - 3} ${y - 10.5}v6M${x + 3} ${y - 10.5}v6" ${S(2.2)}/><ellipse cx="${x - side * 4}" cy="${y + 2}" rx="2" ry="4" fill="#fff" opacity=".5"/></g>`;

const DRAWINGS = {
  calm:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [99, 78, -12, 95, 70]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="bk fb">${eye(46, 79, 6.5)}</g><g class="bk fb">${eye(74, 79, 6.5)}</g>` +
    `<path d="M55 88q2.5 3 5 0q2.5 3 5 0" ${S(3)}/>${blush(88, 35, 85, 1)}</g></g>`,
  attentive:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [102, 66, 58, 95, 72]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="brw"><path d="M68 66q7-4.5 13-1.5" ${S(3)}/></g>` +
    `<g class="bk fb">${eye(48, 79, 6.5)}</g><g class="bk fb">${eye(76, 79, 6.5)}</g>` +
    `<ellipse cx="61" cy="91.5" rx="2.8" ry="3.2" fill="${u("e")}"/>${blush(89, 35, 86, 0.9)}</g></g>` +
    `<g class="ping"><path d="M110 46l6-5M113 56h8M110 66l6 4" ${S(3.5, "#38bdf8")}/></g>`,
  alarmed:
    shadow + feet + arm("aL", [17, 60, -28, 24, 66]) + arm("aR", [103, 60, 28, 96, 66]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="brw"><path d="M38.5 67q5-5 11-2M81.5 67q-5-5-11-2" ${S(3)}/></g>` +
    `${wideEye(46, 80)}${wideEye(74, 80)}` +
    `<g class="mO"><ellipse cx="60" cy="93.5" rx="4.2" ry="5.2" fill="${u("e")}"/><ellipse cx="60" cy="96" rx="2.4" ry="1.6" fill="#fb7185"/></g>` +
    `<g class="mS" style="opacity:0"><ellipse cx="63" cy="94" rx="2.6" ry="2.2" fill="${u("e")}"/></g>${blush(90, 34, 86, 0.7)}</g></g>` +
    `<g class="puff fb" style="opacity:0"><circle cx="70" cy="97" r="3.5" fill="${u("w")}" ${S(2)}/><circle cx="75.5" cy="99" r="4.5" fill="${u("w")}" ${S(2)}/><circle cx="81" cy="96.5" r="3" fill="${u("w")}" ${S(2)}/></g>` +
    `<g class="pop fb"><path d="M90 30l-3 7l8-3z" fill="${u("r")}" ${S(2.5)}/><circle cx="100" cy="20" r="12" fill="${u("r")}" ${S(2.6)}/>` +
    `<ellipse cx="96" cy="14.5" rx="4" ry="2.4" transform="rotate(-30 96 14.5)" fill="#fff" opacity=".55"/><path d="M100 13.5v8M100 26.5v.01" stroke="#fff" stroke-width="4"/></g>`,
  happy:
    shadow +
    `<g class="jump">${foot(44, "fL")}${foot(76, "fR")}${arm("aL", [17, 54, -40, 24, 61], "mL")}${arm("aR", [103, 54, 40, 96, 61], "mR")}` +
    `<g class="tor">${hair}${body}</g><g class="fc"><path d="M40 81q6-8 12 0M68 81q6-8 12 0" ${S(3.5)}/>` +
    `<path d="M53 86q7 10 14 0z" fill="${u("e")}" ${S(3)}/><path d="M56.5 90.5q3.5-2.5 7 0q-3.5 3-7 0z" fill="#fb7185"/>${blush(88, 34, 86, 1.1)}</g></g>` +
    star(15, 24, 1) + star(106, 30, 0.7, "s2") + star(98, 8, 0.45, "s3"),
  thinking:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) +
    `<g class="hd">${hair}${body}<path d="M66 66q6-4 12-2" ${S(3)}/><path d="M40 68.5q5-2 10-1" ${S(3)}/>` +
    `<g class="bk fb"><g class="look">${eye(46, 78, 6.5)}</g></g><g class="bk fb"><g class="look">${eye(74, 78, 6.5)}</g></g>` +
    `<path d="M49 92q5-2 10 0" ${S(3)}/>${blush(89, 34, 86, 0.9)}<g class="chin" style="transform-origin:95px 80px">${limb(79, 92, 60, 10)}</g></g>` +
    `<g class="trail"><circle cx="90" cy="32" r="1.8" fill="#fff" ${S(1.8)}/><circle cx="95" cy="24" r="2.8" fill="#fff" ${S(2)}/></g>` +
    `<rect x="94" y="3" width="26" height="15" rx="7.5" fill="${u("w")}" ${S(2.4)}/>` +
    `<circle class="dot" cx="101" cy="10.5" r="2" fill="${O}"/><circle class="dot d2" cx="107" cy="10.5" r="2" fill="${O}"/><circle class="dot d3" cx="113" cy="10.5" r="2" fill="${O}"/>`,
  confused:
    shadow + feet + arm("aL", [18, 66, -38, 24, 70]) + arm("aR", [102, 66, 38, 96, 70]) +
    `<g class="hd">${hair}${body}<path d="M38.5 66q5-5 11-2" ${S(3)}/><path d="M69 71l10 1" ${S(3)}/>` +
    `<g class="bk fb"><g class="look">${eye(46, 79, 6.8)}</g></g><g class="look">${eye(74, 80, 4.8)}</g>` +
    `<path d="M54 93.5l11-3" ${S(3)}/>${blush(89, 34, 86, 0.85)}</g>` +
    question(100, 26, "q1", true) + question(18, 30, "q2"),
  sleepy:
    shadow + feet + arm("aL", [22, 82, 8, 25, 72]) + arm("aR", [98, 82, -8, 95, 72]) +
    `<g class="hd"><g style="transform:rotate(30deg);transform-origin:60px 41px">${hair}</g>${body}<path d="M39 79q7 5 14 0M67 79q7 5 14 0" ${S(3.5)}/>` +
    `<ellipse class="mo fb" cx="60" cy="92" rx="2.6" ry="3.2" fill="${u("e")}"/>${blush(88, 34, 86, 0.9)}</g>` +
    zed(90, 34, 0.9, "z1") + zed(98, 23, 1.1, "z2") + zed(107, 11, 1.3, "z3"),
  oops:
    shadow + feet +
    `<g class="hd"><g class="scr" style="transform-origin:28px 66px">${limb(24, 46, 18, 11)}</g>${hair}${body}` +
    `<g transform="translate(80 48) rotate(40)"><rect x="-9" y="-3.5" width="18" height="7" rx="3.5" fill="${u("pl")}" ${S(2)}/><rect x="-3" y="-3.5" width="6" height="7" fill="#f2b39c"/><circle cx="-6" cy="0" r=".7" fill="#d98e75"/><circle cx="6" cy="0" r=".7" fill="#d98e75"/></g>` +
    `<path d="M40 70l9-2.5M80 70l-9-2.5" ${S(3)}/><g class="bk fb">${eye(45, 81, 6)}</g><g class="bk fb">${eye(73, 81, 6)}</g>` +
    `<path d="M54 92q3 2.5 6 0q3-2.5 6 0" ${S(3)}/>${blush(89, 34, 86, 1)}</g>` +
    arm("aR", [99, 78, -12, 95, 70]) +
    `<path class="drp" d="M100 44q5 7.5 0 10.5q-5-3 0-10.5z" fill="#dbeafe" ${S(2.3)}/>`,
  walk:
    shadow + foot(44, "fL") + foot(76, "fR") + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [99, 78, -12, 95, 70]) +
    `<g class="hd">${hair}${body}<g class="fc" style="transform:translateX(2.5px)"><g class="bk fb">${eye(47, 79, 6.5)}</g><g class="bk fb">${eye(75, 79, 6.5)}</g>` +
    `<path d="M55 87q6 7 12 0z" fill="${u("e")}" ${S(3)}/>${blush(88, 36, 86, 1)}</g></g>`,
  shy:
    shadow + feet +
    `<g class="hd">${hair}${body}<g class="fc">${eye(46, 79, 6.5)}${eye(74, 79, 6.5)}` +
    `<path d="M54 93q3-2.5 6 0q3 2.5 6 0" ${S(3)}/><g class="bls">${blush(89, 34, 86, 1.25)}</g>` +
    `<g class="hL">${mitt(45, 78, -1)}</g><g class="hR"><g class="pk">${mitt(75, 78, 1)}</g></g></g></g>`,
  waving:
    shadow + feet + arm("aL", [21, 78, 12, 25, 70]) + arm("aR", [106, 50, 28, 99, 60]) +
    `<g class="hd">${hair}${body}<g class="fc"><g class="bk fb">${eye(46, 78, 6.5)}</g><g class="bk fb">${eye(74, 78, 6.5)}</g>` +
    `<path d="M53 87q7 9 14 0z" fill="${u("e")}" ${S(3)}/><path d="M56.5 91q3.5-2.2 7 0q-3.5 2.6-7 0z" fill="#fb7185"/>${blush(88, 34, 86, 1)}</g></g>` +
    `<g class="dash"><path d="M101 33l-3-4M109 29v-6M117 33l3-4" ${S(3.5, "#38bdf8")}/></g>`,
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
  aPop: "0%{transform:scale(0);opacity:0}4%{transform:scale(1.22);opacity:1}9%{transform:scale(1)}15%,19%{transform:rotate(-6deg)}17%,21%{transform:rotate(6deg)}26%,44%{transform:none;opacity:1}54%,100%{transform:scale(.5);opacity:0}",
  hJump: "0%{transform:none}10%{transform:scale(1.07,.9)}18%{transform:translateY(-15px) scale(.96,1.06)}34%{transform:translateY(-18px)}50%{transform:translateY(0) scale(1.08,.9)}58%{transform:scale(.97,1.04)}64%,100%{transform:none}",
  hHair: "0%{transform:none}10%{transform:scaleY(.8)}18%{transform:scaleY(.75) rotate(10deg)}30%{transform:scaleY(1.2) rotate(-6deg)}50%{transform:scaleY(1.25) rotate(4deg)}56%{transform:scaleY(.8) rotate(-8deg)}64%{transform:scaleY(1.08) rotate(5deg)}72%{transform:rotate(-3deg)}80%,100%{transform:none}",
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
  z: "0%{opacity:0;transform:translate(0,4px) scale(.6)}20%{opacity:1}100%{opacity:0;transform:translate(8px,-14px) scale(1.2)}",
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
  wDash: "0%,26%,100%{opacity:0}4%,20%{opacity:1}",
};

function style(mood) {
  const rules = BASE + "\n" + RULES[mood];
  const used = new Set();
  for (const m of rules.matchAll(/animation(?:-name)?:\s*([A-Za-z0-9]+)/g)) if (KEYFRAMES[m[1]]) used.add(m[1]);
  const frames = [...used].map((name) => `@keyframes ${name}{${KEYFRAMES[name]}}`).join("\n");
  return `<style>\n${rules}\n${frames}\n</style>`;
}

/*
  His outline is dark ink and would vanish on a dark page. An SVG in an <img> resolves prefers-color-scheme
  from the color-scheme of the element that shows it, and the .dark class sets that one, so the file follows
  the theme of the dashboard without a second set of drawings.
*/
const DARK_OUTLINE = `@media (prefers-color-scheme:dark){[stroke="${O}"]{stroke:#b7d3e8}}`;

/** The lines of the wave reach past the right edge of the common box. */
const VIEW_BOX = { waving: "0 -2 122 122" };

function svg(mood, animated) {
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${VIEW_BOX[mood] ?? "0 0 120 120"}" class="${mood}" fill="none" stroke-linecap="round" stroke-linejoin="round" role="img" aria-labelledby="title">\n` +
    `<title id="title">Checky, ${mood}</title>\n` +
    `<style>${DARK_OUTLINE}</style>\n` +
    (animated ? style(mood) + "\n" : "") +
    defs + "\n" + DRAWINGS[mood] + "\n</svg>\n"
  );
}

mkdirSync(join(OUT, "still"), { recursive: true });
for (const mood of Object.keys(DRAWINGS)) {
  writeFileSync(join(OUT, `${mood}.svg`), svg(mood, true));
  writeFileSync(join(OUT, "still", `${mood}.svg`), svg(mood, false));
}
console.log(`wrote ${Object.keys(DRAWINGS).length * 2} files to ${OUT}`);

// Tests of the drawings of Checky (scripts/build-checky.mjs, docs/adr/0357). Run: pnpm test:mascot
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { COLORS, DRAWINGS, SMALL_FACES, edgeOf, files } from "./build-checky.mjs";

// The app uses extensionless imports, which Node's TypeScript loader needs resolved.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.includes("/src/lib/") && /^\.\/\w+$/.test(specifier)) return next(new URL(`${specifier}.ts`, context.parentURL).href, context);
    return next(specifier, context);
  },
});

const { MASCOT_MOODS, MASCOT_VARIANTS, mascotSrc } = await import("../src/lib/mascot.ts");
const ROOT = fileURLToPath(new URL("..", import.meta.url));
const FILES = files();

test("the files in the repository are the ones the script writes", () => {
  for (const [path, content] of Object.entries(FILES)) assert.equal(readFileSync(ROOT + path, "utf8"), content, `${path}: run pnpm build:checky`);
  const onDisk = readdirSync(`${ROOT}public/checky`, { recursive: true }).filter((name) => name.endsWith(".svg"));
  assert.deepEqual(onDisk.map((name) => `public/checky/${name}`).sort(), Object.keys(FILES).filter((path) => path.endsWith(".svg")).sort(), "a file nobody writes");
});

test("every mood has a figure and a head, and every address has a file", () => {
  assert.deepEqual(Object.keys(DRAWINGS).sort(), [...MASCOT_MOODS].sort());
  assert.deepEqual(Object.keys(SMALL_FACES).sort(), [...MASCOT_MOODS].sort());
  for (const variant of MASCOT_VARIANTS) {
    for (const mood of MASCOT_MOODS) for (const form of ["moving", "still", "small"]) assert.ok(FILES[`public${mascotSrc(variant, mood, form)}`], `${form} ${mood}`);
  }
});

const luminance = (hex) => {
  const [r, g, b] = [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => {
  const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (light + 0.05) / (dark + 0.05);
};

test("his face reads on his body, and his outline has a light edge on a dark page", () => {
  for (const ground of ["body", "shade", "limb"]) assert.ok(contrast(COLORS.ink, COLORS[ground]) >= 4.5, `ink on ${ground}`);
  assert.ok(contrast(COLORS.ink, "#ffffff") >= 4.5);
  // The page and the band of the dark theme (globals.css).
  for (const page of ["#151d24", "#243b49"]) for (const line of [COLORS.edge, COLORS.smallOutlineOnDark]) assert.ok(contrast(line, page) >= 4.5, `${line} on ${page}`);
  assert.ok(contrast(COLORS.edge, COLORS.ink) >= 4.5);
  for (const [path, svg] of Object.entries(FILES)) {
    if (!path.includes("/a/")) continue;
    // No line of a figure changes its colour: only the edge comes in behind it. The heads swap their outline.
    const rule = path.includes("/small/") ? `.ol{stroke:${COLORS.smallOutlineOnDark}}` : ".edge{display:inline}";
    assert.deepEqual(svg.match(/@media \(prefers-color-scheme:dark\)\{[^}]*\}/g), [`@media (prefers-color-scheme:dark){${rule}`], path);
    if (!path.includes("/small/")) assert.equal(svg.split('class="edge"').length, 2, `${path}: one edge`);
  }
  for (const [mood, svg] of Object.entries(DRAWINGS)) {
    const face = svg.slice(svg.indexOf('<g class="fc"'));
    if (svg.includes('<g class="fc"')) assert.ok(!face.slice(0, face.indexOf("</g></g>")).includes('class="ol"'), `${mood}: an outline inside the face`);
  }
});

// ---- the frame -------------------------------------------------------------------------------------

const times = (m, n) => [m[0] * n[0] + m[2] * n[1], m[1] * n[0] + m[3] * n[1], m[0] * n[2] + m[2] * n[3], m[1] * n[2] + m[3] * n[3], m[0] * n[4] + m[2] * n[5] + m[4], m[1] * n[4] + m[3] * n[5] + m[5]];
const move = (x, y) => [1, 0, 0, 1, x, y];

function matrix(text = "") {
  let m = move(0, 0);
  for (const [, name, args] of text.matchAll(/(\w+)\(([^)]*)\)/g)) {
    const [a, b = name === "scale" ? a : 0, c = 0] = args.split(/[\s,]+/).map(Number);
    if (name === "translate") m = times(m, move(a, b));
    else if (name === "scale") m = times(m, [a, 0, 0, b, 0, 0]);
    else if (name === "rotate") {
      const r = (a * Math.PI) / 180;
      m = times(times(times(m, move(b, c)), [Math.cos(r), Math.sin(r), -Math.sin(r), Math.cos(r), 0, 0]), move(-b, -c));
    } else assert.fail(`transform ${name}`);
  }
  return m;
}

/** The points of a path, control points included: the curve never leaves their hull. */
function pathPoints(d) {
  const size = { m: 2, l: 2, h: 1, v: 1, q: 4, t: 2, c: 6, s: 4, a: 7, z: 0 };
  const points = [];
  let x = 0;
  let y = 0;
  for (const [, letter, args] of d.matchAll(/([a-zA-Z])([^a-zA-Z]*)/g)) {
    const code = letter.toLowerCase();
    const relative = letter === code;
    const numbers = (args.match(/-?(?:\d+\.?\d*|\.\d+)/g) ?? []).map(Number);
    for (let i = 0; i < numbers.length; i += size[code]) {
      const part = numbers.slice(i, i + size[code]);
      const [ox, oy] = relative ? [x, y] : [0, 0];
      if (code === "h") x = ox + part[0];
      else if (code === "v") y = oy + part[0];
      else if (code === "a") [x, y] = [ox + part[5], oy + part[6]];
      else {
        for (let k = 0; k < part.length; k += 2) points.push([ox + part[k], oy + part[k + 1]]);
        [x, y] = points.at(-1);
      }
      points.push([x, y]);
    }
  }
  return points;
}

/** The box of everything a drawing shows, outlines included. */
function bounds(svg) {
  const box = { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity };
  const stack = [move(0, 0)];
  for (const [, close, tag, text] of svg.matchAll(/<(\/?)(\w+)([^>]*?)\/?>/g)) {
    if (tag === "g") {
      if (close) stack.pop();
      else stack.push(times(stack.at(-1), matrix(text.match(/ transform="([^"]*)"/)?.[1])));
      continue;
    }
    const of = (name) => Number(text.match(new RegExp(` ${name}="([^"]*)"`))?.[1] ?? 0);
    const m = times(stack.at(-1), matrix(text.match(/ transform="([^"]*)"/)?.[1]));
    let points;
    if (tag === "path") points = pathPoints(text.match(/ d="([^"]*)"/)[1]);
    else if (tag === "rect") points = [[of("x"), of("y")], [of("x") + of("width"), of("y") + of("height")], [of("x") + of("width"), of("y")], [of("x"), of("y") + of("height")]];
    else {
      const [rx, ry] = tag === "circle" ? [of("r"), of("r")] : [of("rx"), of("ry")];
      points = Array.from({ length: 48 }, (_, i) => [of("cx") + rx * Math.cos((i * Math.PI) / 24), of("cy") + ry * Math.sin((i * Math.PI) / 24)]);
    }
    const half = (of("stroke-width") / 2) * Math.hypot(m[0], m[1]);
    for (const [px, py] of points) {
      const x = m[0] * px + m[2] * py + m[4];
      const y = m[1] * px + m[3] * py + m[5];
      box.left = Math.min(box.left, x - half);
      box.right = Math.max(box.right, x + half);
      box.top = Math.min(box.top, y - half);
      box.bottom = Math.max(box.bottom, y + half);
    }
  }
  return box;
}

test("nothing of a drawing is cut off at the edge of its square", () => {
  for (const [mood, svg] of Object.entries(DRAWINGS)) {
    const box = bounds(svg + edgeOf(svg));
    assert.ok(box.left >= 0 && box.top >= 0 && box.right <= 120 && box.bottom <= 120, `${mood}: ${JSON.stringify(box)}`);
  }
});

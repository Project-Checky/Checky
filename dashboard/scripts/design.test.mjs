// The rules of DESIGN.md that a search can check: colours outside the tokens, sizes outside the scale,
// shadows, gradients, capitals. It cannot see whether a page looks right; it only keeps the known tells out.
// Run: node --test scripts/design.test.mjs

import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const SRC = fileURLToPath(new URL("../src", import.meta.url));

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return walk(path);
    return /\.(tsx|ts|css)$/.test(entry.name) ? [path] : [];
  });
}

const FILES = walk(SRC).map((path) => ({ file: relative(SRC, path), lines: readFileSync(path, "utf8").split("\n") }));

const PALETTE = "slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose";

/**
 * A real exception is listed with the file it lives in and the reason, so the next reader knows it was meant.
 * `allow` entries are path prefixes relative to src.
 */
const RULES = [
  {
    name: "the marker is Checky's pen: a drawn stroke, never text, a fill or a border",
    pattern: /\b(?:text|bg|border|ring|outline|decoration|from|via|to|divide)-marker\b/g,
    allow: [],
  },
  {
    name: "font sizes come from the scale (11 and 13px, else the Tailwind names)",
    pattern: /\btext-\[(\d+(?:\.\d+)?)px\]/g,
    // Sizes from 20px on are display sizes; they are checked by the next rule.
    bad: (match) => !["11", "13"].includes(match[1]) && Number(match[1]) < 20,
    allow: [],
  },
  {
    name: "type larger than a page title exists only in the documented places",
    pattern: /\btext-\[(\d+(?:\.\d+)?)px\]/g,
    bad: (match) => Number(match[1]) >= 20,
    allow: [
      ["components/Tiles.tsx", "statValue, the one size of a key figure"],
      ["components/type.ts", "pageTitle, the title of a page"],
      ["components/ScoreBadge.tsx", "the score numeral"],
      ["components/briefing/Hero.tsx", "headline of the band"],
      ["app/(home)/page.tsx", "headline of the band"],
    ],
  },
  {
    name: "colours come from the tokens, not from the Tailwind palette",
    pattern: new RegExp(`\\b(?:text|bg|border|ring|fill|stroke|outline|from|via|to|divide|decoration)-(?:${PALETTE})-\\d{2,3}\\b|\\b(?:text|bg|border|ring|fill|stroke|outline|divide)-(?:white|black)\\b`, "g"),
    allow: [
      ["components/ui/sheet.tsx", "the scrim behind the sheet"],
      ["components/ui/button.tsx", "white text on the destructive fill, which has no foreground token"],
      ["components/ui/badge.tsx", "white text on the red counter dot"],
      ["app/(home)/checky/page.tsx", "the gallery shows the drawings on white in both themes"],
    ],
  },
  {
    name: "no hex colour in a component",
    // Six or eight digits only: three would also match an issue number (#123) or an anchor (#add).
    // A hex after a letter, "&" or "/" is an entity or part of an address.
    pattern: /(?<![\w&/])#(?:[0-9a-f]{6}|[0-9a-f]{8})\b/gi,
    allow: [
      ["app/globals.css", "the tokens are defined here"],
      ["lib/loginPage.ts", "the login page carries its own tokens (docs/adr/0229)"],
      ["components/checky/companion.css", "--checky-on-marker, dark text on the pink that is the same in both themes"],
    ],
  },
  {
    name: "the only shadows are shadow-card (a hairline) and shadow-overlay",
    pattern: /(?<![\w-])(?:drop-)?shadow-(?:2xs|xs|sm|md|lg|xl|2xl)\b|(?<![\w-])shadow(?=["'`\s])(?!-)/g,
    only: /\.tsx$/,
    allow: [],
  },
  {
    name: "no gradient or blur as decoration",
    pattern: /\bbg-(?:gradient|linear|radial|conic)-|\bbackdrop-blur|(?<![\w-])blur-(?:xs|sm|md|lg|xl|2xl|3xl)\b/g,
    allow: [],
  },
  {
    name: "no text in capitals and no letter spacing",
    // "first-letter:uppercase" is a capital at the start of a sentence and stays allowed.
    pattern: /(?<![\w-]|first-letter:)uppercase(?=["'`\s])|\btracking-(?:tighter|tight|wide|wider|widest|\[)|text-transform:\s*uppercase|letter-spacing:\s*(?!normal\b|0(?![.\d]))[-.\d]/g,
    allow: [],
  },
  {
    name: "no corner above 10px on a box",
    pattern: /\brounded(?:-[trbl]{1,2})?-(?:xl|2xl|3xl|4xl)\b/g,
    allow: [],
  },
  {
    name: "weights stop at 700 and emphasis is not italic",
    pattern: /\bfont-(?:extrabold|black)\b|(?<![\w-])italic(?=["'`\s])/g,
    only: /\.tsx$/,
    allow: [],
  },
  {
    name: "hover changes a colour, it does not lift or scale",
    pattern: /\bhover:-?(?:translate|scale)-|\bhover:shadow-(?!card\b|\[)/g,
    allow: [],
  },
  {
    name: "no sparkle icon for a model",
    pattern: /\b(?:Sparkles?|WandSparkles|Wand2?)(?:Icon)?\b/g,
    only: /\.tsx$/,
    allow: [],
  },
];

for (const rule of RULES) {
  test(rule.name, () => {
    const hits = [];
    for (const { file, lines } of FILES) {
      if (rule.only && !rule.only.test(file)) continue;
      if (rule.allow.some(([prefix]) => file.startsWith(prefix))) continue;
      lines.forEach((line, index) => {
        for (const match of line.matchAll(rule.pattern)) {
          if (!rule.bad || rule.bad(match)) hits.push(`${file}:${index + 1}  ${match[0]}`);
        }
      });
    }
    assert.deepEqual(hits, [], `see DESIGN.md; a real exception goes into the allow list of this rule with its reason`);
  });
}

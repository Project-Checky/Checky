# 0353. The look of the dashboard has one rule file, and a check for what a search can find

## Status
Accepted. Refined by 0356.

## Date
2026-11-29

## Context

The dashboard takes its look from Check24: a navy bar, white flat cards held by a hairline, blue only for
what can be clicked, small dense type. The tokens say this in `globals.css`, and the shared components
(`Panel`, `Chip`, `Button`) carry it. What a page builds by hand was written down nowhere. A survey of all
pages found the same few differences again and again:

- Cards built by hand with a border instead of the hairline, and with five paddings.
- Font sizes between the steps (10, 12.5, 15, 17px) and four sizes for the head of a section.
- Four shadows for a menu or a popover, a card that lifts on hover, glow shadows under Checky's desk.
- Form fields drawn as pills, pills built by hand next to `Chip`, buttons with their own height and weight.
- Blue for a state ("running"), a warning colour for a plain data series, stripes on the left as decoration.
- A label in capitals with letter spacing, a sparkle icon for a model.

Most pages are written by agents. Without a rule each one picks what a template would pick.

## Decision

- `DESIGN.md` in the repository root holds the rules of the look: what the dashboard never does, the meaning
  of every colour, the type scale, the radii, the surfaces, the controls, charts, motion and wording. It
  starts from what the stylesheets of check24.de state.
- `dashboard/src/components/surface.ts` names the surfaces a page may build by hand (`surface`, `surfacePad`,
  `surfaceInset`, `rowButton`, `overlay`). `--overlay-shadow` is the one shadow, the layer shadow of Check24
  with the hairline added; menus, popovers and the sheet use it.
- `dashboard/scripts/design.test.mjs` (`pnpm test:design`, part of `pnpm test`) searches the source for what
  a search can find: palette colours, hex values, sizes outside the scale, shadows, gradients, blur,
  capitals, letter spacing, corners above 10px, lift on hover, sparkle icons. An exception is one line in
  the allow list of its rule, with the reason.
- The pages were brought to these rules in the same change.
- The login page (0229) keeps its dot grid, glow and shadows. A flat version was tried, and the old one
  was preferred.

## Consequences

- A new page has one file to read, and a wrong class fails the test with the file and the line.
- The check sees class names only. Whether spacing, hierarchy and density are right still needs a look at
  the page in both themes.
- 13px and 11px stay as `text-[13px]` and `text-[11px]`. They are steps of the scale without a Tailwind name;
  a name of their own would have meant a rename in more than 400 places while several people add pages.
- The navy band of the start page and of the briefing keeps a headline larger than a page title. It is the
  one exception, named in `DESIGN.md`.

## Alternatives rejected

- Rules in `dashboard/README.md` only: the two lines there (styling, colour rule) did not stop the drift.
- An ESLint plugin for Tailwind classes: a new dependency for what eleven patterns in a test do.
- Theme tokens for 13px and 11px (`text-13`): right in the long run, too many conflicts today.

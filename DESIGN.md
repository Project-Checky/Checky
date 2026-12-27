# Design rules of the dashboard

These rules are binding for everything under `dashboard/src`. Read them before you add or change a page.
The dashboard is white, flat and dense, with text in ink and a pink mark at the thing to look at first. When a rule and the
code disagree, the code is wrong. When you need something the rules do not cover, extend a shared
component and add the rule here in the same change.

The tokens are in `dashboard/src/app/globals.css`. The shared pieces are in `dashboard/src/components`
(`type.ts`, `surface.ts`, `shell.ts`, `Panel`, `PageHeader`, `PageGrid`, `Tiles`, `ResultCard`, `Chip`,
`Segmented`, `DataTable`, `EmptyState`, `Fold`) and `dashboard/src/components/ui` (shadcn/ui).

## The look in short

- A white page. Text, buttons and the selected item of a control are ink (`#17222c`). Blue is data.
- The header is white and has two rows: logo, repository, role and theme; below them the views. No line
  between the rows, a hairline under both.
- One pale band (`#d9ebf4`, a tint of Checky's own blue) behind the headline of the start page and the briefing.
- One pen (`#f03a6a`): Checky marks what to look at first on a page (see "The pen").
- Instrument Sans in the weights 400 to 700. Text is small: 12 to 14px in lists, nothing set in capitals.
- A content column of 1280px.
- Cards are flat: a hairline, no shadow. The only shadow is a soft one under layers.
- Small flat one-colour icons. No decoration, no animation besides a loading state and the pen.
- Short factual labels in sentence case.

## What the dashboard never does

Each of these makes a page look generated.

- No gradient as decoration, no glow, no glass or blur, no coloured soft shadow.
  A gradient is allowed as a data mark (a hatching in a chart, the ramp of a legend) and for the fade of the band.
- No shadow on a card and no lift, scale or shadow on hover. Hover changes a colour, nothing else.
- No violet or other colour outside the tokens. `--bonus` marks the bonus task and nothing else.
- No text in capitals, no `tracking-*`, no small label above a headline for decoration.
- No emoji, no sparkle icon for "AI", no icon in a tinted circle in front of a figure or a headline.
- No coloured stripe on the left of a card for decoration. The stripe has one meaning (see "Colour").
- No corner above 10px on a box. No pills: buttons, chips and tabs have small corners.
- No large centred headline with a claim. A page starts with `PageHeader` and then shows data.
  The one exception is the band (see "The band").
- No motion that only decorates. The motions in `globals.css` each say one thing and are documented there.
- No marketing words: a label names a fact the data states.

## Colour

Use the token classes only (`text-foreground`, `bg-muted`, `text-primary`, ...). No hex, rgb or
Tailwind palette colour (`slate-500`, `blue-50`, `bg-white`, `text-black`) in a component: it would
not follow the dark theme. A new colour is a new token in `globals.css`, with its dark value.

Every colour has one meaning:

| Token | Meaning |
|---|---|
| `primary` (ink) | The filled button and the selected item of a control. |
| `foreground` (ink) | Text, key figures, ranks and scores. |
| `ring` (blue) | Focus. |
| `brand` (pale blue) | The band behind the headline of the start page and the briefing. |
| `marker` (pink) | Checky's pen, and his own badge. Never text, a fill, a control or a series of a chart. |
| `chart-1` (blue) | Data: bars, lines, dots, a state that is "in progress". |
| `chart-2` to `chart-5` | Further series of a chart, in this order. |
| `det`, `llm`, `dm` | Who wrote a note: measured (grey), a model (amber), the decision model (teal, dashed). |
| `success`, `warning`, `destructive` | Urgency only: good, look at it, broken. Never a category of data. |
| `counter` | The red count dot. |
| `muted-foreground`, `faint` | Secondary text; `faint` for the least important (axis labels, credits). |

- A link in text is ink with a thin underline. The base style of `a` draws it; `no-underline` takes it away. The title of a row or a card has none until the pointer is
  on it, because the whole row is clickable. The same goes for a whole paragraph of Checky that opens its note, because
  a fully underlined paragraph is hard to read. Never mark a link by a colour alone.
- A spinner, a "running" label, a progress bar take `chart-1`.
- A tinted background comes with its token pair (`bg-warning-bg text-warning`). Do not build a tint
  with an opacity (`bg-primary/10`, `border-destructive/40`) where a token exists. Opacity steps of
  `chart-*` are fine for data marks.
- The stripe on the left edge (`border-l-[3px]`) marks authorship: amber for a model, teal for the
  decision model. Nothing else gets a stripe; a quiet rule in front of a quote is `border-l-2 border-border`.
  Text a model wrote is drawn by `ModelText`, which sets the stripe and its light fill; do not rebuild it.
- Hover surfaces: `row-hover` for a row of a table or a list, `surface-hover` for a card or a
  secondary button, `accent` for a menu item or a ghost button.

## Type

Instrument Sans for text, Geist Mono for ids, paths, code and commands. Sizes, and nothing between them:

| Size | Class | Used for |
|---|---|---|
| 11px | `text-[11px]` | Labels inside a chart or a diagram, the counter dot, mono chips. |
| 12px | `text-xs` | Meta lines, chips, hints under a field. |
| 13px | `text-[13px]` | Dense interface text: table cells, small buttons, segmented controls, folds. |
| 14px | `text-sm` | Body text, captions, reading text. The base size. |
| 16px | `text-base` | The title of a card (`cardTitle`). |
| 20px | `text-xl` | A head above a group of cards (`sectionTitle`). |
| 28/34px | `pageTitle` | The title of a page (`PageHeader`). |
| 28/34px | `statValue` | A key figure. One size for every figure of every page. |

- A heading takes its class from `type.ts` (`pageTitle`, `sectionTitle`, `cardTitle`, `subTitle`, `cardCaption`),
  never sizes of its own. The same level looks the same on every page.
- No 10px, 12.5px, 15px, 17px. A lead sentence is `text-base`, reading text is `text-sm`.
- Larger type than `statValue` exists in three places only: the headline of the band,
  `ScoreCard` and `RankNumeral`.
- Weights: 400 for text, 500 for controls and chips, 600 for headings and figures. 700 is not needed.
  Never 800 or italic for emphasis.
- Sentence case everywhere. Numbers in columns and figures get `tabular-nums`.
- Reading text is at most about 80 characters wide (`max-w-[80ch]`).

## Shape

| Radius | Class | Used for |
|---|---|---|
| full | `rounded-full` | Dots, bars, the count dot. |
| 10px | `rounded-lg` | Cards, panels, inputs, selects, alerts, popovers, menus, the track of a segmented control. |
| 7px | `rounded-md` | Buttons, the item of a segmented control or tab, a clickable row, a menu item, a tooltip. |
| 5px | `rounded-sm` | Chips, inline code, small marks in a chart. |

- A form field (input, select, textarea) is `rounded-lg`. The repository picker of the start page and the
  question field of Checky have a 2px ink frame, because they are the main thing to do there.
- `rounded-xl`, `rounded-2xl`, `rounded-3xl` and arbitrary radii are not used on boxes.

## Surfaces

- A card is `surface` from `surface.ts`: `rounded-lg bg-card shadow-card`. `shadow-card` is a 1px
  hairline, not a shadow. Never add `border` to a card: the outline would double.
- Padding of a card is `surfacePad` (`px-5 py-4`). A card with a title is a `Panel`; do not rebuild
  its header by hand.
- A quiet box inside a card is `surfaceInset` (a muted fill, no outline). A state box uses its token
  pair without a border (`bg-danger-bg`).
- What floats (popover, menu, sheet, the hover card of a chart) uses `shadow-overlay`, the only real
  shadow of the app. Use `overlay` from `surface.ts` for one built by hand.
- "Nothing here" has three forms and no others. A page or a whole panel without data: `EmptyState`
  (`variant="card"` on a page, `variant="plain"` inside a panel). A block of a page that misses its
  data: `surfaceInset` with `text-[13px] text-muted-foreground` (`BlockEmpty` in `views/blocks.tsx`).
  One line inside a card: `text-sm text-muted-foreground`. A table says it in its `empty` text.
  No dashed boxes built by hand.

## Layout and spacing

- The page box is `shellContainer`: a 1280px column with 16/24px gutters. A page root is `PageGrid`
  (twelve columns) or `PageStack`; both set the gap between cards (16px, 20px from `lg`).
- Inside a card: 20px to the sides, 12px between blocks (`gap-3`), 8px between related items (`gap-2`).
- Pages are dense: a table row is about 36px, a control 28 to 36px. No section padding above 24px.

## Controls

- A button is `Button` from `ui/button`. Do not style a raw `<button>` or `<a>` as a button; a link
  that looks like a button is `<Button asChild>`.
  - `default` (filled ink): the one primary action of a view.
  - `outline` (strong grey outline): the same action repeated in a list, or the second action.
  - `secondary` (light grey outline): neutral actions, filters, toggles.
  - `ghost`: quiet actions in a toolbar. `link`: an action inside text. `destructive`: deletes something.
  - Sizes: `sm` (32px) is the default inside cards and toolbars, `default` (36px) next to an input,
    `xs` (28px) inside a dense row, `lg` (40px) only for the main action of a form.
  - Do not override height, radius or weight of a `Button` with classes. Two exceptions: a button
    whose label is a whole question may wrap (`h-auto min-h-8`), and the send button fills the
    height of the question field.
- One of several options: `Segmented` when the choice lives in the URL, `Tabs`/`HashTabs` for sections
  of a page. The selected item is filled with ink (`bg-primary text-primary-foreground`). A set
  filter and the open view in the header take the light tint (`bg-secondary`).
- A small label is `Chip` (or `Badge`): 22px, 12px text. Do not build a pill by hand. The label at
  the top of a result card is `LabelChip`.
- A table is `DataTable`. It sets the edge, the header and the row height.
- A fold is `Fold`; an explanation behind an icon is `InfoTip`.
- Icons are lucide, in the default stroke: `size-4` in a button, `size-3.5` in a small control,
  `size-3` in a chip. Arrows in text are the glyphs "→", "↑", "↓".
- Focus is the blue ring the components bring. Do not remove or restyle it; in the header use `headerFocus`.

## Charts

- Series take `chart-1` to `chart-5` in order; a single series is `chart-1`.
- Axis and tick labels: 11px, `muted-foreground`. Grid lines: `border`, 1px.
- A line of data is 2px, a sparkline 1.5px. A reference line is dashed `3 3`, a period that is not
  complete is dashed `3 2`.
- A bar track is `h-2 rounded-full bg-muted` (`h-1` inside a dense row). The mark of a legend is `size-2.5`.
- A hover card of a chart is `overlay`. A legend is plain text with a small mark, not a row of pills.
- Urgency colours mark a threshold or a violation, not a series. A band behind a chart that marks
  a span of time is neutral (`fill-foreground/[0.06]`).

## The band

The start page and the briefing each open with one band (`.band` in `globals.css`) in `brand`: a headline, one line of
text and one action. It spans the window and fades into the page, because the picker and the key figures overlap its
lower end. On the start page the header has the same tint. It is the only place where a headline is larger than
a page title.

- The headline is 40/52/58px on the start page and 30/36/40px on the briefing, by breakpoint.
- The button on the band is the `default` button. No second colour on the band besides the pen.
- Below the band the page follows every other rule: `sectionTitle`, `Panel`, `statValue`.

## The pen

The pen is `PenLine` (an underline) and `PenRing` (a circle) from
`components/Mark.tsx`. Besides them only Checky's own drawing `marking` shows the pen, on a page that has a mark.

- It marks what to look at first. When the same thing appears twice on a page (the figure and its bar, the
  first finding and its dot), both may carry it. Never two different things.
- What is marked comes from the data: the first finding of the ranking, the figure the facts or the
  briefing say to watch (`markedFigure` in `components/briefing/words.ts`). A page without such a thing has no mark.
- The text or the number must say the same as the mark. The mark is hidden from screen readers.
- It is drawn once, when the page opens. It does not repeat and does not react to the pointer, except for the ring in
  the score chart, which moves to the dot under the pointer.
- Never use it for a state, a warning, a category or decoration.

## Motion

- `transition-colors` at the default 150ms is the only transition of a control.
- The keyframes in `globals.css` (briefing, pipeline, bars, Checky) are the whole set. A new one
  needs a reason written next to it and must stop under `prefers-reduced-motion`.

## Words

- Short and factual, in sentence case, without an exclamation mark. Say what the data states.
- A button names what happens ("Open finding", "Create issue"), not "Click here" or "Learn more".
- An empty state says what is missing and how to get it.

## Checky

Checky, the mascot, is the only character of the app. His drawing and his movement are his own
(`dashboard/src/components/checky`). The chat, the desk and the bubbles around him follow these
rules: they use the tokens, the radii and the buttons above.

Rules for a new drawing (ADR 0357):

- One curl, rolled to the right. A block with round corners, wider than high. Eyes in the lower half, wide apart.
- Short round arms and two feet. No neck, no clothes, no nose. The only things he holds are the pen and what a mood needs.
- Flat colours from `COLORS` in `dashboard/scripts/build-checky.mjs`: two blues for the body, ink for every line. No gradient.
- His outline is ink in both themes. On a dark page a thin light edge goes around it. Only the small head swaps its outline.
- From 33px on he is the whole figure. Up to 32px he is the head of the logo with the face of the mood, never below 16px.
- He is not stretched, recoloured, or turned upside down. He may be mirrored, so he faces where he goes.
- A drawing shows a mood by its eyes, its mouth and its arms first. A sign beside him ("!", "?", "z") only adds to it.

All his files are generated. Change the script, run `pnpm build:checky`, and look at `/checky` in both themes.

## The login page

The login page (`dashboard/src/lib/loginPage.ts`, ADR 0229) carries its own copy of the tokens, because nothing else is
served before a login. It has its own sizes and a dot grid, on the tint of the band.

## Before you finish a change

- `pnpm lint && pnpm typecheck` in `dashboard/`.
- `pnpm test:design` checks the rules that can be checked by a search (colours outside the tokens,
  sizes outside the scale, shadows, gradients, capitals). A real exception goes into the allowlist
  of `scripts/design.test.mjs` with its reason.
- Look at the page in both themes.

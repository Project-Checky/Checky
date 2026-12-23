# 0356. The dashboard has a look of its own

## Status
Accepted. Refines 0353. Refined by 0357.

## Date
2026-12-23

## Context

The dashboard took its look from Check24 (0353), because it was built for their challenge at a hackathon: a navy bar, a
search pill with a yellow frame, their hex values, and a slanted wordmark with a smile under it. Checky is now a public
project. It must not look like the product of another company, and a wordmark close to a registered one is a risk.

We keep the structure: dense pages, flat cards with a hairline, one meaning per colour, short factual words. Only the
identity changes. Four directions were drawn as working pages and compared.

## Decision

- Ink replaces blue as the colour of text, buttons and selection. A link in text is ink with a thin underline. Blue is
  data. The colours with a fixed meaning (amber for a model, teal for the decision model, the urgency colours, violet for the
  bonus) are kept in slightly different tones.
- The header is white with two rows: logo, repository, role and theme, then the views. A pale tint of Checky's blue
  stands behind the headline of the start page and the briefing and fades into the page.
- A pink underline or ring, Checky's pen, marks what to look at first on a page. What is marked comes from the data.
  The rules are in `DESIGN.md`, "The pen", and `pnpm test:design` refuses the colour as text, fill or border.
- The wordmark is Checky's face and his name in Instrument Sans. The font files are Instrument Sans and Geist Mono, both
  under the SIL Open Font License, in `dashboard/src/fonts`.
- Buttons, tabs and chips have small corners instead of pills. The boxed rating square is a plain number.
- The rows of the findings list show the four factors of the score and the place in the code. The two charts above it
  stand side by side.
- Checky's drawings get a light outline on a dark page, through `prefers-color-scheme` inside the SVG file.
- `DESIGN.md` stays the one rule file and its check stays (0353). Its reference to Check24 is gone.

## Consequences

- A contributor needs no knowledge of Check24 to judge a page.
- The pen must not mark two different things on a page. The check cannot find that, so a reviewer has to look for it.
- A link needs an underline or a clickable row around it, because it has no colour of its own any more.
- The findings page reads the places of the findings it shows, up to 50, from the note index.
- An older browser that resolves `prefers-color-scheme` in an image from the system shows the outline of the system theme.
- The price set `check24` in `config/models.yaml` stays, because it names the prices of an endpoint.

## Alternatives rejected

- A light blue band across the header with Checky's colours everywhere: the smallest change, but the dashboard would still look blue.
- A deep plum bar with pink buttons: the links were too close to the red for "broken".
- A plain developer tool without a band: without Checky it looked like any other tool. Its logo and its finding rows were
  taken over.
- The views in a sidebar, or in one row with the logo: we want them in their own row under the top bar.

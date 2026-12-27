# 0303. A page's place is his home, and the seat at the logo fits the logo

## Status

Accepted. Refines 0289. Refined by 0357 and 0358.

## Date

2026-11-28

## Context

0289 gave Checky one home, a seat next to the logo, and collapsed every place a page offers
(`data-checky-perch`). On the briefing of the day that took him out of the hero, which was drawn for him.
The product owner on 2026-11-28: on the briefing he belongs in his place, not in the bar. And in the bar he
was too small: 48 px with the body well under the height of the letters, and not centred on them.

## Decision

- A page that offers a place has him there: the place is his home on that page. Only its own drawing
  hides (`visibility: hidden` on its image), the place keeps its room, the tail of a callout and the frame
  of an empty state show again.
- A page without a place has him in the seat next to the logo, as in 0289. The corner seat when the bar is
  scrolled away stays.
- In the seat his body is 1.2 times as tall as the logo and centred on it, so it reaches 10 % above and
  below. The size comes from the logo's box: the drawing fills 76 % of its square in height, 78 % in
  width, with its middle at 58 % (measured on `public/checky/a/still`). The seat is as wide as his body.

## Consequences

- At 1440 px: logo 44 px, Checky 69 px square, body about 53 px. At 390 px: 38 px square.
- The briefing hero looks as designed again; the other pages keep the seat.

## Refined (2026-11-29)

A drop on the box that holds his place of the page (the blue hero of the briefing) puts him home, with his short
"put down" line and no explanation of the box: the user puts him back (product owner).

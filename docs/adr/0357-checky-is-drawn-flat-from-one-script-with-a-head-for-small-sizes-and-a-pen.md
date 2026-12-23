# 0357. Checky is drawn flat from one script, with a head for small sizes and a pen

## Status
Accepted. Refines 0225, 0303 and 0356.

## Date
2026-12-23

## Context

Checky was drawn quickly at the hackathon, and we want to keep him. Problems with the drawings:

- On a dark page every ink line turned light (0356), the face included. Mouth, brows and closed eyes had a contrast of
  1.0 to 1.9 to his body and could not be seen.
- The lists show him at 16 to 22px, where the figure with arms, light and shade cannot be read.
- The thought bubble and the lines of the attentive drawing were cut off at the edge, the waving arm did not touch the
  body, and the moving "z" and the jump left the frame.
- The logos were files of their own with another ink. His proportions were copied by hand into `stage.ts`, and the middle
  of the figure was wrong there (58 % of the height instead of 54 %).
- Soft gradients and gloss (0225) do not fit the flat look of 0356.
- His drawing looped at the full frame rate for as long as a page was open.

## Decision

- The shapes and the moods stay. The colours are flat: two tones for the body, one for each other part, the ink of the
  dashboard for every line. There is no gradient.
- The figure has the same ink outline in both themes. On a dark page a thin light edge stands around it, so arms, feet and
  curl keep their shape. The script makes the edge from the outlines, and on a light page it is not displayed.
- Up to 32px `Mascot` shows his head alone, with the eyes and the mouth of the mood (`small/`). It is the head of the logo.
  On a dark page the outline of the head turns light, because two lines do not fit at 16px.
- `scripts/build-checky.mjs` writes everything: the drawings, the heads, the logos and `src/lib/mascotBox.ts`, which says
  where the figure stands in its square.
- A new mood, `marking`: he draws a line with the pen of 0356. He plays it once when he arrives at a page that has a mark,
  and now and then as a look of his own there. On a page without a mark he never shows the pen.
- The drawings he rests in (calm, attentive, sleepy) move in twelve poses per cycle instead of on every frame, and the
  companion drops the hidden drawing after a change. He still keeps moving (0306).
- A change of drawing comes with a short dip of the body, which hides the jump of the arms and brows in the fade.
- `pnpm test:mascot` checks that the files are the ones the script writes, that every mood has all its files, the contrast
  of the face, the outline and the edge, and that no still drawing leaves its square.

## Consequences

- A new mood needs a figure, a head, a line in `src/lib/mascot.ts` and a run of `pnpm build:checky`.
- The test sees the still drawings. Whether the motion leaves the square has to be checked by eye.
- Pink appears in one drawing of Checky. `DESIGN.md` names it as the one exception next to `Mark.tsx`.
- The edge moves with him, so his loop costs a little more on a dark page than on a light one.

## Alternatives rejected

- A 3D figure: a renderer and a model of well over 100 KB against 2 KB per mood, a second set of pictures for the README and
  the login page, and no gain at the sizes he is shown at.
- An animation runtime such as Rive: worth it when he has to react to the pointer, which nothing asks for.
- A light outline in place of the ink one on a dark page: he looked like another figure there than in the light theme.
- The ink outline alone on a dark page: it vanishes, the arms and feet float, and the small head loses its curl.

# 0283. Checky puts a box in the spotlight and can be dropped on one

## Status

Accepted. Extends 0261 and 0289. Refined by 0358.

## Date

2026-11-28

## Context

In the tour, in the guided walk of "Show me" and after an answer, Checky stands at a box of the page and
talks about it. A figure in its corner is easy to miss on a full page. And the product owner wants the
user to drag Checky onto a box to ask about it (2026-11-28). Pat also saw two faults: the bubble was cut
off at the right edge of the window, and a drag during the tour ended the tour, so "Next" was gone.

## Decision

- `spotlight(box)` on the stage puts a ring around one box and dims the rest of the page. It is one frame
  at the end of `<body>`, in document coordinates, under Checky's layer (z-index 39 below 40), with a
  large shadow as the dimmed page and the brand yellow as the ring. It takes no pointer events, so the
  page stays usable, and Checky and his bubble stay bright above it.
- It fades in; from one box to the next it glides. It follows scroll, resize and layout changes with the
  frame loop of 0289. `spotlight(null)` and every route change clear it. No motion with reduced motion.
- A box is an element that matches `BOX_SELECTOR` (`[data-checky-box], [data-checky-target]`).
- A drag ends only his walk. It no longer closes the bubble, so the tour and the spotlight go on. The
  bubble goes along while he is held and is placed again on the drop. A drag can start during a walk, not
  during a press, because a press carries the click of the user.
- On the drop the stage looks for the box under his centre: the topmost element there that is not Checky
  himself, and the nearest box around it. On a box he stands in its top right corner and the `onDrop`
  listeners get the box. On no box they get null; he snaps to his seat within 140 px, or stays where he
  was dropped. His "put down" line is said only when nobody explains the box, and never into an open
  bubble.
- A bubble stays fully inside the window, 8 px from every edge, also while he walks or is held. From his
  seat it opens below him and to the right. The widths of the bubbles come from the width of the window
  without its scrollbar (`--checky-vw`), not from `100vw`. A bubble that grows (a chat with a new message)
  is placed again.

## Consequences

- The tour, the guided walk and the answers show which box they mean without moving the page.
- A drop on the hero of the briefing is a drop on a box, because the hero is a target too.
- The page under the spotlight stays clickable. The stage clears it only on a route change; otherwise
  whoever set it clears it.

## Alternatives rejected

- Four dimming panels around the box: four elements to place on every frame instead of one.
- An SVG mask over the window: it needs a repaint of the whole window on every scroll.
- Ending the tour on a drag, as before: the user only moved Checky aside and lost his place in the tour.

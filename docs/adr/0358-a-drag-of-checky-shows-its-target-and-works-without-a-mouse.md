# 0358. A drag of Checky shows its target and works without a mouse

## Status

Accepted. Refines 0283, 0303 and 0324.

## Date

2026-12-23

## Context

Dropping Checky on a box to have it explained worked, but testing it in the browser turned up several problems:

- Nothing showed which box he would land on. The box under his centre counted, not the one under the pointer.
- There was no way to reach boxes further down or to cancel a drag. On a tall, scrolled box he left the window.
- Touch, windows below 640 px, reduced motion and the keyboard were not supported.
- After a second drop, a question typed before the answer arrived was sent about the first box. Late answers
  replaced tour stops and took the focus from other fields.
- Finding pages, findings rows and several panels were no boxes.

## Decision

- A dashed ring with the name of the box marks the target during a drag. Preview and drop use `landingAt`: the
  box under the pointer first, then his home if it is near, then the box under his centre.
- While dragged he is at most 72 px wide, and the open chat and the spotlight are hidden.
- The page scrolls near the top and bottom of the window. Escape puts him back.
- He glides to his spot in 280 ms. In a tall box he stands at the top of the visible part.
- Dragging works with mouse, pen and touch, at any width and with reduced motion.
- With Checky focused, the arrow keys select a box, Enter or Space drops him and Escape cancels.
- The chat is about the new box as soon as he is dropped. A question, the tour, Escape or a click outside
  cancels the pending explanation.
- Dropping him on the same box again continues its chat.
- A drop during a running question keeps the question. Its answer stays in the chat and does not open the desk.
- Finding sections, findings rows, team themes, figure rows and the drift ribbon are boxes now. Rows are nested
  in an outer box, so the walk and the page context do not list each one.

## Consequences

- Until the first drop, his hover line tells the user about dragging.
- A swipe that starts on Checky does not scroll the page.
- During a tour a drop only moves him.
- Modules in the map graph are not targets, because the stage needs HTML elements and the nodes are SVG.

## Alternatives rejected

- The spotlight as preview: dimming the page for every box he passes flickers.
- A long press to start a drag on touch: slower, and nothing hints at it.
- Clicking a box to explain it: conflicts with the links and charts inside.

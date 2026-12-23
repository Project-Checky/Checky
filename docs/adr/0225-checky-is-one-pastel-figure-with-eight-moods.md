# 0225. Checky is one pastel figure with eight moods

## Status

Accepted. Refines 0092. Refined by 0357.

## Date

2026-11-28

## Context

0092 kept three proposals for Checky (tick box, owl, magnifier) with four moods each, and moved the
wrapper of the image with CSS. The team chose one figure: a soft, glossy pastel-blue block with a curl of
hair, drawn with light and shade so it reads as a small toy. The tick on its forehead was dropped: it read
as a mark on the face, not as a crest.

The four moods of a briefing do not cover the states of a page. Pages without data showed calm ("nothing
needs attention"), the pages for a missing address showed attentive ("there is a finding to look at"), and
loading and failures showed no Checky. Motion of the whole image looked flat, because the arms and eyes
did not move on their own.

## Decision

- One variant, `a`. The drawings of `b` and `c` are removed.
- Eight moods in two groups. Briefing moods: calm, attentive, alarmed, happy. The backend picks one, and
  the type `BriefingMood` holds only these four, so a briefing can never name a page state. Page states:
  thinking (loading or running), confused (no such page), sleepy (no data yet), oops (something failed).
  Only the frontend picks these.
- `scripts/build-checky.mjs` writes all drawings. The SVG files are generated and not edited by hand.
- Each animated file carries its own `<style>`: CSS animations of the parts (arms at the shoulder, eyes,
  brows, head, hair, extras). Browsers run them in an SVG shown with `<img>`, and a media query switches
  them off for `prefers-reduced-motion`. `Mascot.module.css` no longer moves the wrapper.
- Each mood also has a still copy in `still/`. The page cannot pause motion inside an `<img>`, so the
  `still` prop of `Mascot` loads that copy. The favicon is the still calm drawing.
- `EmptyState` shows sleepy by default. A page that is empty because all is well passes calm. Both
  not-found pages show confused. Blocks that cannot be drawn and a failed question show oops. The ask form
  shows thinking while the command runs.

## Consequences

- A new mood is a new entry in the script and in `src/lib/mascot.ts`, then a run of the script.
- Alarmed and happy play short scenes in a loop (alarmed: fright, then a sigh; happy: jump with a turn).
  On a page that stays open they repeat. If that disturbs, the scenes can play a few times and stop.
- The loaders of the module map and the diff graph still show text only.

## Alternatives rejected

- Pre-rendered 3D clips (WebM and HEVC with alpha): truer depth, but a `<video>` per Checky, two formats for
  Safari, and a 3D source the team must keep. The 2.5D drawing was preferred.
- Page states as briefing moods: the backend would have to know about loading and failures in the browser.

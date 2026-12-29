// Checky, the mascot. The drawings are SVG files in public/checky/<variant>/<mood>.svg, written by
// scripts/build-checky.mjs. Each animated file has a still copy in still/ and a head for small sizes in small/.

import { BASE_PATH } from "./demo";

export const MASCOT_VARIANTS = ["a"] as const;
export type MascotVariant = (typeof MASCOT_VARIANTS)[number];

/** The moods a briefing can hold. The backend picks one (internal/thinkers/news/persona_rules.go); the page shows it. */
export const BRIEFING_MOODS = ["calm", "attentive", "alarmed", "happy"] as const;
export type BriefingMood = (typeof BRIEFING_MOODS)[number];

/** The moods for the state of a page. Only the frontend picks these. */
export const PAGE_MOODS = ["thinking", "confused", "sleepy", "oops", "walk", "shy", "waving", "marking"] as const;
export type PageMood = (typeof PAGE_MOODS)[number];

export const MASCOT_MOODS = [...BRIEFING_MOODS, ...PAGE_MOODS] as const;
export type MascotMood = BriefingMood | PageMood;

/** Change this one constant to switch the mascot in the whole app. */
export const DEFAULT_MASCOT_VARIANT: MascotVariant = "a";

export const MASCOT_VARIANT_NAME: Record<MascotVariant, string> = {
  a: "Pastel",
};

export const MASCOT_VARIANT_IDEA: Record<MascotVariant, string> = {
  a: "A soft pastel-blue block with a curl of hair, in flat colours.",
};

export const MASCOT_MOOD_MEANING: Record<MascotMood, string> = {
  calm: "Nothing needs attention.",
  attentive: "There is a finding to look at.",
  alarmed: "A finding needs action now.",
  happy: "Better than the last run.",
  thinking: "Something is loading or running.",
  confused: "The page does not exist.",
  sleepy: "There is no data here yet.",
  oops: "Something failed.",
  walk: "Checky walks around the login page.",
  shy: "Checky covers its eyes while a password is typed.",
  waving: "Checky greets you on the home page.",
  marking: "Checky marked something on this page with his pen.",
};

export function isBriefingMood(value: unknown): value is BriefingMood {
  return (BRIEFING_MOODS as readonly unknown[]).includes(value);
}

const RESTING: Partial<Record<MascotMood, MascotMood>> = { happy: "calm", alarmed: "attentive", waving: "calm", oops: "confused", marking: "calm" };

/**
 * The drawing Checky rests in after one cycle of a mood (docs/adr/0306): a jump, a fright, a wave, a
 * stroke of his pen and a failure do not loop forever; every other drawing loops as it is. A sleepy place
 * (no data yet) rests calm, so he looks asleep only when he sleeps.
 */
export function restingMood(mood: MascotMood, ofPlace = false): MascotMood {
  if (ofPlace && mood === "sleepy") return "calm";
  return RESTING[mood] ?? mood;
}

/** "moving": the drawing with its motion. "still": the same without. "small": his head alone, without motion. */
export type MascotForm = "moving" | "still" | "small";

/** Up to this edge length in pixels only his head is shown. The whole figure is unreadable there. */
export const SMALL_MAX = 32;

export function mascotSrc(variant: MascotVariant, mood: MascotMood, form: MascotForm = "moving"): string {
  return `${BASE_PATH}/checky/${variant}/${form === "moving" ? "" : `${form}/`}${mood}.svg`;
}

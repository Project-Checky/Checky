import type { Manifest, SwitchedOff } from "./types";

/** The entry of a feature that does not run, or null when it does. An older export states none. */
export function switchedOff(manifest: Pick<Manifest, "switched_off"> | null, feature: string): SwitchedOff | null {
  return manifest?.switched_off.find((entry) => entry.id === feature) ?? null;
}

export function offSentence(off: SwitchedOff): string {
  return off.reason.startsWith("needs ") ? `This feature ${off.reason}, which is switched off.` : "An admin has switched this feature off.";
}

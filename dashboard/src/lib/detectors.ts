/** What one finding of a detector is called, singular and plural, for "and 12 more hotspots". */
const DETECTOR_NOUN: Record<string, [string, string]> = {
  "cycle.file": ["file cycle", "file cycles"],
  "cycle.module": ["module cycle", "module cycles"],
  // one finding holds the disabled tests of a module, or of the test files outside every module
  disabled_tests: ["disabled test group", "disabled test groups"],
  duplicates: ["duplicate", "duplicates"],
  hidden_coupling: ["hidden coupling", "hidden couplings"],
  hotspot: ["hotspot", "hotspots"],
  hub: ["hub", "hubs"],
  knowledge_island: ["knowledge island", "knowledge islands"],
  new_usage: ["new usage", "new usages"],
  oversized_component: ["oversized component", "oversized components"],
  rule_violation: ["rule violation", "rule violations"],
  scanner: ["scanner finding", "scanner findings"],
  thin_review: ["thinly reviewed module", "thinly reviewed modules"],
  unstable_dependency: ["unstable dependency", "unstable dependencies"],
  untested_hotspot: ["untested hotspot", "untested hotspots"],
};

/** What a plugin calls the findings of its detector. Checky's own detectors are in the table above. */
export interface DetectorNames {
  singular: string;
  plural: string;
}

export const capitalize = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);

/** "12 hotspots": the plural from the count, and a readable fallback for a detector nobody named. */
export function detectorNoun(detector: string, count: number, names?: DetectorNames | null): string {
  const noun = DETECTOR_NOUN[detector];
  if (noun) return count === 1 ? noun[0] : noun[1];
  if (names) return count === 1 ? names.singular : names.plural;
  const generic = count === 1 ? "finding" : "findings";
  return detector ? `${detector.replace(/[._]/g, " ")} ${generic}` : generic;
}

/** The detector as a capitalised name for one finding, for example "Hidden coupling". */
export function detectorName(detector: string, names?: DetectorNames | null): string {
  return capitalize(DETECTOR_NOUN[detector]?.[0] ?? names?.singular ?? detector.replace(/[._]/g, " "));
}

/** A category such as "change_risk" in plain words, capitalised: "Change risk". */
export function categoryName(category: string): string {
  return capitalize(category.replace(/_/g, " "));
}

/** The names from a payload, or null when it states none. */
export function detectorNames(value: unknown): DetectorNames | null {
  if (typeof value !== "object" || value === null) return null;
  const { singular, plural } = value as Record<string, unknown>;
  return typeof singular === "string" && typeof plural === "string" && singular && plural ? { singular, plural } : null;
}
